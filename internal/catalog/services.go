package catalog

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ProjectServicesFile es el fragmento de compose con los servicios de un
// proyecto (ADR-0049).
const ProjectServicesFile = "services.yaml"

// MaxServicesSize es el tamaño máximo de un fragmento de compose.
const MaxServicesSize = 256 * 1024

// ProjectServicesPath es la ruta del fragmento de projectID en el catálogo.
func ProjectServicesPath(projectID ID) string {
	return "projects/" + projectID.String() + "/" + ProjectServicesFile
}

// ServicesFragment es projects/<id>/services.yaml tal como está escrito. El
// catálogo no lo interpreta: es de compose, y yoby lo comprueba al editarlo y
// al usarlo (ADR-0049).
type ServicesFragment struct {
	content []byte
	exists  bool
}

// Exists dice si el proyecto tiene el archivo.
func (f ServicesFragment) Exists() bool { return f.exists }

// Content devuelve una copia del texto.
func (f ServicesFragment) Content() []byte { return slices.Clone(f.content) }

// Declared dice si el fragmento trae algo más que comentarios y líneas en
// blanco: con eso alcanza para que el proyecto declare servicios.
func (f ServicesFragment) Declared() bool { return ServicesDeclared(f.content) }

// ServicesDeclared es Declared sobre un texto cualquiera.
func ServicesDeclared(content []byte) bool {
	for line := range strings.Lines(string(content)) {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line != "" && !strings.HasPrefix(line, "#") && line != "---" {
			return true
		}
	}
	return false
}

// NewServicesFragment arma el fragmento de un texto (project edit-services).
func NewServicesFragment(content []byte) ServicesFragment {
	return ServicesFragment{content: slices.Clone(content), exists: true}
}

// Services devuelve el fragmento de compose del proyecto (services.yaml).
func (p Project) Services() ServicesFragment { return p.services }

// loadProjectServices lee projects/<id>/services.yaml si existe, sin
// interpretarlo.
func loadProjectServices(root, relDir string) (ServicesFragment, []Problem) {
	rel := relDir + "/" + ProjectServicesFile
	fail := func(msg string) (ServicesFragment, []Problem) {
		return ServicesFragment{}, []Problem{{File: rel, Message: msg}}
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	// Antes de abrirlo: un FIFO dejaría la lectura esperando.
	info, err := os.Stat(full)
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := os.Lstat(full); lerr == nil {
			return fail("es un enlace a un archivo que no existe")
		}
		return ServicesFragment{}, nil
	}
	if err != nil {
		return fail(err.Error())
	}
	if !info.Mode().IsRegular() {
		return fail("no es un archivo regular")
	}
	f, err := os.Open(full)
	if err != nil {
		return fail(err.Error())
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxServicesSize+1))
	if err != nil {
		return fail(err.Error())
	}
	if len(data) > MaxServicesSize {
		return fail(fmt.Sprintf("supera el tamaño máximo de %d KiB", MaxServicesSize/1024))
	}
	return ServicesFragment{content: data, exists: true}, nil
}

// ServicesPasswordVar es la variable con la contraseña de los servicios de un
// workspace, en el fragmento y en las capas de mise.
const ServicesPasswordVar = "YOBY_PASSWORD"

// ServicesPasswordStandIn ocupa el lugar de esa contraseña donde no hay
// workspace: al validar un fragmento y al fijar las herramientas (ADR-0049).
// No es secreto, y nunca llega a un servicio ni a un lockfile.
const ServicesPasswordStandIn = "YobyValorFicticioSinSecreto00000"
