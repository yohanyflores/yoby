package workspace

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

func requireLaneErr(t *testing.T, err error, wantCode string) *LaneError {
	t.Helper()
	if err == nil {
		t.Fatalf("esperaba error %q, obtuvo nil", wantCode)
	}
	var le *LaneError
	if !errors.As(err, &le) {
		t.Fatalf("esperaba *LaneError(%q), obtuvo %T: %v", wantCode, err, err)
	}
	if le.Code != wantCode {
		t.Fatalf("error code = %q (%s), esperaba %q", le.Code, le.Message, wantCode)
	}
	return le
}

func TestParseLaneNameAndHelpers(t *testing.T) {
	id, err := ParseLaneName("fix-login-2")
	if err != nil || id.String() != "fix-login-2" {
		t.Fatalf("ParseLaneName = %q, %v", id, err)
	}
	for _, bad := range []string{"", "../fix-login", "Fix", "fix_login", "a/b", "-fix"} {
		if _, err := ParseLaneName(bad); err == nil {
			t.Errorf("ParseLaneName(%q) debía fallar", bad)
		}
	}
	if got := LaneBranch(id); got != "lane/fix-login-2" {
		t.Errorf("LaneBranch = %q", got)
	}
	if got := LaneSessionName(id); got != "lane--fix-login-2" {
		t.Errorf("LaneSessionName = %q", got)
	}
}

func TestPlanLaneOpen(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	projID, _ := catalog.ParseID("api")
	emptyProjID, _ := catalog.ParseID("vacio")
	wsID, _ := catalog.ParseID("api-fix")
	laneID, _ := catalog.ParseID("fix-login")
	proj := cat.Projects()[projID]
	wsDir := "/tmp/yb/workspaces/api-fix"

	baseInput := func() LaneOpenPlanInput {
		return LaneOpenPlanInput{
			RootDir:           "/tmp/yb",
			WorkspaceID:       wsID,
			WorkspaceDir:      wsDir,
			CanonicalLanesDir: filepath.Join(wsDir, "lanes"),
			Project:           proj,
			Lane:              laneID,
			Repos: []LaneRepoObservation{
				{
					Name:       "api",
					RepoDir:    filepath.Join(wsDir, "repositories", "api"),
					IsPrimary:  true,
					Declared:   true,
					BaseCommit: "1111111111111111111111111111111111111111",
					BaseRev:    "HEAD",
				},
				{
					Name:       "shared",
					RepoDir:    filepath.Join(wsDir, "repositories", "shared"),
					Declared:   true,
					BaseCommit: "2222222222222222222222222222222222222222",
					BaseRev:    "HEAD",
				},
			},
		}
	}

	t.Run("creación nueva con base distinta por repo", func(t *testing.T) {
		in := baseInput()
		in.From = "origin/release/1.2"
		in.Repos[0].BaseRev = "origin/release/1.2"
		in.Repos[0].BaseCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

		res, err := PlanLaneOpen(in)
		if err != nil {
			t.Fatalf("PlanLaneOpen falló: %v", err)
		}
		if res.Mode != LaneOpenCreate || !res.NeedsCleanSession {
			t.Fatalf("modo = %q, clean=%v", res.Mode, res.NeedsCleanSession)
		}
		if len(res.Plan.Steps) != 3 {
			t.Fatalf("esperaba 3 pasos (mkdir + 2 worktrees), obtuvo %d", len(res.Plan.Steps))
		}
		mk, ok := res.Plan.Steps[0].(plan.AnchoredMkdirStep)
		if !ok || mk.Rel != "workspaces/api-fix/lanes/fix-login" {
			t.Fatalf("paso 0 = %#v", res.Plan.Steps[0])
		}
		add1 := res.Plan.Steps[1].(plan.GitWorktreeAddStep)
		add2 := res.Plan.Steps[2].(plan.GitWorktreeAddStep)
		if !add1.CreateBranch || !add1.RecordBase || add1.StartCommit != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || add1.Branch != "lane/fix-login" {
			t.Errorf("add1 = %+v", add1)
		}
		if !add2.CreateBranch || !add2.RecordBase || add2.StartCommit != "2222222222222222222222222222222222222222" || add2.Branch != "lane/fix-login" {
			t.Errorf("add2 = %+v", add2)
		}
	})

	t.Run("proyecto sin repositorios", func(t *testing.T) {
		in := baseInput()
		in.Project = cat.Projects()[emptyProjID]
		in.Repos = nil
		_, err := PlanLaneOpen(in)
		requireLaneErr(t, err, "lane.no_repositories")
	})

	t.Run("repositorio sin commits o base inválida", func(t *testing.T) {
		in := baseInput()
		in.Repos[1].BaseCommit = ""
		in.Repos[1].BaseMissing = true
		_, err := PlanLaneOpen(in)
		le := requireLaneErr(t, err, "lane.base_not_found")
		if !strings.Contains(le.Message, "shared") {
			t.Errorf("mensaje = %q", le.Message)
		}
	})

	t.Run("colisión con refs/heads/lane", func(t *testing.T) {
		in := baseInput()
		in.Repos[0].LanePrefixRefExists = true
		_, err := PlanLaneOpen(in)
		le := requireLaneErr(t, err, "lane.branch_exists")
		if !strings.Contains(le.Message, "refs/heads/lane") || !strings.Contains(le.Message, "api") {
			t.Errorf("mensaje = %q", le.Message)
		}
	})

	t.Run("ramas conservadas sin --resume sugiere --resume cuando todas son reutilizables", func(t *testing.T) {
		in := baseInput()
		in.Repos[0].LaneBranchExists = true
		in.Repos[1].LaneBranchExists = true
		_, err := PlanLaneOpen(in)
		le := requireLaneErr(t, err, "lane.branch_exists")
		if !strings.Contains(le.Message, "--resume") {
			t.Errorf("debía sugerir --resume: %q", le.Message)
		}
	})

	t.Run("reapertura --resume con ramas completas crea checkouts sin crear ramas", func(t *testing.T) {
		in := baseInput()
		in.Resume = true
		in.Repos[0].LaneBranchExists = true
		in.Repos[1].LaneBranchExists = true
		res, err := PlanLaneOpen(in)
		if err != nil {
			t.Fatalf("PlanLaneOpen --resume falló: %v", err)
		}
		if res.Mode != LaneOpenResume || !res.NeedsCleanSession {
			t.Fatalf("modo=%q clean=%v", res.Mode, res.NeedsCleanSession)
		}
		for _, s := range res.Plan.Steps[1:] {
			if add := s.(plan.GitWorktreeAddStep); add.CreateBranch || add.RecordBase {
				t.Errorf("--resume no debe crear rama ni sobreescribir la base: %+v", add)
			}
		}
	})

	t.Run("reapertura --resume con rama faltante", func(t *testing.T) {
		in := baseInput()
		in.Resume = true
		in.Repos[0].LaneBranchExists = true
		in.Repos[1].LaneBranchExists = false
		_, err := PlanLaneOpen(in)
		le := requireLaneErr(t, err, "lane.incomplete")
		if !strings.Contains(le.Message, "shared") {
			t.Errorf("mensaje = %q", le.Message)
		}
	})

	t.Run("reapertura --resume con rama ocupada fuera de la lane", func(t *testing.T) {
		in := baseInput()
		in.Resume = true
		in.Repos[0].LaneBranchExists = true
		in.Repos[1].LaneBranchExists = true
		in.Repos[1].Worktrees = []LaneWorktreeEntry{
			{Path: "/tmp/externo/shared", Branch: "refs/heads/lane/fix-login"},
		}
		_, err := PlanLaneOpen(in)
		le := requireLaneErr(t, err, "lane.branch_in_use")
		if !strings.Contains(le.Message, "/tmp/externo/shared") {
			t.Errorf("mensaje = %q", le.Message)
		}
	})

	t.Run("lane ya abierta se reutiliza y rechaza --from", func(t *testing.T) {
		in := baseInput()
		in.Repos[0].Worktrees = []LaneWorktreeEntry{{Path: filepath.Join(wsDir, "lanes/fix-login/api"), Branch: "refs/heads/lane/fix-login"}}
		in.Repos[1].Worktrees = []LaneWorktreeEntry{{Path: filepath.Join(wsDir, "lanes/fix-login/shared"), Branch: "refs/heads/lane/fix-login"}}
		res, err := PlanLaneOpen(in)
		if err != nil {
			t.Fatal(err)
		}
		if res.Mode != LaneOpenReuse || res.NeedsCleanSession || len(res.Plan.Steps) != 0 {
			t.Fatalf("esperaba reutilización sin pasos, obtuvo %+v", res)
		}
		in.From = "main"
		_, err = PlanLaneOpen(in)
		requireLaneErr(t, err, "lane.already_open")
	})

	t.Run("ruta ajena en carpeta de la lane da lane.path_conflict", func(t *testing.T) {
		in := baseInput()
		in.LaneDirExists = true
		in.LaneDirIsDir = true
		in.LaneDirEntries = []LaneDirEntry{{Name: "notas.txt", Path: filepath.Join(wsDir, "lanes/fix-login/notas.txt")}}
		_, err := PlanLaneOpen(in)
		le := requireLaneErr(t, err, "lane.path_conflict")
		if !strings.Contains(le.Message, "notas.txt") {
			t.Errorf("mensaje = %q", le.Message)
		}
	})

	t.Run("worktree parcial o prunable da lane.incomplete", func(t *testing.T) {
		in := baseInput()
		in.Repos[0].Worktrees = []LaneWorktreeEntry{{Path: filepath.Join(wsDir, "lanes/fix-login/api"), Branch: "refs/heads/lane/fix-login"}}
		_, err := PlanLaneOpen(in)
		requireLaneErr(t, err, "lane.incomplete")

		in.Repos[1].Worktrees = []LaneWorktreeEntry{{Path: filepath.Join(wsDir, "lanes/fix-login/shared"), Branch: "refs/heads/lane/fix-login", Prunable: true}}
		_, err = PlanLaneOpen(in)
		requireLaneErr(t, err, "lane.incomplete")
	})
}

func TestBuildLaneList(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	projID, _ := catalog.ParseID("api")
	wsDir := "/tmp/yb/workspaces/api-fix"

	got := BuildLaneList(LaneListInput{
		WorkspaceDir:      wsDir,
		CanonicalLanesDir: filepath.Join(wsDir, "lanes"),
		Project:           cat.Projects()[projID],
		Repos: []LaneRepoObservation{
			{
				Name: "api", Declared: true,
				Worktrees: []LaneWorktreeEntry{
					{Path: filepath.Join(wsDir, "repositories/api"), Branch: "refs/heads/main"},
					{Path: filepath.Join(wsDir, "lanes/zeta/api"), Branch: "refs/heads/lane/zeta", HEAD: "aaa"},
					{Path: filepath.Join(wsDir, "lanes/alfa/api"), Branch: "refs/heads/lane/alfa", HEAD: "bbb"},
					{Path: filepath.Join(wsDir, "lanes/rota/api"), Branch: "refs/heads/lane/rota", Prunable: true},
				},
			},
			{
				Name: "shared", Declared: true,
				Worktrees: []LaneWorktreeEntry{
					{Path: filepath.Join(wsDir, "lanes/alfa/shared"), Branch: "refs/heads/lane/alfa", HEAD: "ccc"},
				},
			},
		},
	})
	if len(got) != 3 {
		t.Fatalf("esperaba 3 lanes, obtuvo %+v", got)
	}
	// Orden alfabético estable: alfa, rota, zeta.
	if got[0].Name != "alfa" || got[0].Status != LaneStatusComplete || len(got[0].MissingRepositories) != 0 {
		t.Errorf("lane 0 = %+v", got[0])
	}
	if got[1].Name != "rota" || got[1].Status != LaneStatusIncomplete || !got[1].Worktrees[0].Prunable {
		t.Errorf("lane 1 = %+v", got[1])
	}
	if got[2].Name != "zeta" || got[2].Status != LaneStatusIncomplete || !reflect.DeepEqual(got[2].MissingRepositories, []string{"shared"}) {
		t.Errorf("lane 2 = %+v", got[2])
	}

	// Ruta absoluta `/workspace/lanes/...` fuera del workspace del host se marca expected=false e incomplete.
	external := BuildLaneList(LaneListInput{
		WorkspaceDir:      wsDir,
		CanonicalLanesDir: filepath.Join(wsDir, "lanes"),
		Project:           cat.Projects()[projID],
		Repos: []LaneRepoObservation{
			{
				Name: "api", Declared: true,
				Worktrees: []LaneWorktreeEntry{
					{Path: "/workspace/lanes/ext/api", Branch: "refs/heads/lane/ext", HEAD: "ddd"},
				},
			},
			{
				Name: "shared", Declared: true,
				Worktrees: []LaneWorktreeEntry{
					{Path: "/workspace/lanes/ext/shared", Branch: "refs/heads/lane/ext", HEAD: "eee"},
				},
			},
		},
	})
	if len(external) != 1 || external[0].Status != LaneStatusIncomplete || external[0].Worktrees[0].Expected {
		t.Errorf("lane externa debía marcar expected=false e incomplete: %+v", external)
	}

	// Lista vacía devuelve slice no nulo.
	empty := BuildLaneList(LaneListInput{WorkspaceDir: wsDir, Project: cat.Projects()[projID]})
	if empty == nil || len(empty) != 0 {
		t.Errorf("lista vacía = %#v", empty)
	}
}

func TestPlanLaneClose(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	projID, _ := catalog.ParseID("api")
	wsID, _ := catalog.ParseID("api-fix")
	laneID, _ := catalog.ParseID("fix-login")
	wsDir := "/tmp/yb/workspaces/api-fix"

	cleanInput := func() LaneClosePlanInput {
		return LaneClosePlanInput{
			RootDir:           "/tmp/yb",
			WorkspaceID:       wsID,
			WorkspaceDir:      wsDir,
			CanonicalLanesDir: filepath.Join(wsDir, "lanes"),
			Project:           cat.Projects()[projID],
			Lane:              laneID,
			LaneDirExists:     true,
			LaneDirIsDir:      true,
			LaneDirEntries: []LaneDirEntry{
				{Name: "api", Path: filepath.Join(wsDir, "lanes/fix-login/api")},
				{Name: "shared", Path: filepath.Join(wsDir, "lanes/fix-login/shared")},
			},
			Worktrees: []LaneCloseObservation{
				{Repository: "api", RepoDir: filepath.Join(wsDir, "repositories/api"), Entry: LaneWorktreeEntry{Path: filepath.Join(wsDir, "lanes/fix-login/api"), Branch: "refs/heads/lane/fix-login", HEAD: "111"}},
				{Repository: "shared", RepoDir: filepath.Join(wsDir, "repositories/shared"), Entry: LaneWorktreeEntry{Path: filepath.Join(wsDir, "lanes/fix-login/shared"), Branch: "refs/heads/lane/fix-login", HEAD: "222"}},
			},
		}
	}

	t.Run("cierre limpio genera pasos en orden del proyecto y rmdir anclado", func(t *testing.T) {
		res, err := PlanLaneClose(cleanInput())
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Targets) != 2 || res.Targets[0].Repository != "api" || res.Targets[1].Repository != "shared" {
			t.Fatalf("targets = %+v", res.Targets)
		}
		if res.CleanupDirStep.Rel != "workspaces/api-fix/lanes/fix-login" || !res.CleanupDirStep.IgnoreNotEmpty {
			t.Errorf("cleanup = %+v", res.CleanupDirStep)
		}
	})

	t.Run("entrada ajena da lane.path_conflict", func(t *testing.T) {
		in := cleanInput()
		in.LaneDirEntries = append(in.LaneDirEntries, LaneDirEntry{Name: "nota.txt", Path: filepath.Join(wsDir, "lanes/fix-login/nota.txt")})
		_, err := PlanLaneClose(in)
		requireLaneErr(t, err, "lane.path_conflict")
	})

	t.Run("prunable da lane.incomplete", func(t *testing.T) {
		in := cleanInput()
		in.Worktrees[1].Entry.Prunable = true
		_, err := PlanLaneClose(in)
		requireLaneErr(t, err, "lane.incomplete")
	})

	t.Run("sucio, ignorado, marca de índice, bisect, detached y bloqueado dan lane.dirty", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*LaneClosePlanInput)
		}{
			{"ignorado", func(in *LaneClosePlanInput) { in.Worktrees[1].Status.IgnoredFiles = []string{"a.log"} }},
			{"marca índice", func(in *LaneClosePlanInput) { in.Worktrees[0].Status.IndexFlagFiles = []string{"f.go"} }},
			{"bisect", func(in *LaneClosePlanInput) { in.Worktrees[0].Status.InProgressOps = []string{"bisect"} }},
			{"detached", func(in *LaneClosePlanInput) { in.Worktrees[0].Entry.Detached = true }},
			{"otra rama", func(in *LaneClosePlanInput) { in.Worktrees[0].Entry.Branch = "refs/heads/main" }},
			{"locked", func(in *LaneClosePlanInput) { in.Worktrees[1].Entry.Locked = true }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				in := cleanInput()
				tc.mutate(&in)
				_, err := PlanLaneClose(in)
				requireLaneErr(t, err, "lane.dirty")
			})
		}
	})

	t.Run("lane inexistente da lane.not_found", func(t *testing.T) {
		in := cleanInput()
		in.Worktrees = nil
		in.LaneDirEntries = nil
		_, err := PlanLaneClose(in)
		requireLaneErr(t, err, "lane.not_found")
	})

	t.Run("worktree en ruta inesperada o repo no declarado da lane.path_conflict", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*LaneClosePlanInput)
		}{
			{"ruta con otro nombre", func(in *LaneClosePlanInput) {
				in.Worktrees[0].Entry.Path = filepath.Join(wsDir, "lanes/fix-login/otro")
				in.LaneDirEntries[0] = LaneDirEntry{Name: "otro", Path: filepath.Join(wsDir, "lanes/fix-login/otro")}
			}},
			{"subdirectorio anidado", func(in *LaneClosePlanInput) {
				in.Worktrees[0].Entry.Path = filepath.Join(wsDir, "lanes/fix-login/sub/api")
				in.LaneDirEntries[0] = LaneDirEntry{Name: "sub", Path: filepath.Join(wsDir, "lanes/fix-login/sub")}
			}},
			{"repo no declarado", func(in *LaneClosePlanInput) {
				in.Worktrees = append(in.Worktrees, LaneCloseObservation{
					Repository: "extra",
					RepoDir:    filepath.Join(wsDir, "repositories/extra"),
					Entry:      LaneWorktreeEntry{Path: filepath.Join(wsDir, "lanes/fix-login/extra"), Branch: "refs/heads/lane/fix-login", HEAD: "333"},
				})
				in.LaneDirEntries = append(in.LaneDirEntries, LaneDirEntry{Name: "extra", Path: filepath.Join(wsDir, "lanes/fix-login/extra")})
			}},
			{"ruta absoluta del contenedor fuera del workspace del host", func(in *LaneClosePlanInput) {
				in.Worktrees[0].Entry.Path = "/workspace/lanes/fix-login/api"
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				in := cleanInput()
				tc.mutate(&in)
				res, err := PlanLaneClose(in)
				requireLaneErr(t, err, "lane.path_conflict")
				if len(res.Targets) != 0 {
					t.Fatalf("no debía generar pasos de retiro: %+v", res.Targets)
				}
			})
		}
	})
}

// La sesión de las lanes sale de PrivateSession sin cambiar sus comandos
// (ADR-0017): la carpeta de la referencia y el script de lectura son los de
// siempre.
func TestLaneSessionIsPrivateSession(t *testing.T) {
	lane, _ := catalog.ParseID("fix-login")
	s := LaneSession(catalog.Project{}, lane)
	if s.Name != "lane--fix-login" || s.StateFile != LaneSessionStateDir+"/fix-login.sockdir" {
		t.Fatalf("sesión = %+v", s)
	}
	if !strings.HasPrefix(s.ReadStateScript(), "for d in /home /home/yoby /home/yoby/.local /home/yoby/.local/state /home/yoby/.local/state/yoby /home/yoby/.local/state/yoby/lanes; do\n") {
		t.Errorf("script = %s", s.ReadStateScript())
	}
	prep := PlanLanePrepareSession("c", catalog.Project{}, lane, "/tmp/yl/abc", false)
	args := prep.Steps[0].(plan.ExecStep).Args
	want := `set -e; umask 077; mkdir -p /tmp/yl "$1" /home/yoby/.local/state/yoby/lanes; chmod 0700 /tmp/yl "$1" /home/yoby/.local/state/yoby/lanes; tmp="$2.tmp.$$"; printf '%s\n' "$1" > "$tmp"; mv -f "$tmp" "$2"`
	if args[2] != want {
		t.Errorf("script de preparación = %q", args[2])
	}
	wt := WorktreeSession(catalog.Project{}, lane)
	if wt.Name != "worktree--fix-login" || wt.StateFile != WorktreeSessionStateDir+"/fix-login.sockdir" || wt.WorkDir != "/workspace/worktrees/fix-login" {
		t.Errorf("sesión del worktree = %+v", wt)
	}
}
