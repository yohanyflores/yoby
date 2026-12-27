# Arquitectura de `yoby`

> **Regla de mantenimiento:** Este documento es un **mapa vivo del sistema actual** (máximo 1–2 páginas), no un tutorial ni un registro histórico. Debe revisarse y actualizarse antes de archivar cualquier cambio que altere módulos, límites o flujos.

> **Estado:** núcleo CLI, catálogo, targets locales y remotos (copia de yoby en el target, ADR-0023), perfiles de identidad, `workspace create|list|stop|delete`, labels e ícono de los proyectos y sus identidades y repositorios (`project list|edit|delete`), ícono propio de cada workspace (`workspace edit`), listar, editar y borrar servidores e identidades (`target list|edit|delete`, `identity list|edit|delete`), ir a la ventana abierta de un workspace en Hyprland y el ícono del workspace en la barra del escritorio, `yoby open` y `yoby attach` con el motor de compose, capas de mise con sus lockfiles e importación de herramientas y tareas desde el repositorio principal, imagen completa de la experiencia publicada en GHCR con canales, configuración de zellij del perfil, carpetas del home persistentes e identidad de git del workspace, agentes de código (`yoby agent`, con `--target`) y sus cuentas (`yoby agent account`), detección de Docker rootless y Podman, y lanes solo locales con integración en la copia principal (`yoby lane open|list|diff|apply|close`, `attach --lane`, congeladas desde el 2026-12-17) con su Git en un contenedor desechable, y la interacción con el portapapeles y los archivos (copia por OSC 52, `yoby send`/`receive` con `--clipboard`, `yoby inbox list|clean`, `ctrl+alt+v` en kitty, y `yoby view`/`receive` de rutas señaladas con sus atajos) y el reenvío de puertos (`yoby forward`), y el agente SSH del perfil en las ventanas, y el día a día del manager de la TUI (`yoby` sin argumentos: elegir, filtrar por labels, buscar, abrir y apagar, con los íconos de los workspaces y de sus proyectos) la ficha de cada workspace (cuentas de sus agentes, experiencia con su actualización y vuelta atrás, inbox y ajustes, con un selector de carpetas), crear proyectos y workspaces y borrar workspaces, apagar todos y actualizar la experiencia de todos, y administrar proyectos, servidores, identidades y agentes (con la prueba de conexión `target check` y las versiones de los agentes por servidor) desde el manager, implementados (ADR-0001 a ADR-0011 y ADR-0013 a ADR-0042); túneles y el resto del manager pendientes.

## 1. Visión del Sistema

Yoby es una plataforma *terminal-first* de gestión de workspaces: entornos de trabajo aislados que corren en contenedores, en la máquina local o en servidores remotos, con la misma experiencia en ambos casos. Un launcher en el host personal orquesta los targets: el local de forma directa y los remotos por SSH, donde una copia del mismo binario observa y aplica los planes con el mismo ejecutor. En cada target, `docker compose` crea el contenedor como un proyecto por workspace, a partir de una configuración que genera yoby. El estado durable vive en carpetas del target y el contenedor es desechable.

```mermaid
flowchart LR
    subgraph HP["Host personal (Linux)"]
        L["yoby (CLI/TUI)"]
        CAT["Catálogo (git)"]
        T["kitty / ghostty"]
    end
    subgraph TG["Target (local o remoto)"]
        SRV["yoby en el target (remoto: ~/.cache/yoby/bin/)"]
        DC["Docker + plugin de compose"]
        F["Carpetas de yoby (user/, projects/, workspaces/)"]
        AG["user/agents/ (agentes de código)"]
        subgraph PJ["Proyecto de compose yoby-UID-ws"]
            subgraph WS["Workspace (contenedor desechable)"]
                Z["zellij + herramientas + agentes"]
            end
            SV["Servicios auxiliares"]
        end
        RL["Relevo de Git (contenedor desechable, sin red)"]
    end
    REG["GHCR (experiencia: versiones y canal main)"]
    L --> CAT
    L -- "mismo proceso (local) / ssh: mensajes (remoto)" --> SRV
    SRV --> DC
    SRV --> F
    DC --> PJ
    F -- "bind mounts" --> WS
    REG -- "docker pull (yoby, antes de compose)" --> DC
    AG -- "solo lectura" --> WS
    T -- "docker exec (remoto: ssh -t a la copia)" --> Z
    L -- "Git sobre repos expuestos" --> RL
    F -- "repositories/ y lanes/" --> RL
```

## 2. Glosario

Los términos del dominio (host personal, catálogo, experiencia, perfil, proyecto, workspace, target y perfil de identidad) están definidos en [`GLOSARIO.md`](GLOSARIO.md).

## 3. Mapa de Componentes y Responsabilidades

| Componente | Dónde vive | Responsabilidad | Depende de |
| :--- | :--- | :--- | :--- |
| Launcher (`yoby`, CLI) | Host personal | Comandos, catálogo, terminal, llaves y planes; habla con el target por un puerto (en el mismo proceso en local, por SSH en remoto); salida `--json` | `ssh`, `git`, catálogo |
| yoby en el target | Target remoto (`~/.cache/yoby/bin/yoby-<huella>`, fuera de toda raíz) | Copia del binario del host, subida sin reemplazar y verificada en el saludo: observa, aplica planes (también retenidos hasta confirmar o revertir), toma los candados en `/tmp/yoby-<uid>/locks/` y sostiene el reenvío del agente; muere con su entrada ([ADR-0023](adr/0023-yoby-en-el-target-remoto.md)) | Docker, raíz de yoby |
| TUI (manager) | Host personal (mismo binario) | Interfaz interactiva: `yoby` sin argumentos en una terminal; consulta los targets en segundo plano, sin preguntas, y cede la terminal cuando hace falta una passphrase. Solo llama a la capa de comandos ([ADR-0038](adr/0038-manager-de-la-tui.md)) | Capa de comandos |
| Adaptadores del host | Host personal | Abrir la terminal con la identidad del workspace, portapapeles, atajos e integración de escritorio | SO y escritorio |
| Agentes SSH por perfil | Host personal | Un `ssh-agent` por perfil de identidad y máquina, vivo mientras haya una ventana que lo use: el de la raíz para la máquina actual y el del host para los targets remotos. Se publica en `user/ssh-agents/<perfil>/` del target, montada en solo lectura, donde `agent.sock` apunta a la publicación vigente ([ADR-0022](adr/0022-carpetas-que-el-contenedor-puede-escribir.md) · [ADR-0035](adr/0035-agente-ssh-en-el-workspace.md)) | `ssh-agent` |
| Motor (Docker Compose) | Target | Un proyecto por workspace con la configuración de `.yoby/compose.json`: crear, arrancar y recrear | Docker con el plugin de compose |
| Experiencia | GHCR → target | Imagen versionada (amd64 y arm64) con herramientas fijadas por un lockfile de mise, shell en `/etc`, defaults con `merge = "missing"`, `config.kdl` de zellij (salvo que el perfil despliegue el suyo), un `EDITOR` por defecto que abre el editor del workspace y el *entrypoint* que ajusta el UID; declara su contrato, sus herramientas y sus dotfiles. Un workflow la publica: canal `main` y versiones `experience-vN`, que yoby fija por digest | — |
| Agentes de código | Target (`user/agents/`) | Instalaciones oficiales por versión, envoltorios en el `PATH` del workspace y el Node de los agentes; montados en solo lectura | Experiencia (contenedor efímero) |
| Contenedor del workspace | Target | Entorno aislado y desechable; listo cuando su *healthcheck* pasa; mantiene la sesión de zellij | Experiencia, carpetas del target |
| Relevo de Git | Target (contenedor desechable con la imagen del workspace) | Ejecuta, sin red y sin la config del target, el Git y las operaciones de archivos de yoby sobre los repos expuestos; monta solo `repositories/` y `lanes/` en sus mismas rutas, en solo lectura para la revisión de `workspace delete` ([ADR-0021](adr/0021-git-del-workspace-en-un-contenedor-desechable.md)) | Docker, experiencia |
| Servicios auxiliares | Target (mismo proyecto de compose) | Bases de datos y almacenamiento; datos en `services/` | Motor |
| Supervisor de túneles | Dentro del contenedor (binario de yoby desde `user/bin/`, montado en `/opt/yoby/bin`) | Mantener los túneles de salida del proyecto, reconectarlos y recordar cuáles estaban activos | `ssh`, perfil de identidad |

### Paquetes del launcher (`go.mod`)

| Paquete | Tipo (ADR-0009) | Responsabilidad | Puede importar |
| :--- | :--- | :--- | :--- |
| `cmd/yoby` | Entrada | Arma y ejecuta el CLI; le pasa el manager, que corre sin argumentos en una terminal | `internal/cli`, `internal/tui` |
| `internal/cli` | Driver | Flags, subcomandos, presentación en texto o JSON y códigos de salida | `internal/commands` |
| `internal/tui` | Driver | Manager con Bubble Tea: lista del día a día, filtro y búsqueda, abrir y apagar con su progreso, la ficha del workspace (cuentas, experiencia, inbox y ajustes), apagar todos y actualizar la experiencia de todos con su balance, un selector de carpetas reutilizable, los formularios para crear un proyecto o un workspace (validados con los comandos antes de escribir) y la revisión del borrado, el modo administrar (workspaces, proyectos, servidores, agentes e identidades, con sus formularios, su borrado, la prueba de conexión y la instalación de agentes por servidor), una edición de texto común a todas las entradas, teclado, pegado y mouse, íconos como imagen o en bloques (en bloques dentro de zellij; las ventanas del manager los tapan o los recortan), señales propias y salida que espera o cancela lo que está en curso | `internal/commands` |
| `internal/commands` | Fachada | Casos de uso con resultado o error tipado; único que aplica planes; estado del host para el manager (última apertura y filtro recordado, en `$XDG_STATE_HOME/yoby`), íconos de proyectos y workspaces en píxeles y lectura y creación de carpetas del host para el selector; validación sin escribir de `project create` y `workspace create` (`Check`) para los formularios; resuelve, descarga y comprueba la imagen de experiencia; prueba de conexión de un target (`target check`: SSH, Docker, compose y git, en orden y sin seguir tras un corte) y los `Host` de la configuración SSH, para sugerir alias; puerto del target (local o remoto), servidor de la copia en el target y traducción de sus errores | `internal/agent`, `internal/catalog`, `internal/config`, `internal/experience`, `internal/icon`, `internal/identity`, `internal/interaction`, `internal/plan`, `internal/sys/clipboard`, `internal/sys/desktop`, `internal/sys/local`, `internal/sys/remote`, `internal/sys/svg`, `internal/target`, `internal/terminal`, `internal/workspace` |
| `internal/catalog` | Slice | Tipos de dominio válidos por construcción, validación, carga (incluidos los archivos de mise del proyecto y del perfil, sus dotfiles, las carpetas persistentes de `profile/yoby.toml`, el `[git]` de los perfiles de identidad, la importación de mise y los agentes propios), refs de `local.toml`, capa efectiva del proyecto, revisión pura de una importación y planes del catálogo, incluidos los del lockfile y del registro | `internal/config`, `internal/misetools`, `internal/plan` |
| `internal/experience` | Slice | Núcleo puro de canales, identidades de imagen, registro y transiciones de cada workspace, diferencias, retención, contrato y capacidad `relative-worktrees` de la imagen | `internal/misetools` |
| `internal/agent` | Slice | Borde de solo lectura (versiones instaladas) y núcleo puro de los agentes: definiciones incorporadas y del catálogo, planes de instalación, activación y Node, el envoltorio, y la decisión de guardar o cambiar una cuenta a partir de huellas | `internal/catalog`, `internal/plan`, `internal/target` |
| `internal/target` | Slice | Núcleo puro: resuelve targets y sus rutas | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/identity` | Slice | Núcleo puro: validaciones del perfil, plan del `ssh-agent` y config SSH generado (`ssh -F`) | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/interaction` | Slice | Núcleo puro de `send`/`receive`/`inbox`: nombres en `inbox/` y cuáles se reusan, qué enviar del portapapeles, tipo de una imagen por su contenido, plazos y elección por antigüedad, rutas del contenedor y texto que se pega; rutas señaladas (sufijo de línea, candidatos, texto del portapapeles) y cómo abrir en el host lo recibido (firma, extensión y texto); reenvío de puertos: elección del puerto local, alcance de cada escucha desde `/proc/net/tcp*` y plan del puente `socat` | — |
| `internal/terminal` | Slice | Núcleo puro: elección de terminal (`kitty`/`ghostty`), identidad de ventana (workspace y lane, también leída de vuelta) y la principal entre las abiertas, entrada de escritorio oculta con el ícono del workspace, sesión de kitty, permisos del portapapeles, atajos de kitty (`ctrl+alt+v` y los de rutas con `kitten hints`) y plan de lanzamiento | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/workspace` | Slice | Borde (`os.Stat`, lectura anclada de árboles, del checkout y del formato relativo de repos sin enlaces simbólicos) y núcleo puro de `workspace create`, `open` (`compose.json`, `lanes/`, capas de mise con tareas importadas, montajes de agentes y plan en dos fases), `attach` y `lane` (`open`, `list` con estado de integración, `diff`, `apply`, `close` y sesiones aisladas de zellij) | `internal/agent`, `internal/catalog`, `internal/config`, `internal/experience`, `internal/identity`, `internal/misetools`, `internal/plan`, `internal/target` |
| `internal/icon` | Slice | Núcleo puro: el SVG de DiceBear de un ícono (de un proyecto o de un workspace) y su color, sin red ([ADR-0039](adr/0039-dibujo-de-los-iconos.md)) | — |
| `internal/misetools` | Base compartida | Gramática de mise: nombre normalizado de una herramienta y subconjunto importable de claves y solicitudes | — |
| `internal/config` | Base compartida | Rutas XDG (config, caché, datos y estado del host), esquema estricto (`this_target`, `terminal`, `experience`, identidades, `[interaction]`) y edición atómica de `local.toml`; carpeta de descargas del escritorio (`user-dirs.dirs`) | — |
| `internal/plan` | Base compartida | Pasos de plan (puntos de control, `compose up`, attach con `Env`/`LiveOnly`, terminal con su entrada, foco de una ventana, `exec`, `mise lock` efímero, `docker pull`, detener y eliminar contenedor y red, descartar la carpeta de un workspace, agentes efímeros, cuentas de agentes, enlaces atómicos, pasos anclados a una raíz y pasos de worktrees e integración Git de lanes) y `AlwaysSteps` | — |
| `internal/sys/local` | Adaptador | Ejecutor local con `AlwaysSteps`, puntos de control, deshacer en orden inverso, pasos anclados (`openat` sin seguir enlaces), sesión del relevo de Git (contenedor desechable) y su servidor, operaciones Git de worktrees con reversión segura e integración de lanes por el relevo, clonado privado en `.yoby/clones` con publicación sin reemplazo (`RENAME_NOREPLACE`), identidad global y origen local leídos en el target, credenciales de los agentes (lo único que conoce su forma y su contenido), detección de TTY, marca «sin preguntas» en el contexto (`ssh` con `BatchMode`, `ssh-add` y `git` sin terminal, y una llave con passphrase falla con `identity.passphrase_required`), proxy TCP en `127.0.0.1` para `forward` y reexportación de observaciones | `internal/plan`, `internal/sys/docker`, `internal/sys/git`, `internal/sys/gitrelay`, `internal/sys/sshagent`, `internal/sys/terminal` |
| `internal/sys/docker` | Adaptador | Invocación de `docker` y `docker compose` (`info` con el rechazo de Docker rootless y de Podman, `compose up --wait`, `image inspect`, `pull`, búsqueda por etiqueta con montajes y `RW`, `exec` interactivo con señales y `Env`, `exec` no interactivo, también con la salida en flujo, `run --rm` y los argumentos del contenedor del relevo); clasifica sus errores | — |
| `internal/sys/clipboard` | Adaptador | Portapapeles del host (`wl-paste`/`wl-copy` o `xclip`), notificaciones y confirmación con botones (`notify-send`), confirmación en la terminal y ventana activa de Hyprland (`hyprctl`) | — |
| `internal/sys/desktop` | Adaptador | Abrir en el host con `xdg-open`, como texto con la aplicación de `text/plain` (`xdg-mime` y `gtk-launch`) y mostrar una carpeta, lanzados aparte (`Setsid`); ventanas de Hyprland: listarlas (`hyprctl clients -j`) y enfocar una (`hyprctl dispatch`, en Lua desde 0.57) | — |
| `internal/sys/terminal` | Adaptador | Detección en `PATH` y lanzamiento independiente (`Setsid`) de `kitty`, con su sesión por la entrada, o `ghostty` | — |
| `internal/sys/git` | Adaptador | Invocación de `git` (`init`, `clone`, `switch`, `ls-files`, `commit --only`, `diff --quiet` contra `HEAD`, versión, `worktree list/add/remove`, estado completo sin ocultar archivos, `rev-parse`, `for-each-ref`, `show-ref --exists`, `merge-tree`, `commit-tree`, `merge --ff-only`, `update-ref`, transacciones `--stdin` y si `git` está disponible) por `os/exec`, con un ejecutor en el contexto: el del relevo para los repos expuestos, y el del target, con entorno limpio, solo donde `AllowTargetExecution` lo permite (clonado privado, identidad y catálogo) | — |
| `internal/sys/gitrelay` | Adaptador | Protocolo versionado del relevo (mensajes con tamaño), servidor y cliente: Git, procesos como `update-ref --stdin` y operaciones con nombre sobre los archivos de los repos expuestos | `internal/sys/git` |
| `internal/sys/svg` | Adaptador | Dibujar un SVG en píxeles con `rsvg-convert`, opcional: sin él, no hay imagen | — |
| `internal/sys/sshagent` | Adaptador | Invocación de `ssh-agent` y `ssh-add` por `os/exec` | — |
| `internal/sys/remote` | Adaptador de transporte | Arranque por `ssh` (sondeo, subida de la copia, saludo con huella), protocolo con tamaño y JSON (cliente y servidor), reenvío del agente con `-R` para el clonado y para cada ventana (con cierre acotado), reenvío de puertos con `-L`, `attach` con `ssh -t` y una conexión propia por transferencia de `send`/`receive`, en trozos; con la marca «sin preguntas», `BatchMode=yes`; un corte es `target.ssh_failed`. No conoce tipos de dominio | — |
| `internal/archtest` | Pruebas | Verifica fronteras de importación, `os/exec` solo en `internal/sys/*`, paquetes prohibidos, que `internal/sys/remote` no importe el módulo y que solo el puerto y las funciones permitidas accedan al target (`AllowTargetExecution` y lecturas por ruta) | — |

## 4. Límites e Invariantes Globales

- **Transporte según target:** la capa de comandos accede al target solo por su puerto: en local, en el mismo proceso; en remoto, por mensajes a la copia de yoby en el target, que usa el mismo ejecutor. Un corte de la conexión tiene prioridad sobre cualquier otro error (`target.ssh_failed`), y los *keepalives* notan una conexión muerta en menos de un minuto. Los bytes de `send` y `receive` van en remoto por una conexión SSH propia con la copia, no por el protocolo de mensajes ([ADR-0028](adr/0028-envio-y-recepcion-de-archivos.md)). El target remoto tiene el mismo sistema y arquitectura que el host ([ADR-0006](adr/0006-interaccion-entre-host-y-workspace.md) · [ADR-0023](adr/0023-yoby-en-el-target-remoto.md)).
- **Candados y concurrencia:** en cualquier target, en `/tmp/yoby-<uid>/locks/` (workspace, perfil sincronizado, agentes, cuentas de los agentes, agente de una identidad y sus ventanas), así que se excluyen el yoby local del target y los que llegan por SSH; el del catálogo, en el host. El alcance es el del [ADR-0024](adr/0024-modelo-de-uso-y-concurrencia.md).
- **Formato de la raíz:** `yoby.toml` (`format = <n>`) se lee antes de tocar la raíz; uno más nuevo que el binario detiene el comando sin escribir ([ADR-0023](adr/0023-yoby-en-el-target-remoto.md)).
- **Clonado:** en el target, fuera del contenedor, con el agente del perfil del workspace por su socket propio, nunca por `agent.sock` ([ADR-0008](adr/0008-clonado-de-repositorios.md)); en remoto, el del host, reenviado a `/tmp/yoby-<uid>/fwd/<id>/` solo durante el clonado, y un origen local relativo se rechaza ([ADR-0023](adr/0023-yoby-en-el-target-remoto.md)), en la carpeta privada `.yoby/clones` que no se monta; el repo se publica en `repositories/<nombre>` sin reemplazar nada, y un origen local dentro de `workspaces/` se rechaza ([ADR-0021](adr/0021-git-del-workspace-en-un-contenedor-desechable.md)).
- **Git sobre repos expuestos:** un repo en `repositories/` o `lanes/` lo escribe el contenedor, así que yoby nunca corre Git en el target sobre él. Ese Git, y lo que yoby lee o escribe dentro de esos repos, pasa por el relevo, en un contenedor desechable con la imagen del workspace. Sin relevo, el comando falla: nunca vuelve al target ni reporta el fallo como estado de los repos ([ADR-0021](adr/0021-git-del-workspace-en-un-contenedor-desechable.md)). Única excepción: en `workspace delete`, si la imagen del workspace falta o no sirve, los repos quedan como no revisados, que es trabajo en riesgo ([ADR-0033](adr/0033-apagar-y-borrar-workspaces.md)).
- **Aislamiento SSH por perfil:** toda conexión en nombre de un perfil usa un config temporal con `ssh -F` (`IdentityFile none`, `IdentityAgent` del perfil y `UserKnownHostsFile` absoluto), ignorando `~/.ssh/config` y las llaves por defecto ([ADR-0011](adr/0011-configuracion-ssh-generada-por-perfil.md)).
- **Agente SSH en las ventanas:** cada `attach` y `open --here` sostiene el agente del perfil con un candado compartido, y `open` hasta que la ventana que lanzó confirma; la última que se suelta lo detiene. Las lanes y `workspace create` no lo sostienen: usan uno temporal. En remoto, cada ventana lo publica por su propia conexión y la reabre si cae; el target retira la publicación cuando la conexión termina. Orden de los candados: workspace, ventanas, agente. El contenedor solo conoce las claves de los servidores Git del proyecto que ya están en el `known_hosts` del target, en `workspaces/<id>/ssh/`, montada en solo lectura y reescrita en cada `open` ([ADR-0035](adr/0035-agente-ssh-en-el-workspace.md)).
- **Nada pregunta detrás del manager:** lo que el manager lanza en segundo plano lleva la marca «sin preguntas», así que `ssh`, `ssh-add` y `git` fallan en vez de pedir algo por la terminal; para una passphrase, el manager cede la terminal y repite el comando sin la marca ([ADR-0038](adr/0038-manager-de-la-tui.md)).
- **Fuente de verdad:** el catálogo guarda lo deseado. El estado de Docker se consulta en el target. yoby mantiene la elección de experiencia del workspace en su registro del target.
- **Código:** la TUI no tiene lógica propia; solo `internal/sys` usa `os/exec`; solo `internal/commands` aplica planes; se usan los binarios del sistema, no sus SDKs ([ADR-0009](adr/0009-organizacion-del-codigo-y-dependencias-base.md)).
- **Ejecución:** compose corre donde está Docker, con un proyecto por workspace, y yoby nunca lee la configuración de compose ni de devcontainer de los repositorios. Del `mise.toml` del repositorio principal solo lee, sin seguir enlaces simbólicos, lo que revisa una importación explícita y lo que `open` compara con lo aprobado. Los procesos del usuario solo corren en un contenedor listo, con `docker exec --user yoby`, y nunca se construye una imagen por workspace ([ADR-0013](adr/0013-motor-con-docker-compose.md)).
- **Agentes de código:** se instalan solo con su instalador oficial, en un contenedor efímero con el UID del usuario y escritura únicamente en la carpeta de la versión nueva; en el workspace, `user/agents/` va en solo lectura y su versión solo cambia con `yoby agent upgrade`, que conserva la anterior inmediata ([ADR-0015](adr/0015-agentes-de-codigo-en-el-target.md)).
- **Cuentas de los agentes:** las inactivas viven en `user/agent-accounts/<perfil>/<agente>/`, que ningún contenedor monta. Las credenciales no salen del target: el host decide con huellas, estados y nombres, y los errores son mensajes fijos. Cuál está activa se deduce de la credencial en uso, sin anotarlo. Todo comando de cuentas toma el candado de la raíz antes de observar ([ADR-0036](adr/0036-cuentas-de-los-agentes.md)).
- **Imagen de experiencia:** el canal resuelve la imagen actual de yoby. Cada workspace conserva su imagen actual y anterior en `.yoby/experience.json` y `open` usa su imagen registrada. La experiencia local se registra por ID. Las imágenes publicadas incluyen el digest de GHCR con el que yoby las puede recuperar antes de Compose. [ADR-0016](adr/0016-publicacion-y-dotfiles-de-la-experiencia.md) · [ADR-0018](adr/0018-experiencia-de-cada-workspace.md).
- **Capas de mise:** dentro del contenedor, mise ignora la configuración y las tareas de los repositorios y de las lanes, y nunca instala por su cuenta; las capas del perfil, del proyecto y del workspace se montan en solo lectura. La capa del proyecto es un solo TOML efectivo: el manual, que tiene prioridad, más lo aprobado en `mise-imports.toml`; `open` y `project lock` usan la misma. Una tarea importada de archivo (`file`) ejecuta una copia verificada por su huella, y toda tarea importada comprueba su directorio al invocarse. `open` publica `mise/` con pasos anclados a la raíz del target y lee el checkout de la misma forma: ningún componente sigue un enlace simbólico. La preparación, el clonado y `.yoby/` escriben por ruta donde el contenedor no llega, y `open` rechaza antes de empezar una carpeta del workspace que sea un enlace. Las versiones solo cambian con `yoby project lock` o `yoby profile lock`, y lo aprobado solo con `yoby project import-mise --yes` ([ADR-0014](adr/0014-aplicacion-de-las-capas-de-mise.md) · [ADR-0019](adr/0019-importacion-mise-al-catalogo.md)).
- **Contenedor desechable:** lo durable vive en carpetas del target ([ADR-0004](adr/0004-persistencia-y-montaje.md)). Del home solo persisten las carpetas que declara `profile/yoby.toml`, bajo cuatro bases que la imagen prepara (`~/.config`, `~/.local/share`, `~/.local/state`, `~/.cache`): las de nivel `user` en `user/home/`, compartidas por los workspaces del target; las de nivel `identity` en `user/identity-home/<perfil>/`, compartidas por los del mismo perfil de identidad, y las de nivel `workspace` en `workspaces/<id>/home/`; una carpeta que la experiencia ya usa o reserva es un choque ([ADR-0026](adr/0026-carpetas-del-home-persistentes.md) · [ADR-0032](adr/0032-clientes-de-plataformas-y-sesion-por-identidad.md)). La identidad de git se monta en solo lectura en `/etc/yoby/git` desde `workspaces/<id>/git/`, se reescribe en cada `open` sin recrear y la incluye `/etc/gitconfig`, así que el `~/.gitconfig` del perfil y la configuración de un repo la pisan ([ADR-0027](adr/0027-identidad-de-git-del-workspace.md)).
- **Carpetas que el contenedor puede escribir:** ninguna carpeta montada está dentro de otra que el contenedor monta con escritura, y yoby no escribe por ruta dentro de ellas (solo con pasos anclados o sin reemplazo). `open` y `lane open` rechazan un contenedor con montajes anidados (`workspace.unsafe_mounts`) hasta un `open --recreate`. Lo comprueba `internal/workspace/mount_rule_test.go` ([ADR-0022](adr/0022-carpetas-que-el-contenedor-puede-escribir.md)).
- **Lanes, worktrees relativos e integración:** Git es la fuente de verdad de las lanes y nada va al catálogo. `lanes/` se monta en `/workspace/lanes` (escribible) y usa `worktree.useRelativePaths` (Git >= 2.48 en la experiencia, no en el target). `open`, `attach`, `experience upgrade` y `rollback` rechazan imágenes o montajes incompatibles si algún repositorio tiene `extensions.relativeWorktrees` o worktrees en `lanes/`, incluso después de cerrar la última lane. Cada lane corre su propia sesión `lane--<nombre>` en un `ZELLIJ_SOCKET_DIR` privado y los clientes se conectan solo a la instancia viva (sin `--create`). `lane close` comprueba todos los repositorios (incluidos ignorados y operaciones en curso), espera la salida efectiva de zellij, repite la observación antes de retirar los worktrees y conserva siempre las ramas ([ADR-0017](adr/0017-lanes.md)). Al crear cada rama de lane, `lane open` registra `branch.lane/<nombre>.yobyBase`; `lane list`, `lane diff` y `lane apply` necesitan Docker y la imagen del workspace (el relevo), aunque el contenedor esté apagado; nunca integran en HEAD separado ni en la rama por defecto de un auxiliar, usan `merge-tree` sobre un destino virtual sin tocar checkouts ni refs durante la consulta, marcan cada commit con `Yoby-Lane: <nombre> <tip> <base>` y avanzan cada checkout anclado por descriptor sin `reset` ni sobrescritura de ignorados ([ADR-0020](adr/0020-integracion-de-lanes.md)).
- **Secretos:** nunca en el catálogo ni en la imagen; cada workspace accede solo a las identidades que su proyecto permite; nunca se montan el home del host, `~/.ssh` ni el socket de Docker.
- **Un solo dueño por cosa** y **nada se actualiza solo** ([ADR-0001](adr/0001-proposito-y-alcance.md)).
- **Lo que depende del SO del host** va detrás de adaptadores.

## 5. Flujos Principales

### Abrir un workspace (`yoby open`)

```mermaid
sequenceDiagram
    participant U as Usuario
    participant L as yoby (host)
    participant T as Target (directo o ssh)
    participant D as Docker Compose
    participant W as Workspace
    U->>L: yoby open sgaweb-issue-142
    L->>L: lee catálogo y local.toml
    L->>T: toma el candado del proyecto Compose y observa el registro y el contenedor propio
    opt Hyprland, ya hay una ventana principal del workspace y no se pidió --new-window, --here ni --recreate
        L->>U: la enfoca (hyprctl dispatch) y termina, sin tocar Docker ni el target
    end
    L->>T: resuelve y valida la experiencia del workspace; recupera la imagen por digest si falta
    L->>L: perfil sin herramientas ni reemplazos de dotfiles de la experiencia, y lockfiles al día
    L->>T: con el candado del perfil del target, sincroniza profile/ del catálogo a user/profile/
    L->>L: identidad de git: [git] del perfil de identidad o, si no, la global del host
    L->>T: prepara la estructura (y las carpetas persistentes del perfil) y confirma la experiencia si el workspace aún no tiene registro
    L->>L: sostiene el agente del perfil y lo arranca si no hay uno listo (passphrase solo entonces)
    opt primera vez o faltan repos
        T->>T: git clone en .yoby/clones/ (privada) con el agente del perfil (remoto: ssh -R solo mientras clona)
        T->>T: publica en repositories/<repo> sin reemplazar (RENAME_NOREPLACE)
    end
    L->>T: observa el checkout principal (importación de mise: avisos, scripts y directorios)
    L->>T: genera mise/ (capa efectiva, copias verificadas en imported/ y capa del workspace), git/config, ssh/ (claves de los servidores Git) y .yoby/ (compose.json, compose.env)
    T->>D: docker compose up --wait (proyecto yoby-UID-ws)
    D->>W: crea o arranca el contenedor con los bind mounts
    W->>W: el entrypoint ajusta el UID y marca el contenedor listo
    opt el contenedor es propio y usa la imagen del workspace
        L->>W: docker exec: flock + mise install --locked, mise dot apply
    end
    L->>L: deja el .desktop oculto con StartupWMClass y el SVG del ícono del workspace (ícono de la ventana)
    L->>U: abre kitty (clase, título y comando en una sesión por la entrada) o ghostty con la identidad del workspace, y sostiene el agente hasta que la ventana confirme
    U->>T: la ventana publica el agente en agent.sock (remoto: ssh -R propio)
    U->>W: docker exec (remoto: ssh -t a la copia de yoby) → zellij attach
```

### Listar, apagar y borrar workspaces (`yoby workspace list` / `stop` / `delete`)

`list` consulta los targets en paralelo, sin tomar candados; uno que no responde deja sus workspaces en `unknown` con un aviso. En Hyprland, una sola búsqueda de ventanas dice además cuáles tienen la suya abierta en este host; el manager lo marca con `▣`. `stop` detiene el contenedor y no toca datos. `delete`, con el candado del workspace de principio a fin, revisa en el target los repositorios y worktrees que hay en el disco (cambios, commits sin subir y stashes) por el relevo en solo lectura, y pide un sí o no, o el nombre del workspace si se perdería trabajo o algo no se pudo revisar. Después detiene el contenedor, repite la revisión si estaba a salvo, y elimina el contenedor, la red y la carpeta, que aparta como `workspaces/.deleting-<ws>`. Al final quita la ficha del catálogo con un commit: hasta ahí, repetir el comando completa un borrado cortado. [ADR-0033](adr/0033-apagar-y-borrar-workspaces.md).

### Actualizar la experiencia (`yoby experience upgrade` / `rollback`)

Opera sobre el target de `--target` (sin él, la máquina actual); un workspace nombrado de otro target se rechaza antes de conectarse. La revisión compara el origen con la experiencia actual de yoby o con la anterior registrada. Informa las diferencias de contrato y herramientas, los choques con el perfil y el contenedor afectado. Con `--yes`, yoby toma los candados del lote, vuelve a revisar y confirma el origen si faltaba. Elimina por ID el contenedor propio y escribe el registro nuevo de forma atómica. El siguiente `open` crea el contenedor. Tras un upgrade, yoby retira las imágenes publicadas que salieron de `previous` según el inventario de la raíz y las restricciones de Docker. [ADR-0018](adr/0018-experiencia-de-cada-workspace.md).

### Fijar herramientas (`yoby project lock` / `yoby profile lock`)

Con el catálogo válido, la configuración y la identidad de git comprobadas, yoby copia la configuración (en un proyecto, la capa efectiva, sin necesitar el checkout) a una carpeta temporal y ejecuta `mise lock` en un contenedor efímero de la imagen de experiencia (`docker run --rm`, con el UID del usuario). En `project lock`, después toma el candado del proyecto y relee la capa efectiva (`mise.lock_stale` si cambiaron sus herramientas). Luego yoby lee el `mise.lock` resultante y, si cambió, lo escribe en el catálogo con un commit local que solo lo incluye a él. Sin herramientas declaradas no se ejecuta Docker, y un lockfile que sobra se borra.

### Enviar y recibir archivos (`yoby send` / `yoby receive` / `yoby inbox`)

El workspace sale de `--workspace`, de `YOBY_WORKSPACE` o, con `--active-window`, de la ventana activa de Hyprland. Antes de tomar el candado del workspace, `send` abre los archivos del host o lee el portapapeles; una lista de archivos copiada siempre se confirma en el host (terminal o botones de `notify-send`). Con el contenedor listo y su montaje de `inbox/` comprobado, los escribe por el puerto anclados a `inbox/`, sin seguir enlaces ni reemplazar (`-1`, `-2`…), y pega las rutas en el panel con foco del único cliente de la sesión (`zellij action paste --pane-id`); con otro número de clientes, en una lane o sin sesión, van al portapapeles del host. En el target, un contenido que ya está en `inbox/` (mismo tamaño y SHA-256, con un nombre que yoby podría crear), o que ya apareció en el envío, reusa ese archivo y descarta la copia nueva: cada contenido tiene una sola ruta. `receive` lee un archivo regular como el usuario del contenedor (`docker exec`) y lo publica en el host sin reemplazar (`RENAME_NOREPLACE`); con `--clipboard`, lo deja además en el portapapeles del host (una imagen con su tipo, otro archivo como `text/uri-list`). `inbox list` e `inbox clean` no necesitan el contenedor: el target lista por el puerto los archivos regulares de `inbox/` con su `dev:ino`, el host elige por antigüedad y confirma, y el target borra solo los que siguen siendo los mismos, con un resultado por archivo; `clean` toma el candado del workspace. Las ventanas que abre yoby dejan escribir el portapapeles (OSC 52) pero no leerlo, y kitty agrega `ctrl+alt+v` → `yoby send --notify`. [ADR-0028](adr/0028-envio-y-recepcion-de-archivos.md) · [ADR-0029](adr/0029-contenido-repetido-y-limpieza-de-inbox.md).

### Rutas señaladas (`yoby view` / `receive --from-pane`)

Una ruta que se ve en la ventana llega por un atajo de kitty (`kitten hints`) o del portapapeles del host, que se exige con forma de ruta antes de conectarse. Por el puerto, yoby lee la carpeta del panel con foco (`list-clients` y `list-panes -j`) y comprueba los candidatos en el contenedor con un script fijo: primero esa carpeta, después los repositorios del workspace. `view` abre el editor de mise del workspace en un panel o una pestaña nuevos de la sesión (`new-pane`/`new-tab` con un comando fijo) y comprueba que siga vivo; `receive --downloads` publica en la carpeta de descargas del workspace con un nombre libre y `--open` abre lo recibido en el host según su firma y su extensión, fuera del candado. `yoby workspace settings` edita el lugar y la carpeta por workspace en `local.toml`. [ADR-0031](adr/0031-abrir-y-traer-rutas-del-workspace.md).

### Reenviar puertos (`yoby forward`)

Corre en primer plano: elige los puertos en `127.0.0.1` del host, observa el contenedor y reenvía a su IP de Docker, con un proxy TCP propio en local o un `ssh -L` en una conexión propia en remoto. No publica puertos ni recrea el contenedor. Para una aplicación que escucha solo en `localhost`, arranca en el contenedor un puente `socat`, reconocible por su línea de comandos exacta, y lo detiene al terminar. Cada pocos segundos vuelve a observar sin la exclusión, que solo toma al empezar, al cambiar puentes y al reconectar; mientras no hay contenedor observado no reenvía nada. [ADR-0030](adr/0030-reenvio-de-puertos.md).

### Importar mise (`yoby project import-mise`)

La revisión lee el `mise.toml` del repositorio principal en el checkout de un workspace del proyecto, leído por el puerto de su target (local o remoto), y lo compara con lo aprobado y con el TOML manual: altas, cambios, bajas, conflictos y entradas fuera del subconjunto importable. No escribe nada. Con `--yes`, bajo el candado del proyecto, relee el origen y el catálogo y registra `projects/<id>/mise-imports.toml` (o su retiro con `--clear`) en un commit local que solo lo incluye a él. [ADR-0019](adr/0019-importacion-mise-al-catalogo.md).

### Instalar o actualizar agentes (`yoby agent install` / `yoby agent upgrade`)

Sobre el target de `--target` (sin él, la máquina actual), con el catálogo y `local.toml` válidos, los agentes definidos (antes de conectarse) y la raíz segura, yoby solo usa Docker si queda algo por instalar o actualizar. Con el candado de los agentes del target, instala primero Node si algún agente lo pide y después cada agente en una carpeta nueva, `user/agents/<agente>/releases/<n>/`: ejecuta su instalador oficial y `--version` en contenedores efímeros de la imagen de experiencia. Si la versión cambió, registra la versión, cambia `current` de forma atómica, escribe el envoltorio en `user/agents/bin/` y borra lo anterior a la versión previa; si no, borra la carpeta nueva. Un agente que falla no detiene a los demás. Los workspaces en marcha ven el cambio sin recrearse.

### Cambiar la cuenta de un agente (`yoby agent account save` / `use` / `list`)

`--workspace` da el perfil y el target; no hace falta Docker ni que el workspace esté en marcha. Con el candado de las cuentas, observa la sesión en uso y las guardadas, y aplica un plan anclado: `use` pone al día lo guardado de la cuenta en uso y después reemplaza solo la credencial, así que las conversaciones y la configuración siguen; en un segundo plan repone el nombre que muestra Claude, y si falla es un aviso. `use --new` guarda la cuenta en uso, quita la sesión, suelta el candado y mira cada pocos segundos hasta que el usuario inicia la otra, que guarda con el nombre pedido; sin terminal o con `--json` no espera. `use` nombra, desde el catálogo, los otros workspaces del mismo perfil y target, que cambian también ([ADR-0036](adr/0036-cuentas-de-los-agentes.md)).

### Gestionar e integrar lanes (`yoby lane open` / `list` / `diff` / `apply` / `close` y `yoby attach --lane`)

Todas las mutaciones de lanes (`open`, `apply`, `close`) comparten el candado del proyecto Compose del workspace. Cada comando abre una sesión del relevo: un contenedor desechable con la imagen del workspace (`lane open` usa la de `open`; los demás la buscan solo en el Docker local), sin red, que monta `repositories/` y `lanes/` en sus mismas rutas y recibe en el saludo la identidad global leída en el target; todo el Git y las lecturas y escrituras de yoby en esos repos pasan por él. `lane open` comprueba la capacidad `relative-worktrees` y el montaje `/workspace/lanes`, prepara el contenedor como `open` (arrancándolo si hace falta), crea o reabre (`--resume`) los worktrees relativos en `lanes/<nombre>/<repo>` con rama `lane/<nombre>` registrando `branch.lane/<nombre>.yobyBase` al crearla (reversión segura si un repo falla), prepara la sesión de zellij en el repo principal de la lane con un `ZELLIJ_SOCKET_DIR` privado y abre la terminal con título `yoby · <ws> · <lane>` (`YOBY_LANE`) o se conecta con `--here` tras liberar el candado. `lane list` observa catálogo, sistema de archivos y Git por el relevo, sin `merge-tree`, derivando el estado de integración por commits y marcas `Yoby-Lane`. `lane diff` (con la lane abierta o cerrada) resuelve la base (`--base` > `yobyBase` > reflog), analiza la historia (caso A/B, marcas válidas y ambigüedad) y calcula el resultado con `git merge-tree --write-tree` contra un destino virtual sin tocar checkouts ni refs. `lane apply` (bajo el candado del proyecto) ejecuta el preflight todo-o-nada por precedencia fija en todos los repos, ancla por descriptor (`O_NOFOLLOW`) cada checkout y `.git`, construye el commit con `commit-tree` marcado con `Yoby-Lane`, avanza con `merge --ff-only --no-overwrite-ignore --no-autostash`, cierra la verificación bajo `git update-ref --stdin` (`verify HEAD` + `prepare`/`abort`) y, ante un lock exacto de la rama esperada con el índice ya avanzado, recupera una sola vez mediante CAS transaccional condicionado a `HEAD`; ante un fallo parcial conserva lo ya integrado para permitir el reintento. `lane close` valida todos los repos, detiene y limpia la sesión viva si el contenedor corre (sin arrancarlo si está detenido), revalida el estado y retira los worktrees conservando las ramas y su registro de base. [ADR-0017](adr/0017-lanes.md) · [ADR-0020](adr/0020-integracion-de-lanes.md) · [ADR-0021](adr/0021-git-del-workspace-en-un-contenedor-desechable.md).

## 6. Decisiones Fundacionales (ADRs Vigentes)

Detalle y *trade-offs* en [`adr/`](adr/) (plantilla: `adr/0000-plantilla.md`).

| ADR | Decisión |
| :--- | :--- |
| [0001](adr/0001-proposito-y-alcance.md) | Propósito, principios y alcance de la v0.1 |
| [0002](adr/0002-lenguaje-y-runtime-del-launcher.md) | Go + Bubble Tea, binario estático único |
| [0003](adr/0003-arquitectura-base-y-motor-de-ejecucion.md) | SSH, contenedor desechable con zellij; el motor lo reemplaza el 0013 |
| [0004](adr/0004-persistencia-y-montaje.md) | Carpetas del target por categoría, `~` generado (salvo las carpetas persistentes del perfil: 0026) |
| [0005](adr/0005-mise-como-motor-de-capas.md) | mise como motor de capas y reglas de personalización |
| [0006](adr/0006-interaccion-entre-host-y-workspace.md) | Portapapeles, archivos, forwarding, túneles y agente SSH (portapapeles y archivos: 0028; puertos: 0030; agente: 0035) |
| [0007](adr/0007-formato-del-catalogo.md) | Catálogo en TOML, un archivo por entidad, en git |
| [0008](adr/0008-clonado-de-repositorios.md) | Clonado en el target con el agente del perfil (en remoto, el del host reenviado: 0023) |
| [0009](adr/0009-organizacion-del-codigo-y-dependencias-base.md) | Slices, núcleo que produce planes, adaptadores; cobra, go-toml/v2, testscript |
| [0010](adr/0010-un-target-es-una-maquina.md) | Un target es una máquina; `local.toml` declara cuál es la actual |
| [0011](adr/0011-configuracion-ssh-generada-por-perfil.md) | Configuración SSH generada (`ssh -F`) al actuar en nombre de un perfil |
| [0012](adr/0012-runtime-del-target.md) | Runtime del target fijado por yoby (reemplazado por el 0013) |
| [0013](adr/0013-motor-con-docker-compose.md) | Motor con Docker Compose: un proyecto por workspace, ajuste de UID en el *entrypoint* de la imagen |
| [0014](adr/0014-aplicacion-de-las-capas-de-mise.md) | Aplicación de las capas de mise en cada `open`, configuración de los repositorios ignorada y lockfiles generados en un contenedor efímero |
| [0015](adr/0015-agentes-de-codigo-en-el-target.md) | Agentes de código con su instalador oficial en `user/agents/`, montados en solo lectura, sin autoactualización y con sesión por perfil |
| [0016](adr/0016-publicacion-y-dotfiles-de-la-experiencia.md) | Publicación de la experiencia en GHCR con canales, herramientas con lockfile y dotfiles sin choques |
| [0017](adr/0017-lanes.md) | Lanes dentro de un workspace: worktrees relativos en `lanes/`, compatibilidad de experiencia y sesiones aisladas de zellij |
| [0018](adr/0018-experiencia-de-cada-workspace.md) | Experiencia por workspace, actualización con revisión previa y vuelta a la imagen anterior |
| [0019](adr/0019-importacion-mise-al-catalogo.md) | Importación de herramientas y tareas de mise al catálogo como un registro aparte y un TOML efectivo |
| [0020](adr/0020-integracion-de-lanes.md) | Integración de lanes en la copia principal: base registrada, destino virtual con `merge-tree`, marca `Yoby-Lane` y avance verificado |
| [0021](adr/0021-git-del-workspace-en-un-contenedor-desechable.md) | Git sobre los repos expuestos en un contenedor desechable con un relevo, sin red; clonado privado y publicación sin reemplazo |
| [0022](adr/0022-carpetas-que-el-contenedor-puede-escribir.md) | Carpetas que el contenedor puede escribir: agente SSH en `user/ssh-agents/<perfil>/` en solo lectura, sin montajes anidados ni escrituras por ruta dentro de ellas |
| [0023](adr/0023-yoby-en-el-target-remoto.md) | yoby en el target remoto: copia del binario como servidor por SSH, protocolo con tamaño y JSON, aplicación retenida, candados en `/tmp/yoby-<uid>/locks/` y formato de la raíz |
| [0024](adr/0024-modelo-de-uso-y-concurrencia.md) | Modelo de uso y concurrencia: una cuenta = una persona y su catálogo, uno o varios hosts, comandos a mano |
| [0025](adr/0025-configuracion-de-zellij-del-perfil.md) | Configuración de zellij del perfil: si el perfil despliega `~/.config/zellij/config.kdl`, las sesiones se crean con ella (`ZELLIJ_CONFIG_FILE`), sin que yoby la lea; fish en el `PATH` del sistema |
| [0026](adr/0026-carpetas-del-home-persistentes.md) | Carpetas del home persistentes declaradas por el perfil, bajo cuatro bases que la imagen prepara (niveles: 0032) |
| [0027](adr/0027-identidad-de-git-del-workspace.md) | Identidad de git del workspace: `[git]` del perfil de identidad o la global del host, montada en `/etc/yoby/git` e incluida desde `/etc/gitconfig` |
| [0028](adr/0028-envio-y-recepcion-de-archivos.md) | Envío y recepción de archivos: `inbox/` anclada sin reemplazo, conexión SSH propia en remoto, rutas pegadas en la sesión, confirmación en el host de las listas del portapapeles, y lectura del portapapeles negada al workspace |
| [0029](adr/0029-contenido-repetido-y-limpieza-de-inbox.md) | Contenido repetido y limpieza de `inbox/`: reuso comparado en el target, listado y borrado anclados con `dev:ino` y resultado por archivo, y `receive --clipboard` |
| [0030](adr/0030-reenvio-de-puertos.md) | Reenvío de puertos: `forward` en primer plano solo en `127.0.0.1`, puente `socat` para las aplicaciones en `localhost`, puerto local libre automático y reconexión |
| [0031](adr/0031-abrir-y-traer-rutas-del-workspace.md) | Abrir y traer rutas del workspace: rutas señaladas resueltas en el contenedor, `view` con el editor del workspace en la sesión, descargas con nombre libre y apertura en el host por tipo, atajos de kitty |
| [0032](adr/0032-clientes-de-plataformas-y-sesion-por-identidad.md) | Clientes de plataformas (`gh`, `glab`…) fuera de la imagen, en la capa de mise del perfil, y niveles de las carpetas persistentes: `user`, `identity` y `workspace` |
| [0033](adr/0033-apagar-y-borrar-workspaces.md) | Apagar y borrar workspaces: borrar elimina todo, con revisión del trabajo en riesgo y confirmación proporcional |
| [0034](adr/0034-editor-por-defecto-de-la-experiencia.md) | Editor por defecto de la experiencia: `yoby-editor` abre el editor de las capas de mise, o `nvim`, para zellij, git y lo que corre sin mise activado |
| [0035](adr/0035-agente-ssh-en-el-workspace.md) | Agente SSH en el workspace: vive mientras haya una ventana, una conexión por ventana remota, y claves de los servidores Git tomadas del `known_hosts` del target |
| [0036](adr/0036-cuentas-de-los-agentes.md) | Cuentas de los agentes: varias por agente y perfil, y el cambio reemplaza solo la credencial, en el target |
| [0037](adr/0037-labels-e-icono-de-los-proyectos.md) | Labels e ícono de los proyectos: sus workspaces heredan las labels (el ícono de cada workspace lo decide el ADR-0042), un filtro no nombra lo que deja fuera, y el ícono se guarda como estilo y semilla de DiceBear |
| [0042](adr/0042-icono-de-cada-workspace.md) | Ícono de cada workspace: propio, por defecto la familia del ícono de su proyecto con el nombre del workspace como semilla, calculado y no escrito; lo usan su ventana y el manager |
