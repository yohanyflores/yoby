package workspace

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Worktrees del workspace (ADR-0046): `worktrees/<nombre>/<repo>`, un
// worktree relativo por repositorio con una rama `<nombre>` marcada con
// `branch.<nombre>.yobyWorktree = <nombre>`.

// WorktreeError es un error de dominio de los worktrees, con su código.
type WorktreeError struct {
	Code    string
	Message string
}

func (e *WorktreeError) Error() string { return e.Message }

// ParseWorktreeName valida el nombre de un worktree con las reglas de los
// identificadores del catálogo.
func ParseWorktreeName(raw string) (catalog.ID, error) {
	id, err := catalog.ParseID(raw)
	if err != nil {
		return catalog.ID{}, &WorktreeError{Code: "worktree.invalid_name", Message: fmt.Sprintf("nombre de worktree inválido %q: %v", raw, err)}
	}
	return id, nil
}

// WorktreeMarkKey es la clave de configuración que marca la rama del
// worktree: una rama sin ella no es de yoby.
func WorktreeMarkKey(branch string) string {
	return "branch." + branch + ".yobyWorktree"
}

// WorktreeDir devuelve `<wsDir>/worktrees/<nombre>`.
func WorktreeDir(workspaceDir string, name catalog.ID) string {
	return filepath.Join(workspaceDir, "worktrees", name.String())
}

// WorktreeRepoDir devuelve `<wsDir>/worktrees/<nombre>/<repo>`.
func WorktreeRepoDir(workspaceDir string, name catalog.ID, repo string) string {
	return filepath.Join(workspaceDir, "worktrees", name.String(), repo)
}

// ContainerWorktreeRepoDir devuelve `/workspace/worktrees/<nombre>/<repo>`.
func ContainerWorktreeRepoDir(name catalog.ID, repo string) string {
	return path.Join(ContainerWorktreesDir, name.String(), repo)
}

// ContainerWorktreeWorkDir es la carpeta inicial de la sesión del worktree:
// el worktree del repositorio principal.
func ContainerWorktreeWorkDir(project catalog.Project, name catalog.ID) string {
	if repos := project.Repositories(); len(repos) > 0 {
		return ContainerWorktreeRepoDir(name, repos[0].Name())
	}
	return path.Join(ContainerWorktreesDir, name.String())
}

// WorktreeRepoState es lo observado, por el relevo, de un repositorio del
// proyecto para el worktree Name.
type WorktreeRepoState struct {
	Name    string
	RepoDir string
	// Cloned dice si repositories/<repo> es un repositorio; Empty, si no tiene
	// commits, y Head, su commit actual.
	Cloned bool
	Empty  bool
	Head   string
	// BranchExists y BranchMarked: la rama `<nombre>` y si lleva la marca de
	// este worktree. Blocking es una rama `<nombre>/…` que impide crearla.
	BranchExists bool
	BranchMarked bool
	Blocking     string
	// Marks son las ramas marcadas para este worktree, existan o no.
	Marks []string
}

// WorktreeCreateInput agrupa lo observado para crear un worktree.
type WorktreeCreateInput struct {
	RootDir      string
	WorkspaceID  catalog.ID
	WorkspaceDir string
	Name         catalog.ID
	// Repos son los repositorios del proyecto, en su orden.
	Repos []WorktreeRepoState
	// DirExists dice si ya hay algo en worktrees/<nombre>.
	DirExists bool
}

// WorktreeCreatePlan son los planes de un worktree nuevo: Dir crea su carpeta
// en el target y Git, por el relevo, marca cada rama y crea cada worktree.
type WorktreeCreatePlan struct {
	Dir       plan.Plan
	Git       plan.Plan
	Checkouts []WorktreeCheckout
}

// WorktreeCheckout es el worktree de un repositorio.
type WorktreeCheckout struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	// Start es el commit del que parte la rama al crearla.
	Start string `json:"start,omitempty"`
}

// PlanWorktreeCreate decide si se puede crear el worktree y arma sus planes.
// Ninguno de sus errores deja nada creado.
func PlanWorktreeCreate(in WorktreeCreateInput) (WorktreeCreatePlan, error) {
	fail := func(code, format string, args ...any) (WorktreeCreatePlan, error) {
		return WorktreeCreatePlan{}, &WorktreeError{Code: code, Message: fmt.Sprintf(format, args...)}
	}
	if len(in.Repos) == 0 {
		return fail("worktree.no_repositories", "el proyecto de %s no tiene repositorios: un worktree es otra copia de ellos", in.WorkspaceID)
	}
	for _, r := range in.Repos {
		if !r.Cloned {
			return fail("worktree.missing_repository", "falta el clon de %s en repositories/; ejecuta `yoby open %s` para clonarlo", r.Name, in.WorkspaceID)
		}
	}
	for _, r := range in.Repos {
		if r.Empty || r.Head == "" {
			return fail("worktree.empty_repository", "el repositorio %s no tiene commits: no hay de dónde partir la rama %s", r.Name, in.Name)
		}
	}
	remnant := in.DirExists
	for _, r := range in.Repos {
		remnant = remnant || r.BranchMarked || len(r.Marks) > 0
	}
	if remnant {
		return fail("worktree.exists", "el worktree %s ya existe en %s (o quedan restos suyos); bórralo con `yoby worktree delete %s %s`", in.Name, in.WorkspaceID, in.WorkspaceID, in.Name)
	}
	for _, r := range in.Repos {
		switch {
		case r.BranchExists:
			return fail("worktree.branch_exists", "el repositorio %s ya tiene una rama %s que no creó yoby para este worktree", r.Name, in.Name)
		case r.Blocking != "":
			return fail("worktree.branch_exists", "el repositorio %s tiene la rama %s, que impide crear la rama %s", r.Name, r.Blocking, in.Name)
		}
	}

	out := WorktreeCreatePlan{Checkouts: make([]WorktreeCheckout, 0, len(in.Repos))}
	out.Dir.Add(plan.AnchoredMkdirStep{
		Root: in.RootDir,
		Rel:  path.Join("workspaces", in.WorkspaceID.String(), "worktrees", in.Name.String()),
		Perm: 0o755,
	})
	branch := in.Name.String()
	for _, r := range in.Repos {
		dir := WorktreeRepoDir(in.WorkspaceDir, in.Name, r.Name)
		// La marca va antes de la rama: una rama de yoby nunca queda sin ella.
		out.Git.Add(
			plan.GitWorktreeMarkStep{RepoDir: r.RepoDir, Branch: branch, Worktree: branch},
			plan.GitWorktreeAddStep{RepoDir: r.RepoDir, WorktreeDir: dir, Branch: branch, CreateBranch: true, StartCommit: r.Head},
		)
		out.Checkouts = append(out.Checkouts, WorktreeCheckout{Repository: r.Name, Path: dir, Branch: branch, Start: r.Head})
	}
	return out, nil
}

// WorktreeListRepo es lo observado de un repositorio del proyecto para listar
// los worktrees.
type WorktreeListRepo struct {
	Name    string
	RepoDir string
	// Cloned dice si repositories/<repo> es un repositorio que se pudo leer.
	Cloned bool
	// Marks son sus marcas (rama → worktree) y Branches, las ramas locales
	// que existen entre las que interesan (las marcadas y los nombres).
	Marks    map[string]string
	Branches map[string]bool
	// Worktrees son sus worktrees registrados.
	Worktrees []WorktreeRegistration
}

// WorktreeRegistration es un worktree registrado en un repositorio.
type WorktreeRegistration struct {
	Path string
	// Branch es el nombre corto; vacío con HEAD separado.
	Branch string
	// Incomplete dice que el checkout no está entero: `git worktree add` no
	// terminó (Git deja el registro bloqueado con «initializing» hasta el
	// final, a veces sin HEAD) o a la carpeta le falta su `.git`, como tras un
	// `git worktree remove` cortado. Su carpeta es un resto, no un checkout.
	Incomplete bool
}

// WorktreeDirEntry es una entrada de worktrees/.
type WorktreeDirEntry struct {
	Name    string
	IsDir   bool
	Entries []string
}

// WorktreeListInput agrupa lo observado para listar los worktrees.
type WorktreeListInput struct {
	WorkspaceDir string
	Repos        []WorktreeListRepo
	Dirs         []WorktreeDirEntry
	// Sessions es el estado de la sesión de cada worktree; nil si el
	// contenedor no está en marcha.
	Sessions map[string]ZellijSessionState
}

// WorktreeSummary es un worktree del workspace.
type WorktreeSummary struct {
	Name         string                `json:"name"`
	Complete     bool                  `json:"complete"`
	Branch       string                `json:"branch"`
	Repositories []WorktreeRepoSummary `json:"repositories"`
	// Session es alive, absent o unknown (el contenedor no está en marcha).
	Session string `json:"session"`
	// Missing dice qué no coincide en uno incompleto.
	Missing []string `json:"missing,omitempty"`
}

// WorktreeRepoSummary es el worktree de un repositorio.
type WorktreeRepoSummary struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Checkout   bool   `json:"checkout"`
	Branch     bool   `json:"branch"`
	Marked     bool   `json:"marked"`
}

// BuildWorktreeList lista los worktrees: los de worktrees/ y los que solo
// dejaron una marca o una rama marcada. Uno está completo si su carpeta tiene
// exactamente los repositorios del proyecto y cada uno es un worktree
// registrado de su repositorio, en su rama marcada.
func BuildWorktreeList(in WorktreeListInput) []WorktreeSummary {
	names := map[string]bool{}
	dirs := map[string]WorktreeDirEntry{}
	for _, d := range in.Dirs {
		names[d.Name] = true
		dirs[d.Name] = d
	}
	for _, r := range in.Repos {
		for _, v := range r.Marks {
			names[v] = true
		}
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)

	out := []WorktreeSummary{}
	for _, name := range sorted {
		s := WorktreeSummary{Name: name, Branch: name, Repositories: []WorktreeRepoSummary{}, Session: "unknown"}
		d, hasDir := dirs[name]
		switch {
		case !hasDir:
			s.Missing = append(s.Missing, "falta la carpeta worktrees/"+name)
		case !d.IsDir:
			s.Missing = append(s.Missing, "worktrees/"+name+" no es una carpeta")
		}
		declared := map[string]bool{}
		for _, r := range in.Repos {
			declared[r.Name] = true
			dir := filepath.Join(in.WorkspaceDir, "worktrees", name, r.Name)
			rs := WorktreeRepoSummary{Repository: r.Name, Path: dir}
			if r.Cloned {
				rs.Branch = r.Branches[name]
				rs.Marked = r.Marks[name] == name
				for _, wt := range r.Worktrees {
					if filepath.Clean(wt.Path) == dir && wt.Branch == name && !wt.Incomplete {
						rs.Checkout = hasDir && slices.Contains(d.Entries, r.Name)
					}
				}
			}
			switch {
			case !r.Cloned:
				s.Missing = append(s.Missing, "no se pudo leer el repositorio "+r.Name)
			case !rs.Marked:
				s.Missing = append(s.Missing, r.Name+": falta la marca de la rama "+name)
			case !rs.Branch:
				s.Missing = append(s.Missing, r.Name+": falta la rama "+name)
			case !rs.Checkout:
				s.Missing = append(s.Missing, r.Name+": falta su worktree en la rama "+name)
			}
			s.Repositories = append(s.Repositories, rs)
		}
		if hasDir {
			for _, e := range d.Entries {
				if !declared[e] {
					s.Missing = append(s.Missing, "worktrees/"+name+"/"+e+" no es un repositorio del proyecto")
				}
			}
		}
		s.Complete = len(s.Missing) == 0
		if in.Sessions != nil {
			s.Session = "absent"
			if in.Sessions[name] == SessionAlive {
				s.Session = "alive"
			}
		}
		out = append(out, s)
	}
	return out
}

// WorktreeDeleteRepo es lo observado de un repositorio del proyecto antes de
// borrar el worktree.
type WorktreeDeleteRepo struct {
	Name    string
	RepoDir string
	// Cloned dice si el repositorio se pudo leer.
	Cloned bool
	// Marked dice si tiene la marca de la rama del worktree, y BranchOID es
	// el commit de esa rama; vacío si no existe.
	Marked    bool
	BranchOID string
	// DirExists dice si existe worktrees/<nombre>/<repo>.
	DirExists bool
	// Registered es el registro de Git cuya carpeta es la del worktree; nil
	// si no hay.
	Registered *WorktreeRegistration
	// Elsewhere es otra carpeta donde está activa la rama del worktree.
	Elsewhere string
}

// WorktreeDeleteInput es lo observado antes de borrar el worktree Name.
type WorktreeDeleteInput struct {
	Name catalog.ID
	// RootDir es la raíz de yoby en el target, desde donde se anclan los
	// borrados en el target, y WorkspaceDir, la carpeta del workspace dentro
	// de ella.
	RootDir      string
	WorkspaceDir string
	// Dir es la entrada worktrees/<nombre>; nil si no existe.
	Dir   *WorktreeDirEntry
	Repos []WorktreeDeleteRepo
}

// Found dice si queda algo del worktree: su carpeta o una marca.
func (in WorktreeDeleteInput) Found() bool {
	if in.Dir != nil {
		return true
	}
	for _, r := range in.Repos {
		if r.Marked {
			return true
		}
	}
	return false
}

// Diverged dice qué no coincide con lo que creó yoby (ADR-0046): una carpeta
// registrada en otra rama, en HEAD separado o en una rama sin marca, la rama
// activa en otro checkout, una carpeta sin registro en un repositorio sin
// marca, o entradas de worktrees/<nombre>/ que no son repositorios del
// proyecto. Vacío si todo coincide.
func (in WorktreeDeleteInput) Diverged() []string {
	name := in.Name.String()
	var out []string
	if in.Dir != nil && !in.Dir.IsDir {
		out = append(out, "worktrees/"+name+" no es una carpeta")
	}
	declared := map[string]bool{}
	for _, r := range in.Repos {
		declared[r.Name] = true
		switch reg := r.Registered; {
		case reg != nil && reg.Incomplete && r.Marked && (reg.Branch == "" || reg.Branch == name):
			// Un checkout incompleto en un repositorio marcado: un resto.
		case reg != nil && reg.Branch == "":
			out = append(out, r.Name+": su checkout quedó en un HEAD separado")
		case reg != nil && reg.Branch != name:
			out = append(out, r.Name+": su checkout está en la rama "+reg.Branch)
		case reg != nil && !r.Marked:
			out = append(out, r.Name+": la rama "+name+" no tiene la marca de yoby")
		case reg == nil && r.DirExists && !r.Marked:
			out = append(out, r.Name+": worktrees/"+name+"/"+r.Name+" no es un worktree de yoby")
		}
		if r.Elsewhere != "" {
			out = append(out, r.Name+": la rama "+name+" está activa en "+r.Elsewhere)
		}
	}
	if in.Dir != nil {
		for _, e := range in.Dir.Entries {
			// Lo apartado por un borrado cortado de un resto se termina de
			// borrar.
			if aside, ok := strings.CutPrefix(e, ".deleting-"); ok && declared[aside] {
				continue
			}
			if !declared[e] {
				out = append(out, "worktrees/"+name+"/"+e+" no es un repositorio del proyecto")
			}
		}
	}
	return out
}

// WorktreeDeletePlan son las fases del borrado: quitar los checkouts (Git),
// los restos (en el target), las ramas marcadas y sus marcas (Git), y la
// carpeta (en el target).
type WorktreeDeletePlan struct {
	Checkouts plan.Plan
	Leftovers plan.Plan
	Branches  plan.Plan
	Dir       plan.Plan
}

// PlanWorktreeDelete arma el borrado de un worktree que no diverge. force
// descarta los cambios de sus checkouts: solo cuando se confirmó perderlos.
// Una rama sin marca no se toca; la marca se quita después de borrar la rama.
func PlanWorktreeDelete(in WorktreeDeleteInput, force bool) WorktreeDeletePlan {
	name := in.Name.String()
	dir := WorktreeDir(in.WorkspaceDir, in.Name)
	rel, _ := filepath.Rel(in.RootDir, dir)
	rel = filepath.ToSlash(rel)
	var p WorktreeDeletePlan
	for _, r := range in.Repos {
		checkout := filepath.Join(dir, r.Name)
		incomplete := r.Registered != nil && r.Registered.Incomplete
		aside := in.Dir != nil && slices.Contains(in.Dir.Entries, ".deleting-"+r.Name)
		discard := plan.DiscardDirStep{Root: in.RootDir, Rel: rel, Name: r.Name, Aside: ".deleting-" + r.Name}
		switch {
		case r.Registered != nil && !incomplete:
			p.Checkouts.Add(plan.GitWorktreeRemoveStep{RepoDir: r.RepoDir, WorktreeDir: checkout, Force: force})
			if aside {
				// Lo que apartó un borrado cortado, junto al checkout: se
				// borra después de quitarlo.
				p.Leftovers.Add(discard)
			}
		case r.DirExists, aside:
			// Un resto, una carpeta sin registro en un repositorio marcado, o
			// lo que apartó un borrado cortado.
			p.Leftovers.Add(discard)
		}
		if incomplete {
			// Con la carpeta ya borrada, Git quita solo el registro que
			// apunta a ella, aunque esté bloqueado o le falte el HEAD.
			p.Branches.Add(plan.GitWorktreeRemoveStep{RepoDir: r.RepoDir, WorktreeDir: checkout, Force: true, Locked: true})
		}
		if r.Marked {
			if r.BranchOID != "" {
				p.Branches.Add(plan.GitBranchDeleteStep{RepoDir: r.RepoDir, Branch: name, ExpectedCommit: r.BranchOID})
			}
			p.Branches.Add(plan.GitWorktreeUnmarkStep{RepoDir: r.RepoDir, Branch: name})
		}
	}
	if in.Dir != nil {
		p.Dir.Add(plan.AnchoredRmdirStep{Root: in.RootDir, Rel: rel})
	}
	return p
}
