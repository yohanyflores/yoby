package local

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
)

func setupIsolatedGit(t *testing.T) {
	t.Helper()
	cfgDir := t.TempDir()
	globalCfg := filepath.Join(cfgDir, "gitconfig")
	content := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(globalCfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", cfgDir)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		prev, had := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		key := k
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(key, prev)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func TestExecutorAppliesStepsInOrder(t *testing.T) {
	setupIsolatedGit(t)
	ctx := context.Background()

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	cloneDst := filepath.Join(root, "cloned")

	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: filepath.Join(repo, "sub")},
		plan.GitInitStep{Dir: repo},
		plan.WriteFileStep{Path: filepath.Join(repo, "yoby.toml"), Content: "format = 1\n"},
		plan.WriteFileStep{Path: filepath.Join(repo, "sub", ".gitkeep"), Content: ""},
		plan.GitCommitStep{
			Dir:     repo,
			Files:   []string{"yoby.toml", "sub/.gitkeep"},
			Message: "chore: inicial",
		},
		plan.GitCloneStep{URL: repo, Dir: cloneDst},
	)

	execLocal := NewExecutor()
	if err := execLocal.Apply(ctx, p); err != nil {
		t.Fatalf("Apply falló: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(cloneDst, "yoby.toml"))
	if err != nil {
		t.Fatalf("ReadFile clonado: %v", err)
	}
	if string(got) != "format = 1\n" {
		t.Errorf("yoby.toml clonado = %q, esperaba %q", string(got), "format = 1\n")
	}

	cmd := exec.Command("git", "rev-list", "--count", "HEAD")
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git rev-list: %v (%s)", err, out)
	}
	if strings.TrimSpace(string(out)) != "1" {
		t.Errorf("commits = %q, esperaba 1", strings.TrimSpace(string(out)))
	}
}

func TestExecutorStopsAtFirstErrorAndIdentifiesStep(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	marker := filepath.Join(root, "after-failure.txt")
	missingParentFile := filepath.Join(root, "no-existe", "archivo.toml")

	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: filepath.Join(root, "ok")},
		plan.WriteFileStep{Path: missingParentFile, Content: "x = 1\n"},
		plan.WriteFileStep{Path: marker, Content: "no debería escribirse\n"},
	)

	err := NewExecutor().Apply(ctx, p)
	if err == nil {
		t.Fatal("esperaba error en el segundo paso")
	}

	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("esperaba *StepError, obtuvo %T: %v", err, err)
	}
	if stepErr.Index != 1 {
		t.Errorf("StepError.Index = %d, esperaba 1", stepErr.Index)
	}
	if stepErr.Step.Kind() != plan.KindWriteFile {
		t.Errorf("StepError.Step.Kind() = %q, esperaba %q", stepErr.Step.Kind(), plan.KindWriteFile)
	}
	if !strings.Contains(err.Error(), "paso 2") || !strings.Contains(err.Error(), missingParentFile) {
		t.Errorf("mensaje de error %q debe indicar el paso fallido", err.Error())
	}

	// El paso posterior al fallo no debe haberse ejecutado.
	if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("el paso posterior al fallo no debió ejecutarse (marker existe: %v)", statErr)
	}
}
