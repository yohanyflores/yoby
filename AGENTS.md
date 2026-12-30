# AGENTS.md — Reglas del Proyecto `yoby`

Este archivo define las reglas operativas para cualquier agente de código que trabaje en este repositorio.

## 1. Resumen y Comandos Base

- **Proyecto:** `yoby`, plataforma de gestión de workspaces *terminal-first* con una experiencia homologada en local y en remoto. Propósito, principios y alcance: [`docs/adr/0001-proposito-y-alcance.md`](docs/adr/0001-proposito-y-alcance.md). Lenguaje y runtime (Go + Bubble Tea, binario estático único): [`docs/adr/0002-lenguaje-y-runtime-del-launcher.md`](docs/adr/0002-lenguaje-y-runtime-del-launcher.md). Arquitectura base y motor de ejecución (SSH en el target, contenedor desechable con zellij; el motor lo reemplaza el ADR-0013): [`docs/adr/0003-arquitectura-base-y-motor-de-ejecucion.md`](docs/adr/0003-arquitectura-base-y-motor-de-ejecucion.md). Persistencia y montaje: [`docs/adr/0004-persistencia-y-montaje.md`](docs/adr/0004-persistencia-y-montaje.md). Capas dentro del contenedor (mise): [`docs/adr/0005-mise-como-motor-de-capas.md`](docs/adr/0005-mise-como-motor-de-capas.md). Interacción entre host y workspace (portapapeles, archivos, forwarding, túneles, agente SSH): [`docs/adr/0006-interaccion-entre-host-y-workspace.md`](docs/adr/0006-interaccion-entre-host-y-workspace.md). Formato del catálogo (TOML, un archivo por entidad, git): [`docs/adr/0007-formato-del-catalogo.md`](docs/adr/0007-formato-del-catalogo.md). Clonado de repositorios (en el target, con el agente del perfil): [`docs/adr/0008-clonado-de-repositorios.md`](docs/adr/0008-clonado-de-repositorios.md). Organización del código y dependencias base (slices, núcleo que produce planes, adaptadores en `internal/sys`; cobra, go-toml/v2, testscript): [`docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md`](docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md). Un target es una máquina (`this_target` en `local.toml`): [`docs/adr/0010-un-target-es-una-maquina.md`](docs/adr/0010-un-target-es-una-maquina.md). Configuración SSH generada al actuar en nombre de un perfil: [`docs/adr/0011-configuracion-ssh-generada-por-perfil.md`](docs/adr/0011-configuracion-ssh-generada-por-perfil.md). Runtime del target fijado por yoby (reemplazado por el ADR-0013): [`docs/adr/0012-runtime-del-target.md`](docs/adr/0012-runtime-del-target.md). Motor con Docker Compose: [`docs/adr/0013-motor-con-docker-compose.md`](docs/adr/0013-motor-con-docker-compose.md). Aplicación de las capas de mise: [`docs/adr/0014-aplicacion-de-las-capas-de-mise.md`](docs/adr/0014-aplicacion-de-las-capas-de-mise.md). Agentes de código en el target: [`docs/adr/0015-agentes-de-codigo-en-el-target.md`](docs/adr/0015-agentes-de-codigo-en-el-target.md). Publicación, herramientas y dotfiles de la experiencia: [`docs/adr/0016-publicacion-y-dotfiles-de-la-experiencia.md`](docs/adr/0016-publicacion-y-dotfiles-de-la-experiencia.md). Lanes dentro de un workspace (worktrees relativos y sesiones aisladas): [`docs/adr/0017-lanes.md`](docs/adr/0017-lanes.md). Experiencia de cada workspace y su actualización: [`docs/adr/0018-experiencia-de-cada-workspace.md`](docs/adr/0018-experiencia-de-cada-workspace.md). Importación de herramientas y tareas de mise al catálogo: [`docs/adr/0019-importacion-mise-al-catalogo.md`](docs/adr/0019-importacion-mise-al-catalogo.md). Integración de lanes en la copia principal (base registrada, destino virtual, marca `Yoby-Lane` y avance verificado): [`docs/adr/0020-integracion-de-lanes.md`](docs/adr/0020-integracion-de-lanes.md). Git del workspace en un contenedor desechable (relevo sin red sobre los repos expuestos y clonado privado): [`docs/adr/0021-git-del-workspace-en-un-contenedor-desechable.md`](docs/adr/0021-git-del-workspace-en-un-contenedor-desechable.md). Carpetas que el contenedor puede escribir (agente SSH fuera del perfil y en solo lectura, sin montajes anidados): [`docs/adr/0022-carpetas-que-el-contenedor-puede-escribir.md`](docs/adr/0022-carpetas-que-el-contenedor-puede-escribir.md). Modelo de uso y concurrencia (una cuenta del sistema = una persona y su catálogo, uno o varios hosts, comandos a mano): [`docs/adr/0024-modelo-de-uso-y-concurrencia.md`](docs/adr/0024-modelo-de-uso-y-concurrencia.md).
- **Idioma:** Documentación, ADRs, propuestas, diseños y especificaciones en **Español** *(manteniendo en inglés únicamente los encabezados estructurales de OpenSpec —`## Purpose`, `## Requirements`, `### Requirement:`, `#### Scenario:`, `## ADDED/MODIFIED/REMOVED/RENAMED Requirements`— y las palabras clave `SHALL`/`MUST`)*.
- **Diagramas:** siempre como **código de diagrama**, en un bloque etiquetado con su lenguaje y listo para copiar y renderizar. Está prohibido el **arte ASCII**: cajas y flechas dibujadas con caracteres para leerse tal cual.
  - **En respuestas al usuario:** elegir el lenguaje que mejor exprese el caso, entre Mermaid, D2, PlantUML, Structurizr DSL, Graphviz (DOT), Pikchr y nomnoml.
  - **Link de Kroki:** cada diagrama en una respuesta al usuario va acompañado, debajo del bloque, de un link de Kroki en SVG generado con el skill [`kroki-link`](.agents/skills/kroki-link/SKILL.md).
  - **En documentos del repositorio:** Mermaid por defecto, porque se renderiza sin herramientas extra en GitHub, GitLab y los IDEs. Usar otro lenguaje solo si es claramente mejor para ese diagrama.
  - Si ningún lenguaje de diagramas alcanza (por ejemplo, mockups de terminal o UI), usar **SVG** o **HTML autocontenido**.
- **Comandos del proyecto** *(Go)*:
  - Build: `CGO_ENABLED=0 go build ./...`
  - Test: `go test ./...`
  - Lint / Typecheck: `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (no debe listar archivos; revisa los archivos rastreados y los nuevos, no los ignorados) y `go vet ./...`

## 2. Mapa de Fuentes de Verdad

| Ruta | Rol | Mutabilidad |
| :--- | :--- | :--- |
| `openspec/specs/` | **Qué hace el sistema hoy** (*Living Specs* por capacidad). | Se actualiza al sincronizar/archivar cambios. |
| `openspec/changes/` | **Trabajo activo** (`proposal.md`, `design.md`, `specs/`, `tasks.md`) e historial en `archive/`. | Efímero mientras está activo; inmutable en `archive/`. |
| `docs/ARCHITECTURE.md` | **Mapa global del sistema** (módulos, fronteras y flujos; máx. 1–2 páginas). | Vivo; se revisa antes de archivar cada cambio. |
| `docs/ESTILO-TUI.md` | **Guía de estilo de la TUI** (colores, filas, grupos, ventanas y teclas). | Viva; un patrón nuevo se agrega ahí antes de usarlo. |
| `docs/ROADMAP.md` | **Backlog:** hitos, orden, estado y fases futuras. | Vivo; se actualiza al archivar cada cambio. |
| `docs/exploraciones/` | **Lluvias de ideas y pruebas desechables** sobre un tema (texto, capturas y código en un módulo aparte). No deciden nada. | Libre; lo que se decide pasa a un ADR, al ROADMAP o a un cambio. |
| `docs/adr/NNNN-*.md` | **Decisiones duraderas de arquitectura** y sus *trade-offs*. | Editable mientras no exista implementación, es decir, hasta que se archive el primer cambio de OpenSpec con código. Desde entonces es inmutable: para cambiar una decisión se crea un ADR nuevo, y en el anterior solo se edita `Estado` → `Reemplazado por ADR-XXXX`, o `Reemplazado en parte por ADR-XXXX` si el nuevo cambia solo una parte y el resto sigue vigente. |

## 3. Flujo de Trabajo y Reglas Innegociables

### 3.1 Criterio de Fast-Track vs. OpenSpec (`changes/`)
- **Pasa por `openspec/changes/`:** Todo trabajo que agregue, modifique o elimine algún requisito en `openspec/specs/`. Cualquier capacidad o comportamiento nuevo que aún no exista en `openspec/specs/` cuenta como requisito `ADDED` y debe pasar por `changes/`.
- **Fast-Track directo (sin abrir `changes/`):** Trabajo que **no altera ningún requisito** de `openspec/specs/` (bugfix que restaura un comportamiento ya especificado, refactor interno, optimización, mantenimiento de CI/tooling o corrección documental). Va con commit directo; si toca código ejecutable, incluye un test que cubra el cambio (en un bugfix, un test que falla antes del fix).

### 3.2 Frontera `ADR` vs. `design.md` (cero duplicación)
- **`design.md` es opcional.** Crearlo solo si hay complejidad real: varias alternativas viables, migración de datos, un cambio que cruza módulos o un riesgo que deba explicarse. Si no, se omite.
- **Va en `openspec/changes/<cambio>/design.md`:** Decisiones tácticas que **dejan de importar cuando se archiva el cambio** (orden de implementación, pasos de migración puntual, alternativas locales descartadas durante la tarea).
- **Va en `docs/adr/NNNN-<slug>.md`:** Decisiones que **siguen vigentes después de archivar** (elección de librerías/stack, forma o esquema de datos, autenticación/autorización, contratos entre módulos, invariantes transversales). Usar `docs/adr/0000-plantilla.md`; en este caso, `design.md` **solo enlaza el ADR** sin repetir su contenido.

### 3.3 Trazabilidad de Tests en `tasks.md`
- Todo `tasks.md` de un cambio con código ejecutable debe incluir ítems explícitos con rutas reales de archivo en el formato exacto:
  - `- [ ] Tests: ruta/real/al/archivo.test.ext`
- No marcar `[x]` hasta que el archivo exista en esa ruta y las pruebas pasen.

### 3.4 Gate de `docs/ARCHITECTURE.md` antes de archivar
- Antes de archivar cualquier cambio (`openspec archive` / `/openspec-archive-change`), responder explícitamente:
  > *¿Este cambio altera módulos, límites o flujos del sistema?*
- Si la respuesta es **sí**, actualizar `docs/ARCHITECTURE.md` antes de archivar. Mantenerlo siempre entre 1 y 2 páginas como mapa estructural, nunca como tutorial.

### 3.5 Reglas de código (aplican también en fast-track)
- **Procesos externos:** usar los binarios del sistema (`ssh`, `scp`, `docker`, `docker compose`, `git`) mediante `os/exec`. Prohibido usar el SDK de Docker, `golang.org/x/crypto/ssh` o reimplementar sus protocolos ([ADR-0002](docs/adr/0002-lenguaje-y-runtime-del-launcher.md)).
- **`os/exec` solo en `internal/sys/*`:** en código de producción (archivos que no son `_test.go`), ningún otro paquete importa directamente `os/exec` ([ADR-0009](docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)).
- **Planes:** el núcleo de cada slice es puro y devuelve un plan como datos; el borde de la slice solo lee y observa. **Solo `internal/commands` importa los ejecutores del plan y lo aplica** ([ADR-0009](docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)).
- **Entradas externas** (catálogo, `local.toml`, flags, salidas de binarios): se convierten una sola vez, en el borde, a tipos de dominio válidos por construcción (*parse, don't validate*).
- **TUI:** llama, en el mismo proceso, a la misma capa de comandos que usa el CLI y consume el mismo resultado estructurado que serializa `--json`. Nunca llama a paquetes internos directamente ni tiene lógica propia ([ADR-0002](docs/adr/0002-lenguaje-y-runtime-del-launcher.md)).
- **Estilo de la TUI:** antes de dibujar o cambiar una pantalla, leer [`docs/ESTILO-TUI.md`](docs/ESTILO-TUI.md) y reutilizar sus patrones; uno nuevo se agrega ahí primero, como regla general.
- **Conexiones SSH de larga vida** (agente reenviado, port forwards): siempre en una conexión propia con `ControlPath=none` ([ADR-0006](docs/adr/0006-interaccion-entre-host-y-workspace.md)).
- Antes de un cambio que cruce componentes, leer los invariantes de [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) §4.

### 3.6 Continuidad entre agentes
Una sesión puede cortarse de golpe (tokens, cuota, caída) o el usuario puede cambiar de agente a mitad de una tarea. El estado del trabajo en curso **no** puede vivir solo en la sesión ni en la memoria privada de una herramienta. Se sigue el skill [`handoff`](.agents/skills/handoff/SKILL.md).
- **Dónde:** `openspec/changes/<cambio>/handoff.md`, dentro del cambio activo; se archiva con él. **El agente que planifica el cambio lo crea.** Un fast-track que se corta a la mitad usa un `HANDOFF.md` temporal en la raíz, que se borra al terminar.
- **En cada subpaso** se actualiza el handoff **en disco** (estado y próximo paso), y cada hallazgo se anota en el momento en que aparece.
- **Al retomar** (el mismo agente u otro): leer este archivo, el `handoff.md` y el `tasks.md`; revisar `git status` y `git diff`; **correr los tests**; seguir desde "Próximo paso". Nunca rehacer una tarea marcada `[x]` sin leer antes por qué está así.
- **Roles:** los pasos se asignan **por rol** (planificador, implementador, revisor), nunca por herramienta ni modelo; el handoff registra qué agente asignó el usuario a cada rol. Si un paso no es de tu rol, o requiere un humano que no está, déjalo constar y detente.
- **Commits:** en la rama de un cambio, un commit al cerrar la planificación, commits simples cada vez que una tarea o un bloque queda en verde y uno final después de archivar. **En la rama base, el agente no commitea**: deja los cambios para que el usuario los revise, y como ahí todo el cambio está sin commitear, nunca descarta en bloque (`restore`, `clean`, `stash`). Descartar trabajo commiteado requiere confirmación explícita del usuario.
- **Al archivar:** los hallazgos durables se promueven: trampas transversales a §4 de este archivo; trampas de un módulo, a un test que las reproduzca; decisiones, a un ADR; estructura, a `docs/ARCHITECTURE.md`.

### 3.7 Dónde se trabaja un cambio
- **Lo decide el usuario en cada cambio:** en la rama base o en un worktree propio, `../<repo>.worktrees/<cambio>`, en la rama `change/<cambio>`. OpenSpec y el handoff funcionan igual en los dos casos.
- **El ciclo del worktree va por fuera de OpenSpec**, con el skill [`worktree`](.agents/skills/worktree/SKILL.md): `new` desde la copia principal; el usuario abre la sesión del agente dentro del worktree para todo el ciclo (proponer, implementar, revisar, archivar); commit final en el worktree; `close` desde la copia principal, que comprueba que todo esté limpio, integra con un solo commit (*squash*) y quita el worktree y la rama.
- **`close` commitea en la rama base:** lo corre el usuario o un agente con su autorización. Ningún agente cambia la rama de la copia principal.

### 3.8 Modelo de uso y concurrencia
yoby es personal: una cuenta del sistema es una persona y su catálogo, que la usa desde uno o varios hosts, con comandos lanzados a mano ([ADR-0024](docs/adr/0024-modelo-de-uso-y-concurrencia.md)). Al planificar y al revisar, la concurrencia cubierta es solo esta:
- un comando que se corta o falla, que queda recuperable con un comando;
- dos comandos sobre el mismo workspace, desde cualquier host, donde el segundo falla con `workspace.busy`;
- lo compartido de una raíz que ya tiene candado, y el agente del perfil.

Las fuentes se consideran de a una: un caso que exige combinarlas en un instante preciso (un corte justo mientras otro comando actúa sobre el mismo workspace) queda fuera. Las demás carreras, las rutas rebuscadas y las cuentas compartidas también quedan fuera: basta con no corromper en silencio. Un hallazgo fuera de esto no es alto ni medio, y no justifica un mecanismo nuevo.

## 4. Trampas conocidas

Solo trampas **transversales** de entorno y herramientas, con un tope de unas 20 líneas, porque este archivo se carga en cada turno. Las trampas propias de un módulo no van aquí: se protegen con un test que las reproduce. Antes de "arreglar" algo relacionado, leer esto.

- **`openspec` no está en el PATH** de las shells no interactivas: está instalado con mise. Usar `mise exec -- openspec …`.
- **`pkill -f <patrón>` puede matar la propia shell** si el patrón aparece en su línea de comandos. Usar el truco del corchete: `pkill -f '[a]gent-1.sock'`.
- **zsh no separa en palabras una variable** (`$SSH` con espacios no se expande como varios argumentos), y en `"$X:ro"` aplica el modificador `:r` a `$X`. Usar arrays o un script de bash, y `${X}`.
- **`docker exec` sin `-i` no pasa la entrada estándar** al contenedor, y **cortar el cliente** (una señal, la terminal cerrada, SSH caído) **no termina el proceso de adentro**: queda vivo con su pty.
- **SSH con una conexión maestra viva** (`ControlMaster`): un `-R` o `-L` pasa por la maestra **aunque se use `ControlMaster=no`**, y muere con ella. Para reenvíos de larga vida, `ControlPath=none`.
- **Las rutas de sockets Unix tienen como máximo 108 bytes** (`ControlPath`, sockets del agente). Una ruta larga falla con "path too long".
- **sshd no borra los sockets viejos** de `ssh -R`; hay que limpiarlos.
- **Un bind mount crea como root los directorios padres que falten.** La imagen y yoby deben crearlos antes, con el usuario correcto. Y `useradd -m` deja el home en `0700`: un contenedor con otro UID no lo atraviesa.
- **Un symlink con ruta absoluta fuera de la carpeta montada da ENOENT** dentro del contenedor; usar symlinks relativos dentro de la misma carpeta.
- **Compose interpola `$` y carga el `.env`** de la carpeta del proyecto: la configuración generada escapa cada `$` como `$$` y se pasa un `--env-file` propio y vacío ([ADR-0013](docs/adr/0013-motor-con-docker-compose.md)).
- **`docker exec` funciona con el *healthcheck* en `starting`**, y `compose up --no-recreate` no recrea aunque cambie la imagen: "listo" y "desactualizado" los decide yoby. Los tests que consultan o mueven la etiqueta `:dev` del mismo daemon comparten `/tmp/yoby-integration-dev.lock` hasta restaurar la etiqueta.
- **En `find`, el operador `,` tiene menos precedencia que `-o`**: después de `-prune -o`, agrupar las ramas con `\( … \)`, o se evalúan también sobre lo podado.
- **Los mensajes del cliente de Docker cambian entre versiones** (el 29 dice `failed to connect to the docker API …`): clasificar por la forma de la primera línea, no por subcadenas, y ante un error ambiguo preguntarle al daemon con `docker info` y un plazo propio.
- **docker-in-docker en el devcontainer, con un kernel solo nftables**, no arranca con `iptables-legacy`: `update-alternatives --set iptables /usr/sbin/iptables-nft` (y lo mismo para `ip6tables`).
- **zellij:** `action write-chars` necesita un cliente conectado a la sesión, y con un `config.kdl` incompleto abre su asistente de configuración, que captura el texto. Cada instancia de sesión de lane usa su propio `ZELLIJ_SOCKET_DIR` corto (<=108 bytes) y `attach --index 0` sin `--create` para no resucitar sesiones terminadas ni colisionar por prefijo ([ADR-0017](docs/adr/0017-lanes.md)). `action paste` sin `--pane-id` puede no llegar al panel si el cliente se conectó con `docker exec` desde el host: usar el panel con foco que da `list-clients`.
- **Git (`extensions.relativeWorktrees`):** crear un worktree con `--relative-paths` activa la extensión en el repo y esta persiste aunque se retiren todos los worktrees (Git < 2.48 rechaza el repo); además `git worktree remove` borra archivos ignorados incluso sin `--force` ([ADR-0017](docs/adr/0017-lanes.md)). Y Git termina con 0 y sin aviso cuando omite ramas o worktrees de una carpeta que no puede leer (`.git/refs/heads/x/`, `.git/worktrees/`): para dar un repo por limpio hay que recorrerlos aparte ([ADR-0033](docs/adr/0033-apagar-y-borrar-workspaces.md)).
- **mise (dotfiles y lockfile):** `install --locked` falla si una herramienta no tiene entrada en el lockfile; `copy` o `template` combinados con `merge` sobre el mismo archivo nunca se estabilizan; una edición (`block`, `line`, `merge`) y un reemplazo completo del mismo archivo hacen fallar `dot apply`; dos `merge = true` sobre la misma clave dan error; `merge = "missing"` deja defaults viejos si `~` persiste; y `dot apply` sin `--yes --force` no sobrescribe un dotfile ya copiado ni un archivo de la imagen ([ADR-0005](docs/adr/0005-mise-como-motor-de-capas.md)).
- **mise (repositorios e instalaciones):** `ignored_config_paths` en `/etc/mise/config.toml` no tiene efecto: se usa `MISE_IGNORED_CONFIG_PATHS`, con rutas separadas por `:`, y las tareas de archivo de un repo (`mise-tasks/`) se ignoran aparte, con `MISE_TASK_DISABLE_PATHS`. `mise run` confía en la carpeta actual sin preguntar. Por defecto mise instala lo que falta y reescribe el lockfile (`mise exec`, tareas). Sus candados viven en la caché de cada contenedor, así que dos instalaciones sobre un `~/.local/share/mise` compartido necesitan un `flock` ([ADR-0014](docs/adr/0014-aplicacion-de-las-capas-de-mise.md)).
- **`kitty <cmd>` y `kitty +kitten <cmd>` abren una ventana nueva** en el escritorio del usuario. La ayuda de launch se lee con `kitty @ launch --help`. Un `launch --type=background` (lo que corre un atajo) no recibe `KITTY_LISTEN_ON` ni `KITTY_PID`: el socket de su ventana sale de su PPID ([ADR-0045](docs/adr/0045-control-del-workspace.md)). En este host, `kitty` y `ghostty` viven en `/usr/bin` junto a `docker`/`git`/`tar`: todo test que pueda lanzar terminales usa un `PATH` aislado con guarda (nunca antepuesto).
- **`/dev/null` tiene `os.ModeCharDevice` en Linux** y los hijos de `go test` heredan `/dev/tty`: detectar terminal con `ioctl(TCGETS)` y, sin terminal, lanzar `ssh-add`/`git` con `Setsid` y `SSH_ASKPASS_REQUIRE=never`.
- **`go test -overlay` toma rutas literales:** este repo se abre por más de una ruta (enlaces), así que las claves del overlay salen de `go list -f '{{.Dir}}' ./<paquete>`; con otra ruta, la mutación no se aplica y el test pasa sin probar nada. `TestE2E` recompila yoby en un `go build` hijo: el overlay también va en `GOFLAGS`, con claves desde las dos rutas del repo.
- **OpenSSH resuelve `UserKnownHostsFile` por defecto y `~` en un config con `/etc/passwd`, no con `$HOME`**: los configs generados con `-F` deben escribir rutas absolutas entre comillas ([ADR-0011](docs/adr/0011-configuracion-ssh-generada-por-perfil.md)).
