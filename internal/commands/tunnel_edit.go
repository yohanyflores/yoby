package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// `yoby project tunnel`: crear, cambiar o borrar un túnel sin abrir un editor
// (ADR-0050).

// ProjectTunnelOptions son los parámetros de `yoby project tunnel`. Un puntero
// nil deja ese campo como está.
type ProjectTunnelOptions struct {
	Project string
	Name    string
	Port    *string
	// To es el destino, y Via, el bastión; vacío, lo quita. Los dos reemplazan
	// a un comando.
	To, Via *string
	// Command es el comando con sus argumentos; reemplaza a To y a Via.
	// CommandLine es lo mismo en una línea, como en el formulario.
	Command     []string
	CommandLine *string
	Production  *bool
	// Delete quita el túnel, y Create falla si ya hay uno con ese nombre.
	Delete, Create bool
}

// ProjectTunnelInfo es un túnel como lo declara su proyecto.
type ProjectTunnelInfo struct {
	Name        string   `json:"name"`
	Port        uint16   `json:"port"`
	Destination string   `json:"destination"`
	Via         string   `json:"via,omitempty"`
	To          string   `json:"to,omitempty"`
	Command     []string `json:"command,omitempty"`
	Production  bool     `json:"production"`
	// CommandLine es Command en una línea, para editarlo.
	CommandLine string `json:"-"`
}

func projectTunnelInfo(t catalog.Tunnel) ProjectTunnelInfo {
	s := t.Spec()
	return ProjectTunnelInfo{Name: t.Name().String(), Port: t.Port(), Destination: t.Destination(), Via: s.Via, To: s.To,
		Command: s.Command, Production: s.Production, CommandLine: catalog.JoinCommandLine(s.Command)}
}

// ProjectTunnelResult es el resultado de `yoby project tunnel`.
type ProjectTunnelResult struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	// Tunnel es cómo quedó; nil si se borró.
	Tunnel  *ProjectTunnelInfo `json:"tunnel,omitempty"`
	Changed bool               `json:"changed"`
}

func (r ProjectTunnelResult) Text() string {
	if r.Tunnel == nil {
		return fmt.Sprintf("Túnel %s borrado de %s. Si está abierto en un workspace, sigue así hasta que lo cierres.", r.Name, r.Project)
	}
	text := fmt.Sprintf("Túnel %s de %s: 127.0.0.1:%d a %s", r.Name, r.Project, r.Tunnel.Port, interaction.DisplayPath(r.Tunnel.Destination))
	if r.Tunnel.Production {
		text += ", de producción"
	}
	if !r.Changed {
		return text + ". Ya estaba así."
	}
	return text + ". Guardado."
}

// ProjectTunnel crea, cambia o borra un túnel de un proyecto en su
// tunnels.toml, con un commit.
func ProjectTunnel(ctx context.Context, opts ProjectTunnelOptions) (ProjectTunnelResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectTunnelResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return projectTunnelAt(ctx, paths.CatalogDir, opts, local.NewExecutor())
}

func projectTunnelAt(ctx context.Context, catalogDir string, opts ProjectTunnelOptions, applier planApplier) (ProjectTunnelResult, error) {
	none := ProjectTunnelResult{}
	sets := opts.Port != nil || opts.To != nil || opts.Via != nil || opts.Command != nil || opts.CommandLine != nil || opts.Production != nil
	switch {
	case opts.Delete && sets:
		return none, NewError(CategoryUsage, "cli.usage", "--delete no se combina con lo que define el túnel")
	case !opts.Delete && !sets:
		return none, NewError(CategoryUsage, "cli.usage", "indica qué guardar: --port, --to, --via, --production o un comando después de --; o --delete para borrarlo")
	}
	name, err := catalog.ParseID(opts.Name)
	if err != nil {
		return none, tunnelInvalid("name", fmt.Errorf("nombre de túnel inválido: %w", err))
	}
	f, err := openProjectFile(ctx, catalogDir, opts.Project, catalog.ProjectTunnelsPath)
	if err != nil {
		return none, err
	}
	defer f.unlock()
	id, proj, path, existing := f.project, f.config, f.path, f.content

	current, declared := proj.Tunnel(opts.Name)
	res := ProjectTunnelResult{Project: id.String(), Path: path, Name: opts.Name}
	var want *catalog.Tunnel
	if opts.Delete {
		if !declared {
			return none, NewError(CategoryGeneral, "tunnel.not_found", fmt.Sprintf("el proyecto %s no declara un túnel %s", id, name))
		}
	} else {
		if declared && opts.Create {
			return none, tunnelInvalid("name", fmt.Errorf("el proyecto %s ya tiene un túnel %s", id, name))
		}
		next, err := opts.apply(current, declared)
		if err != nil {
			return none, err
		}
		info := projectTunnelInfo(next)
		want, res.Tunnel = &next, &info
	}
	content, err := catalog.EditProjectTunnelTOML(existing, name, want)
	if errors.Is(err, catalog.ErrEntityEditUnsupported) {
		return none, WrapError(CategoryGeneral, "tunnels.edit_unsupported", fmt.Sprintf(
			"%s declara %s de una forma que yoby no sabe cambiar sin tocar el resto: usa una tabla [tunnels.%s], con `yoby project edit-tunnels %s`", path, name, name, id), err)
	}
	if err != nil {
		return none, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	if declared && want != nil && sameTunnel(current, *want) {
		// Sin cambios no se reescribe: sus comentarios se quedan.
		content = existing
	}
	verb := "guardar"
	if opts.Delete {
		verb = "borrar"
	}
	if res.Changed, err = f.save(ctx, content, fmt.Sprintf("feat(catalog): %s el túnel %s de %s", verb, name, id), applier); err != nil {
		return none, err
	}
	return res, nil
}

func sameTunnel(a, b catalog.Tunnel) bool {
	return a.Port() == b.Port() && a.Production() == b.Production() && a.Destination() == b.Destination() &&
		catalog.JoinCommandLine(a.Command()) == catalog.JoinCommandLine(b.Command())
}

// apply cambia current con lo que piden las opciones.
func (o ProjectTunnelOptions) apply(current catalog.Tunnel, declared bool) (catalog.Tunnel, error) {
	var s catalog.TunnelSpec
	if declared {
		s = current.Spec()
	}
	command := o.Command
	if o.CommandLine != nil {
		var err error
		if command, err = splitCommandLine(*o.CommandLine); err != nil {
			return catalog.Tunnel{}, tunnelInvalid("command", err)
		}
	}
	if command != nil {
		s.Via, s.To, s.Command = "", "", command
	} else if o.To != nil || o.Via != nil {
		s.Command = nil
	}
	if o.Port != nil {
		s.Port = strings.TrimSpace(*o.Port)
	}
	if o.To != nil {
		s.To = strings.TrimSpace(*o.To)
	}
	if o.Via != nil {
		s.Via = strings.TrimSpace(*o.Via)
	}
	if o.Production != nil {
		s.Production = *o.Production
	}
	t, err := catalog.ParseTunnel(o.Name, s)
	var fe *catalog.TunnelFieldError
	if errors.As(err, &fe) {
		return t, tunnelInvalid(fe.Field, fe.Err)
	}
	return t, err
}

// tunnelInvalid es un valor inválido de un túnel. Sus detalles llevan el campo
// y el motivo solo, para mostrarlo junto al campo.
func tunnelInvalid(field string, err error) *Error {
	text := err.Error()
	if field != "" {
		text = field + ": " + text
	}
	return WrapError(CategoryUsage, "tunnel.invalid", text, err).WithDetails(map[string]string{"field": field, "reason": err.Error()})
}

// splitCommandLine separa una línea en argumentos por los espacios, respetando
// las comillas y \, sin expandir nada: no corre en un shell.
func splitCommandLine(line string) ([]string, error) {
	out := []string{}
	var arg strings.Builder
	var quote rune
	open, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			if quote == '"' && r != '"' && r != '\\' {
				arg.WriteRune('\\')
			}
			arg.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, open = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			arg.WriteRune(r)
		case r == '"' || r == '\'':
			quote, open = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if open {
				out = append(out, arg.String())
				arg.Reset()
				open = false
			}
		default:
			arg.WriteRune(r)
			open = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("falta cerrar una comilla %c", quote)
	}
	if escaped {
		return nil, errors.New(`termina en \`)
	}
	if open {
		out = append(out, arg.String())
	}
	return out, nil
}

// ProjectTunnelsResult es lo que declara un proyecto, para editarlo.
type ProjectTunnelsResult struct {
	Project string              `json:"project"`
	Tunnels []ProjectTunnelInfo `json:"tunnels"`
	// Services son los servicios que declara, como destinos posibles, y
	// Workspaces, los workspaces que lo comparten.
	Services   []string `json:"services"`
	Workspaces []string `json:"workspaces"`
}

// ProjectTunnels lee los túneles que declara un proyecto, sin conectarse.
func ProjectTunnels(_ context.Context, project string) (ProjectTunnelsResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectTunnelsResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return projectTunnelsAt(paths.CatalogDir, project)
}

func projectTunnelsAt(catalogDir, project string) (ProjectTunnelsResult, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return ProjectTunnelsResult{}, err
	}
	id, err := catalog.ParseID(project)
	proj, ok := cat.Projects()[id]
	if err != nil || !ok {
		return ProjectTunnelsResult{}, NewError(CategoryGeneral, "project.not_found", fmt.Sprintf("el proyecto %q no existe en el catálogo", project))
	}
	res := ProjectTunnelsResult{Project: project, Tunnels: []ProjectTunnelInfo{}, Services: declaredServices(proj), Workspaces: projectWorkspaces(cat, id)}
	for _, t := range proj.Tunnels() {
		res.Tunnels = append(res.Tunnels, projectTunnelInfo(t))
	}
	// Los que comparten un puerto, juntos.
	slices.SortStableFunc(res.Tunnels, func(a, b ProjectTunnelInfo) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), strings.Compare(a.Name, b.Name))
	})
	return res, nil
}
