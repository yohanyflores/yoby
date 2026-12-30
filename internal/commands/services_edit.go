package commands

import (
	"context"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// ProjectFileEditResult es el resultado de `yoby project edit-services` y
// `edit-tunnels`.
type ProjectFileEditResult struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	// Warnings son lo que se guardó sin validar o lo que yoby va a ignorar.
	Warnings []string `json:"warnings,omitempty"`
}

func (r ProjectFileEditResult) Text() string {
	text := PortsEditResult{Project: r.Project, Path: r.Path, Status: r.Status}.Text()
	for _, w := range r.Warnings {
		text += "\nAviso: " + w
	}
	return text
}

// ProjectEditServices edita projects/<id>/services.yaml con el editor del
// usuario, como ProjectEditPorts, y lo valida en el Docker de este host
// (ADR-0049).
func ProjectEditServices(ctx context.Context, project string) (ProjectFileEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectFileEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	ctx, stop := hangupContext(ctx)
	defer stop()
	return servicesEditAt(ctx, paths.CatalogDir, project, hostComposer{}, defaultMiseEditDeps())
}

// hostComposer homologa con el compose de este host.
type hostComposer struct{}

func (hostComposer) ComposeConfig(ctx context.Context, fragment []byte) ([]byte, error) {
	return local.DockerComposeConfig(ctx, fragment)
}

func (hostComposer) ComposeCheck(ctx context.Context, project string, file []byte) error {
	return local.DockerComposeCheck(ctx, project, file)
}

func servicesEditAt(ctx context.Context, catalogDir, project string, composer serviceComposer, deps miseEditDeps) (ProjectFileEditResult, error) {
	var warnings []string
	id, rel, status, err := projectFileEditAt(ctx, catalogDir, project, projectFileEdit{
		path: catalog.ProjectServicesPath, code: "services", template: servicesTemplate,
		validate: func(proj catalog.Project) error {
			_, notices, err := homologateServices(ctx, composer, proj.Services().Content(), catalog.ID{})
			warnings = notices
			coded, ok := AsError(err)
			switch {
			case err == nil:
				return nil
			case ok && (coded.Code == "docker.unavailable" || coded.Code == "docker.compose_unavailable"):
				// Las claves ya se comprobaron: falta lo que solo sabe compose.
				warnings = append(warnings, "este host no tiene Docker con compose: el fragmento se guardó sin validarlo; se comprueba al encender los servicios")
				return nil
			}
			return err
		},
	}, deps)
	if err != nil {
		return ProjectFileEditResult{}, err
	}
	res := ProjectFileEditResult{Project: id.String(), Path: rel, Status: status}
	if status == MiseEditSaved {
		res.Warnings = warnings
	}
	return res, nil
}

// ProjectEditTunnels edita projects/<id>/tunnels.toml con el editor del
// usuario, como ProjectEditPorts (ADR-0050).
func ProjectEditTunnels(ctx context.Context, project string) (ProjectFileEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectFileEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	ctx, stop := hangupContext(ctx)
	defer stop()
	return tunnelsEditAt(ctx, paths.CatalogDir, project, defaultMiseEditDeps())
}

func tunnelsEditAt(ctx context.Context, catalogDir, project string, deps miseEditDeps) (ProjectFileEditResult, error) {
	id, rel, status, err := projectFileEditAt(ctx, catalogDir, project, projectFileEdit{
		path: catalog.ProjectTunnelsPath, code: "tunnels", template: tunnelsTemplate,
	}, deps)
	if err != nil {
		return ProjectFileEditResult{}, err
	}
	return ProjectFileEditResult{Project: id.String(), Path: rel, Status: status}, nil
}

// servicesTemplate y tunnelsTemplate son el contenido inicial de un archivo
// que no existe: solo comentarios, así que guardarlo sin cambios no crea nada.
var servicesTemplate = strings.TrimLeft(`
# Servicios del proyecto (ADR-0049): un fragmento de compose. Cada workspace
# tiene los suyos, con sus propios datos, y los usa por su nombre: postgres:5432.
#
# ${YOBY_PASSWORD} es la contraseña que yoby genera para cada workspace. Está
# también en su entorno, y el mise.toml del proyecto puede usarla:
#   DATABASE_URL = "postgres://app:{{ env.YOBY_PASSWORD }}@postgres:5432/app"
#
# services:
#   postgres:
#     image: postgres:17
#     environment:
#       POSTGRES_USER: app
#       POSTGRES_PASSWORD: ${YOBY_PASSWORD}
#     volumes: ["pg:/var/lib/postgresql/data"]
#     healthcheck:
#       test: ["CMD-SHELL", "pg_isready -U app"]
#       interval: 2s
#       retries: 30
#     expose: ["5432"]              # para que yoby sepa qué puerto reenviar
#   oracle:
#     image: gvenzl/oracle-free:slim
#     x-yoby: {start: manual}       # solo con `+"`yoby service start`"+`
#
# volumes:
#   pg: {}
#
# No se admiten build ni carpetas montadas. Un archivo de texto va en configs,
# con content.
#
# Cuándo arranca uno se cambia también con `+"`yoby project service`"+`, o en el
# control del workspace (yoby control), sin este editor.
`, "\n")

const tunnelsTemplate = `# Túneles del proyecto (ADR-0050). Se abren con ` + "`yoby tunnel up`" + `, en un panel
# de la pestaña "túneles" del workspace.
#
# [tunnels.pedidos]
# via = "deploy@bastion.example.com"   # [usuario@]host[:puerto]
# to = "db.interna:5432"               # visto desde el bastión
# port = 15432                         # puerto en 127.0.0.1 del workspace
# production = true                    # pide confirmación y se señala en rojo
#
# Sin via, lleva directo: a un servicio del proyecto, o a un host que el
# workspace ya alcanza.
#
# [tunnels.pedidos-local]
# to = "postgres:5432"
# port = 15432
#
# Los que tienen el mismo port son alternativas: abrir uno cierra el otro, y la
# aplicación usa siempre 127.0.0.1:15432. Cambia adónde llega, y no su usuario
# ni su contraseña: esos son de la aplicación.
#
# [tunnels.panel]
# command = ["bash", "scripts/tunel.sh"]   # corre en el repositorio principal
# port = 18080
#
# Un command tiene que quedarse en primer plano y terminar cuando pierde la
# conexión: sin "ssh -f" ni "&". Con ssh, agrega -o ExitOnForwardFailure=yes y
# -o ServerAliveInterval=15. yoby lo vuelve a correr cada vez que termina.
# Un programa instalado con mise se corre así: ["mise", "exec", "--", "programa"].
#
# Uno solo se cambia también con ` + "`yoby project tunnel`" + `, o en el control del
# workspace (yoby control), sin este editor.
`
