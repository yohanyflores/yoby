package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// Resultados de editar la configuración de mise.
const (
	MiseEditSaved     = "saved"
	MiseEditUnchanged = "unchanged"
	MiseEditDiscarded = "discarded"
)

// MiseEditResult es el resultado de `yoby project edit-mise` y `yoby profile
// edit-mise`.
type MiseEditResult struct {
	// Project es vacío en el perfil.
	Project string `json:"project,omitempty"`
	// Path es la ruta del archivo dentro del catálogo.
	Path   string `json:"path"`
	Status string `json:"status"`
	// ToolsChanged dice si cambiaron las herramientas declaradas: entonces
	// falta fijarlas.
	ToolsChanged bool `json:"tools_changed"`
}

func (r MiseEditResult) lockCommand() string {
	if r.Project == "" {
		return "yoby profile lock"
	}
	return "yoby project lock " + r.Project
}

func (r MiseEditResult) Text() string {
	switch r.Status {
	case MiseEditUnchanged:
		return fmt.Sprintf("%s: sin cambios.", r.Path)
	case MiseEditDiscarded:
		return fmt.Sprintf("%s: descartado, el catálogo no cambió.", r.Path)
	}
	out := fmt.Sprintf("%s: guardado en el catálogo.", r.Path)
	if r.ToolsChanged {
		out += fmt.Sprintf("\nCambiaron las herramientas: fíjalas con `%s`.", r.lockCommand())
	}
	return out
}

// miseEditDeps son los efectos de editar: el editor, la pregunta tras un
// error y el aplicador del plan.
type miseEditDeps struct {
	edit func(ctx context.Context, file string) error
	// again pregunta si volver al editor después de problem.
	again   func(ctx context.Context, problem string) bool
	applier planApplier
	// beforeSave corre después del editor, antes de tomar el candado (tests).
	beforeSave func()
}

func defaultMiseEditDeps() miseEditDeps {
	return miseEditDeps{
		edit: local.RunEditor,
		again: func(ctx context.Context, problem string) bool {
			return askEditAgain(ctx, os.Stdin, os.Stderr, problem)
		},
		applier: local.NewExecutor(),
	}
}

// askEditAgain muestra problem y pregunta si volver al editor: Enter o e
// vuelve, d (o Ctrl+C, o la entrada cerrada) descarta.
func askEditAgain(ctx context.Context, in *os.File, out io.Writer, problem string) bool {
	_, _ = fmt.Fprintf(out, "\n%s\n\n⏎ o e: volver al editor con lo escrito · d: descartar ", problem)
	for {
		switch local.ReadKey(ctx, in) {
		case '\r', '\n', 'e', 'E':
			_, _ = fmt.Fprintln(out)
			return true
		case 'd', 'D', 0:
			_, _ = fmt.Fprintln(out)
			return false
		}
	}
}

// ProjectEditMise edita projects/<id>/mise.toml con el editor del usuario.
func ProjectEditMise(ctx context.Context, project string) (MiseEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return MiseEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	// Cerrar la terminal cancela, y lo escrito se revierte, en vez de cortar
	// entre la escritura y el commit.
	ctx, stop := hangupContext(ctx)
	defer stop()
	return miseEditAt(ctx, paths.CatalogDir, project, true, defaultMiseEditDeps())
}

// ProfileEditMise edita profile/config.toml con el editor del usuario.
func ProfileEditMise(ctx context.Context) (MiseEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return MiseEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	// Cerrar la terminal cancela, y lo escrito se revierte, en vez de cortar
	// entre la escritura y el commit.
	ctx, stop := hangupContext(ctx)
	defer stop()
	return miseEditAt(ctx, paths.CatalogDir, "", false, defaultMiseEditDeps())
}

// miseEditAt edita una copia fuera del catálogo y, si cambió y el catálogo
// con ella es válido, la guarda con un commit (design.md, decisión 6).
func miseEditAt(ctx context.Context, catalogDir, projectArg string, isProject bool, deps miseEditDeps) (MiseEditResult, error) {
	none := MiseEditResult{}
	notFound := NewError(CategoryGeneral, "project.not_found",
		fmt.Sprintf("el proyecto %q no existe en el catálogo", projectArg))
	var projectID catalog.ID
	rel := catalog.ProfileDir + "/" + catalog.ProfileMiseFile
	if isProject {
		id, err := catalog.ParseID(projectArg)
		if err != nil {
			return none, notFound
		}
		projectID, rel = id, "projects/"+id.String()+"/"+catalog.ProjectMiseFile
	}
	// Los cambios pendientes del archivo, antes de validar el catálogo: un
	// archivo a medio editar es catalog.uncommitted, aunque no sea válido.
	if _, err := os.Stat(filepath.Join(catalogDir, ".git")); err == nil {
		if err := checkUncommitted(ctx, catalogDir, rel, "antes de editarlo"); err != nil {
			return none, err
		}
	}
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return none, err
	}
	var layer catalog.MiseLayer
	res := MiseEditResult{Path: rel}
	if isProject {
		proj, ok := cat.Projects()[projectID]
		if !ok {
			return none, notFound
		}
		layer, res.Project = proj.Mise(), projectID.String()
	} else {
		layer = cat.Profile().Mise()
	}
	original, originalExists := layer.Config().Content(), layer.Config().Exists()
	before := layer.Config().Tools()
	var after []string
	msg := "feat(catalog): editar la configuración de mise del perfil"
	if isProject {
		msg = fmt.Sprintf("feat(catalog): editar mise.toml de %s", projectID)
	}
	status, err := editCatalogFileAt(ctx, catalogDir, catalogFileEdit{
		rel: rel, code: "mise", project: projectID, lock: isProject,
		original: original, exists: originalExists, msg: msg,
		validate: func(cat catalog.Catalog) error {
			if !isProject {
				after = cat.Profile().Mise().Config().Tools()
				return nil
			}
			proj := cat.Projects()[projectID]
			// La misma combinación con la importación que hace open.
			if _, err := effectiveProjectMise(proj, nil); err != nil {
				return errors.New(interaction.DisplayPath(err.Error()))
			}
			after = proj.Mise().Config().Tools()
			return nil
		},
	}, deps)
	if err != nil {
		return none, err
	}
	res.Status = status
	res.ToolsChanged = status == MiseEditSaved && !slices.Equal(before, after)
	return res, nil
}

// catalogFileEdit es un archivo del catálogo que se edita con el editor:
// mise.toml, profile/config.toml, ports.toml, services.yaml o tunnels.toml.
type catalogFileEdit struct {
	rel string
	// code es el prefijo de los códigos de error: mise, ports…
	code string
	// lock dice si se toma el candado de project antes de guardar.
	project  catalog.ID
	lock     bool
	original []byte
	exists   bool
	// start es lo que abre el editor; nil es original.
	start []byte
	msg   string
	// validate recibe el catálogo de la copia, ya válido, con lo editado.
	validate func(cat catalog.Catalog) error
	// failOnDiscard hace que descartar después de un error de validate con
	// código (un *Error) termine con ese error, y no como descartado.
	failOnDiscard bool
}

// editCatalogFileAt edita una copia de fe.rel fuera del catálogo y, si
// cambió y el catálogo con ella es válido, la guarda con un commit. Devuelve
// MiseEditSaved, MiseEditUnchanged o MiseEditDiscarded.
func editCatalogFileAt(ctx context.Context, catalogDir string, fe catalogFileEdit, deps miseEditDeps) (string, error) {
	rel, code := fe.rel, fe.code
	if err := checkUncommitted(ctx, catalogDir, rel, "antes de editarlo"); err != nil {
		return "", err
	}
	real := filepath.Join(catalogDir, filepath.FromSlash(rel))
	if err := checkNoLinks(catalogDir, rel); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "yoby-edit-*")
	if err != nil {
		return "", WrapError(CategoryGeneral, code+".edit_failed", err.Error(), err)
	}
	defer os.RemoveAll(tmp)
	// Con el mismo nombre, para que el editor lo reconozca como TOML.
	file := filepath.Join(tmp, filepath.Base(rel))
	start := fe.original
	if fe.start != nil {
		start = fe.start
	}
	if err := os.WriteFile(file, start, 0o600); err != nil {
		return "", WrapError(CategoryGeneral, code+".edit_failed", err.Error(), err)
	}

	var content []byte
	for {
		if err := deps.edit(ctx, file); err != nil {
			if errors.Is(err, local.ErrEditorMissing) {
				return "", WrapError(CategoryGeneral, code+".editor_missing", fmt.Sprintf(
					"%s: revisa VISUAL o EDITOR", interaction.DisplayPath(err.Error())), err)
			}
			if ctx.Err() != nil {
				return "", WrapError(CategoryGeneral, code+".edit_cancelled", "edición cancelada: el catálogo no cambió", err)
			}
			return "", WrapError(CategoryGeneral, code+".edit_failed", interaction.DisplayPath(err.Error()), err)
		}
		if content, err = os.ReadFile(file); err != nil {
			return "", WrapError(CategoryGeneral, code+".edit_failed", err.Error(), err)
		}
		if bytes.Equal(content, start) {
			return MiseEditUnchanged, nil
		}
		problem := validateCatalogEdit(catalogDir, rel, content, fe.validate)
		if problem == nil {
			break
		}
		if !deps.again(ctx, problem.Error()) {
			if coded, ok := AsError(problem); ok && fe.failOnDiscard {
				return "", coded
			}
			return MiseEditDiscarded, nil
		}
	}

	if deps.beforeSave != nil {
		deps.beforeSave()
	}
	// Con el candado del proyecto, como fijar e importar: si el archivo
	// cambió mientras se editaba, no se pisa.
	if fe.lock {
		release, err := acquireProjectLock(fe.project, os.Getuid())
		if err != nil {
			return "", err
		}
		defer release()
	}
	if err := checkNoLinks(catalogDir, rel); err != nil {
		return "", err
	}
	now, err := os.ReadFile(real)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	info, lerr := os.Lstat(real)
	nowExists := lerr == nil
	if !bytes.Equal(now, fe.original) || nowExists != fe.exists || (nowExists && !info.Mode().IsRegular()) {
		return "", NewError(CategoryGeneral, code+".edit_conflict", fmt.Sprintf(
			"%s cambió mientras lo editabas: no se guardó; vuelve a editarlo", rel))
	}
	if err := applyEntityAndLocal(ctx, catalogDir, rel, string(content), fe.msg, nil, deps.applier); err != nil {
		return "", err
	}
	return MiseEditSaved, nil
}

// validateCatalogEdit valida el catálogo con content en lugar de rel, en una
// copia sin .git, y después check sobre el catálogo de la copia.
func validateCatalogEdit(catalogDir, rel string, content []byte, check func(catalog.Catalog) error) error {
	tmp, err := os.MkdirTemp("", "yoby-edit-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := copyCatalogTree(catalogDir, tmp); err != nil {
		return err
	}
	dst := filepath.Join(tmp, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// Sin seguir un enlace de la copia: escribiría fuera de ella.
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.WriteFile(dst, content, 0o644); err != nil {
		return err
	}
	cat, err := loadCatalog(tmp)
	if err != nil {
		var valErr *catalog.ValidationError
		if errors.As(err, &valErr) {
			// Las rutas de los problemas, relativas al catálogo.
			for i := range valErr.Problems {
				if r, relErr := filepath.Rel(tmp, valErr.Problems[i].File); relErr == nil && filepath.IsLocal(r) {
					valErr.Problems[i].File = filepath.ToSlash(r)
				}
			}
			return errors.New(interaction.DisplayPath(valErr.Error()))
		}
		return err
	}
	return check(cat)
}

// checkNoLinks rechaza rel si él o alguna de sus carpetas es un enlace, o
// si no es un archivo regular: guardar escribiría fuera del catálogo, y git
// no registra archivos debajo de un enlace.
func checkNoLinks(catalogDir, rel string) error {
	cur := ""
	for _, part := range strings.Split(rel, "/") {
		cur = path.Join(cur, part)
		info, err := os.Lstat(filepath.Join(catalogDir, filepath.FromSlash(cur)))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
		}
		last := cur == rel
		if info.Mode()&fs.ModeSymlink != 0 || (last && !info.Mode().IsRegular()) || (!last && !info.IsDir()) {
			return NewError(CategoryGeneral, "mise.edit_unsupported", fmt.Sprintf(
				"%s es un enlace o no es un archivo regular: edítalo a mano", cur))
		}
	}
	return nil
}

// copyCatalogTree copia src en dst, sin .git: los archivos regulares y los
// enlaces tal cual.
func copyCatalogTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		r, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" && r != "." {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, r), 0o755)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, filepath.Join(dst, r))
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, r), data, 0o644)
	})
}
