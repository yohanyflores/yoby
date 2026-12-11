# ADR-0001: Propósito y alcance de yoby

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0017](./0017-lanes.md)
- **Fecha:** 2026-11-27

## Contexto

Cada vez que cambia el proyecto, el servidor o la tecnología, hay que volver a armar el entorno de trabajo: herramientas, configuración, atajos y aspecto. Las soluciones existentes (devcontainers, Codespaces, DevPod, Coder) homologan el entorno **del proyecto**, no la experiencia **del usuario**. La personalización se reduce a un repo de dotfiles con un script opaco que corre una sola vez, sin forma de verificar qué cambia al actualizar. Además, la mayoría gira alrededor de un IDE gráfico. Queremos trabajar *terminal-first*, con la misma experiencia en local y en remoto, y decidir nosotros cuándo cambia.

En una versión anterior se intentó respetar el `devcontainer.json` de cada repositorio y resultó inmanejable: cada repo imponía su propio entorno y la experiencia dejaba de ser homologable.

## Opciones Consideradas

1. **Adoptar Codespaces o DevPod como producto final** — Maduros y estándar / homologan el proyecto, no al usuario; personalización opaca y sin control al actualizar; pensados para IDEs.
2. **Dotfiles y gestor de herramientas directo en cada máquina** — Simple / no aísla, ensucia el host, no es reproducible entre servidores ni sirve para servidores compartidos.
3. **Plataforma propia que versiona la experiencia del usuario y la despliega en contenedores locales o remotos** — Control total de la experiencia y de sus actualizaciones / hay que construir y mantener la plataforma.

## Decisión

Elegimos la **opción 3**. Yoby es una plataforma de gestión de workspaces *terminal-first* que ofrece una experiencia de trabajo homologada, aislada, persistente y reproducible, en local o en un servidor remoto. **Cambia el proyecto, el servidor o la tecnología; no cambia tu forma de trabajar.**

### Principios

1. **Homologa al usuario, no solo al proyecto.** La experiencia es un artefacto versionado: una imagen base y la configuración de terminal del host personal que la acompaña.
2. **El usuario decide cuándo actualizar.** Ni la experiencia ni las herramientas cambian sin una acción explícita. Las herramientas de evolución rápida, como los agentes, se instalan desde su distribución oficial sin esperar a otros catálogos, y su actualización es una acción explícita y rápida. Su autoactualización nativa se desactiva por defecto cuando la herramienta lo permite, y el usuario puede reactivarla en su perfil.
3. **Personalización natural y verificable.** Cada cosa tiene un solo dueño. La experiencia fija qué herramientas trae y en qué versión. El proyecto define sus herramientas, que el usuario actualiza cuando decide, y su identidad visual base, que heredan sus workspaces. El perfil, uno por usuario y común a todo yoby, guarda la configuración de las herramientas de la experiencia (plugins, temas, atajos) sin copiarla, además de las herramientas personales que el usuario quiere en todos sus workspaces. Si el usuario reemplaza la configuración completa de una herramienta, yoby lo hace visible, porque esa parte deja de recibir las mejoras de la experiencia. Al actualizar, yoby muestra qué cambia y con qué personalizaciones choca, antes de aplicar.
4. **Terminal-first.** La terminal es el entorno de trabajo; yoby no se integra con IDEs gráficos.
5. **La interacción es parte de la experiencia.** Portapapeles, archivos, puertos y credenciales deben comportarse igual en local y en remoto.
6. **Independiente de la máquina.** Las definiciones viven en un catálogo versionado en git. Los secretos nunca van al catálogo, y el estado de los workspaces se consulta en los targets, no se guarda.

### Alcance de la v0.1

- Launcher de terminal (CLI/TUI) para host personal Linux, con kitty o ghostty. El núcleo no se acopla a una distribución ni a un escritorio concretos; la integración de escritorio inicial puede ser específica de Wayland.
- Definir proyectos de uno o más repos en el catálogo y registrar targets: el local, y remotos por SSH con IP y credenciales provistas por el usuario.
- Crear workspaces, con varios por proyecto incluso en el mismo target (por ejemplo, uno por rama), y abrir en ellos una terminal con sesión persistente.
- Interacción básica igual en local y remoto: portapapeles de texto, envío y recepción de archivos e imágenes (incluido desde el portapapeles), y port forwarding hacia aplicaciones del workspace que escuchan en todas las interfaces.
- Perfiles de identidad: varias cuentas por agente (por ejemplo, de cliente y personales). El proyecto declara las identidades que puede usar, el workspace elige cuál usar, y cada workspace solo accede a las identidades permitidas. El login y la renovación de tokens los hace siempre la herramienta oficial.
- Servicios auxiliares locales del workspace (bases de datos como postgres, almacenamiento, etc.), declarados como fragmento compose. Sus datos persisten fuera del contenedor de experiencia y sobreviven a recrearlo. Yoby usa compose y no modela esos servicios por su cuenta.
- Túneles de salida hacia servicios privados (por ejemplo, bases de datos tras un bastión), declarados como presets en el proyecto y operables al vuelo desde yoby, con reconexión automática. La credencial del bastión la elige el usuario: agent forwarding o una llave dedicada en el target.
- Experiencia opinada por defecto, más un perfil de usuario que la ajusta o la reemplaza por partes.
- Actualización controlada de la experiencia y de las herramientas.

### Fuera de alcance (permanente)

- Integración con IDEs gráficos.
- Respetar el `devcontainer.json` o la configuración de mise que traigan los repositorios. Yoby define el entorno con su propio formato. *(Esto no excluye usar herramientas como el CLI de devcontainer internamente; esa decisión corresponde al ADR de arquitectura base.)*

### Fuera de alcance en la v0.1

- **Hosts Windows.**
- **Aprovisionar servidores:** en la v0.1 el target remoto ya existe y el usuario aporta su IP y credenciales.
- **Interacción avanzada:** forwarding hacia aplicaciones que solo escuchan en `127.0.0.1` dentro del contenedor e imágenes en el portapapeles por protocolo de terminal (OSC 5522).

### Restricciones de diseño (no resolver en la v0.1, pero no impedir)

- **Servidores compartidos** entre varios usuarios de yoby, cada uno con sus propios workspaces. El launcher siempre es de un solo usuario.
- **Kubernetes** como otro tipo de target.
- **macOS como host personal.** Lo que depende del sistema operativo (portapapeles, apertura de la terminal, atajos e integración de escritorio) va detrás de adaptadores.
- **Ejecutar Docker desde dentro del workspace** (por ejemplo, para construir imágenes o levantar el compose de un repo).
- **Orquestación de agentes:** ejecutar y supervisar varios agentes de código dentro de un mismo workspace, cada uno en su propio git worktree de los repositorios del workspace. Los worktrees se crean con rutas relativas y dentro de carpetas montadas, para que funcionen igual desde el target y desde el contenedor. Es una fase posterior, y el diseño no debe impedirla.

## Consecuencias

- **Positivas:** Una sola experiencia en cualquier proyecto y target. Las actualizaciones son predecibles y se pueden revisar antes de aplicarlas. Una máquina nueva queda lista clonando el catálogo.
- **Negativas / Trade-offs:** Hay que mantener la imagen de experiencia y su compatibilidad con la configuración de terminal del host personal. El host personal necesita kitty o ghostty, y los targets necesitan Docker. Cuando un repo declara sus herramientas, el proyecto tiene que declararlas por su cuenta.
