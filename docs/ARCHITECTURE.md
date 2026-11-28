# Arquitectura de `yoby`

> **Regla de mantenimiento:** Este documento es un **mapa vivo del sistema actual** (máximo 1–2 páginas), no un tutorial ni un registro histórico. Debe revisarse y actualizarse antes de archivar cualquier cambio que altere módulos, límites o flujos.

> **Estado:** diseño aceptado (ADR-0001 a ADR-0009); todavía no hay implementación.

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

| Término | Significado |
| :--- | :--- |
| **Host personal** | La máquina del usuario, donde corren el launcher y la terminal (kitty o ghostty). |
| **Catálogo** | Repositorio git en `~/.config/yoby/catalog/` con las definiciones del usuario en TOML: perfil, identidades, targets, proyectos y workspaces. Sin secretos ni estado. Lo propio de cada máquina va aparte, en `~/.config/yoby/local.toml`. |
| **Experiencia** | Versión opinada y versionada de yoby: una imagen OCI (Debian, herramientas, defaults, zellij) más la configuración de terminal del host que la acompaña. |
| **Perfil** | Personalización del usuario sobre la experiencia, común a todo yoby: configuración de herramientas, tema y herramientas personales. |
| **Proyecto** (*project* en el CLI y el código) | Definición de lo que se trabaja: repositorios, herramientas, servicios, túneles, identidades permitidas e identidad visual base. |
| **Workspace** | Un proyecto materializado en un target: contenedor, carpetas, rama y sesión. Un proyecto puede tener varios. |
| **Target** | Dónde corre un workspace: el host local o un servidor accesible por SSH, con Docker. |
| **Perfil de identidad** | Conjunto de cuentas (por ejemplo, de cliente o personales) que usan los agentes de un workspace. |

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

## 4. Límites e Invariantes Globales

- **Transporte según target:** en el local, yoby actúa directo (`devcontainer`, `cp`, agente del perfil en la carpeta `agent/` montada, IP del contenedor); en los remotos, por SSH (`ssh`, `scp`, `ssh -R`, `ssh -L`). La capacidad es la misma; cambia solo el transporte.
- **Clonado de repositorios:** al crear el workspace, yoby clona sus repositorios en `workspaces/<workspace>/repositories/` **en el target, fuera del contenedor**, con el agente del perfil de identidad del workspace. Los archivos quedan con el UID del usuario del target.
- **Una fuente de verdad por tema:** el catálogo guarda el estado deseado; el estado observado se consulta en los targets (Docker y etiquetas) y nunca se guarda.
- **La TUI no tiene lógica propia:** llama, en el mismo proceso, a la capa de comandos del CLI y usa su resultado estructurado.
- **Binarios del sistema:** yoby invoca `ssh`, `scp`, `docker`, `devcontainer` y `git`; no usa sus SDKs ni reimplementa sus protocolos.
- **Yoby nunca lee** el `devcontainer.json` ni la configuración de mise de los repositorios.
- **El CLI de devcontainer corre donde está Docker**, nunca desde el host contra un Docker remoto.
- **El contenedor es desechable:** lo durable vive en carpetas del target ([ADR-0004](adr/0004-persistencia-y-montaje.md)). La configuración de capas del proyecto y del workspace la genera yoby en `workspaces/<workspace>/mise/` y se monta en solo lectura en `/workspace/.mise/` ([ADR-0005](adr/0005-mise-como-motor-de-capas.md)).
- **Secretos:** nunca en el catálogo ni en la imagen. Un workspace solo accede a las identidades que su proyecto permite.
- **Nunca se montan** el home del host, `~/.ssh` ni el socket de Docker.
- **Un solo dueño por cosa:** la experiencia fija herramientas y versiones; el proyecto, las suyas; el perfil, la configuración personal; el workspace, su identidad visual.
- **Nada se actualiza solo:** experiencia, herramientas, agentes y runtime del target cambian solo por acción del usuario.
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

- [ADR-0001: Propósito y alcance de yoby](adr/0001-proposito-y-alcance.md): principios, alcance de la v0.1 y fronteras del producto.
- [ADR-0002: Lenguaje y runtime del launcher](adr/0002-lenguaje-y-runtime-del-launcher.md): Go + Bubble Tea, binario estático único y uso de los binarios del sistema.
- [ADR-0003: Arquitectura base y motor de ejecución](adr/0003-arquitectura-base-y-motor-de-ejecucion.md): SSH del sistema, CLI de devcontainer en el target, contenedor desechable con zellij y distribución por registro OCI.
- [ADR-0004: Persistencia y montaje](adr/0004-persistencia-y-montaje.md): carpetas del target por categoría en dos niveles (usuario y workspace), `~` generado y perfil en solo lectura.
- [ADR-0005: mise como motor de capas](adr/0005-mise-como-motor-de-capas.md): experiencia, perfil, proyecto y workspace combinados por mise dentro del contenedor, con reglas de personalización.
- [ADR-0006: Interacción entre el host personal y el workspace](adr/0006-interaccion-entre-host-y-workspace.md): portapapeles por OSC 52, `yoby send`/`receive`, port forwarding, túneles supervisados y agente SSH por perfil de identidad.
- [ADR-0007: Formato del catálogo](adr/0007-formato-del-catalogo.md): TOML, un archivo por entidad en un repositorio git, `local.toml` por máquina y commits locales sin push automático.
- [ADR-0008: Clonado de repositorios](adr/0008-clonado-de-repositorios.md): en el target, fuera del contenedor, con el agente del perfil del workspace.
- [ADR-0009: Organización del código y dependencias base](adr/0009-organizacion-del-codigo-y-dependencias-base.md): monolito modular por slices, núcleo funcional que produce planes, adaptadores en `internal/sys`, *parse, don't validate*; cobra, go-toml/v2 y testscript.
- Consultar el detalle y *trade-offs* en `docs/adr/` (plantilla en `docs/adr/0000-plantilla.md`).
