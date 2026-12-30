# ADR-0004: Persistencia y montaje

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0013](./0013-motor-con-docker-compose.md), [ADR-0017](./0017-lanes.md), [ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md), [ADR-0026](./0026-carpetas-del-home-persistentes.md), [ADR-0033](./0033-apagar-y-borrar-workspaces.md), [ADR-0046](./0046-worktrees-del-workspace.md) y [ADR-0049](./0049-servicios-del-workspace.md)
- **Fecha:** 2026-11-27

## Contexto

El [ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md) define el contenedor del workspace como desechable: se recrea al cambiar de experiencia o ante cualquier fallo. Lo que debe sobrevivir (código, credenciales, herramientas instaladas, datos de servicios) tiene que vivir fuera de él, y debe poder inspeccionarse y respaldarse con herramientas normales. Los spikes mostraron dos trampas. Si se persiste `~` completo, los defaults viejos de la experiencia quedan pegados aunque la imagen cambie. Y al hacer un bind mount, Docker crea como root los directorios padres que no existen, de modo que el usuario del contenedor no puede escribir en ellos. Además, algunas cosas son del usuario (agentes, credenciales, caché de herramientas) y conviene compartirlas entre sus workspaces, mientras que otras son de cada workspace.

## Opciones Consideradas

1. **Volúmenes de Docker** — Gestionados por Docker / opacos: no se inspeccionan ni se respaldan con herramientas normales, y quedan atados al daemon.
2. **Persistir `~` completo** — Simple / los defaults viejos de la experiencia quedan pegados, y mezcla en un solo lugar estado, caché y secretos.
3. **Carpetas explícitas en el target, por categoría y en dos niveles (usuario y workspace), montadas como bind mounts** — Inspeccionables, respaldables y con permisos por categoría / hay que diseñar y mantener la estructura.

## Decisión

Elegimos la **opción 3**.

```mermaid
flowchart LR
    subgraph R["Raíz de yoby en el target (700)"]
        subgraph U["user/ (compartido entre workspaces)"]
            UP["profile/"]
            UM["mise/"]
            UA["agents/"]
            UR["runtime/"]
            UB["bin/"]
            UI["identities/&lt;perfil&gt;/"]
        end
        subgraph P["projects/&lt;proyecto&gt;/"]
            PS["services/ (compartidos)"]
        end
        subgraph W["workspaces/&lt;workspace&gt;/"]
            WY[".yoby/"]
            WR["repositories/"]
            WI["inbox/"]
            WB["sandbox/"]
            WT["state/"]
            WM["mise/"]
            WS["services/"]
        end
    end
    subgraph C["Contenedor del workspace (desechable)"]
        CP["~/.config/mise (solo lectura)"]
        CM["~/.local/share/mise"]
        CA["~/.local/share/yoby/agents"]
        CI["/persistent/identities/&lt;perfil&gt;"]
        CR["/workspace/repositories"]
        CIN["/workspace/inbox"]
        CS["/workspace/sandbox"]
        CT["/persistent/state"]
        CB["/opt/yoby/bin (solo lectura)"]
        CMS["/workspace/.mise (solo lectura)"]
    end
    UP --> CP
    UM --> CM
    UA --> CA
    UI -- "solo las permitidas" --> CI
    WR --> CR
    WI --> CIN
    WB --> CS
    WT --> CT
    UB --> CB
    WM --> CMS
    WS -. "servicios de compose" .-> SV["Contenedores de servicios"]
    PS -. "shared: project" .-> SV
    UR -. "lo usa yoby en el target" .-> WY
```

### Raíz y niveles

- **Raíz:** cada usuario SSH tiene su raíz de yoby en el target, por defecto `~/.local/share/yoby` (configurable por target), con permisos `700`.
- **`user/`**, compartido entre todos los workspaces del usuario en ese target:
  - `profile/`: copia del perfil del catálogo, que yoby sincroniza al abrir un workspace. Se monta **solo lectura**; el perfil se modifica desde el catálogo.
  - `mise/`: instalaciones y caché de mise. Las herramientas no se vuelven a descargar al recrear el contenedor.
  - `agents/`: binarios de los agentes, sin secretos. Al actualizar un agente cambia para todos los workspaces de ese target. La estructura debe permitir separarlos más adelante por arquitectura y base de la experiencia.
  - `runtime/`: Node y el CLI de devcontainer que yoby instala en el target ([ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md)). No se monta en los contenedores.
  - `bin/`: el binario de yoby para la arquitectura del target (`yoby-linux-<arch>`, según `uname -m`), en la **misma versión que el launcher del host**. Se monta en solo lectura en `/opt/yoby/bin/` y lo usan los procesos de yoby dentro del contenedor, como el supervisor de túneles ([ADR-0006](./0006-interaccion-entre-host-y-workspace.md)). No depende de la versión de la experiencia.
  - `identities/<perfil>/`: credenciales de los agentes por perfil de identidad. Un workspace solo monta las identidades que su proyecto permite, y el agente usa la que corresponda mediante su variable de configuración (por ejemplo, `CLAUDE_CONFIG_DIR` o `CODEX_HOME`). Así se cambia de cuenta sin recrear el contenedor. Cada perfil tiene además `agent/`, donde se publica su agente SSH ([ADR-0006](./0006-interaccion-entre-host-y-workspace.md)). Si el perfil usa el modo `memory`, sus credenciales viven en una carpeta del usuario en el tmpfs del target, con permisos `700`, en lugar de en disco.
- **`projects/<proyecto>/services/`:** datos de los servicios marcados como compartidos (`shared: project`).
- **`workspaces/<workspace>/`:**
  - `.yoby/`: `devcontainer.json`, compose y metadatos generados por yoby. **No se monta** en el contenedor.
  - `repositories/`: uno o más repositorios del workspace.
  - `inbox/`: archivos recibidos con `yoby send`.
  - `sandbox/`: espacio descartable que sobrevive a recrear el contenedor y se limpia solo con una acción explícita.
  - `state/`: historial de la shell y estado de las aplicaciones del workspace.
  - `mise/`: configuración de capas del proyecto y del workspace generada por yoby ([ADR-0005](./0005-mise-como-motor-de-capas.md)). Se monta en solo lectura en `/workspace/.mise/`.
  - `services/`: datos de los servicios auxiliares del workspace, separados del contenedor de experiencia.

### Reglas

- **`~` no se persiste.** Se genera en cada arranque a partir de la experiencia y el perfil.
- **Antes de cada arranque**, yoby verifica y crea, con el usuario y los permisos correctos, toda la estructura de carpetas del workspace, incluidas las de tmpfs del modo `memory`, que desaparecen al reiniciar el target. Docker nunca debe crear un punto de montaje por su cuenta, porque lo crearía como root.
- **La imagen de experiencia crea de antemano**, con el usuario correcto, todos los directorios padres de los puntos de montaje.
- **Nunca se montan** el home del host, `~/.ssh`, el socket de Docker ni carpetas de otros workspaces.
- **Borrar un workspace** elimina por defecto el contenedor, no sus datos. Borrar `repositories/`, `state/` o `services/` exige una acción explícita, cada una por separado.

## Consecuencias

- **Positivas:** Recrear el contenedor no pierde nada que importe. Todo se inspecciona y respalda con herramientas normales. Agentes, credenciales y herramientas se comparten sin reinstalar ni volver a iniciar sesión. Las identidades no permitidas nunca llegan al contenedor.
- **Negativas / Trade-offs:** La estructura es parte del contrato de yoby, y cambiarla exige migración. Dentro de un mismo workspace, todas las identidades permitidas son visibles entre sí. Compartir los binarios de agentes requiere cuidar la compatibilidad cuando conviven experiencias de distinta base.
