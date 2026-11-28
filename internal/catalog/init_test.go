package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
)

func TestPlanInitIsPureAndComplete(t *testing.T) {
	base := t.TempDir()
	catalogDir := filepath.Join(base, "catalog")

	p := PlanInit(catalogDir)

	// El núcleo no debe tocar el disco.
	if _, err := os.Stat(catalogDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("PlanInit no debe crear nada en disco, Stat devolvió: %v", err)
	}

	var mkdirs []string
	var writes = map[string]string{}
	var gitInits []string
	var commits []plan.GitCommitStep

	for _, step := range p.Steps {
		switch s := step.(type) {
		case plan.MkdirStep:
			mkdirs = append(mkdirs, s.Path)
		case plan.WriteFileStep:
			writes[s.Path] = s.Content
		case plan.GitInitStep:
			gitInits = append(gitInits, s.Dir)
		case plan.GitCommitStep:
			commits = append(commits, s)
		}
	}

	if !slices.Contains(mkdirs, catalogDir) {
		t.Errorf("falta MkdirStep para %s", catalogDir)
	}
	for _, d := range EntityDirs {
		wantDir := filepath.Join(catalogDir, d)
		if !slices.Contains(mkdirs, wantDir) {
			t.Errorf("falta MkdirStep para %s", wantDir)
		}
		wantKeep := filepath.Join(catalogDir, d, ".gitkeep")
		if content, ok := writes[wantKeep]; !ok || content != "" {
			t.Errorf("falta WriteFileStep vacío para %s (ok=%v, content=%q)", wantKeep, ok, content)
		}
	}

	wantMeta := filepath.Join(catalogDir, "yoby.toml")
	if writes[wantMeta] != "format = 1\n" {
		t.Errorf("yoby.toml = %q, esperaba %q", writes[wantMeta], "format = 1\n")
	}

	if len(gitInits) != 1 || gitInits[0] != catalogDir {
		t.Errorf("gitInits = %v, esperaba [%s]", gitInits, catalogDir)
	}

	if len(commits) != 1 {
		t.Fatalf("esperaba 1 GitCommitStep, obtuvo %d", len(commits))
	}
	commit := commits[0]
	if commit.Dir != catalogDir {
		t.Errorf("commit.Dir = %q, esperaba %q", commit.Dir, catalogDir)
	}
	wantCommitFiles := []string{
		"yoby.toml",
		"profile/.gitkeep",
		"identities/.gitkeep",
		"targets/.gitkeep",
		"projects/.gitkeep",
		"workspaces/.gitkeep",
	}
	if !slices.Equal(commit.Files, wantCommitFiles) {
		t.Errorf("commit.Files = %v, esperaba %v", commit.Files, wantCommitFiles)
	}
	if commit.Message == "" {
		t.Error("commit.Message no debe estar vacío")
	}
}

func TestCheckTargetEmpty(t *testing.T) {
	t.Run("ruta inexistente es válida", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nuevo")
		if err := CheckTargetEmpty(dir); err != nil {
			t.Fatalf("CheckTargetEmpty falló: %v", err)
		}
	})

	t.Run("directorio vacío es válido", func(t *testing.T) {
		dir := t.TempDir()
		if err := CheckTargetEmpty(dir); err != nil {
			t.Fatalf("CheckTargetEmpty falló: %v", err)
		}
	})

	t.Run("directorio no vacío devuelve ErrCatalogExists", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "yoby.toml"), []byte("format = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := CheckTargetEmpty(dir)
		if !errors.Is(err, ErrCatalogExists) {
			t.Fatalf("esperaba ErrCatalogExists, obtuvo %v", err)
		}
	})
}
