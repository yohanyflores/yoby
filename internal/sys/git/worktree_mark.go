package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Marca de la rama de un worktree (ADR-0046): `branch.<rama>.yobyWorktree`
// en la configuración local del repositorio. Distingue una rama de yoby de una
// creada a mano.

// WorktreeMarkKey es la clave de la marca de branch.
func WorktreeMarkKey(branch string) string {
	return "branch." + branch + ".yobyWorktree"
}

func checkRepoBranch(op, repoDir, branch string) error {
	if strings.TrimSpace(repoDir) == "" {
		return fmt.Errorf("%s: el directorio no puede estar vacío", op)
	}
	if strings.TrimSpace(branch) == "" {
		return fmt.Errorf("%s: la rama no puede estar vacía", op)
	}
	return nil
}

// ReadWorktreeMark lee la marca de branch; ("", false, nil) si no está.
func ReadWorktreeMark(ctx context.Context, repoDir, branch string) (string, bool, error) {
	if err := checkRepoBranch("git config", repoDir, branch); err != nil {
		return "", false, err
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "config", "--local", "--get", WorktreeMarkKey(branch))
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config", 1); allowed {
			return "", false, nil
		} else {
			return "", false, ferr
		}
	}
	val := strings.TrimSpace(out)
	return val, val != "", nil
}

// ListWorktreeMarks devuelve las ramas marcadas para el worktree name.
func ListWorktreeMarks(ctx context.Context, repoDir, name string) ([]string, error) {
	if err := checkRepoBranch("git config", repoDir, name); err != nil {
		return nil, err
	}
	all, err := ListAllWorktreeMarks(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	var branches []string
	for b, v := range all {
		if v == name {
			branches = append(branches, b)
		}
	}
	slices.Sort(branches)
	return branches, nil
}

// ListAllWorktreeMarks devuelve todas las marcas del repositorio: rama →
// worktree.
func ListAllWorktreeMarks(ctx context.Context, repoDir string) (map[string]string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git config: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "config", "--local", "-z", "--get-regexp", `^branch\..*\.yobyworktree$`)
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config", 1); allowed {
			return map[string]string{}, nil
		} else {
			return nil, ferr
		}
	}
	marks := map[string]string{}
	for _, entry := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		key, value, ok := strings.Cut(entry, "\n")
		if !ok {
			continue
		}
		// Git devuelve la clave con la sección y la variable en minúsculas, y
		// la subsección (la rama) tal cual.
		b := strings.TrimSuffix(strings.TrimPrefix(key, "branch."), ".yobyworktree")
		if v := strings.TrimSpace(value); b != "" && b != key && v != "" {
			marks[b] = v
		}
	}
	return marks, nil
}

// WriteWorktreeMark escribe la marca de branch con el valor name.
func WriteWorktreeMark(ctx context.Context, repoDir, branch, name string) error {
	if err := checkRepoBranch("git config", repoDir, branch); err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("git config: el worktree no puede estar vacío")
	}
	if _, err := runGitSafe(ctx, repoDir, "config", "--local", WorktreeMarkKey(branch), name); err != nil {
		return classifyGitError("git config yobyWorktree", err)
	}
	return nil
}

// UnsetWorktreeMark quita la marca de branch; si no está, no es un error.
func UnsetWorktreeMark(ctx context.Context, repoDir, branch string) error {
	if err := checkRepoBranch("git config --unset", repoDir, branch); err != nil {
		return err
	}
	if _, err := runGitSafe(ctx, repoDir, "config", "--local", "--unset-all", WorktreeMarkKey(branch)); err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config --unset yobyWorktree", 5); allowed {
			return nil
		} else {
			return ferr
		}
	}
	return nil
}

// DeleteBranchAt borra refs/heads/<branch> solo si apunta a oid. Si la rama
// ya no está, no hace nada; si apunta a otro commit, falla sin tocarla.
func DeleteBranchAt(ctx context.Context, repoDir, branch, oid string) error {
	if err := checkRepoBranch("git update-ref -d", repoDir, branch); err != nil {
		return err
	}
	if !isHexOID(oid) {
		return fmt.Errorf("git update-ref -d: OID inválido %q", oid)
	}
	ref := "refs/heads/" + branch
	current, exists, err := LookupRef(ctx, repoDir, ref)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if current != oid {
		return fmt.Errorf("la rama %s cambió (está en %s y se esperaba %s): no se borra", branch, current, oid)
	}
	if _, err := runGitSafe(ctx, repoDir, "update-ref", "-d", ref, oid); err != nil {
		return classifyGitError("git update-ref -d", err)
	}
	return nil
}

// HeadCommit resuelve el commit de HEAD en repoDir. empty es true si HEAD
// apunta a una rama que todavía no tiene commits (un repositorio vacío).
// Cualquier otro problema es un error.
func HeadCommit(ctx context.Context, repoDir string) (oid string, empty bool, err error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("git rev-parse: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "rev-parse", "-q", "--verify", "HEAD^{commit}")
	if err == nil {
		if oid := strings.TrimSpace(out); oid != "" {
			return oid, false, nil
		}
	} else if missing, ferr := isAllowedExit(ctx, err, "git rev-parse HEAD", 1); !missing {
		return "", false, ferr
	}
	// Sin commit: un HEAD simbólico hacia una rama que no existe es un
	// repositorio vacío.
	ref, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return "", false, classifyGitError("git symbolic-ref", err)
	}
	target := strings.TrimSpace(ref)
	if !strings.HasPrefix(target, "refs/heads/") {
		return "", false, fmt.Errorf("HEAD apunta a %q", target)
	}
	if _, exists, err := LookupRef(ctx, repoDir, target); err != nil {
		return "", false, err
	} else if exists {
		return "", false, fmt.Errorf("HEAD apunta a %s pero no se pudo resolver", target)
	}
	return "", true, nil
}

// FirstBranchUnder devuelve la primera rama local bajo `<prefix>/` (nombre
// corto), o "" si no hay: impide crear la rama prefix.
func FirstBranchUnder(ctx context.Context, repoDir, prefix string) (string, error) {
	if err := checkRepoBranch("git for-each-ref", repoDir, prefix); err != nil {
		return "", err
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "for-each-ref", "--count=1", "--format=%(refname)", "--", "refs/heads/"+prefix+"/")
	if err != nil {
		return "", classifyGitError("git for-each-ref", err)
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "refs/heads/"), nil
}
