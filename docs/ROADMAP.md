# Roadmap de `yoby`

> **Regla de mantenimiento:** este documento es el backlog vivo: qué hitos hay, en qué orden y en qué estado. No registra decisiones (eso es de los [ADRs](adr/)) ni el trabajo en curso (eso es de `openspec/changes/`). Se actualiza al archivar cada cambio.

## Hitos de la v0.1

Cada hito es una porción vertical que se puede usar, y se construye como un cambio de OpenSpec (`AGENTS.md` §3). Un solo cambio en curso a la vez.

```mermaid
flowchart LR
    H1["H1 · Núcleo CLI y catálogo"] --> H2a["H2a · Creación de workspaces"]
    H2a --> H2b["H2b · Open local"]
    H2b --> H2c["H2c · Motor con Docker Compose"]
    H2c --> H3a["H3a · Capas de mise"]
    H3a --> H3b["H3b · Imagen completa y GHCR"]
    H3b --> H3c["H3c · experience upgrade"]
    H3a --> H3d["H3d · Importación desde los repositorios"]
    H3d --> H3e["H3e · Carpetas que el contenedor puede escribir"]
    H2c --> H4["H4 · Target remoto"]
    H4 --> H5["H5 · Identidades y agente"]
    H4 --> PP["Perfil propio"]
    H2c --> H5
    H5 --> H6["H6 · Interacción"]
    H5 --> H7["H7 · Servicios y túneles"]
    H4 --> H7
    H3b --> L1["L1 · Lanes"]
    L1 --> L2["L2 · Integración de lanes"]
    L2 --> L2b["L2b · Publicación de lanes"]
    L2 --> H9["H9 · Git seguro en el target"]
    H3b --> L3["L3 · Estado de los agentes"]
    L1 --> L3
    H1 --> H8["H8 · TUI"]
    H6 --> H8
    L2 --> H8
    L3 --> H8
```

| Hito | Entrega | ADRs | Estado |
| :--- | :--- | :--- | :--- |
| **H1 · Núcleo CLI y catálogo** | Capa de comandos con `--json`, `yoby init`, validación del catálogo, `local.toml`, commits locales y test de fronteras | 0002, 0007, 0009 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-11-28-nucleo-cli-y-catalogo/)) |
| **H2a · Creación de workspaces** | Esquemas de targets/proyectos/`local.toml`, `target add`, `identity add`, `project create`, `workspace create` en la máquina actual, estructura de carpetas y clonado aislado por perfil | 0004, 0008, 0010, 0011 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-11-29-workspace-create/)) |
| **H2b · Open local** | Runtime fijado (Node y CLI de devcontainer), imagen de experiencia mínima construida localmente (`experience/build.sh`), `yoby open` (`--here`, `--recreate`) y `yoby attach` con kitty o ghostty y zellij | 0003, 0004, 0012 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-11-29-open-local/)) |
| **H2c · Motor con Docker Compose** | Sale el CLI de devcontainer: cada workspace es un proyecto de `docker compose` (aunque su único servicio sea el contenedor de la experiencia), el ajuste de UID pasa al *entrypoint* de la imagen (sin imágenes derivadas `-uid`), se elimina el runtime de Node y yoby avisa cuando un contenedor está desactualizado | 0003, 0004, 0013 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-02-motor-docker/)) |
| **H3a · Capas de mise** | mise en la imagen, capas del perfil, del proyecto y del workspace aplicadas en cada `open`, validación del perfil y lockfiles (`project lock`, `profile lock`) | 0005, 0014 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-03-capas-mise/)) |
| **H3b · Imagen completa y GHCR** | Imagen completa de la experiencia (herramientas, agentes y dotfiles por defecto) y publicación en GHCR | 0005, 0015, 0016 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-04-experiencia-completa/)) |
| **H3c · `experience upgrade`** | Actualizar la experiencia con un diff de lo que cambia | 0005, [0018](adr/0018-experiencia-de-cada-workspace.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-05-experience-upgrade/)) |
| **H3d · Importación desde los repositorios** | Copiar versiones y tareas del `mise.toml` de un repositorio al proyecto del catálogo, con aviso cuando se desincronizan, sin copiar `[env]` con `MISE_*` | 0014, [0019](adr/0019-importacion-mise-al-catalogo.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-09-mise-repo-import/)) |
| **H3e · Carpetas que el contenedor puede escribir** | El agente SSH del perfil sale de la carpeta del perfil a `user/ssh-agents/<perfil>/` y se monta en solo lectura; ningún montaje queda dentro de otro con escritura, ni yoby escribe por ruta dentro de ellos, y `open` y `lane open` rechazan los contenedores con montajes anidados hasta un `open --recreate`. Se preveía anclar también la preparación de `open`, el clonado, `.yoby/` y `experience upgrade`/`rollback`, y la entrega a Compose: quedaron fuera porque escriben donde el contenedor no llega, así que anclarlas no le quita ningún poder | [0022](adr/0022-carpetas-que-el-contenedor-puede-escribir.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-17-agente-ssh-fuera-del-perfil/)) |
| **H4 · Target remoto** | yoby en el target remoto: copia del binario del host como servidor por SSH, para `workspace create`, `open`, `attach`, `agent`, `experience` e `import-mise` (lanes, solo locales). Un target remoto solo necesita SSH, Docker con compose y git, con el mismo sistema y arquitectura que el host | 0003, 0004, 0010, 0013, [0023](adr/0023-yoby-en-el-target-remoto.md), [0024](adr/0024-modelo-de-uso-y-concurrencia.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-19-target-remoto/)) |
| **Perfil propio** | Segundo paso del MVP: la configuración de zellij del perfil (archivo plano o plantilla de mise) crea y conecta las sesiones del workspace, en local y en remoto, y las de las lanes; su `default_shell` elige la shell (fish queda en el `PATH` del sistema). La imagen agrega `en_US.UTF-8` y las previsualizaciones de yazi (`chafa`, `ffmpeg`, `7z`, `pdftoppm`), y se publica `experience-v2` | 0005, [0025](adr/0025-configuracion-de-zellij-del-perfil.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-19-perfil-propio/)) |
| **Entorno propio** | Tercer paso del MVP: carpetas del home persistentes declaradas en `profile/yoby.toml` (`[persist]`, de nivel `user` o `workspace`, bajo `~/.config`, `~/.local/share`, `~/.local/state` y `~/.cache`), identidad de git del workspace desde `[git]` del perfil de identidad o, si no lo tiene, la global del host, y el compilador de C en la imagen. Se publica `experience-v3` | 0004, [0026](adr/0026-carpetas-del-home-persistentes.md), [0027](adr/0027-identidad-de-git-del-workspace.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-20-entorno-propio/)) |
| **Clientes de plataformas** | `gh`, `gh-dash` y `glab` salen de la imagen: el perfil los declara en su capa de mise, con la versión fijada en su lockfile y actualizada con `yoby profile lock`. `[persist]` suma el nivel `identity`: una sesión por perfil de identidad y por target, que sobrevive a recrear. Se publica `experience-v5`. Validado en vivo con `gh` y `twg`, en local y en remoto | [0032](adr/0032-clientes-de-plataformas-y-sesion-por-identidad.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-21-clientes-de-plataformas/)) |
| **Editor del workspace** | La tecla `e` del modo scroll de zellij y `git commit` abren el editor del workspace (`VISUAL` o `EDITOR` de las capas de mise, o `nvim`), con el comando `yoby-editor` de la imagen. Se publica `experience-v6`. Validado en vivo | [0034](adr/0034-editor-por-defecto-de-la-experiencia.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-22-editor-del-workspace/)) |
| **Apagar y borrar workspaces** | `workspace list` (también en remoto; un target que no responde no lo hace fallar), `workspace stop` y `workspace delete`, que borra el contenedor, la red, la carpeta y la ficha del catálogo. Antes revisa los repositorios y pide un sí o no, o el nombre del workspace si se perdería trabajo. Validado en vivo, en local y en remoto | [0033](adr/0033-apagar-y-borrar-workspaces.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-22-apagar-y-borrar-workspaces/)) |
| **H5 · Identidades y agente** | El agente SSH del perfil llega al workspace mientras haya una ventana, en local y en remoto (una conexión por ventana, que se reabre tras un corte), y el contenedor recibe las claves de los servidores Git del proyecto. Validado en vivo contra GitHub, en local y en un servidor. El modo `memory` queda fuera: no hace falta para `git push` | 0006, 0008, [0035](adr/0035-agente-ssh-en-el-workspace.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-22-agente-ssh-en-el-workspace/)) |
| **Cuentas de los agentes** | `yoby agent account save`, `use`, `use --new` y `list`: varias cuentas de Claude y de Codex por perfil y target, y el cambio reemplaza solo la credencial, así que la conversación sigue con la otra cuenta. En Codex se retoma por ID o por nombre, porque su lista separa las conversaciones por cuenta. Validado en vivo con cuentas reales en un servidor. Borrar una cuenta guardada (`remove`) queda para después | 0015, [0036](adr/0036-cuentas-de-los-agentes.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-22-cuentas-de-agentes/)) |
| **Labels e ícono de los proyectos** | Primer paso hacia el manager de la TUI: un proyecto declara `labels` (por ejemplo, un cliente) e `icon`, que heredan sus workspaces. `yoby project list` y `project edit`, `--label` e `--icon` en `project create`, y `workspace list --label`, que no consulta ni nombra lo que el filtro deja fuera. El ícono se guarda como estilo y semilla de DiceBear y todavía no se dibuja. Validado en vivo con el catálogo del usuario | 0007, [0037](adr/0037-labels-e-icono-de-los-proyectos.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-23-proyectos-labels-e-icono/)) |
| **Manager: día a día** | `yoby` sin argumentos, en una terminal, abre el manager: los workspaces encendidos y los últimos usados, con la vista previa y el ícono de cada proyecto (imagen en kitty y ghostty, bloques de color donde no se puede, también dentro de zellij); filtro por labels que se recuerda, búsqueda que abre con `⏎` o deja la lista reducida con `↑↓`, abrir con su progreso y apagar desde `espacio`, con teclado y mouse. Consulta los targets en segundo plano y sin preguntas: uno que no responde no frena a los demás, y para una passphrase cede la terminal. yoby recuerda en cada host la última apertura de cada workspace. Validado en vivo en kitty, ghostty y zellij, salvo la passphrase, que cubren los tests | [0038](adr/0038-manager-de-la-tui.md), [0039](adr/0039-dibujo-de-los-iconos.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-23-manager-dia-a-dia/)) |
| **Servidores e identidades** | `yoby target list|edit|delete` e `identity list|edit|delete`, con `--json` y `--label` que no nombra lo que el filtro deja fuera, `target edit --this-machine` para declarar un servidor existente como esta máquina, y `--git-name`/`--git-email` en `identity add`. El id no cambia, lo que está en uso no se borra y borrar toca solo el catálogo y el `local.toml` de este host, avisando lo que queda en cada máquina. Validado en vivo con el catálogo del usuario | 0007, 0010, [0040](adr/0040-editar-y-borrar-servidores-e-identidades.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-23-servidores-e-identidades/)) |
| **Ícono de la ventana e ir a ella** | El ícono del proyecto en la ventana de cada workspace, para reconocerla en la barra del escritorio: al abrir, un `.desktop` oculto con `StartupWMClass=dev.yoby.ws-<ws>` y el SVG del proyecto; al borrar el workspace, se quitan. Abrir un workspace que ya tiene ventana lleva a ella en vez de lanzar otra: en Hyprland, buscándola por su clase y su título (`hyprctl clients -j`) y enfocándola (`hyprctl dispatch`, en Lua desde 0.57); en otro escritorio, o si no se puede, abre una nueva. `--new-window` abre otra; en el manager, `⏎` va a la ventana o la abre, `o` abre otra y `▣` marca los que tienen ventana (también `window` en `workspace list`). kitty recibe la clase y el título en una sesión por su entrada, para que una pestaña desacoplada no pase por la del workspace; en ghostty eso no se puede y queda como límite conocido. Validado en vivo en Hyprland con kitty, ghostty y la barra DMS, salvo las lanes, en pausa. Publicarlo como acceso directo, después y como opción | 0037, 0039, [0041](adr/0041-ir-a-la-ventana-y-su-icono.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-23-icono-e-ir-a-la-ventana/)) |
| **Manager: la ficha del workspace** | `→` convierte la vista previa en la ficha del workspace, con pestañas: **cuentas** (usar otra con `⏎`, guardar una sesión con `s`, agregar otra con `+` esperando el inicio de sesión, y antes de aceptar en qué otros workspaces cambia; `c` lleva ahí desde la lista), **inbox** (borrar los de más de 7 días o todos, con confirmación y solo lo que se vio) y **ajustes** (dónde se abren las rutas y la carpeta de descargas, con un selector de carpetas al estilo de yazi, o volver a heredar). Con un filtro puesto no nombra lo que queda fuera. `agent account list` dice qué workspaces comparten las cuentas (`shared_with`). Validado en vivo, en local y en remoto, salvo guardar una sesión, que cubren los tests | 0038 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-24-ficha-del-workspace/)) |
| **Manager: crear y borrar** | `n` y `espacio` crean un proyecto (con URL o con una carpeta de este host, labels, identidades e ícono) o un workspace (proyecto, servidor, identidad, rama y nombre) en formularios que validan con los comandos antes de escribir; la creación corre en segundo plano, con su fila «creándose…», y al terminar abre la ventana. Una creación fallida muestra su error y `⏎` vuelve al formulario. Borrar revisa primero y pide el nombre si se perdería trabajo. Pantallas sin lista que ofrecen `n`, salir mientras se crea o se borra, pegado de la terminal en todas las entradas, y en los formularios `tab` para cambiar de campo, `↑↓` dentro de una lista y casillas `[ ]`/`[x]`. Validado en vivo, en local y en remoto, salvo una llave con passphrase, que cubren los tests | 0038 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-25-crear-y-borrar-workspaces/)) |
| **Manager: experiencia y acciones de a varios** | Tercera entrega del manager. Desde `espacio`, `X` apaga todos los encendidos a la vista, de a uno y sin frenar ante un fallo, y `U` revisa por servidor la experiencia de todos y aplica, con confirmación, solo lo que la revisión dio para actualizar; los dos dicen antes qué no pueden tocar, muestran un balance por workspace, reintentan lo no hecho con `r` y siguen con la ventana cerrada («ver el progreso» en el menú). La ficha suma la pestaña **experiencia**, segunda: la revisión de `experience upgrade` (de qué experiencia a cuál, cambios, choques con el perfil y el contenedor que se elimina), aplicarla y volver a la anterior con `experience rollback`. En el menú, la tecla de una acción distingue mayúsculas (`x` apaga uno, `X` todos). Con un filtro de labels, nada oculto se nombra. Validado en vivo | [0018](adr/0018-experiencia-de-cada-workspace.md), [0038](adr/0038-manager-de-la-tui.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-26-manager-experiencia-y-lotes/)) |
| **Manager: administrar servidores e identidades** | Cuarta entrega del manager, en parte. `tab` cambia entre el día a día y el modo **administrar**, con su panel de entidades (workspaces, servidores e identidades), su lista con búsqueda propia y su ficha. Servidores: estado sin conectarse, probar la conexión con `r` (`target check`: SSH, Docker, compose y git; `t` la repite con la terminal), crear y editar con sugerencias de los `Host` de la configuración SSH, y borrar solo si nada lo usa. Identidades: git, llaves (con `ctrl+f` para elegir el archivo) y proyectos que la usan; crear, editar y borrar con los avisos del resultado. Toda entrada de texto de la TUI tiene cursor, inicio/fin y supr. Con un filtro de labels, lo oculto se cuenta y no se nombra. Validado en vivo | [0038](adr/0038-manager-de-la-tui.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-27-manager-administrar-servidores-e-identidades/)) |
| **Ícono por workspace** | Cada workspace tiene su propio ícono, para distinguir en la barra del escritorio dos ventanas del mismo proyecto: por defecto, la familia del ícono del proyecto con el nombre del workspace como semilla, calculado sin escribirlo (los workspaces existentes lo toman sin cambiar su archivo). `workspace create --icon`, `workspace edit --icon|--no-icon` (con un candado local de la ficha compartido con `create` y `delete`) e `icon` en `workspace list --json`; la semilla deja de tener el límite de 64 caracteres. El manager muestra el ícono del workspace delante de su nombre y en la vista previa y la ficha, conserva el del proyecto junto a su nombre, y el formulario de workspace elige familia y semilla. El SVG de la ventana cambia de ruta con el ícono, porque la barra de DMS guarda la imagen según su ruta. Validado en vivo con DMS | 0037, [0042](adr/0042-icono-de-cada-workspace.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-26-icono-por-workspace/)) |
| **H6 · Interacción** | `send`/`receive`, `forward` y atajos de kitty y Hyprland validados en vivo | 0006, [0028](adr/0028-envio-y-recepcion-de-archivos.md), [0029](adr/0029-contenido-repetido-y-limpieza-de-inbox.md), [0030](adr/0030-reenvio-de-puertos.md), [0031](adr/0031-abrir-y-traer-rutas-del-workspace.md) | ✅ Completo: copia por OSC 52, `send`/`receive` y `ctrl+alt+v` en kitty, validados en vivo (cambio `portapapeles-e-imagenes`, archivado el 2026-12-20); `send` sin duplicados en `inbox/`, `inbox list`, `inbox clean` y `receive --clipboard` validados en vivo (cambio `mejoras-de-inbox`, archivado el 2026-12-20); `view`, `receive` de rutas señaladas (`--from-pane`, `--from-clipboard`, `--downloads`, `--open`), `workspace settings` y sus atajos de kitty, validados en vivo en kitty (cambio `abrir-y-traer-rutas`, archivado el 2026-12-21); `forward` con puente para `localhost`, `--list` y reconexión, validado en vivo en local y en remoto con `experience-v4` (cambio `puertos`, archivado el 2026-12-21). El atajo de Hyprland queda sin validar en vivo (ver las notas) |
| **H7 · Servicios y túneles** | Servicios del proyecto declarados en el compose del workspace (iniciarlos y detenerlos desde el control) y túneles con presets, supervisor y protección de producción | 0001, 0006 | Pendiente |
| **L1 · Lanes** | `lane open`, `lane list`, `lane close` y `attach --lane` desde el CLI: un worktree relativo por repo del workspace en `lanes/<nombre>/` (`/workspace/lanes`), una sesión de zellij aislada por lane (usando la configuración y el layout de zellij), apertura en la terminal configurada (ventana propia con clase del workspace y título de la lane) o `--here`, y compatibilidad de experiencia | [0017](adr/0017-lanes.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-11-lanes/)) |
| **L2 · Integración de lanes** | Base registrada al abrir cada lane, `lane diff` (resumen por repo y conflictos predichos sin tocar ningún checkout, con la lane abierta o cerrada), `lane apply` (un commit por repo sobre la rama actual de la lane principal, marcado con `Yoby-Lane`, con aviso o `--strict` si el destino avanzó y reintento tras un fallo parcial). El borrado de las ramas integradas (`lane close --prune`) queda fuera | [0017](adr/0017-lanes.md), [0020](adr/0020-integracion-de-lanes.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-13-lane-integration/)) |
| **H9 · Git seguro en el target** | Política para la configuración local de los repos, que el contenedor puede escribir y que hace que Git ejecute comandos en el target (filtros, *merge drivers*, `textconv`, `gpg.program`, `.git` o `commondir` redirigidos), aplicada a todo el Git que yoby corre sobre esos repos (L1, L2 y lo que siga). Comparar una lista de configuración permitida con correr Git en un contenedor desechable. Parte de la investigación y el spike de L2 (`f3c228a`) | [0021](adr/0021-git-del-workspace-en-un-contenedor-desechable.md) | ✅ Archivado ([cambio](../openspec/changes/archive/2026-12-17-git-en-contenedor/)): Git de las lanes en un contenedor desechable con un relevo, y clonado privado en `create`, `open` y `lane open`. Pruebas de lanes con Docker real, diferidas ([Lanes congeladas](#lanes-congeladas)) |
| **L2b · Publicación de lanes** | `lane push`: publicar una lane como rama propia en el remoto (modelo B), un push por repo cambiado contra su base registrada, sin abrir el PR | [0020](adr/0020-integracion-de-lanes.md) | Congelado (ver [Lanes congeladas](#lanes-congeladas)) |
| **L3 · Estado de los agentes** | Qué hace cada agente (trabajando, esperando, terminó) por hooks, y detección por procesos para los agentes sin hooks, sin importar quién los lanzó | [0017](adr/0017-lanes.md) | Congelado (ver [Lanes congeladas](#lanes-congeladas)) |
| **H8 · TUI** | Bubble Tea sobre la capa de comandos: labels e ícono de los proyectos y luego el manager, en cinco entregas (ver las notas); el día a día, la ficha del workspace, crear y borrar, la experiencia y las acciones de a varios, y administrar servidores e identidades están implementados. El tablero de lanes sobre `lane list --json` queda congelado con las lanes | 0002 | Pendiente |

### Lanes congeladas

Decisión del usuario del 2026-12-17: las lanes no son necesarias por ahora y su costo frenaba la base. Se termina H9 y después se sigue con la base (H3e, H4, H5, `workspace stop`/`delete`, etc.).

- L1 y L2 siguen en el código y funcionando, y sus tests siguen corriendo: un cambio de la base que las rompa las arregla.
- No se invierte más en ellas: L2b, L3 y el tablero de lanes de H8 esperan a que se retomen.
- Al retomarlas, lo primero son las pruebas de lanes con Docker real que H9 dejó diferidas (`tasks.md` de `git-en-contenedor`, "Diferido").

### Notas para hitos concretos

- **H3d:** el spike de `task_config.includes` se hizo en la planificación: se descartaron los includes y `conf.d`, y las tareas de archivo ejecutan una copia verificada del script ([ADR-0019](adr/0019-importacion-mise-al-catalogo.md)).
- **H4:** resuelto en `target-remoto`: Docker rootless y Podman se rechazan con `docker.unsupported_engine`, y la copia del binario vive en `~/.cache/yoby/bin/` del target (no en `user/bin/`). Quedan para después: publicar binarios por arquitectura y borrar las copias viejas.
- **H5:** cada contenedor anterior a `agente-ssh-en-el-workspace` se recrea una vez con `open --recreate`. Con todas las ventanas cerradas, un push por SSH falla y se repite al reabrir. Queda para otro cambio reconectar la ventana remota misma si un corte la cierra.
- **H8:** el manager se diseñó en la [exploración de la TUI](exploraciones/tui/README.md). Antes, labels e ícono de los proyectos, con `project list` y `project edit` (hecho). Después, el manager en [cinco entregas](exploraciones/tui/prototipos/elegido/revision-respuesta.md): 1) el día a día: elegir, filtrar, buscar, abrir y apagar (hecho); 2) la ficha y crear: la ficha con cuentas, inbox y ajustes (hecha, con un selector de carpetas que sirve a los formularios que vienen), y crear y borrar un workspace con el formulario de proyecto, con `target list` antes (hecho); 3) experiencia y acciones de a varios (hecho); 4) administrar proyectos, servidores, identidades y agentes, con sus comandos de listar, editar y borrar antes (servidores e identidades, hechos: sus comandos en `servidores-e-identidades` y el modo administrar en `manager-administrar-servidores-e-identidades`; faltan proyectos y agentes; esa entrega y la 2) exponen en `--json` los avisos que hoy solo salen en texto: de dónde viene una referencia huérfana, cuándo se aplican git y las llaves, y la reutilización de sesiones al borrar una identidad); y 5) red, herramientas y perfil. Volver a una ventana abierta y la señal `▣` llegaron con el ícono de la ventana; el trabajo sin subir y la rama se suman cuando exista su consulta. El panel de cada workspace va después.
- **H6:** `ctrl+alt+v` en kitty validado en vivo (`portapapeles-e-imagenes`); el atajo de Hyprland (`yoby send --active-window --notify`, la vía para ghostty) está probado con `hyprctl` falso, sin validar en vivo. Los atajos de rutas de kitty (`ctrl+alt+o`, `ctrl+alt+d`, `ctrl+alt+c` y sus variantes) quedaron validados en vivo con `abrir-y-traer-rutas`. Pendiente aparte: el `Ctrl-g` de micro choca con el bloqueo de zellij.

### Pendiente sin hito asignado

- **Bitácora de los comandos** (pedido del usuario, 2026-12-25): que los comandos dejen un registro de lo que hacen, para depurar rápido; hoy un fallo solo deja el mensaje final. Va como cambio aparte.
- **Fast-track pendiente: el catálogo acepta campos con otras mayúsculas.** `Labels = […]` o `ID = "…"` se leen como `labels` e `id`, en todos los archivos, porque el decodificador de TOML no distingue mayúsculas. La spec pide rechazar los campos que yoby no reconoce (`internal/catalog/load.go`, `decodeStrictTOML`). Al corregirlo, un catálogo que hoy es válido puede dejar de serlo.
- **Fast-track pendiente: cancelar `agent install` sale como corte de SSH.** Si el usuario cancela durante la instalación de un agente o de Node en un servidor, el descarte falla con el cliente ya cancelado y el comando informa `target.ssh_failed` en vez de la cancelación (`internal/commands/agent.go`, `installOne` y `ensureNode`).
- **Fast-track pendiente: el JSON de `experience upgrade` pierde el resultado al cortarse la revisión.** Si SSH se corta mientras se leen los detalles de la imagen de origen, el código es `target.ssh_failed` pero `error.details` queda vacío, porque `preferTransport` devuelve el corte interno sin el resultado (`internal/commands/experience.go`).

- **Ventana remota que se reconecta sola (por planificar, cambio chico aparte de H5):** si la red cae sin aviso (wifi, laptop suspendida), la ventana de un workspace remoto queda abierta pero congelada, porque su `ssh` no lleva `ServerAliveInterval` (`AttachArgs`, `internal/sys/remote/attach.go`); si SSH detecta el corte, el comando termina con `target.ssh_failed`. La sesión de zellij sigue en el servidor y se recupera con `yoby open <ws>`. Agregar solo la comprobación periódica no alcanza: un corte de un minuto, que hoy la ventana puede sobrevivir, la cerraría. Tiene que ir junto con la reconexión a la misma sesión. Falta comprobar en vivo qué hace la ventana en cada caso.

- **Próxima versión de la experiencia (`experience-v2`):**
  - CLI de Rundeck (`rd`), pedido por el usuario: no está en el registro de mise y necesita Java 17 o superior (sus clases son de la versión 61), que la imagen no trae. Hay que elegir cómo fijar un JRE y el `.jar` con checksum.
  - Harlequin avisa `System Locale Not Set` con el `LANG=C.UTF-8` por defecto de la imagen; se puede apagar con un default de la experiencia (opción `locale` de su configuración). Desde `perfil-propio` la imagen trae `en_US.UTF-8`, disponible aunque no sea el activo por defecto.
  - Un bot (Renovate o Dependabot) que avise cuando sale una base nueva; la base ya va fijada por digest desde H3b.

- **Clientes de plataformas en el perfil (para el usuario):**
  - `gh`: iniciar sesión con `gh auth login --git-protocol ssh --skip-ssh-key --web`; sin esas opciones ofrece crear una llave o escribir en `~/.gitconfig`, que viene del perfil en solo lectura. Con `gh-dash`, declarar también `gh`, que es quien le da el token.
  - Volver a `experience-v4` o anterior con `gh` en el perfil choca con `profile.experience_tool`: `experience rollback` lo informa y no aplica nada. Hay que quitar antes `gh` del perfil.
  - Jira Cloud: el usuario eligió `twg`, el CLI de Atlassian (`twg = "latest"` y `"~/.config/twg" = "identity"`). Validado en vivo con la 1.6.1: login con URL y código, lectura de Jira y la misma sesión en otro workspace de la identidad (en local), y la sesión tras recrear (en remoto). Usar `twg login` y no `twg setup`, que además instala skills y un servicio de systemd; actualizar con `yoby profile lock` y no con `twg upgrade`. Los comandos `[Enriched]` gastan créditos Rovo de la organización. La alternativa era `github:ankitpokhrel/jira-cli`, con tablas interactivas y un token de API guardado a mano.

- **Pestañas de zellij de ancho fijo con marquesina (idea, sin evaluar):** desde zellij 0.45, una pestaña sin nombre muestra el título que manda el programa del panel (`~/…: lazygit - lazygit`), y la barra crece hasta desbordarse en `← +n` / `+n →`. En 0.46.1 ninguna opción fija o limita el ancho de una pestaña, y ningún plugin de zellij desplaza el texto. Hoy se evita con nombres fijos: en el perfil del usuario, crear una pestaña pide su nombre (`NewTab; SwitchToMode "renametab"; TabNameInput 0;`). La marquesina necesitaría una barra de pestañas propia, un plugin WASM que la imagen traiga y que reemplace `zellij:bars`, con texto que se desplaza dentro de un ancho fijo. Falta evaluar si un plugin de terceros (zjstatus u otro) ya lo resuelve, qué pasa con los indicadores de atención de 0.46 y el costo de mantenerla con cada versión de zellij.

- **Configuración de zellij editable por workspace (por planificar):** hoy, lo que se cambia desde la pantalla de configuración de zellij dentro del contenedor se pierde en el próximo `open`, porque yoby aplica el perfil con `mise dot apply --yes --force`. El usuario eligió, el 2026-12-20:
  - que cada workspace tenga su copia del `config.kdl`, en una carpeta propia que se conserva al recrear el contenedor y que yoby le pasa a zellij con `ZELLIJ_CONFIG_FILE`;
  - que la copia se siembre con la configuración del perfil en el primer `open` y que yoby no la vuelva a pisar;
  - un comando para traer esa copia al perfil del catálogo, con diff y confirmación.

  zellij 0.46.1 guarda en el archivo que cargó: lo edita en el lugar conservando los comentarios, deja `config.kdl.bak` en la misma carpeta (que tiene que poder escribirse), pregunta si el archivo cambió por fuera y lo recarga al cambiar. El perfil del usuario despliega el archivo como copia simple, sin plantilla; con una plantilla, traer el archivo generado borraría sus variables, así que el comando la rechazaría. Lo que trae al catálogo lo escribió el contenedor y llega a todos los workspaces: diff con los nombres escapados y confirmación explícita. Cambia en parte el [ADR-0025](adr/0025-configuracion-de-zellij-del-perfil.md), así que lleva un ADR nuevo. Faltan tres decisiones del usuario, con la recomendación del planificador:
  - dónde se trabaja: un worktree propio;
  - sin configuración de zellij en el perfil: sin copia por workspace, y se sigue usando la de la imagen;
  - nombres: `yoby zellij diff|reset|save [<ws>]`, donde `reset` vuelve a sembrar desde el perfil.

- **Audio para los agentes (idea, sin evaluar):** algunos agentes de código (Claude Code, Agy, Codex y quizás otros) aceptan entrada de voz, pero dentro del contenedor no hay dispositivo de audio, y en un target remoto el micrófono está en otra máquina, del otro lado de SSH. Falta investigar:
  - qué agentes la soportan y cómo capturan el audio;
  - si basta con exponer al contenedor el audio del host (por ejemplo, el socket de PipeWire o PulseAudio) en local, y reenviarlo por SSH en remoto, como el agente SSH del [ADR-0006](adr/0006-interaccion-entre-host-y-workspace.md);
  - qué riesgos tiene dar acceso al micrófono a un workspace.

  Encaja con H6 (interacción).

- **Diseñador de layouts de zellij y arranque de agentes por lane** (trabajo futuro fuera de L1): en L1, yoby crea la sesión de zellij en el repositorio principal de la lane y deja a zellij aplicar su configuración y layout; generar layouts a medida con paneles y agentes apagados (`start_suspended`) queda para un cambio posterior.

- **Docker de pruebas dentro de las lanes / ambientes independientes por lane** (trabajo futuro fuera de L1): las lanes de un workspace comparten puertos, red, servicios y perfil; ejecutar contenedores de prueba aislados por lane o Docker desde dentro del workspace queda como trabajo futuro (según la restricción de diseño del ADR-0001).

- **Docker 29 con `io.containerd.snapshotter.v1` y `experience = "local"` (bug preexistente detectado al validar L2):** cuando `docker build --provenance=false -t localhost/yoby/experience:dev` sobrescribe la única etiqueta de una imagen local bajo el snapshotter de containerd, `docker image inspect <id-anterior>` devuelve `No such image` de inmediato aunque siga existiendo un contenedor con ese ID (`TestIntegrationOpen/scripts/open-recreate` y `experiencia` fallan con `experience.image_missing` tras reconstruir `:dev`). No afecta a imágenes publicadas en GHCR (tienen digest). Queda pendiente revisar cómo retener o etiquetar imágenes locales en Docker 29 + containerd.

## H2c: sin el CLI de devcontainer

Decidido en la exploración del 2026-11-30, y la base del ADR-0013. El ADR-0003 eligió el CLI de devcontainer en el target por el ajuste de UID, los hooks y el ciclo de vida. Con una imagen de experiencia propia, opinada y fija, que no tiene que adaptarse a todos los ambientes, ninguna de esas razones pesa ya, y el costo sí: Node y el CLI en cada target (ADR-0012), unos 50 MB en el primer `open` y una imagen derivada `-uid` por workspace que nadie borra.

- **Cada workspace es un proyecto de `docker compose`** (`yoby-<UID>-<ws>`), siempre, aunque su único servicio sea el contenedor de la experiencia: un solo ciclo de vida (`up`, `stop`, `down`), el estado de todo con `docker compose ps --format json`, una red común para los servicios de H7, y control de cada servicio por separado desde el tab de control.
- **El ajuste de UID va en el *entrypoint* de la imagen**, al arrancar, sin imágenes derivadas.
- **Los hooks** los ejecuta yoby con `docker exec`.
- **Un target solo necesita SSH, Docker con el plugin de compose y git.** Desaparece el runtime de Node, y con él el ADR-0012 entero.
- **Las reglas de código no cambian:** yoby usa los binarios `docker` y `docker compose` con `os/exec`, nunca el SDK.

El reemplazo parcial de un ADR se marca con `Estado: Aceptado · Reemplazado en parte por ADR-XXXX` (`AGENTS.md` §2), como en los ADR-0003 y ADR-0004.

## Lanes: varios frentes de trabajo en un mismo workspace

Las lanes (L1–L3) son la forma que tomó la orquestación de agentes que el ADR-0001 dejaba como restricción de diseño (no impedir). Van después de H3b, porque la imagen completa trae las herramientas (agentes, yazi, lazygit, zellij y Git >= 2.48). El [ADR-0017](adr/0017-lanes.md) formaliza la base de L1 y amplía el alcance del ADR-0001 y los montajes del ADR-0004:

- **Una lane es un frente de trabajo paralelo dentro de un workspace**, con o sin agentes. No es un workspace por agente: el workspace es el ambiente de una rama, con la app, los servicios y los túneles, y levantarlo por cada agente es demasiado costoso.
- **La lane principal es `repositories/`.** Las demás viven en `workspaces/<id>/lanes/<nombre>/` (montado en `/workspace/lanes`) y replican su forma: un worktree de cada repo del workspace, como hermanos, para que las rutas relativas entre repos (`../shared`) funcionen igual en todas.
- **Todo abre en el repo principal de la lane** (el primero del proyecto). Los repos auxiliares quedan a mano como hermanos.
- **git es la fuente de verdad:** yoby descubre los worktrees con `git worktree list`, también los que crean el usuario o los agentes. Nada va al catálogo. `state/` solo guarda el estado volátil de los agentes.
- **Rutas relativas para cualquiera:** yoby configura los repos con `worktree.useRelativePaths` (git 2.48 o superior), porque el target y el contenedor ven los repos en rutas distintas. Los worktrees viven dentro de carpetas montadas, para sobrevivir a recrear el contenedor.
- **Una sesión de zellij aislada por lane (`lane--<nombre>`):** en L1, yoby prepara la sesión en el repo principal de la lane con su propio directorio de sockets y deja a zellij aplicar su configuración y layout; el diseñador de layouts generados y los agentes con `start_suspended` quedan como trabajo futuro. zellij es el supervisor: no hay demonio.
- **Monitoreo a demanda**, por hooks del agente y por procesos (L3).
- **Integración (modelo A, L2):** las lanes son ramas hijas de la rama del workspace (`lane/<nombre>`), con su base registrada en Git. Se revisan y se aplican desde la lane principal: `lane diff` resume y predice conflictos con `git merge-tree`, y `lane apply` crea un commit por repo sin dejar nunca el checkout a medio merge; los conflictos se resuelven en la lane. Nunca se integra sin una acción del usuario ([ADR-0020](adr/0020-integracion-de-lanes.md)).
- **Publicación (modelo B, L2b):** una lane con una tarea independiente se publica como rama propia en el remoto para un PR aparte, sin levantar otro workspace. yoby hace el push; el PR lo abre el usuario o el agente.
- **La TUI solo presenta:** administra la capa de comandos (`yoby lane …`), según la regla del ADR-0002.
- **Continuidad:** el skill `handoff` y el skill `worktree` de este repositorio son la versión chica de las lanes. El objetivo es que yoby se construya con yoby.

Preguntas abiertas, para resolver en L2b, L3 y trabajo futuro:

- Ambiente compartido y Docker de pruebas: las lanes del mismo contenedor comparten puertos y servicios (por ejemplo, postgres), así que las migraciones de un agente afectan a todos. En L1 el ambiente real es compartido y Docker de pruebas queda como trabajo futuro.
- Spike de zellij para el diseñador futuro: `zellij run --floating` sobre una sesión detachada y `start_suspended` en layouts generados.
- Qué agentes aceptan directorios extra (`--add-dir` o equivalente) y cuáles tienen hooks (L3).
- Dueño de los layouts generados (trabajo futuro): la experiencia, el perfil del usuario o ambos.
- Borrado de las ramas de lanes integradas (`lane close --prune`), sacado de L2: Git no ofrece un borrado atómico que contemple todos sus usos concurrentes (rebase, bisect, alias, checkouts en transición), así que hace falta decidir qué garantía dar. Mientras tanto, `git branch -D lane/<nombre>` también quita el registro de base.

## La ventana del workspace: la terminal del host como superficie de yoby

yoby aprovecha la terminal donde corre en el host, sin perder la identidad de cada proyecto. Lo siguiente se acordó en la exploración del 2026-11-30. No tiene hitos propios: cada parte entra en el hito que se indica, y las decisiones durables se formalizan en ADRs al planificarlo.

Las ideas, con el lugar donde se detalla cada una:

1. **Color del tab** según lo que hace el agente de esa lane → [Señales del workspace](#señales-del-workspace).
2. **Urgencia** de la ventana en la barra del escritorio → [Señales del workspace](#señales-del-workspace).
3. **Notificación con clic** que lleva al tab exacto → [Señales del workspace](#señales-del-workspace).
4. **Título vivo** de la ventana, con plantilla → [Identidad](#identidad) y [Señales del workspace](#señales-del-workspace).
5. **Paleta de comandos** → [Paleta, tareas y envío al agente](#paleta-tareas-y-envío-al-agente).
6. **Tareas efímeras** (`yoby run`) → [Paleta, tareas y envío al agente](#paleta-tareas-y-envío-al-agente).
7. **Enviar una salida al agente**, editable → [Paleta, tareas y envío al agente](#paleta-tareas-y-envío-al-agente).
8. **La lane principal se distingue** de las demás → [Identidad](#identidad).
9. **Rojo si hay producción cerca** → [Señales del workspace](#señales-del-workspace).
10. **Restaurar la ventana** con sus tabs → [La ventana y sus tabs](#la-ventana-y-sus-tabs).
11. **Grafo de lanes** → [Vistas](#vistas).
12. **Broadcast** → [Aparcado](#aparcado).

### La ventana y sus tabs

- **Una ventana por workspace**, como proceso propio de kitty (lo que H2b ya hace). Así yoby le da opciones propias (`-o`, `--config`) sin tocar el `kitty.conf` del usuario: posición de la barra de tabs, atajos de yoby y control remoto solo por un socket propio (`allow_remote_control=socket-only`, `--listen-on`; la ruta respeta el límite de 108 bytes).
- **En L1 (entregado):** cada `lane open` sin `--here` abre su propia ventana en la terminal configurada (`kitty` o `ghostty`) con la clase del workspace (`dev.yoby.ws-<ws>`), el título `yoby · <ws> · <lane>` y `YOBY_LANE=<lane>`, conectando por `yoby attach <ws> --lane <lane>`. El modo de ventana única con tabs de kitty queda para trabajo posterior (H8 / integración de terminal).
- **Nace con dos tabs**, generados con un *session file* de kitty: el **tab de control** (un manager del workspace que corre en el host) y el **tab de la lane principal**. Cada lane que se abre agrega un tab. El tab de control queda siempre abierto, porque es el que pinta las señales; un atajo de kitty salta a él y vuelve al tab anterior (`yoby control --toggle`, que reconoce el workspace por `YOBY_WORKSPACE`). Si algún día molesta verlo en la barra, el pintor pasa a un proceso en segundo plano por ventana y el control se abre a pedido. → H8 / integración de terminal.
- **Un tab es solo un cliente** de la sesión de zellij de su lane: cerrarlo no pierde nada. Pasar un tab a su propia ventana lo hace yoby (abre otra ventana con la clase del workspace, se atacha a la misma sesión y cierra el tab), así que la identidad no depende de kitty. → H8 / integración de terminal.
- **Restaurar la ventana:** yoby recuerda qué lanes estaban abiertas como tabs y las vuelve a abrir igual después de reiniciar. → H8 / integración de terminal.
- **ghostty:** si no se pueden controlar sus tabs desde afuera en Linux, cada lane abre su propia ventana con la misma identidad.
- **Desde dentro del contenedor no se abren tabs del host:** abrir lanes y tabs se hace desde el tab de control, la TUI o la paleta.

### Identidad

- **Clase** `dev.yoby.<proyecto>.<ws>`, para que el usuario escriba reglas de su escritorio por workspace, por proyecto (`dev.yoby.<proyecto>.*`) o para todas las ventanas de yoby (`dev.yoby.*`). **Las reglas son del usuario, nunca de yoby.** Cambia la clase que fija la spec de H2b (`dev.yoby.ws-<ws>`).
- **Ícono por proyecto con [DiceBear](https://www.dicebear.com/)**: su librería oficial en Go (`github.com/dicebear/dicebear-go/v11`, MIT) genera el SVG dentro del proceso, sin red, y es determinista (el mismo estilo y la misma semilla dan el mismo SVG). Los estilos son definiciones JSON de un módulo de Go (`github.com/dicebear/styles/v11`), así que quedan compilados en el binario; un estilo propio sería otra definición JSON. yoby muestra una grilla de variaciones y el usuario elige una. `project.toml` guarda la elección (estilo y semilla), no la imagen; cada host genera el SVG en una carpeta local y lo instala con un `.desktop` cuyo `StartupWMClass` es la clase. Funciona igual en GNOME, KDE, niri o Hyprland. Cada workspace tiene su propio ícono, por defecto de la familia del de su proyecto ([ADR-0042](adr/0042-icono-de-cada-workspace.md)). Se admiten todos los estilos del módulo ([ADR-0037](adr/0037-labels-e-icono-de-los-proyectos.md)); los CC BY piden atribución, que va en los créditos de yoby cuando incluya la librería. Un estilo propio de yoby queda para después.
- **Título** por plantilla en el perfil. Por defecto: `yoby · <ws> · <estado>`.
- **Colores:** la lane principal usa los colores del proyecto, y las demás lanes, una variante atenuada, para no confundir nunca en qué copia se está trabajando.

### Señales del workspace

Varios productores dentro del contenedor escriben señales en `/workspace/state`: los hooks de los agentes (L3), el supervisor de túneles (H7) y las tareas de `yoby run`. Un solo pintor, el tab de control del host, decide cómo se ven. Las recibe por *push*, con una sola lógica en local y en remoto: lanza `yoby signals --watch` **dentro del contenedor** por el mismo camino que `yoby attach` (`docker exec` en local, SSH más `docker exec` en remoto), usando el binario montado en `/opt/yoby/bin/` (ADR-0004), y lee un evento por línea. El watcher vigila la carpeta con fsnotify, vive solo mientras el control está conectado (termina cuando se cierra su entrada estándar) y no es un demonio: no hay ningún proceso permanente ni en el host ni en el target. Con el contenedor detenido no hay señales que mostrar; que está detenido, el host lo sabe por `docker compose ps`.

- **Color del tab** (`kitty @ set-tab-color`): por ejemplo, ámbar si un agente espera, verde si terminó, rojo si falló. Refleja el estado, y vuelve a la normalidad cuando el estado cambia.
- **Urgencia de la ventana:** una campana marca la ventana como urgente, y la barra del escritorio lo muestra en el botón de su escritorio virtual (por ejemplo, la clase `urgent` de waybar). Se limpia sola al enfocar la ventana.
- **Notificación con clic** (protocolo OSC 99 de kitty), que lleva al tab exacto. Funciona con cualquier agente.
- **Título vivo** de la ventana, con la plantilla.

- **Rojo si hay producción cerca:** mientras el workspace tenga abierto un túnel hacia producción (H7, protección de producción), la ventana entera se pinta de rojo (borde o barra de tabs). Es un aviso que no se puede ignorar.

Cada señal tiene alcance de lane (pinta su tab) o de workspace (pinta la ventana entera, como el túnel a producción), y un orden de prioridad: producción, después agente esperando, después tarea fallida. → L3 y H7.

**Los productores solo escriben señales:** no saben quién las muestra ni cómo. Así se puede sumar otro pintor sin tocarlos. Opcional, solo si resulta posible sin agregar complicaciones: un **pintor dentro del contenedor**, un plugin de barra de estado de zellij (como zjstatus o zj-status-bar, que reciben mensajes por `zellij pipe`), que muestre las mismas señales en la barra de zellij. Serviría al atacharse desde fuera de la ventana de yoby (por SSH desde otra máquina o desde otra terminal), donde no hay manager ni kitty. zellij 0.46 no tiene un comando para colorear un tab o un pane (sus colores salen del tema de la sesión), así que sin plugin solo queda renombrar el tab (`rename-tab-by-id`). Una señal del workspace, como el túnel a producción, tendría que verse en las sesiones de todas sus lanes.

### Paleta, tareas y envío al agente

- **Paleta de comandos:** un atajo de kitty abre un *overlay* en el host, con un buscador de lanes, workspaces, acciones de yoby y tareas del proyecto. → H8 (antes, como comando simple del CLI).
- **Tareas con mise:** las tareas del proyecto se definen en el catálogo como tareas de mise, en la capa del proyecto ([ADR-0005](adr/0005-mise-como-motor-de-capas.md)), y corren dentro del contenedor, en la lane elegida (`mise run`). La paleta las lista con `mise tasks ls --json`. Si un repo trae un `justfile`, sus recetas también se ofrecen. Las tareas del `mise.toml` de un repo no, porque cargarían su entorno, y el ADR-0001 lo deja fuera de alcance. → H3a (las tareas del proyecto) y H3d (copiarlas desde un repo).
- **Tareas efímeras:** `yoby run <lane> -- <comando>` abre un tab temporal con la salida. Si pasa, se cierra solo; si falla, queda abierto y en rojo.
- **Tareas del host:** en el tab de control, para lo que solo puede correr en el host (abrir la app en el navegador, abrir el PR, un cliente gráfico de base de datos sobre el túnel). Van en un archivo separado de la capa del contenedor y reciben variables de yoby, como los puertos reenviados. Propuesta: que yoby fije mise también en el host (una versión fijada, descargada a su caché y verificada por checksum), para tener la misma versión y el mismo formato en los dos lados sin exigir instalarlo.
- **Enviar una salida al agente:** desde la paleta, la salida del último comando de una lane se captura dentro del contenedor (`zellij action dump-screen`; kitty no puede, porque ve la pantalla de zellij), se puede editar antes de enviar, y llega al agente de la lane elegida. Si es larga, va como archivo a `inbox/` y el agente recibe la ruta, como `send` en el ADR-0006. → H6.

### Vistas

- **Grafo de lanes** en el tab de control: ramas, commits por lane y conflictos predichos. Primero en texto; como imagen con el protocolo de kitty, solo si el texto se queda corto. → H8.

### Aparcado

- **Abrir cada ventana en un escritorio virtual concreto:** posible con reglas del usuario por clase, o como opción de yoby más adelante.
- **Broadcast** (escribir lo mismo en todas las lanes): sin un uso claro todavía.
- **Windows y macOS:** el modelo se traslada (por ejemplo, Windows Terminal abre ventanas con nombre y tabs con `wt -w <nombre> new-tab`), pero queda como "no impedir", según el ADR-0001.

### Preguntas abiertas

- Si ghostty permite controlar sus tabs desde afuera en Linux, y qué colores y señales soporta.
- Si vale la pena un estilo propio de yoby para los íconos, además de los CC0 de DiceBear.
- Fijar mise en el host (descargado y verificado por yoby) o exigir que esté instalado.
- Si la notificación propia de cada agente se apaga dentro del contenedor, para no duplicar avisos.
- Pedir confianza antes de la primera ejecución de una tarea del host, si algún día los catálogos se comparten.
- Con qué clase queda una ventana creada con `detach_tab` de kitty (si conserva la del workspace, yoby no necesita hacerlo por su cuenta).
