package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// ComposeFileView es un archivo de compose generado por yoby, para leerlo.
type ComposeFileView struct {
	// Name es compose.json o services.json, y Path, su ruta en el target.
	Name string `json:"name"`
	Path string `json:"path"`
	// About dice qué describe y de cuándo es.
	About string `json:"about"`
	// YAML es su contenido. La contraseña de los servicios va como
	// ${YOBY_PASSWORD}.
	YAML string `json:"yaml"`
}

// ServiceConfigResult es el resultado de `yoby service config`.
type ServiceConfigResult struct {
	Workspace string            `json:"workspace"`
	Project   string            `json:"project"`
	Files     []ComposeFileView `json:"files"`
	Warnings  []string          `json:"warnings,omitempty"`
}

// Text es YAML: un documento por archivo, y lo demás, en comentarios.
func (r ServiceConfigResult) Text() string {
	var b strings.Builder
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "# Aviso: %s\n", strings.ReplaceAll(w, "\n", "\n# "))
	}
	for i, f := range r.Files {
		if i > 0 {
			b.WriteString("---\n")
		}
		fmt.Fprintf(&b, "# %s: %s\n%s", f.Name, f.About, f.YAML)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ServiceConfig muestra los archivos de compose de un workspace: el de su
// contenedor y el de sus servicios.
func ServiceConfig(ctx context.Context, name string) (ServiceConfigResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceConfigResult, error) {
		return serviceConfigAt(ctx, catalogDir, localFile, name, defaultServiceDeps())
	})
}

func serviceConfigAt(ctx context.Context, catalogDir, localFile, name string, deps serviceDeps) (_ ServiceConfigResult, err error) {
	defer func() { err = preferTransport(err) }()
	c, closePort, err := connectServices(ctx, catalogDir, localFile, name, deps.lifecycleDeps)
	if err != nil {
		return ServiceConfigResult{}, err
	}
	defer closePort()
	res := ServiceConfigResult{Workspace: c.id.String(), Project: c.proj.ID().String(), Files: []ComposeFileView{}}
	if err := c.workspaceCompose(ctx, &res); err != nil {
		return ServiceConfigResult{}, err
	}
	if err := c.servicesCompose(ctx, &res); err != nil {
		return ServiceConfigResult{}, err
	}
	return res, nil
}

// workspaceCompose agrega el archivo del contenedor del workspace, como lo
// dejó la última apertura.
func (c serviceConn) workspaceCompose(ctx context.Context, res *ServiceConfigResult) error {
	path := workspace.ComposeFilePath(c.dir)
	invalid := func(err error) error {
		if t := findTransport(err); t != nil {
			return t
		}
		return WrapError(CategoryGeneral, "workspace.invalid", fmt.Sprintf("no se pudo leer %s: %v", path, err), err)
	}
	data, err := c.port.ReadMetaFile(c.dir, workspace.ComposeFile)
	if err != nil {
		return invalid(err)
	}
	if data == nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s todavía no se abrió: su %s se escribe al abrirlo", c.id, workspace.ComposeFile))
		return nil
	}
	text, err := workspace.ComposeYAML(data)
	if err != nil {
		return invalid(err)
	}
	res.Files = append(res.Files, ComposeFileView{Name: workspace.ComposeFile, Path: path, YAML: text,
		About: "el contenedor del workspace, según la última vez que se abrió"})
	containers, err := c.containers(ctx)
	if err != nil {
		return err
	}
	label, err := workspace.ComposeConfigLabel(data)
	if err != nil {
		return invalid(err)
	}
	if current := pickCurrentContainer(containers); current != nil && current.Labels[workspace.LabelConfig] != label {
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"el contenedor de %s se creó con otra configuración: `yoby open %s --recreate` aplica la de %s", c.id, c.id, workspace.ComposeFile))
	}
	return nil
}

// servicesCompose agrega el archivo de los servicios, con lo que declara hoy
// el proyecto.
func (c serviceConn) servicesCompose(ctx context.Context, res *ServiceConfigResult) error {
	set, notices, err := c.services(ctx, c.proj)
	if err != nil {
		return err
	}
	res.Warnings = append(res.Warnings, notices...)
	if len(set.List()) == 0 {
		return nil
	}
	state, err := c.servicesState(ctx)
	if err != nil {
		return err
	}
	secret, err := c.readServicesSecret()
	if err != nil {
		return err
	}
	// La contraseña no entra: en su lugar va la variable, como en el
	// fragmento.
	secret.Password = "${" + catalog.ServicesPasswordVar + "}"
	data, err := workspace.RenderServices(set, workspace.ServicesRender{Project: c.project, RootHash: state.RootHash,
		Secret: secret, VolumeOwners: state.VolumeOwners()})
	if err != nil {
		return err
	}
	text, err := workspace.ComposeYAML(data)
	if err != nil {
		return err
	}
	res.Files = append(res.Files, ComposeFileView{Name: workspace.ServicesFile, Path: workspace.ServicesFilePath(c.dir), YAML: text,
		About: "los servicios, según lo que declara hoy el proyecto " + c.proj.ID().String()})
	for _, svc := range set.List() {
		if svc.Outdated(state.Container(svc.Name())) {
			res.Warnings = append(res.Warnings, fmt.Sprintf(
				"%s se creó con otra configuración: `yoby service restart %s %s` aplica esta", svc.Name(), c.id, svc.Name()))
		}
	}
	return nil
}
