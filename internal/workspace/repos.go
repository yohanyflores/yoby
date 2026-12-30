package workspace

import (
	"path"
	"strings"
)

// Estado de los repos de un workspace (`yoby workspace repos`, ADR-0046): la
// misma revisión del borrado, agrupada por repositorio. Cada checkout de
// repositories/ y de worktrees/ lleva lo de su rama o su HEAD; el repositorio,
// las otras ramas y los stashes.

// RepoStatus es un repositorio con sus checkouts.
type RepoStatus struct {
	Repository string           `json:"repository"`
	Checkouts  []CheckoutStatus `json:"checkouts"`
	// OtherBranches son las ramas locales con commits sin subir que ningún
	// checkout mostrado tiene activa, y los HEADs de worktrees que ya no están.
	OtherBranches []UnpushedWork `json:"other_branches"`
	Stashes       int            `json:"stashes"`
}

// CheckoutStatus es un checkout de repositories/ o de worktrees/.
type CheckoutStatus struct {
	// Name es la carpeta sin repositories/ ni worktrees/: `api` o
	// `fix-login/api`.
	Name     string `json:"name"`
	Worktree string `json:"worktree,omitempty"`
	Path     string `json:"path"`
	Branch   string `json:"branch,omitempty"`
	Detached bool   `json:"detached,omitempty"`
	Changes  int    `json:"changes"`
	Hidden   int    `json:"hidden"`
	// Unpushed son los commits sin subir de su rama o de su HEAD.
	Unpushed int `json:"unpushed"`
	// Unreviewed es por qué no se pudo revisar entero; vacío si se pudo.
	Unreviewed string `json:"unreviewed,omitempty"`
}

// ReposFromReview agrupa la revisión por repositorio, en el orden en que
// aparecen. Los checkouts de las lanes no se muestran: sus ramas pasan a las
// otras ramas del repositorio.
func ReposFromReview(checkouts []CheckoutWork) []RepoStatus {
	out := []RepoStatus{}
	index := map[string]int{}
	repo := func(name string) *RepoStatus {
		i, ok := index[name]
		if !ok {
			i = len(out)
			index[name] = i
			out = append(out, RepoStatus{Repository: name, Checkouts: []CheckoutStatus{}, OtherBranches: []UnpushedWork{}})
		}
		return &out[i]
	}
	for _, c := range checkouts {
		r := repo(c.Repository)
		r.Stashes += c.Stashes
		var own int
		for _, u := range c.Unpushed {
			switch {
			case u.OtherBranch:
				r.OtherBranches = append(r.OtherBranches, u)
			case c.Lane != "":
				u.OtherBranch = true
				r.OtherBranches = append(r.OtherBranches, u)
			default:
				own += u.Commits
			}
		}
		if c.Lane != "" {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(c.Path, "repositories/"), "worktrees/")
		r.Checkouts = append(r.Checkouts, CheckoutStatus{
			Name: path.Clean(name), Worktree: c.Worktree, Path: c.Path, Branch: c.Branch, Detached: c.Detached,
			Changes: c.Changes, Hidden: c.Hidden, Unpushed: own, Unreviewed: c.Unreviewed,
		})
	}
	return out
}
