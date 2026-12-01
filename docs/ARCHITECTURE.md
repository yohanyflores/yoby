# Arquitectura de `yoby`

> **Regla de mantenimiento:** Este documento es un **mapa vivo del sistema actual** (máximo 1–2 páginas), no un tutorial ni un registro histórico. Debe revisarse y actualizarse antes de archivar cualquier cambio que altere módulos, límites o flujos.

> **Estado:** núcleo CLI, catálogo, targets, perfiles de identidad, `workspace create`, runtime fijado, imagen mínima de experiencia, `yoby open` y `yoby attach` en local implementados (ADR-0001 a ADR-0012); capas de mise, targets remotos, interacción y TUI pendientes.

## 1. Visión del Sistema

Yoby es una plataforma *terminal-first* de gestión de workspaces: entornos de trabajo aislados que corren en contenedores, en la máquina local o en servidores remotos, con la misma experiencia en ambos casos. Un launcher en el host personal orquesta los targets: el local de forma directa y los remotos por SSH. En cada target, el CLI de devcontainer crea el contenedor a partir de una configuración que genera yoby. El estado durable vive en carpetas del target y el contenedor es desechable.

```mermaid
flowchart LR
    subgraph HP["Host personal (Linux)"]
        L["yoby (CLI/TUI)"]
        CAT["Catálogo (git)"]
        T["kitty / ghostty"]
    end
    subgraph TG["Target (local o remoto)"]
        RT["runtime: Node + CLI devcontainer"]
        F["Carpetas de yoby (user/, projects/, workspaces/)"]
        subgraph WS["Workspace (contenedor desechable)"]
            Z["zellij + herramientas + agentes"]
        end
        SV["Servicios (compose)"]
    end
    REG["Registro OCI (experiencia)"]
    L --> CAT
    L -- "directo (local) / ssh (remoto)" --> RT
    RT --> WS
    RT --> SV
    F -- "bind mounts" --> WS
    REG -- "docker pull" --> WS
    T -- "devcontainer exec (vía ssh en remoto)" --> Z
```

## 2. Glosario

Los términos del dominio (host personal, catálogo, experiencia, perfil, proyecto, workspace, target y perfil de identidad) están definidos en [`GLOSARIO.md`](GLOSARIO.md).

## 3. Mapa de Componentes y Responsabilidades

| Componente | Dónde vive | Responsabilidad | Depende de |
| :--- | :--- | :--- | :--- |
| Launcher (`yoby`, CLI) | Host personal | Comandos, generación de configuración y orquestación de targets (directa en local, por SSH en remoto); salida `--json` | `ssh`, `git`, catálogo |
| TUI | Host personal (mismo binario) | Interfaz interactiva; solo invoca comandos del CLI | CLI |
| Adaptadores del host | Host personal | Abrir la terminal con la identidad del workspace, portapapeles, atajos e integración de escritorio | SO y escritorio |
| Agentes SSH por perfil | Host personal | Un `ssh-agent` por perfil de identidad, publicado una vez por (target, perfil) en la carpeta `agent/`: con `ssh-agent -a` dentro de ella (local) o con `ssh -R` (remoto) | `ssh-agent` |
| Runtime del target | Target, `user/runtime/` | Node y CLI de devcontainer en versiones fijadas por yoby | — |
| Motor (CLI de devcontainer) | Target | Crear y recrear contenedores con la configuración de `.yoby/` | Docker |
| Experiencia | Registro OCI → target | Imagen versionada con herramientas, defaults y `config.kdl` de zellij | — |
| Contenedor del workspace | Target | Entorno aislado y desechable; mantiene la sesión de zellij | Experiencia, carpetas del target |
| Servicios auxiliares | Target (compose) | Bases de datos y almacenamiento; datos en `services/` | Motor |
| Supervisor de túneles | Dentro del contenedor (binario de yoby desde `user/bin/`, montado en `/opt/yoby/bin`) | Mantener los túneles de salida del proyecto, reconectarlos y recordar cuáles estaban activos | `ssh`, perfil de identidad |

### Paquetes del launcher (`go.mod`)

| Paquete | Tipo (ADR-0009) | Responsabilidad | Puede importar |
| :--- | :--- | :--- | :--- |
| `cmd/yoby` | Entrada | Arma y ejecuta el CLI | `internal/cli` |
| `internal/cli` | Driver | Flags, subcomandos, presentación en texto o JSON y códigos de salida | `internal/commands` |
| `internal/tui` | Driver | Reservado (`doc.go`) para la TUI; sujeto a fronteras desde el inicio | `internal/commands` |
| `internal/commands` | Fachada | Casos de uso con resultado o error tipado; único que aplica planes | `internal/catalog`, `internal/config`, `internal/experience`, `internal/identity`, `internal/plan`, `internal/sys/local`, `internal/target`, `internal/terminal`, `internal/workspace` |
| `internal/catalog` | Slice | Tipos de dominio válidos por construcción, validación, carga, refs de `local.toml` y planes del catálogo | `internal/config`, `internal/plan` |
| `internal/experience` | Slice | Núcleo puro: referencia local de la imagen de experiencia esperada | — |
| `internal/target` | Slice | Núcleo puro: resuelve targets, rutas y versiones/checksums/plan del runtime (`user/runtime/`) | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/identity` | Slice | Núcleo puro: validaciones del perfil, plan del `ssh-agent` y config SSH generado (`ssh -F`) | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/terminal` | Slice | Núcleo puro: elección de terminal (`kitty`/`ghostty`), identidad de ventana y plan de lanzamiento | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/workspace` | Slice | Borde (`os.Stat`) y núcleo puro de `workspace create`, `open` (`devcontainer.json`, etiquetas y plan) y `attach` | `internal/catalog`, `internal/config`, `internal/experience`, `internal/identity`, `internal/plan`, `internal/target` |
| `internal/config` | Base compartida | Rutas XDG (config y caché), esquema estricto (`this_target`, `terminal`, identidades) y edición atómica de `local.toml` | — |
| `internal/plan` | Base compartida | Pasos de plan (incluidos puntos de control, runtime, devcontainer, attach y terminal) y `AlwaysSteps` | — |
| `internal/sys/local` | Adaptador | Ejecutor local con `AlwaysSteps`, puntos de control, deshacer en orden inverso, detección de TTY y reexportación de observaciones | `internal/plan`, `internal/sys/devcontainer`, `internal/sys/docker`, `internal/sys/download`, `internal/sys/git`, `internal/sys/sshagent`, `internal/sys/terminal` |
| `internal/sys/docker` | Adaptador | Invocación de `docker` (`info`, `image inspect`, búsqueda e inspección de contenedores por etiqueta) | — |
| `internal/sys/devcontainer` | Adaptador | Invocación del CLI de devcontainer fijado (`up` con `--log-format json`, `exec` y sesión interactiva con manejo de señales) | — |
| `internal/sys/download` | Adaptador | Descarga con `net/http` a la caché local y verificación de checksums (SHA-256 y `sha512` SRI) | — |
| `internal/sys/terminal` | Adaptador | Detección en `PATH` y lanzamiento independiente (`Setsid`) de `kitty` o `ghostty` | — |
| `internal/sys/git` | Adaptador | Invocación de `git` (`init`, `clone`, `switch`, `commit --only`) por `os/exec` | — |
| `internal/sys/sshagent` | Adaptador | Invocación de `ssh-agent` y `ssh-add` por `os/exec` | — |
| `internal/archtest` | Pruebas | Verifica fronteras de importación, `os/exec` solo en `internal/sys/*` y paquetes prohibidos | — |

## 4. Límites e Invariantes Globales

- **Transporte según target:** el local se opera directo y los remotos por SSH; la capacidad es la misma ([ADR-0006](adr/0006-interaccion-entre-host-y-workspace.md)).
- **Clonado:** en el target, fuera del contenedor, con el agente del perfil del workspace ([ADR-0008](adr/0008-clonado-de-repositorios.md)).
- **Aislamiento SSH por perfil:** toda conexión en nombre de un perfil usa un config temporal con `ssh -F` (`IdentityFile none`, `IdentityAgent` del perfil y `UserKnownHostsFile` absoluto), ignorando `~/.ssh/config` y las llaves por defecto ([ADR-0011](adr/0011-configuracion-ssh-generada-por-perfil.md)).
- **Fuente de verdad:** el catálogo guarda lo deseado; lo observado se consulta en los targets y nunca se guarda.
- **Código:** la TUI no tiene lógica propia; solo `internal/sys` usa `os/exec`; solo `internal/commands` aplica planes; se usan los binarios del sistema, no sus SDKs ([ADR-0009](adr/0009-organizacion-del-codigo-y-dependencias-base.md)).
- **Ejecución:** el CLI de devcontainer corre donde está Docker, y yoby nunca lee el `devcontainer.json` ni la configuración de mise de los repositorios.
- **Contenedor desechable:** lo durable vive en carpetas del target ([ADR-0004](adr/0004-persistencia-y-montaje.md)).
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
    participant D as CLI devcontainer + Docker
    participant W as Workspace
    U->>L: yoby open sgaweb-issue-142
    L->>L: lee catálogo y local.toml
    opt primer uso del target
        L->>T: instala Node y el CLI de devcontainer fijados en user/runtime/ (ADR-0012)
    end
    L->>T: sincroniza perfil a user/profile/
    L->>T: publica el agente del perfil (local: monta / remoto: ssh -R)
    L->>T: genera .yoby/ (devcontainer.json, compose) y mise/
    opt primera vez o faltan repos
        T->>T: git clone en repositories/ con el agente del perfil
    end
    T->>D: devcontainer up (si no está corriendo)
    D->>W: crea el contenedor con los bind mounts
    W->>W: aplica capas: experiencia, perfil, proyecto y workspace
    L->>U: abre kitty/ghostty con la identidad del workspace
    U->>W: devcontainer exec (remoto: vía ssh) → zellij attach
```

## 6. Decisiones Fundacionales (ADRs Vigentes)

Detalle y *trade-offs* en [`adr/`](adr/) (plantilla: `adr/0000-plantilla.md`).

| ADR | Decisión |
| :--- | :--- |
| [0001](adr/0001-proposito-y-alcance.md) | Propósito, principios y alcance de la v0.1 |
| [0002](adr/0002-lenguaje-y-runtime-del-launcher.md) | Go + Bubble Tea, binario estático único |
| [0003](adr/0003-arquitectura-base-y-motor-de-ejecucion.md) | SSH, CLI de devcontainer en el target, contenedor desechable con zellij |
| [0004](adr/0004-persistencia-y-montaje.md) | Carpetas del target por categoría, `~` generado |
| [0005](adr/0005-mise-como-motor-de-capas.md) | mise como motor de capas y reglas de personalización |
| [0006](adr/0006-interaccion-entre-host-y-workspace.md) | Portapapeles, archivos, forwarding, túneles y agente SSH |
| [0007](adr/0007-formato-del-catalogo.md) | Catálogo en TOML, un archivo por entidad, en git |
| [0008](adr/0008-clonado-de-repositorios.md) | Clonado en el target con el agente del perfil |
| [0009](adr/0009-organizacion-del-codigo-y-dependencias-base.md) | Slices, núcleo que produce planes, adaptadores; cobra, go-toml/v2, testscript |
| [0010](adr/0010-un-target-es-una-maquina.md) | Un target es una máquina; `local.toml` declara cuál es la actual |
| [0011](adr/0011-configuracion-ssh-generada-por-perfil.md) | Configuración SSH generada (`ssh -F`) al actuar en nombre de un perfil |
| [0012](adr/0012-runtime-del-target.md) | Runtime del target fijado por yoby, instalado al primer uso |
| [0013](adr/0013-motor-con-docker-compose.md) | Motor con Docker Compose: un proyecto por workspace, ajuste de UID en el *entrypoint* de la imagen (propuesto) |
