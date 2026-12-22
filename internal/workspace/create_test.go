package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

func loadTestCatalog(t *testing.T) (string, catalog.Catalog) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"yoby.toml":               "format = 1\n",
		"identities/cliente.toml": "id = \"cliente\"\n",
		"targets/laptop.toml":     "id = \"laptop\"\nroot = \"/tmp/yb\"\n",
		"projects/api/project.toml": `id = "api"
identities = ["cliente"]

[[repositories]]
url = "git@github.com:org/api.git"

[[repositories]]
url = "git@github.com:org/shared.git"
`,
	}
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatalf("catalog.Load falló: %v", err)
	}
	return dir, cat
}

func TestObserveTargetFollowsSymlinkOnRoot(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "real-root")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(base, "link-root")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatal(err)
	}

	obs, err := ObserveTarget(linkRoot, filepath.Join(linkRoot, "workspaces", "ws-1"))
	if err != nil {
		t.Fatalf("ObserveTarget falló: %v", err)
	}
	if !obs.RootExists || !obs.RootIsDir {
		t.Fatalf("esperaba raíz existente como directorio, obtuvo %+v", obs)
	}
	if obs.RootPerm != 0o755 {
		t.Errorf("RootPerm = %04o, esperaba 0755 (os.Stat debe seguir el enlace simbólico)", obs.RootPerm)
	}
	if obs.WorkspaceExists {
		t.Errorf("WorkspaceExists = true, esperaba false")
	}
}

func TestPlanCreatePureAndOrdered(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")

	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	// Verificar que PlanCreate no toca el disco (ni crea /tmp/yb ni workspaces/api-fix.toml).
	res, err := PlanCreate(CreatePlanInput{
		CatalogDir:   catDir,
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		Target:       resolved,
		IdentityID:   identID,
		Branch:       "fix-login",
		Observation:  TargetObservation{},
		AgentAlive:   false,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/yoby-ssh-test",
		HomeDir:      "/home/ana",
	})
	if err != nil {
		t.Fatalf("PlanCreate falló: %v", err)
	}

	if _, statErr := os.Stat(res.CatalogFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("PlanCreate no debe tocar el disco; %s existe", res.CatalogFile)
	}

	// El último paso del plan debe ser GitCommitStep con solo workspaces/api-fix.toml.
	if len(res.All().Steps) == 0 {
		t.Fatal("el plan no tiene pasos")
	}
	last := res.All().Steps[len(res.All().Steps)-1]
	commitStep, ok := last.(plan.GitCommitStep)
	if !ok {
		t.Fatalf("el último paso debe ser GitCommitStep, obtuvo %T", last)
	}
	if len(commitStep.Files) != 1 || commitStep.Files[0] != "workspaces/api-fix.toml" {
		t.Errorf("commit files = %v, esperaba [workspaces/api-fix.toml]", commitStep.Files)
	}

	// Debe tener pasos Always para detener agente y borrar config SSH temporal.
	var hasStop, hasRemoveSSH bool
	for _, s := range res.All().AlwaysSteps {
		if s.Kind() == plan.KindAgentStop {
			hasStop = true
		}
		if rm, ok := s.(plan.RemoveStep); ok && rm.Path == "/tmp/yoby-ssh-test" {
			hasRemoveSSH = true
		}
	}
	if !hasStop || !hasRemoveSSH {
		t.Errorf("AlwaysSteps incompletos: hasStop=%v hasRemoveSSH=%v", hasStop, hasRemoveSSH)
	}

	// Clonado privado (ADR-0021): preparar .yoby/clones, y por repo clonar
	// ahí, cambiar de rama solo el principal y publicar sin reemplazar. Nada
	// de Git apunta a repositories/.
	var cloneSeq []string
	for _, s := range res.All().Steps {
		switch st := s.(type) {
		case plan.PrepareClonesStep:
			if st.Root != resolved.RootDir || st.Rel != "workspaces/api-fix" {
				t.Errorf("PrepareClonesStep inesperado: %+v", st)
			}
			cloneSeq = append(cloneSeq, "prepare")
		case plan.GitCloneStep:
			cloneSeq = append(cloneSeq, "clone "+strings.TrimPrefix(st.Dir, res.WorkspaceDir+"/"))
		case plan.GitSwitchBranchStep:
			cloneSeq = append(cloneSeq, "switch "+strings.TrimPrefix(st.Dir, res.WorkspaceDir+"/")+" "+st.Branch)
		case plan.PublishRepoStep:
			if st.Root != resolved.RootDir || st.Rel != "workspaces/api-fix" {
				t.Errorf("PublishRepoStep inesperado: %+v", st)
			}
			cloneSeq = append(cloneSeq, "publish "+st.Clone+" "+st.Name)
		case plan.WriteFileStep:
			if st.Path == res.CatalogFile && len(cloneSeq) == 0 {
				t.Error("el registro en el catálogo debe ir después del clonado")
			}
		}
	}
	wantSeq := []string{
		"prepare",
		"clone .yoby/clones/api-clon",
		"switch .yoby/clones/api-clon fix-login",
		"publish api-clon api",
		"clone .yoby/clones/shared-clon",
		"publish shared-clon shared",
	}
	if strings.Join(cloneSeq, "\n") != strings.Join(wantSeq, "\n") {
		t.Errorf("secuencia de clonado:\n got  %q\n want %q", cloneSeq, wantSeq)
	}
	for _, r := range res.Repositories {
		if r.Dir != filepath.Join(res.WorkspaceDir, "repositories", r.Name) {
			t.Errorf("PlannedRepo.Dir = %s, esperaba repositories/%s", r.Dir, r.Name)
		}
	}

	// La carpeta del workspace se reserva en exclusiva (B3-M1).
	var exclusive bool
	for _, s := range res.All().Steps {
		if mk, ok := s.(plan.MkdirStep); ok && mk.Path == res.WorkspaceDir {
			exclusive = mk.Exclusive
		}
	}
	if !exclusive {
		t.Errorf("el MkdirStep de %s debe ser exclusivo", res.WorkspaceDir)
	}

	// lanes/ debe crearse anclada a la raíz del target con permisos 0755.
	var hasAnchoredLanes bool
	for _, s := range res.All().Steps {
		if am, ok := s.(plan.AnchoredMkdirStep); ok &&
			am.Root == resolved.RootDir && am.Rel == "workspaces/api-fix/lanes" && am.Perm == 0o755 {
			hasAnchoredLanes = true
		}
	}
	if !hasAnchoredLanes {
		t.Errorf("el plan de creación debe crear workspaces/api-fix/lanes con AnchoredMkdirStep(0755)")
	}
}

func TestPlanCreateRejectsInsecureRootAndExistingDir(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")

	t.Run("raíz accesible por otros falla con ErrInsecureRoot", func(t *testing.T) {
		_, err := PlanCreate(CreatePlanInput{
			CatalogDir:   catDir,
			WorkspaceID:  wsID,
			Project:      cat.Projects()[projID],
			Target:       resolved,
			IdentityID:   identID,
			Observation:  TargetObservation{RootExists: true, RootIsDir: true, RootPerm: 0o755},
			SSHConfigDir: "/tmp/ssh-1",
			HomeDir:      "/home/ana",
		})
		if !errors.Is(err, ErrInsecureRoot) {
			t.Fatalf("esperaba ErrInsecureRoot, obtuvo: %v", err)
		}
		if !strings.Contains(err.Error(), "/tmp/yb") || !strings.Contains(err.Error(), "755") {
			t.Errorf("el error %q debe indicar la raíz y los permisos 755", err.Error())
		}
	})

	t.Run("carpeta de workspace ya existente falla con ErrWorkspaceDirExists", func(t *testing.T) {
		_, err := PlanCreate(CreatePlanInput{
			CatalogDir:   catDir,
			WorkspaceID:  wsID,
			Project:      cat.Projects()[projID],
			Target:       resolved,
			IdentityID:   identID,
			Observation:  TargetObservation{RootExists: true, RootIsDir: true, RootPerm: 0o700, WorkspaceExists: true},
			SSHConfigDir: "/tmp/ssh-1",
			HomeDir:      "/home/ana",
		})
		if !errors.Is(err, ErrWorkspaceDirExists) {
			t.Fatalf("esperaba ErrWorkspaceDirExists, obtuvo: %v", err)
		}
		if !strings.Contains(err.Error(), "api-fix") {
			t.Errorf("el error %q debe indicar la ruta existente", err.Error())
		}
	})

	t.Run("raíz demasiado larga falla con ErrSocketPathTooLong", func(t *testing.T) {
		longRoot := "/" + strings.Repeat("r", 80)
		resolvedLong := target.Resolved{
			Target:  cat.Targets()[tgtID],
			Kind:    target.KindThisMachine,
			RootDir: longRoot,
		}
		_, err := PlanCreate(CreatePlanInput{
			CatalogDir:   catDir,
			WorkspaceID:  wsID,
			Project:      cat.Projects()[projID],
			Target:       resolvedLong,
			IdentityID:   identID,
			Observation:  TargetObservation{},
			SSHConfigDir: "/tmp/ssh-1",
			HomeDir:      "/home/ana",
		})
		if !errors.Is(err, identity.ErrSocketPathTooLong) {
			t.Fatalf("esperaba ErrSocketPathTooLong, obtuvo: %v", err)
		}
	})
}

// user/mise/, user/profile/ y user/agents/ son parte de la estructura con 0700
// (spec workspaces, "Estructura del workspace").
func TestPlanCreateUserDirs(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	resolved.RootDir = filepath.Join(t.TempDir(), "yb")
	res, err := PlanCreate(CreatePlanInput{
		CatalogDir:   catDir,
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		Target:       resolved,
		IdentityID:   identID,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/yoby-ssh-test",
		HomeDir:      "/home/ana",
	})
	if err != nil {
		t.Fatal(err)
	}
	applyUserDirs(t, res.Shared, resolved, identID)
}

func TestLocalOriginPath(t *testing.T) {
	cases := []struct {
		origin string
		path   string
		local  bool
	}{
		{"/srv/git/api.git", "/srv/git/api.git", true},
		{"../api", "../api", true},
		{"api", "api", true},
		{"file:///srv/git/api.git", "/srv/git/api.git", true},
		// B3R4-M1: la ruta de un file:// es la decodificada, la que usa Git.
		{"file:///srv/r%20local/api.git", "/srv/r local/api.git", true},
		{"file://localhost/srv/r%20local/api.git", "/srv/r local/api.git", true},
		{"file:///srv/r local/api.git", "/srv/r local/api.git", true},
		{"file:///srv/a%3Fb%23c%25d", "/srv/a?b#c%d", true},
		// B3R5-B1: `%23` y `%3F` finales siguen aceptándose.
		{"file:///srv/api.git%23", "/srv/api.git#", true},
		{"file:///srv/api.git%3F", "/srv/api.git?", true},
		{"/srv/r%20local/api.git", "/srv/r%20local/api.git", true},
		{"./dir:con-dos-puntos", "./dir:con-dos-puntos", true},
		{"/srv/a:b", "/srv/a:b", true},
		{"git@github.com:org/api.git", "", false},
		{"host:ruta/api", "", false},
		{"https://github.com/org/api.git", "", false},
		{"ssh://git@host/org/api.git", "", false},
	}
	for _, c := range cases {
		p, local, err := LocalOriginPath(c.origin)
		if err != nil || p != c.path || local != c.local {
			t.Errorf("LocalOriginPath(%q) = (%q, %v, %v), esperaba (%q, %v, nil)", c.origin, p, local, err, c.path, c.local)
		}
	}

	// Un file:// que no se puede comprobar es un error de plan, no un
	// origen remoto.
	for _, origin := range []string{
		"file://otrohost/srv/api.git",
		"file://localhost:22/srv/api.git",
		"file://ana@localhost/srv/api.git",
		"file://rel/api",
		"file:///srv/api.git?x=1",
		"file:///srv/api.git#rama",
		// B3R5-B1: una `#` o una `?` literales finales también se rechazan.
		"file:///srv/api.git#",
		"file:///srv/api.git?",
		"file://localhost/srv/api.git#",
		"file://",
		"file://localhost",
		"file:///srv/%zz",
		// B3R5-M1: el error no repite el origen; R5_MARCA no puede aparecer.
		"file://ana:R5_MARCA@localhost/srv/api.git",
		"file://R5_MARCA@localhost/srv/api.git",
		"file://R5_MARCA/srv/api.git",
		"file://R5_MARCA:22/srv/api.git",
		"file:///srv/api.git?access_token=R5_MARCA",
		"file:///srv/api.git#R5_MARCA",
		"file:///srv/R5_MARCA/%zz",
		"file://ana:R5_MARCA@localhost/srv/%zz",
	} {
		p, local, err := LocalOriginPath(origin)
		if !errors.Is(err, ErrInvalidFileOrigin) || !local || p != "" {
			t.Errorf("LocalOriginPath(%q) = (%q, %v, %v), esperaba ErrInvalidFileOrigin", origin, p, local, err)
			continue
		}
		if msg := err.Error(); strings.Contains(msg, "R5_MARCA") || strings.Contains(msg, "ana") || strings.Contains(msg, "/srv/") {
			t.Errorf("LocalOriginPath(%q): el error repite el origen: %q", origin, msg)
		}
	}
}

func TestPlanCreateOrigins(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	in := CreatePlanInput{
		CatalogDir:   catDir,
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		Target:       resolved,
		IdentityID:   identID,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/ssh-1",
		HomeDir:      "/home/ana",
		CloneNonce:   "n0nce",
	}
	clones := func(res CreatePlanResult) map[string]string {
		out := map[string]string{}
		for _, s := range res.All().Steps {
			if c, ok := s.(plan.GitCloneStep); ok {
				out[filepath.Base(c.Dir)] = c.URL
			}
		}
		return out
	}

	t.Run("usa el origen resuelto y el nonce", func(t *testing.T) {
		in := in
		in.Origins = map[string]string{"api": "/srv/git/api.git"}
		res, err := PlanCreate(in)
		if err != nil {
			t.Fatal(err)
		}
		got := clones(res)
		if got["api-n0nce"] != "/srv/git/api.git" || got["shared-n0nce"] != "git@github.com:org/shared.git" {
			t.Errorf("orígenes del plan: %v", got)
		}
	})

	t.Run("rechaza un file:// con otra autoridad", func(t *testing.T) {
		in := in
		in.Origins = map[string]string{"api": "file://rel/api"}
		if _, err := PlanCreate(in); !errors.Is(err, ErrInvalidFileOrigin) {
			t.Fatalf("esperaba ErrInvalidFileOrigin, obtuvo %v", err)
		}
	})

	for _, origin := range []string{"../api", "dir/x:y"} {
		t.Run("rechaza el origen local relativo "+origin, func(t *testing.T) {
			in := in
			in.Origins = map[string]string{"api": origin}
			if _, err := PlanCreate(in); !errors.Is(err, ErrRelativeLocalOrigin) {
				t.Fatalf("esperaba ErrRelativeLocalOrigin, obtuvo %v", err)
			}
		})
	}
}

// Raíz nueva: el plan de create declara el formato del binario justo después
// de crear la raíz, sin reemplazar otra declaración.
func TestPlanCreateDeclaresRootFormat(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	resolved.RootDir = filepath.Join(t.TempDir(), "yb")
	res, err := PlanCreate(CreatePlanInput{
		CatalogDir:   catDir,
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		Target:       resolved,
		IdentityID:   identID,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/yoby-ssh-test",
		HomeDir:      "/home/ana",
	})
	if err != nil {
		t.Fatal(err)
	}
	steps := res.All().Steps
	if len(steps) < 2 {
		t.Fatalf("plan corto: %#v", steps)
	}
	if m, ok := steps[0].(plan.MkdirStep); !ok || m.Path != resolved.RootDir {
		t.Fatalf("primer paso = %#v, esperaba crear la raíz", steps[0])
	}
	w, ok := steps[1].(plan.WriteFileStep)
	if !ok || w.Path != filepath.Join(resolved.RootDir, "yoby.toml") || !w.IfMissing || w.Perm != 0o600 {
		t.Fatalf("segundo paso = %#v, esperaba la declaración sin reemplazo", steps[1])
	}
	if f, err := target.ParseRootFormat([]byte(w.Content)); err != nil || f != target.RootFormat {
		t.Fatalf("la declaración escrita es %q: %d, %v", w.Content, f, err)
	}
}

// Diseño, decisión 12: create en tres planes. La raíz compartida va aparte,
// el plan del target no vuelve a crearla y el del host solo registra.
func TestPlanCreatePhases(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	local := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	remote := local
	remote.Kind = target.KindRemote
	// Una raíz que en la máquina actual daría un socket demasiado largo:
	// en remoto el agente vive en el host.
	remote.RootDir = "/srv/" + strings.Repeat("r", 100)
	cloneEnv := map[string]string{"SSH_AUTH_SOCK": "/tmp/yoby-1001/fwd/ab/agent.sock", "GIT_SSH_COMMAND": "ssh -F '/tmp/yoby-1001/fwd/ab/config'"}
	for name, in := range map[string]CreatePlanInput{
		"máquina actual": {Target: local, IdentityKeys: []string{"/home/ana/.ssh/cliente"}, SSHConfigDir: "/tmp/yoby-ssh-test"},
		"remoto":         {Target: remote, CloneEnv: cloneEnv},
	} {
		t.Run(name, func(t *testing.T) {
			in.CatalogDir, in.WorkspaceID, in.Project, in.IdentityID, in.HomeDir, in.CloneNonce = catDir, wsID, cat.Projects()[projID], identID, "/home/ana", "n0"
			res, err := PlanCreate(in)
			if err != nil {
				t.Fatal(err)
			}
			root := in.Target.RootDir
			agentDir := in.Target.SSHAgentDir(identID)
			for _, s := range res.Shared.Steps {
				switch st := s.(type) {
				case plan.MkdirStep:
					if st.Path != root && !strings.HasPrefix(st.Path, root+"/user/") {
						t.Errorf("la raíz compartida no debe crear %s", st.Path)
					}
				case plan.WriteFileStep:
					if st != target.RootFormatStep(root) {
						t.Errorf("la raíz compartida solo escribe la declaración de formato: %+v", st)
					}
				default:
					t.Errorf("paso inesperado en la raíz compartida: %s", s.Describe())
				}
			}
			if len(res.Shared.AlwaysSteps) != 0 {
				t.Errorf("la raíz compartida no tiene pasos finales: %v", res.Shared.AlwaysSteps)
			}
			for _, s := range res.Target.Steps {
				switch st := s.(type) {
				case plan.MkdirStep:
					// En la máquina actual, el agente arma su carpeta, que ya existe.
					if st.Path == root || (strings.HasPrefix(st.Path, root+"/user/") && st.Path != agentDir) {
						t.Errorf("el plan del target no debe volver a crear %s", st.Path)
					}
					if name == "remoto" && st.Path == agentDir {
						t.Errorf("en remoto no se toca la carpeta del agente del target")
					}
				case plan.WriteFileStep:
					if strings.HasPrefix(st.Path, catDir) || st.Path == target.RootFormatPath(root) {
						t.Errorf("el plan del target no escribe %s", st.Path)
					}
				case plan.AgentStartStep, plan.AgentAddKeyStep:
					if name == "remoto" {
						t.Errorf("en remoto el agente vive en el host: %s", s.Describe())
					}
				case plan.GitCloneStep:
					if name == "remoto" && st.Env["SSH_AUTH_SOCK"] != cloneEnv["SSH_AUTH_SOCK"] {
						t.Errorf("el clonado remoto debía usar el agente reenviado: %v", st.Env)
					}
				case plan.GitCommitStep:
					t.Error("el commit va en el plan del host")
				}
			}
			var host []string
			for _, s := range res.Host.Steps {
				host = append(host, string(s.Kind()))
				if w, ok := s.(plan.WriteFileStep); ok && (!w.Atomic || w.Path != res.CatalogFile) {
					t.Errorf("la ficha del catálogo se escribe de forma atómica: %+v", w)
				}
			}
			if strings.Join(host, ",") != "mkdir,write_file,git_commit" {
				t.Errorf("plan del host = %v", host)
			}
		})
	}
}

// Spec workspaces, «Primera vez en la máquina»: el workspace tiene sus diez
// carpetas, incluidas home/ y git/, y existen user/home/ y
// user/identity-home/<perfil>/.
func TestPlanCreateEnvironmentDirs(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	res, err := PlanCreate(CreatePlanInput{
		CatalogDir:   catDir,
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		Target:       resolved,
		IdentityID:   identID,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/yoby-ssh-test",
		HomeDir:      "/home/ana",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(WorkspaceSubdirs) != 10 {
		t.Errorf("WorkspaceSubdirs = %v, se esperaban diez carpetas", WorkspaceSubdirs)
	}
	want := map[string]os.FileMode{
		WorkspaceHomeDir(res.WorkspaceDir):         0o755,
		GitIdentityDir(res.WorkspaceDir):           0o755,
		UserHomeDir(resolved.RootDir):              0o700,
		IdentityHomesDir(resolved.RootDir):         0o700,
		IdentityHomeDir(resolved.RootDir, identID): 0o700,
	}
	got := map[string]os.FileMode{}
	for _, s := range res.All().Steps {
		if mk, ok := s.(plan.MkdirStep); ok {
			if _, wanted := want[mk.Path]; wanted {
				got[mk.Path] = mk.Perm
			}
		}
	}
	for dir, perm := range want {
		if p, ok := got[dir]; !ok || p != perm {
			t.Errorf("%s: MkdirStep con %o (presente=%v), se esperaba %o", dir, p, ok, perm)
		}
	}
}
