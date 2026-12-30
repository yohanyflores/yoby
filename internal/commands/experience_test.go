package commands

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

func TestExperienceReviewIsReadOnlyAndReportsConflicts(t *testing.T) {
	fx := readyFixture(t)
	app := &openRecordingApplier{}
	deps := makeTestDeps(fx, app, app)
	lock, err := acquireWorkspaceLock(deps.workspaceLockBase, testProject, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	writeCatalog(t, fx, map[string]string{
		"profile/config.toml": "[tools]\nrd = \"1.0\"\n[dotfiles.\"~/.config/lazygit/config.yml\"]\nsource = \"config.yml\"\n",
		"profile/config.yml":  "git: {}\n",
	})
	own := projectContainer("cid-origen", true, "healthy")
	own.ImageID = testOtherExperienceID
	own.ImageRef = experience.LocalImageRef
	deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{own})
	deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
		if id == testOtherExperienceID {
			// El origen no tiene que cumplir el contrato actual.
			return local.ImageInfo{Labels: map[string]string{
				experience.ContractLabel: "1", experience.ToolsLabel: "git,mise,zellij,jq",
			}}, nil
		}
		return compatibleExperienceInfo("git,mise,zellij,rd"), nil
	}
	result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
		ExperienceOptions{Workspaces: []string{"api-fix", "api-fix"}}, false, deps)
	if err != nil || len(result.Workspaces) != 1 {
		t.Fatalf("revisión = %+v, %v", result, err)
	}
	item := result.Workspaces[0]
	if item.Status != ExperiencePending || item.Source.ID() != testOtherExperienceID ||
		item.Destination.ID() != testExperienceID || item.Container.ID != own.ID || !item.Container.Running {
		t.Fatalf("workspace = %+v", item)
	}
	if !slices.Equal(item.Conflicts.Tools, []string{"rd"}) ||
		!slices.Equal(item.Conflicts.Dotfiles, []string{"~/.config/lazygit/config.yml"}) {
		t.Fatalf("choques = %+v", item.Conflicts)
	}
	if item.Diff == nil || !item.Diff.ContractChanged || item.Diff.Added[0].Name != "rd" || item.Diff.Removed[0].Name != "jq" {
		t.Fatalf("diff = %+v", item.Diff)
	}
	if _, err := os.Stat(experienceRecordPath(fx.wsDir)); !errors.Is(err, os.ErrNotExist) || len(app.plans) != 0 {
		t.Fatalf("la revisión modificó el workspace: %v, planes %+v", err, app.plans)
	}
}

func TestExperienceReviewHandlesMissingOrigin(t *testing.T) {
	fx := readyFixture(t)
	storeTestExperience(t, fx, testOtherExperienceID, "")
	app := &openRecordingApplier{}
	deps := makeTestDeps(fx, app, app)
	deps.dockerFindContainers = findSequence(fx.wsDir, nil)
	details := deps.dockerImageDetails
	deps.dockerImageDetails = func(ctx context.Context, id string) (local.ImageInfo, error) {
		if id == testOtherExperienceID {
			return local.ImageInfo{}, local.ErrDockerImageMissing
		}
		return details(ctx, id)
	}
	result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile, ExperienceOptions{}, false, deps)
	if err != nil || len(result.Workspaces) != 1 {
		t.Fatalf("revisión = %+v, %v", result, err)
	}
	item := result.Workspaces[0]
	if item.Status != ExperiencePending || item.Diff == nil || item.Diff.SourceToolsKnown || item.Diff.SourceVersionsKnown {
		t.Fatalf("origen ausente = %+v", item)
	}
}

func TestExperienceReviewChecksTargetsAndRootBeforeDocker(t *testing.T) {
	for _, tc := range []struct {
		name, localTOML, workspace, code string
		mode                             os.FileMode
	}{
		{"sin máquina", "experience = \"local\"\n", "ausente", "target.not_declared", 0o700},
		{"sin workspace", "this_target = \"laptop\"\n", "ausente", "workspace.not_found", 0o700},
		{"workspace de otro target", "this_target = \"laptop\"\n", "api-remoto", "workspace.other_target", 0o700},
		{"raíz insegura", "this_target = \"laptop\"\n", "api-fix", "workspace.insecure_root", 0o755},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := readyChannelFixture(t, tc.localTOML)
			if err := os.Chmod(fx.rootDir, tc.mode); err != nil {
				t.Fatal(err)
			}
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			deps.dockerCheck = func(context.Context) error { t.Fatal("se consultó Docker"); return nil }
			_, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
				ExperienceOptions{Workspaces: []string{tc.workspace}}, false, deps)
			requireCode(t, err, tc.code, CategoryGeneral)
		})
	}
}

func compatibleExperienceInfo(tools string) local.ImageInfo {
	return local.ImageInfo{Labels: map[string]string{
		experience.ContractLabel: experience.ContractVersion,
		experience.ToolsLabel:    tools,
		experience.DotfilesLabel: "~/.config/lazygit/config.yml",
	}}
}

func testExperienceRecord(t *testing.T, dir string) experience.Record {
	t.Helper()
	id, _ := catalog.ParseID(filepath.Base(dir))
	record, err := readWorkspaceExperience(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func testApplyExperienceFileSteps(ctx context.Context, p plan.Plan) error {
	for _, step := range p.Steps {
		switch step.(type) {
		case plan.MkdirStep, plan.AnchoredMkdirStep, plan.AnchoredRemoveStep, plan.WriteFileStep, plan.CheckpointStep:
		default:
			return errors.New("paso inesperado: " + step.Describe())
		}
	}
	return local.NewExecutor().Apply(ctx, p)
}

func ownedExperienceContainer(wsDir, id, imageID string) local.ContainerInfo {
	return local.ContainerInfo{ID: id, ImageID: imageID, Running: true, Health: "healthy",
		Mounts: []local.ContainerMount{{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir}}}
}

func putExperienceRecord(t *testing.T, dir string, record experience.Record) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(experienceRecordPath(dir)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWorkspaceExperience(context.Background(), local.NewExecutor(), dir, record); err != nil {
		t.Fatal(err)
	}
}

func testExperienceIdentity(t *testing.T, digit string, published bool) experience.Identity {
	t.Helper()
	id := "sha256:" + strings.Repeat(digit, 64)
	var digest string
	if published {
		digest = "ghcr.io/yohanyflores/yoby-experience@" + id
	}
	value, err := experience.ParseIdentity(id, digest)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestExperienceUpgradePreservesOriginAcrossFailures(t *testing.T) {
	for _, tc := range []struct {
		stage   string
		wantID  string
		present bool
		fail    bool
	}{
		{"antes de registrar origen", "", true, true},
		{"rm falla presente", testOtherExperienceID, true, true},
		{"rm falla ausente", testExperienceID, false, false},
		{"registro de destino falla", testOtherExperienceID, false, true},
		{"respuesta perdida", testExperienceID, false, true},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			fx := readyFixture(t)
			present := true
			inject := true
			container := ownedExperienceContainer(fx.wsDir, "cid-origen", testOtherExperienceID)
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
				if present {
					return []local.ContainerInfo{container}, nil
				}
				return nil, nil
			}
			app.fn = func(ctx context.Context, p plan.Plan) error {
				if len(p.Steps) != 1 {
					t.Fatalf("cada fase requiere su propio plan: %+v", p)
				}
				switch step := p.Steps[0].(type) {
				case plan.ContainerRemoveStep:
					if step.Container != container.ID || testExperienceRecord(t, fx.wsDir).Current().ID() != testOtherExperienceID {
						t.Fatal("se eliminó el contenedor sin confirmar su origen")
					}
					if inject && tc.stage == "rm falla presente" {
						return errors.New("rm falló")
					}
					present = false
					if inject && tc.stage == "rm falla ausente" {
						return errors.New("rm perdió su respuesta")
					}
					return nil
				case plan.WriteFileStep:
					if inject && ((present && tc.stage == "antes de registrar origen") ||
						(!present && tc.stage == "registro de destino falla")) {
						return errors.New("fallo de escritura")
					}
					if err := testApplyExperienceFileSteps(ctx, p); err != nil {
						return err
					}
					if inject && !present && tc.stage == "respuesta perdida" {
						return errors.New("respuesta perdida después de escribir")
					}
					return nil
				default:
					return testApplyExperienceFileSteps(ctx, p)
				}
			}
			opts := ExperienceOptions{Yes: true, Workspaces: []string{"api-fix"}}
			result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile, opts, false, deps)
			if tc.fail {
				requireCode(t, err, "experience.upgrade_failed", CategoryGeneral)
			} else if err != nil {
				t.Fatal(err)
			}
			if got := testExperienceRecord(t, fx.wsDir).Current().ID(); got != tc.wantID || present != tc.present {
				t.Fatalf("estado = %q y contenedor presente %t; resultado = %+v", got, present, result)
			}
			inject = false
			result, err = experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile, opts, false, deps)
			wantStatus := ExperienceUpdated
			if tc.wantID == testExperienceID {
				wantStatus = ExperienceUpToDate
			}
			record := testExperienceRecord(t, fx.wsDir)
			if err != nil || present || result.Workspaces[0].Status != wantStatus ||
				record.Current().ID() != testExperienceID || record.Previous().ID() != testOtherExperienceID {
				t.Fatalf("reintento = %+v, %v, registro %+v, contenedor presente %t", result, err, record, present)
			}
		})
	}
}

func TestExperienceApplyChecksWorkspaceLocksAndConflicts(t *testing.T) {
	fx := readyFixture(t)
	app := &openRecordingApplier{}
	deps := makeTestDeps(fx, app, app)
	writeCatalog(t, fx, map[string]string{
		"workspaces/web.toml": "id = \"web\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
		"profile/config.toml": "[tools]\nrd = \"1\"\n[dotfiles.\"~/.config/lazygit/config.yml\"]\nsource = \"config.yml\"\n",
		"profile/config.yml":  "git: {}\n",
	})
	opts := ExperienceOptions{Yes: true, Workspaces: []string{"web", "api-fix"}}
	web, _ := catalog.ParseID("web")
	lock, err := acquireWorkspaceLock(deps.workspaceLockBase, workspace.ComposeProjectName(deps.ownerUID, web), os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	deps.dockerCheck = func(context.Context) error {
		t.Fatal("se consultó Docker antes de conseguir todos los candados")
		return nil
	}
	_, err = experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile, opts, false, deps)
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	// También se liberó api-fix, aunque su candado se consiguió antes de web.
	first, err := acquireWorkspaceLock(deps.workspaceLockBase, testProject, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	_ = lock.Close()

	storeTestExperience(t, fx, testOtherExperienceID, "")
	deps.dockerCheck = func(context.Context) error { return nil }
	deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) { return nil, nil }
	deps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		return compatibleExperienceInfo("git,mise,zellij,rd"), nil
	}
	_, err = experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile, opts, false, deps)
	detail := requireCode(t, err, "profile.experience_tool", CategoryGeneral)
	if !strings.Contains(detail.Message, "rd") || !strings.Contains(detail.Message, "~/.config/lazygit/config.yml") ||
		len(app.plans) != 0 || testExperienceRecord(t, fx.wsDir).Current().ID() != testOtherExperienceID {
		t.Fatalf("fallo con choques = %v, planes %+v", err, app.plans)
	}
}

func TestExperienceApplyPartialFailureAndRetention(t *testing.T) {
	for _, mode := range []string{"se borra", "uso actual", "uso anterior", "registro ilegible", "Docker rechaza"} {
		t.Run(mode, func(t *testing.T) {
			fx := readyFixture(t)
			writeCatalog(t, fx, map[string]string{
				"workspaces/web.toml":  "id = \"web\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
				"workspaces/otro.toml": "id = \"otro\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
			})
			old := testExperienceIdentity(t, "2", false)
			retired := testExperienceIdentity(t, "3", true)
			webDir := filepath.Join(filepath.Dir(fx.wsDir), "web")
			otherDir := filepath.Join(filepath.Dir(fx.wsDir), "otro")
			putExperienceRecord(t, fx.wsDir, (experience.Record{}).Upgrade(retired).Upgrade(old))
			putExperienceRecord(t, webDir, (experience.Record{}).Upgrade(old))
			switch mode {
			case "uso actual":
				putExperienceRecord(t, otherDir, (experience.Record{}).Upgrade(retired))
			case "uso anterior":
				putExperienceRecord(t, otherDir, (experience.Record{}).Upgrade(retired).Upgrade(old))
			case "registro ilegible":
				putExperienceRecord(t, otherDir, (experience.Record{}).Upgrade(old))
				if err := os.WriteFile(experienceRecordPath(otherDir), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			web := ownedExperienceContainer(webDir, "web-bloqueado", old.ID())
			var removed []string
			app := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
				switch step := p.Steps[0].(type) {
				case plan.ContainerRemoveStep:
					if step.Container != web.ID {
						t.Fatalf("intento de borrar el contenedor %s", step.Container)
					}
					return errors.New("contenedor ocupado")
				case plan.ImageRemoveStep:
					removed = append(removed, step.Image)
					if mode == "Docker rechaza" {
						return errors.New("imagen con varias etiquetas")
					}
					return nil
				default:
					return testApplyExperienceFileSteps(ctx, p)
				}
			}}
			deps := makeTestDeps(fx, app, app)
			deps.dockerFindContainers = func(_ context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
				if strings.HasSuffix(labels[workspace.LabelComposeProject], "-web") {
					return []local.ContainerInfo{web}, nil
				}
				return nil, nil
			}
			result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
				ExperienceOptions{Yes: true, Workspaces: []string{"api-fix", "web"}}, false, deps)
			partial := requireCode(t, err, "experience.upgrade_failed", CategoryGeneral)
			details, ok := partial.Details.(ExperienceResult)
			if !ok || details.Workspaces[0].Status != ExperienceUpdated || details.Workspaces[1].Status != ExperienceFailed ||
				testExperienceRecord(t, webDir).Current() != old {
				t.Fatalf("resultado parcial = %+v, %v", result, err)
			}
			wantRemove := mode == "se borra" || mode == "Docker rechaza"
			if (len(removed) > 0) != wantRemove || (wantRemove && !slices.Equal(removed, []string{retired.ID()})) ||
				(len(result.DeletedImages) > 0) != (mode == "se borra") ||
				(len(result.Warnings) > 0) != (mode == "registro ilegible" || mode == "Docker rechaza") {
				t.Fatalf("retención = %+v, intentos %v", result, removed)
			}
		})
	}
}

func TestExperienceApplyRejectsForeignContainerAndInvalidDirectory(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		mutate     func(t *testing.T, fx openFixture)
	}{
		{"contenedor ajeno", "workspace.foreign_container", func(t *testing.T, fx openFixture) {}},
		{"enlace hacia afuera", "workspace.invalid", func(t *testing.T, fx openFixture) {
			t.Helper()
			outside := t.TempDir()
			if err := os.WriteFile(filepath.Join(outside, "experience.json"), []byte("registro ajeno"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(fx.wsDir, ".yoby")); err != nil {
				t.Fatal(err)
			}
		}},
		{"enlace colgante", "workspace.invalid", func(t *testing.T, fx openFixture) {
			t.Helper()
			if err := os.Symlink(filepath.Join(t.TempDir(), "ausente"), filepath.Join(fx.wsDir, ".yoby")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := readyFixture(t)
			tc.mutate(t, fx)
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
				if tc.code != "workspace.foreign_container" {
					t.Fatal("no debe observar el contenedor cuando .yoby es inválida")
				}
				return []local.ContainerInfo{ownedExperienceContainer(t.TempDir(), "ajeno", testOtherExperienceID)}, nil
			}
			result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
				ExperienceOptions{Yes: true, Workspaces: []string{"api-fix"}}, false, deps)
			requireCode(t, err, "experience.upgrade_failed", CategoryGeneral)
			if item := result.Workspaces[0]; item.Status != ExperienceFailed || item.Error.Code != tc.code || len(app.plans) != 0 {
				t.Fatalf("workspace rechazado = %+v, planes %+v", item, app.plans)
			}
		})
	}
}

func TestExperienceRollbackChecksPreviousAndSwapsBothWays(t *testing.T) {
	for _, mode := range []string{"sin anterior", "otro contrato", "anterior fuera de Docker", "dos intercambios"} {
		t.Run(mode, func(t *testing.T) {
			fx := readyFixture(t)
			current := testExperienceIdentity(t, "1", false)
			previous := testExperienceIdentity(t, "2", false)
			record := (experience.Record{}).Upgrade(current)
			if mode != "sin anterior" {
				record = (experience.Record{}).Upgrade(previous).Upgrade(current)
			}
			putExperienceRecord(t, fx.wsDir, record)
			app := &openRecordingApplier{fn: testApplyExperienceFileSteps}
			deps := makeTestDeps(fx, app, app)
			deps.dockerFindContainers = findSequence(fx.wsDir, nil)
			deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
				if id == previous.ID() {
					switch mode {
					case "otro contrato":
						return local.ImageInfo{Labels: map[string]string{experience.ContractLabel: "99"}}, nil
					case "anterior fuera de Docker":
						return local.ImageInfo{}, local.ErrDockerImageMissing
					}
				}
				return compatibleExperienceInfo("git,mise,zellij"), nil
			}
			opts := ExperienceOptions{Yes: true, Workspaces: []string{"api-fix"}}
			result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile, opts, true, deps)
			codes := map[string]string{
				"sin anterior": "experience.no_previous", "otro contrato": "experience.image_incompatible",
				"anterior fuera de Docker": "experience.image_missing",
			}
			if code := codes[mode]; code != "" {
				cmdErr := requireCode(t, err, code, CategoryGeneral)
				if (mode == "otro contrato" && !strings.Contains(cmdErr.Message, "con esta versión de yoby")) ||
					len(app.plans) != 0 || testExperienceRecord(t, fx.wsDir) != record {
					t.Fatalf("rollback rechazado: %v, planes %+v", err, app.plans)
				}
				return
			}
			swapped, _ := record.Rollback()
			if err != nil || result.Workspaces[0].Status != ExperienceUpdated || testExperienceRecord(t, fx.wsDir) != swapped {
				t.Fatalf("primer intercambio = %+v, %v", result, err)
			}
			result, err = experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile, opts, true, deps)
			if err != nil || result.Workspaces[0].Status != ExperienceUpdated || testExperienceRecord(t, fx.wsDir) != record {
				t.Fatalf("segundo intercambio = %+v, %v", result, err)
			}
		})
	}
}

func TestExperienceRetiredDuringOpenRecoversOnNextOpen(t *testing.T) {
	fx := readyFixture(t)
	writeCatalog(t, fx, map[string]string{
		"workspaces/web.toml": "id = \"web\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
	})
	retired := testExperienceIdentity(t, "3", true)
	current := testExperienceIdentity(t, "2", false)
	next := testExperienceIdentity(t, "1", false)
	putExperienceRecord(t, fx.wsDir, (experience.Record{}).Upgrade(retired).Upgrade(current))
	webDir := filepath.Join(filepath.Dir(fx.wsDir), "web")
	if err := os.MkdirAll(filepath.Join(webDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var imagePresent atomic.Bool
	imagePresent.Store(true)
	atCompose := make(chan struct{})
	removed := make(chan struct{})
	openErr := make(chan error, 1)
	startOpen := make(chan struct{})
	containerExists := false
	var observedRef string
	var pulled []string
	webApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		if hasStep(p, plan.KindImagePull) {
			pulled = append(pulled, p.Steps[0].(plan.ImagePullStep).Image)
			imagePresent.Store(true)
			return nil
		}
		if hasStep(p, plan.KindComposeUp) {
			for _, s := range p.Steps {
				if step, ok := s.(plan.WriteFileStep); ok && strings.HasSuffix(step.Path, "compose.json") {
					observedRef = step.Content
				}
			}
			if len(pulled) == 0 {
				close(atCompose)
				select {
				case <-removed:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if !imagePresent.Load() {
				return errors.New("imagen retirada antes de compose")
			}
			containerExists = true
			return nil
		}
		if hasStep(p, plan.KindExec) {
			return nil
		}
		return testApplyExperienceFileSteps(ctx, p)
	}}
	host := &openRecordingApplier{}
	depsB := makeTestDeps(fx, webApp, host)
	depsB.publishedImage = retired.Ref()
	depsB.dockerInspectImage = func(context.Context, string) (string, error) { return retired.ID(), nil }
	depsB.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		if !imagePresent.Load() {
			return local.ImageInfo{}, local.ErrDockerImageMissing
		}
		return compatibleExperienceInfo("git,mise,zellij"), nil
	}
	depsB.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
		if !containerExists {
			return nil, nil
		}
		c := ownedExperienceContainer(webDir, "web", retired.ID())
		c.Labels = map[string]string{workspace.LabelComposeProject: "yoby-1000-web"}
		return []local.ContainerInfo{c}, nil
	}
	go func() {
		select {
		case <-startOpen:
		case <-ctx.Done():
			openErr <- ctx.Err()
			return
		}
		_, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "web"}, depsB)
		openErr <- err
	}()
	depsA := makeTestDeps(fx, &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		if hasStep(p, plan.KindImageRemove) {
			if id := p.Steps[0].(plan.ImageRemoveStep).Image; id != retired.ID() {
				t.Fatalf("quiso borrar %s, se esperaba %s", id, retired.ID())
			}
			close(startOpen)
			select {
			case <-atCompose:
			case err := <-openErr:
				t.Fatalf("la apertura terminó antes de llegar a compose: %v", err)
			case <-ctx.Done():
				return ctx.Err()
			}
			if testExperienceRecord(t, webDir).Current() != retired {
				t.Fatal("B debe tener su registro confirmado antes del borrado")
			}
			imagePresent.Store(false)
			close(removed)
			return nil
		}
		return testApplyExperienceFileSteps(ctx, p)
	}}, host)
	depsA.dockerFindContainers = findSequence(fx.wsDir, nil)
	depsA.dockerInspectImage = func(context.Context, string) (string, error) { return next.ID(), nil }
	result, err := experienceChangeAt(ctx, fx.catalogDir, fx.localFile,
		ExperienceOptions{Yes: true, Workspaces: []string{"api-fix"}}, false, depsA)
	if err != nil || !slices.Equal(result.DeletedImages, []string{retired.ID()}) {
		t.Fatalf("actualización = %+v, %v", result, err)
	}
	if err := <-openErr; err == nil || containerExists || testExperienceRecord(t, webDir).Current() != retired {
		t.Fatalf("apertura concurrente = %v, contenedor creado = %t", err, containerExists)
	}
	if _, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "web"}, depsB); err != nil {
		t.Fatal(err)
	}
	if !containerExists || !slices.Equal(pulled, []string{retired.Ref()}) || !strings.Contains(observedRef, retired.Ref()) {
		t.Fatalf("recuperación = %v, contenedor = %t, composición = %s", pulled, containerExists, observedRef)
	}
}

func TestExperienceCompatibilityWithRelativeWorktrees(t *testing.T) {
	oldImg := testExperienceIdentity(t, "1", false)
	newImg := testExperienceIdentity(t, "2", false)
	oldInfo := compatibleExperienceInfo("git,mise,zellij")
	newInfo := compatibleExperienceInfo("git,mise,zellij")
	newInfo.Labels[experience.RelativeWorktreesLabel] = "true"

	enableRelative := func(t *testing.T, wsDir string) {
		t.Helper()
		gitDir := filepath.Join(wsDir, "repositories", "api", ".git")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := "[core]\n\trepositoryformatversion = 1\n[extensions]\n\trelativeWorktrees = true\n"
		if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("rollback a imagen anterior funciona sin repos convertidos", func(t *testing.T) {
		fx := readyFixture(t)
		record := (experience.Record{}).Upgrade(oldImg).Upgrade(newImg)
		putExperienceRecord(t, fx.wsDir, record)
		app := &openRecordingApplier{fn: testApplyExperienceFileSteps}
		deps := makeTestDeps(fx, app, app)
		deps.dockerFindContainers = findSequence(fx.wsDir, nil)
		deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
			if id == newImg.ID() {
				return newInfo, nil
			}
			return oldInfo, nil
		}
		res, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
			ExperienceOptions{Workspaces: []string{"api-fix"}, Yes: true}, true, deps)
		if err != nil || len(res.Workspaces) != 1 || res.Workspaces[0].Status != ExperienceUpdated {
			t.Fatalf("rollback sin repos convertidos = %+v, %v", res, err)
		}
		if got := testExperienceRecord(t, fx.wsDir).Current().ID(); got != oldImg.ID() {
			t.Fatalf("registro actual = %s, esperaba %s", got, oldImg.ID())
		}
	})

	t.Run("rollback a imagen antigua falla tras cerrar la última lane, con y sin --yes", func(t *testing.T) {
		fx := readyFixture(t)
		enableRelative(t, fx.wsDir)
		record := (experience.Record{}).Upgrade(oldImg).Upgrade(newImg)
		putExperienceRecord(t, fx.wsDir, record)
		own := ownedExperienceContainer(fx.wsDir, "cid-live", newImg.ID())
		app := &openRecordingApplier{}
		deps := makeTestDeps(fx, app, app)
		deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{own})
		deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
			if id == newImg.ID() {
				return newInfo, nil
			}
			return oldInfo, nil
		}
		for _, yes := range []bool{false, true} {
			_, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
				ExperienceOptions{Workspaces: []string{"api-fix"}, Yes: yes}, true, deps)
			cmdErr := requireCode(t, err, "experience.image_incompatible", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "api-fix") || !strings.Contains(cmdErr.Message, oldImg.Ref()) {
				t.Errorf("yes=%v mensaje = %q (debe nombrar workspace e imagen destino)", yes, cmdErr.Message)
			}
			if len(app.plans) != 0 || testExperienceRecord(t, fx.wsDir) != record {
				t.Fatalf("yes=%v modificó contenedor o registro: planes=%d", yes, len(app.plans))
			}
		}
	})

	t.Run("upgrade hacia destino incompatible falla antes de declarar al día y conserva estado", func(t *testing.T) {
		for _, currentImg := range []experience.Identity{newImg, oldImg} {
			fx := readyFixture(t)
			enableRelative(t, fx.wsDir)
			record := (experience.Record{}).Upgrade(currentImg)
			putExperienceRecord(t, fx.wsDir, record)
			own := ownedExperienceContainer(fx.wsDir, "cid-up", currentImg.ID())
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			deps.dockerInspectImage = func(context.Context, string) (string, error) { return oldImg.ID(), nil }
			deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{own})
			deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
				if id == newImg.ID() {
					return newInfo, nil
				}
				return oldInfo, nil
			}
			for _, yes := range []bool{false, true} {
				_, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
					ExperienceOptions{Workspaces: []string{"api-fix"}, Yes: yes}, false, deps)
				cmdErr := requireCode(t, err, "experience.image_incompatible", CategoryGeneral)
				if !strings.Contains(cmdErr.Message, "api-fix") || !strings.Contains(cmdErr.Message, oldImg.Ref()) {
					t.Errorf("current=%s yes=%v mensaje = %q", currentImg.ID(), yes, cmdErr.Message)
				}
				if len(app.plans) != 0 || testExperienceRecord(t, fx.wsDir) != record {
					t.Fatalf("current=%s yes=%v tocó contenedor o registro", currentImg.ID(), yes)
				}
			}
		}
	})

	// ADR-0046: un worktree deja los repositorios en el formato relativo, así
	// que volver a una imagen sin esa capacidad falla igual.
	t.Run("rollback a imagen antigua con un worktree", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		record := (experience.Record{}).Upgrade(oldImg).Upgrade(newImg)
		putExperienceRecord(t, f.wsDir, record)
		if err := os.Chmod(f.root, 0o700); err != nil {
			t.Fatal(err)
		}
		f.docker.containers[0].ImageID = newImg.ID()
		f.deps.open.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
			if id == newImg.ID() {
				return newInfo, nil
			}
			return oldInfo, nil
		}
		_, err := experienceChangeAt(context.Background(), f.fx.catalogDir, f.fx.localFile,
			ExperienceOptions{Workspaces: []string{"api-fix"}, Yes: true}, true, f.deps.open)
		cmdErr := requireCode(t, err, "experience.image_incompatible", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "api") || testExperienceRecord(t, f.wsDir) != record {
			t.Errorf("mensaje = %q; registro cambiado: %v", cmdErr.Message, testExperienceRecord(t, f.wsDir) != record)
		}
	})

	t.Run("rollback --yes comparte el candado del workspace", func(t *testing.T) {
		fx := readyFixture(t)
		record := (experience.Record{}).Upgrade(oldImg).Upgrade(newImg)
		putExperienceRecord(t, fx.wsDir, record)
		app := &openRecordingApplier{}
		deps := makeTestDeps(fx, app, app)
		lock, err := acquireWorkspaceLock(deps.workspaceLockBase, testProject, os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()

		_, err = experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
			ExperienceOptions{Workspaces: []string{"api-fix"}, Yes: true}, true, deps)
		requireCode(t, err, "workspace.busy", CategoryGeneral)
		if len(app.plans) != 0 || testExperienceRecord(t, fx.wsDir) != record {
			t.Fatal("rollback bajo bloqueo modificó el estado")
		}
	})

	t.Run("lote mixto de upgrade --yes actualiza los compatibles y rechaza solo el incompatible (R6)", func(t *testing.T) {
		fx := readyFixture(t)
		writeCatalog(t, fx, map[string]string{
			"workspaces/web.toml": "id = \"web\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
		})
		webDir := filepath.Join(filepath.Dir(fx.wsDir), "web")
		if err := os.MkdirAll(filepath.Join(webDir, "repositories"), 0o755); err != nil {
			t.Fatal(err)
		}
		enableRelative(t, fx.wsDir)

		recAPI := (experience.Record{}).Upgrade(newImg)
		recWeb := (experience.Record{}).Upgrade(newImg)
		putExperienceRecord(t, fx.wsDir, recAPI)
		putExperienceRecord(t, webDir, recWeb)

		ownAPI := ownedExperienceContainer(fx.wsDir, "cid-api", newImg.ID())
		ownWeb := ownedExperienceContainer(webDir, "cid-web", newImg.ID())

		removedContainers := []string{}
		app := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if len(p.Steps) == 1 {
				if rm, ok := p.Steps[0].(plan.ContainerRemoveStep); ok {
					removedContainers = append(removedContainers, rm.Container)
					return nil
				}
			}
			return testApplyExperienceFileSteps(ctx, p)
		}}
		deps := makeTestDeps(fx, app, app)
		deps.dockerInspectImage = func(context.Context, string) (string, error) { return oldImg.ID(), nil }
		deps.dockerFindContainers = func(_ context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			if strings.HasSuffix(labels[workspace.LabelComposeProject], "-web") {
				return []local.ContainerInfo{ownWeb}, nil
			}
			return []local.ContainerInfo{ownAPI}, nil
		}
		deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
			if id == newImg.ID() {
				return newInfo, nil
			}
			return oldInfo, nil
		}

		// Revisión sin --yes: falla con experience.image_incompatible e informa ambos workspaces.
		revRes, revErr := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
			ExperienceOptions{Workspaces: []string{"api-fix", "web"}, Yes: false}, false, deps)
		requireCode(t, revErr, "experience.image_incompatible", CategoryGeneral)
		if len(revRes.Workspaces) != 2 || revRes.Workspaces[0].Status != ExperienceFailed || revRes.Workspaces[1].Status != ExperiencePending {
			t.Fatalf("revisión mixta inesperada: %+v", revRes.Workspaces)
		}

		// Aplicación con --yes: actualiza web, conserva api-fix y devuelve experience.upgrade_failed.
		applyRes, applyErr := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
			ExperienceOptions{Workspaces: []string{"api-fix", "web"}, Yes: true}, false, deps)
		batchErr := requireCode(t, applyErr, "experience.upgrade_failed", CategoryGeneral)
		details, ok := batchErr.Details.(ExperienceResult)
		if !ok || len(details.Workspaces) != 2 {
			t.Fatalf("detalles inesperados: %+v", batchErr.Details)
		}
		if applyRes.Workspaces[0].Status != ExperienceFailed || applyRes.Workspaces[0].Error == nil ||
			applyRes.Workspaces[0].Error.Code != "experience.image_incompatible" {
			t.Errorf("api-fix debía quedar failed con experience.image_incompatible: %+v", applyRes.Workspaces[0])
		}
		if applyRes.Workspaces[1].Status != ExperienceUpdated {
			t.Errorf("web debía quedar updated: %+v", applyRes.Workspaces[1])
		}
		if got := testExperienceRecord(t, fx.wsDir); got != recAPI {
			t.Errorf("registro de api-fix no debía cambiar: %+v", got)
		}
		if got := testExperienceRecord(t, webDir).Current().ID(); got != oldImg.ID() {
			t.Errorf("web debía actualizarse a %s, obtuvo %s", oldImg.ID(), got)
		}
		// Verificar que solo se eliminó el contenedor de web, no el de api-fix.
		if !slices.Equal(removedContainers, []string{"cid-web"}) {
			t.Fatalf("contenedores eliminados = %v, esperaba [cid-web]", removedContainers)
		}
	})
}

// Spec experiencia, «Actualizar en un servidor», con el retiro de imágenes en
// el target, y un lote que se corta a la mitad y se completa con otro
// comando.
func TestExperienceRemoteTarget(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*remoteOpenEnv, experience.Identity, experience.Identity) {
		t.Helper()
		e := newRemoteOpenEnv(t, "", "")
		writeCatalog(t, e.fx, map[string]string{
			"workspaces/api-dos.toml": "id = \"api-dos\"\nproject = \"api\"\ntarget = \"remoto\"\nidentity = \"cliente\"\n",
		})
		old := testExperienceIdentity(t, "2", false)
		retired := testExperienceIdentity(t, "3", true)
		for _, ws := range []string{"api-fix", "api-dos"} {
			dir := filepath.Join(e.rootDir, "workspaces", ws)
			if err := os.MkdirAll(filepath.Join(dir, "repositories", "api"), 0o755); err != nil {
				t.Fatal(err)
			}
			putExperienceRecord(t, dir, (experience.Record{}).Upgrade(retired).Upgrade(old))
		}
		if err := os.Chmod(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		e.setDocker(func(d *openDeps) {
			d.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) { return nil, nil }
		})
		return e, old, retired
	}
	upgrade := func(t *testing.T, e *remoteOpenEnv) (ExperienceResult, error) {
		t.Helper()
		res, err := experienceChangeAt(ctx, e.fx.catalogDir, e.fx.localFile,
			ExperienceOptions{Target: "remoto", Yes: true}, false, e.deps)
		e.waitServer(t)
		return res, err
	}
	removedImages := func(plans []plan.Plan) []string {
		var out []string
		for _, p := range plans {
			for _, s := range p.Steps {
				if r, ok := s.(plan.ImageRemoveStep); ok {
					out = append(out, r.Image)
				}
			}
		}
		return out
	}

	t.Run("actualizar en un servidor", func(t *testing.T) {
		e, old, retired := setup(t)
		localRecord := filepath.Join(e.fx.wsDir, ".yoby")
		before, _ := os.ReadDir(localRecord)
		res, err := upgrade(t, e)
		if err != nil {
			t.Fatal(err)
		}
		for _, ws := range []string{"api-fix", "api-dos"} {
			rec := testExperienceRecord(t, filepath.Join(e.rootDir, "workspaces", ws))
			if rec.Current() == old || rec.Previous() != old {
				t.Errorf("%s en el servidor: %+v", ws, rec)
			}
		}
		if got := removedImages(e.srv.plans); !slices.Equal(got, []string{retired.ID()}) || !slices.Equal(res.DeletedImages, got) {
			t.Errorf("retiro en el servidor: pasos %v, resultado %v", got, res.DeletedImages)
		}
		if len(e.host.plans) != 0 {
			t.Errorf("la máquina actual no debía cambiar: %d planes", len(e.host.plans))
		}
		if after, _ := os.ReadDir(localRecord); len(after) != len(before) {
			t.Errorf("el workspace de la máquina actual cambió")
		}
	})

	t.Run("corte al retirar la imagen final", func(t *testing.T) {
		e, old, _ := setup(t)
		var once sync.Once
		e.srv.onApply = func(p plan.Plan) {
			if hasStep(p, plan.KindImageRemove) {
				once.Do(e.conn.cut)
			}
		}
		res, err := upgrade(t, e)
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		for _, w := range res.Workspaces {
			if (w.Workspace == "api-fix" || w.Workspace == "api-dos") && w.Status != ExperienceUpdated {
				t.Errorf("el resultado parcial debía decir que %s quedó actualizado: %+v", w.Workspace, w)
			}
		}
		if typed, _ := AsError(err); typed == nil || typed.Details == nil {
			t.Errorf("el error debía llevar el resultado parcial: %#v", err)
		}
		for _, ws := range []string{"api-fix", "api-dos"} {
			if rec := testExperienceRecord(t, filepath.Join(e.rootDir, "workspaces", ws)); rec.Previous() != old {
				t.Errorf("%s debía quedar actualizado: %+v", ws, rec)
			}
		}
	})

	// En la revisión, un corte al consultar la imagen de origen o su
	// lockfile no se degrada a «metadatos desconocidos».
	for _, stage := range []string{"detalles", "lockfile"} {
		t.Run("corte en la revisión al leer los "+stage+" del origen", func(t *testing.T) {
			e, old, _ := setup(t)
			e.setDocker(func(d *openDeps) {
				details, readFile := d.dockerImageDetails, d.dockerReadImageFile
				d.dockerImageDetails = func(ctx context.Context, ref string) (local.ImageInfo, error) {
					if stage == "detalles" && ref == old.ID() {
						e.conn.cut()
						return local.ImageInfo{}, errors.New("docker image inspect falló")
					}
					return details(ctx, ref)
				}
				d.dockerReadImageFile = func(ctx context.Context, ref, file string) ([]byte, error) {
					if stage == "lockfile" && ref == old.ID() {
						e.conn.cut()
						return nil, errors.New("no se pudo leer")
					}
					return readFile(ctx, ref, file)
				}
			})
			_, err := experienceChangeAt(ctx, e.fx.catalogDir, e.fx.localFile,
				ExperienceOptions{Target: "remoto", Workspaces: []string{"api-fix"}}, false, e.deps)
			e.waitServer(t)
			requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		})
	}

	t.Run("lote con un corte", func(t *testing.T) {
		e, old, _ := setup(t)
		var once sync.Once
		e.srv.onApply = func(p plan.Plan) {
			for _, s := range p.Steps {
				if w, ok := s.(plan.WriteFileStep); ok && strings.Contains(w.Path, string(filepath.Separator)+"api-fix"+string(filepath.Separator)) {
					once.Do(e.conn.cut)
				}
			}
		}
		_, err := upgrade(t, e)
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if got := removedImages(e.srv.plans); len(got) != 0 {
			t.Errorf("después del corte no debía retirar imágenes: %v", got)
		}
		e.srv.onApply = nil
		if _, err := upgrade(t, e); err != nil {
			t.Fatalf("el segundo comando debía completar el lote: %v", err)
		}
		var current []experience.Identity
		for _, ws := range []string{"api-fix", "api-dos"} {
			rec := testExperienceRecord(t, filepath.Join(e.rootDir, "workspaces", ws))
			if rec.Current() == old {
				t.Errorf("%s quedó sin actualizar: %+v", ws, rec)
			}
			current = append(current, rec.Current())
		}
		if current[0] != current[1] {
			t.Errorf("los dos debían quedar con la misma experiencia: %v", current)
		}
	})
}

// Spec experiencia, «Volver a una experiencia sin carpetas persistentes» y
// «Volver atrás con carpetas persistentes»: la revisión informa la carpeta, y
// con --yes no cambia el registro ni el contenedor.
func TestExperienceRollbackToImageWithoutPersistBases(t *testing.T) {
	fx := readyFixture(t)
	writeCatalog(t, fx, map[string]string{"profile/yoby.toml": "[persist]\n\"~/.local/share/nvim\" = \"user\"\n"})
	current := testExperienceIdentity(t, "1", false)
	previous := testExperienceIdentity(t, "2", false)
	record := (experience.Record{}).Upgrade(previous).Upgrade(current)
	putExperienceRecord(t, fx.wsDir, record)
	app := &openRecordingApplier{fn: testApplyExperienceFileSteps}
	deps := makeTestDeps(fx, app, app)
	own := projectContainer("cid-actual", true, "healthy")
	own.ImageID = current.ID()
	deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{own})
	deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
		info := compatibleExperienceInfo("git,mise,zellij")
		if id == current.ID() {
			info.Labels[experience.PersistBasesLabel] = "~/.config,~/.local/share,~/.local/state,~/.cache"
		}
		return info, nil
	}

	result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
		ExperienceOptions{Workspaces: []string{"api-fix"}}, true, deps)
	if err != nil || len(result.Workspaces) != 1 {
		t.Fatalf("revisión = %+v, %v", result, err)
	}
	if got := result.Workspaces[0].Conflicts.PersistUnsupported; !slices.Equal(got, []string{"~/.local/share/nvim"}) {
		t.Errorf("PersistUnsupported = %v", got)
	}
	if !strings.Contains(result.Text(), "~/.local/share/nvim") {
		t.Errorf("el texto debía nombrar la carpeta:\n%s", result.Text())
	}
	raw, err := json.Marshal(result)
	if err != nil || !strings.Contains(string(raw), `"persist_unsupported":["~/.local/share/nvim"]`) {
		t.Errorf("JSON = %s, %v", raw, err)
	}

	_, err = experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
		ExperienceOptions{Yes: true, Workspaces: []string{"api-fix"}}, true, deps)
	detail := requireCode(t, err, "profile.persist_unsupported", CategoryGeneral)
	if !strings.Contains(detail.Message, "~/.local/share/nvim") {
		t.Errorf("el mensaje debía nombrar la carpeta: %q", detail.Message)
	}
	if len(app.plans) != 0 || testExperienceRecord(t, fx.wsDir) != record {
		t.Fatalf("rollback con choques modificó el workspace: planes %+v", app.plans)
	}
}

// Spec experiencia, «Choques de varios tipos»: el código es el del primer
// tipo presente y el mensaje nombra todos.
func TestExperienceUpgradeWithDotfileAndPersistConflicts(t *testing.T) {
	fx := readyFixture(t)
	writeCatalog(t, fx, map[string]string{
		"profile/config.toml": "[dotfiles.\"~/.config/lazygit/config.yml\"]\nsource = \"config.yml\"\n",
		"profile/config.yml":  "git: {}\n",
		"profile/yoby.toml":   "[persist]\n\"~/.cache/nvim\" = \"user\"\n",
	})
	storeTestExperience(t, fx, testOtherExperienceID, "")
	app := &openRecordingApplier{}
	deps := makeTestDeps(fx, app, app)
	deps.dockerFindContainers = findSequence(fx.wsDir, nil)
	deps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		return compatibleExperienceInfo("git,mise,zellij"), nil
	}
	_, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
		ExperienceOptions{Yes: true, Workspaces: []string{"api-fix"}}, false, deps)
	detail := requireCode(t, err, "profile.dotfile_conflict", CategoryGeneral)
	for _, want := range []string{"~/.config/lazygit/config.yml", "~/.cache/nvim"} {
		if !strings.Contains(detail.Message, want) {
			t.Errorf("el mensaje %q debía nombrar %s", detail.Message, want)
		}
	}
	if len(app.plans) != 0 || testExperienceRecord(t, fx.wsDir).Current().ID() != testOtherExperienceID {
		t.Fatalf("upgrade con choques modificó el workspace: planes %+v", app.plans)
	}
}

// Spec experiencia, «Choques con el perfil antes de actualizar» y
// «Actualización con choques», con una carpeta persistente donde la
// experiencia de destino aplica defaults: la revisión la informa (también con
// el workspace al día) y --yes no aplica nada.
func TestExperienceUpgradePersistConflict(t *testing.T) {
	cases := []struct {
		name   string
		stored string // experiencia registrada; "" sin registro ni contenedor
		status string
	}{
		{"pendiente", testOtherExperienceID, ExperiencePending},
		{"al día", testExperienceID, ExperienceUpToDate},
		{"sin origen", "", ExperienceUpToDate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := readyFixture(t)
			writeCatalog(t, fx, map[string]string{"profile/yoby.toml": "[persist]\n\"~/.config/lazygit\" = \"user\"\n"})
			if c.stored != "" {
				storeTestExperience(t, fx, c.stored, "")
			}
			app := &openRecordingApplier{fn: testApplyExperienceFileSteps}
			deps := makeTestDeps(fx, app, app)
			// Con experiencia registrada, un contenedor propio en marcha: --yes
			// no debe eliminarlo antes de devolver el choque.
			var containers []local.ContainerInfo
			if c.stored != "" {
				containers = []local.ContainerInfo{ownedExperienceContainer(fx.wsDir, "cid-actual", c.stored)}
			}
			deps.dockerFindContainers = findSequence(fx.wsDir, containers)
			deps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
				info := compatibleExperienceInfo("git,mise,zellij")
				info.Labels[experience.PersistBasesLabel] = "~/.config,~/.local/share,~/.local/state,~/.cache"
				return info, nil
			}
			recordBefore := experienceRecordSnapshot(t, fx.wsDir)

			result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
				ExperienceOptions{Workspaces: []string{"api-fix"}}, false, deps)
			if err != nil || len(result.Workspaces) != 1 {
				t.Fatalf("revisión = %+v, %v", result, err)
			}
			item := result.Workspaces[0]
			if item.Status != c.status {
				t.Errorf("Status = %q, se esperaba %q", item.Status, c.status)
			}
			if c.stored != "" && (item.Container == nil || item.Container.ID != "cid-actual") {
				t.Errorf("Container = %+v, se esperaba cid-actual", item.Container)
			}
			want := []persistConflict{{Dir: "~/.config/lazygit", Defaults: []string{"~/.config/lazygit/config.yml"}}}
			if !reflect.DeepEqual(item.Conflicts.PersistConflicts, want) || len(item.Conflicts.PersistUnsupported) != 0 {
				t.Errorf("Conflicts = %+v", item.Conflicts)
			}
			if text := result.Text(); !strings.Contains(text, "El perfil persiste ~/.config/lazygit (con ~/.config/lazygit/config.yml), donde esa experiencia aplica defaults.") {
				t.Errorf("el texto debía nombrar el choque:\n%s", text)
			}
			raw, err := json.Marshal(result)
			if err != nil || !strings.Contains(string(raw), `"persist_conflicts":[{"dir":"~/.config/lazygit","defaults":["~/.config/lazygit/config.yml"]}]`) {
				t.Errorf("JSON = %s, %v", raw, err)
			}

			_, err = experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
				ExperienceOptions{Yes: true, Workspaces: []string{"api-fix"}}, false, deps)
			detail := requireCode(t, err, "profile.persist_conflict", CategoryGeneral)
			if !strings.Contains(detail.Message, "~/.config/lazygit") {
				t.Errorf("el mensaje debía nombrar la carpeta: %q", detail.Message)
			}
			if len(app.plans) != 0 || experienceRecordSnapshot(t, fx.wsDir) != recordBefore {
				t.Fatalf("upgrade con choques modificó el workspace: planes %+v", app.plans)
			}
		})
	}
}

// experienceRecordSnapshot devuelve el registro de experiencia tal como está
// en disco, o "" si no existe.
func experienceRecordSnapshot(t *testing.T, wsDir string) string {
	t.Helper()
	data, err := os.ReadFile(experienceRecordPath(wsDir))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// El manager muestra la revisión con las mismas funciones que el CLI y arma
// resultados sin importar internal/experience: el texto y el JSON no cambian.
func TestExperienceResultDescriptionForManager(t *testing.T) {
	const v1 = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	const v2 = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	if NewExperienceImage("v1") != nil {
		t.Fatal("un ID inválido no da una imagen")
	}
	item := ExperienceWorkspaceResult{
		Workspace: "api", Status: ExperiencePending,
		Source: NewExperienceImage(v1), Destination: NewExperienceImage(v2),
		Diff:      NewExperienceDiff("1", "2", []string{"rg"}, []string{"fd"}),
		Conflicts: ProfileExperienceConflicts{Tools: []string{"node"}},
		Container: &ExperienceContainer{ID: "c1", Running: true},
	}
	if item.SourceText() != v1 || item.DestinationText() != v2 {
		t.Fatalf("origen y destino = %q, %q", item.SourceText(), item.DestinationText())
	}
	if (ExperienceWorkspaceResult{}).SourceText() != "sin experiencia" {
		t.Fatal("sin origen se dice «sin experiencia»")
	}
	wantDiff := []string{"Contrato de 1 a 2.", "Entra rg", "Sale fd"}
	if got := item.DiffLines(); !slices.Equal(got, wantDiff) {
		t.Fatalf("DiffLines = %q", got)
	}
	if !item.HasConflicts() || (ExperienceWorkspaceResult{}).HasConflicts() {
		t.Fatal("HasConflicts no distingue los choques")
	}
	wantConflicts := []string{"El perfil ya declara node. Quita esas herramientas del perfil."}
	if got := item.ConflictLines(); !slices.Equal(got, wantConflicts) {
		t.Fatalf("ConflictLines = %q", got)
	}
	result := ExperienceResult{Workspaces: []ExperienceWorkspaceResult{item}, DeletedImages: []string{}, Warnings: []string{}}
	wantText := "api pasaría de " + v1 + " a " + v2 + "\n" +
		"  Contrato de 1 a 2.\n  Entra rg\n  Sale fd\n" +
		"  El perfil ya declara node. Quita esas herramientas del perfil.\n" +
		"  --yes eliminará el contenedor c1 en marcha y cerrará sus sesiones."
	if got := result.Text(); got != wantText {
		t.Fatalf("Text =\n%s\nquiero\n%s", got, wantText)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := `{"workspaces":[{"workspace":"api","status":"pending","source":{"id":"` + v1 + `"},"destination":{"id":"` + v2 + `"},` +
		`"diff":{"contract_before":"1","contract_after":"2","contract_changed":true,"source_tools_known":true,"source_versions_known":true,"destination_versions_known":true,"added":[{"name":"rg"}],"removed":[{"name":"fd"}]},` +
		`"conflicts":{"tools":["node"]},"container":{"id":"c1","running":true}}],"deleted_images":[],"warnings":[]}`
	if string(data) != wantJSON {
		t.Fatalf("JSON =\n%s\nquiero\n%s", data, wantJSON)
	}
}

// SourceOnly da la experiencia actual del workspace sin resolver ni
// descargar la de destino: la consulta del encabezado del control
// (ADR-0045).
func TestExperienceSourceOnlyDoesNotPull(t *testing.T) {
	fx := readyFixture(t)
	app := &openRecordingApplier{}
	deps := makeTestDeps(fx, app, app)
	own := projectContainer("cid-origen", true, "healthy")
	own.ImageID = testOtherExperienceID
	own.ImageRef = experience.LocalImageRef
	deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{own})
	inspected := []string{}
	deps.dockerImageDetails = func(_ context.Context, id string) (local.ImageInfo, error) {
		inspected = append(inspected, id)
		if id == testOtherExperienceID {
			return local.ImageInfo{Labels: map[string]string{experience.ContractLabel: "1"}}, nil
		}
		return local.ImageInfo{}, local.ErrDockerImageMissing
	}
	result, err := experienceChangeAt(context.Background(), fx.catalogDir, fx.localFile,
		ExperienceOptions{Workspaces: []string{"api-fix"}, SourceOnly: true}, false, deps)
	if err != nil || len(result.Workspaces) != 1 || result.Workspaces[0].Source.ID() != testOtherExperienceID || result.Workspaces[0].Destination != nil {
		t.Fatalf("resultado = %+v, %v", result, err)
	}
	if len(app.plans) != 0 || slices.ContainsFunc(inspected, func(id string) bool { return id != testOtherExperienceID }) {
		t.Fatalf("buscó o descargó el destino: planes %+v, inspeccionó %v", app.plans, inspected)
	}
}
