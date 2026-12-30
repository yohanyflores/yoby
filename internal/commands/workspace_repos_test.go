package commands

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

func (f *deleteFixture) repos() (WorkspaceReposResult, error) {
	return workspaceReposAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceReposOptions{Workspace: f.ws}, f.deps)
}

func repoNamed(t *testing.T, res WorkspaceReposResult, name string) workspace.RepoStatus {
	t.Helper()
	for _, r := range res.Repos {
		if r.Repository == name {
			return r
		}
	}
	t.Fatalf("no está el repositorio %s: %+v", name, res.Repos)
	return workspace.RepoStatus{}
}

// ADR-0046: `workspace repos` es la revisión del borrado, agrupada por
// repositorio, en local y en remoto.
func TestWorkspaceRepos(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		t.Run("repos y un worktree", func(t *testing.T) {
			writeFixture(t, filepath.Join(f.api, "README.md"), "cambio\n", 0o644)
			wt := filepath.Join(f.wsDir, "worktrees", "fix-login", "api")
			reviewGit(t, f.api, "worktree", "add", "-q", "--relative-paths", "-b", "fix-login", wt)
			reviewGit(t, wt, "commit", "-q", "--allow-empty", "-m", "uno")
			res, err := f.repos()
			if err != nil {
				t.Fatal(err)
			}
			api := repoNamed(t, res, "api")
			want := []workspace.CheckoutStatus{
				{Name: "api", Path: "repositories/api", Branch: "main", Changes: 1},
				{Name: "fix-login/api", Worktree: "fix-login", Path: "worktrees/fix-login/api", Branch: "fix-login", Unpushed: 1},
			}
			if !slices.Equal(api.Checkouts, want) || len(api.OtherBranches) != 0 || api.Stashes != 0 {
				t.Fatalf("api = %+v", api)
			}
			text := res.Text()
			for _, s := range []string{"api: main · 1 cambio sin commitear", "fix-login/api: fix-login · 1 commit sin subir"} {
				if !strings.Contains(text, s) {
					t.Errorf("el texto no dice %q:\n%s", s, text)
				}
			}
		})

		t.Run("stash y otra rama, con el contenedor apagado", func(t *testing.T) {
			f.docker.containers[0].Running = false
			reviewGit(t, f.api, "stash", "-q")
			reviewGit(t, f.api, "switch", "-q", "-c", "vieja")
			reviewGit(t, f.api, "commit", "-q", "--allow-empty", "-m", "en vieja")
			reviewGit(t, f.api, "switch", "-q", "main")
			res, err := f.repos()
			if err != nil {
				t.Fatal(err)
			}
			api := repoNamed(t, res, "api")
			if api.Stashes != 1 || !slices.Equal(api.OtherBranches, []workspace.UnpushedWork{{Branch: "vieja", Commits: 1, OtherBranch: true}}) {
				t.Fatalf("api = %+v", api)
			}
			for _, c := range api.Checkouts {
				if c.Unpushed != 0 && c.Branch != "fix-login" {
					t.Errorf("la rama vieja no es de ningún checkout: %+v", c)
				}
			}
			if !strings.Contains(res.Text(), "otras ramas: vieja (1 commit sin subir)") || !strings.Contains(res.Text(), "1 stash") {
				t.Errorf("texto:\n%s", res.Text())
			}
			if f.docker.steps != nil {
				t.Errorf("no debía tocar Docker: %v", f.docker.steps)
			}
		})

		t.Run("no se pudo revisar", func(t *testing.T) {
			if err := os.Remove(filepath.Join(f.api, ".git", "HEAD")); err != nil {
				t.Fatal(err)
			}
			res, err := f.repos()
			if err != nil {
				t.Fatal(err)
			}
			api := repoNamed(t, res, "api")
			if api.Checkouts[0].Unreviewed == "" || !strings.Contains(res.Text(), "api: rama desconocida · no se pudo revisar") {
				t.Fatalf("api = %+v\n%s", api, res.Text())
			}
		})
	})
}

// Sin el contenedor de Git, `workspace repos` falla como la revisión del
// borrado, sin dar nada por limpio.
func TestWorkspaceReposRelayFails(t *testing.T) {
	f := newDeleteFixture(t, false)
	f.deps.open.openGitRelay = func(context.Context, local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
		return nil, local.ErrGitRelay
	}
	_, err := f.repos()
	requireErrCode(t, err, "workspace.review_failed")
}

// Sin la imagen, `workspace repos` falla con código 1 en vez de dar los
// repositorios por no revisados.
func TestWorkspaceReposImageMissing(t *testing.T) {
	f := newDeleteFixture(t, false)
	f.deps.open.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		return local.ImageInfo{}, local.ErrDockerImageMissing
	}
	_, err := f.repos()
	requireErrCode(t, err, "experience.image_missing")
}

// Con una imagen que no admite worktrees relativos, el contenedor de Git no
// corre: falla, no da los repositorios por no revisados.
func TestWorkspaceReposImageIncompatible(t *testing.T) {
	f := newDeleteFixture(t, false)
	f.deps.open.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		return local.ImageInfo{Labels: map[string]string{}}, nil
	}
	_, err := f.repos()
	requireErrCode(t, err, "lane.git_incompatible")
}
