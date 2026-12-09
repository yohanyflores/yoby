# Proposal

## Why

Hoy el catálogo y el repositorio pueden declarar las mismas herramientas y tareas de mise. El usuario copia a mano lo que quiere usar y pierde de vista cuándo cambió el origen. H3d da un flujo explícito para adoptar esos datos desde un checkout existente y detectar su desincronización.

## What Changes

- `yoby project import-mise <proyecto> --from <workspace>` revisa herramientas y tareas elegibles del `mise.toml` del repositorio principal. Con `--yes`, guarda una selección aprobada en el catálogo. Una nueva importación sustituye esa selección y `--clear` permite retirarla con la misma confirmación.
- `project lock` y `open` usan una configuración efectiva común. Para una tarea de archivo, `open` prepara una copia verificada del script desde el checkout.
- `open` avisa cuando cambian las entradas aprobadas o su origen deja de estar disponible. El catálogo conserva lo aprobado.

## Capabilities

### New Capabilities

### Modified Capabilities

- `capas` — revisión e importación de mise, configuración efectiva, lockfile y avisos de desincronización.
- `catalogo` — registro versionado de entradas aprobadas y su origen.

## Non-goals

- Targets remotos, varios orígenes por proyecto, descubrimiento de tareas sueltas y lanes.
- Carga de entornos, hooks, includes o plugins del repositorio. La primera versión admite un subconjunto explícito de herramientas y tareas.
- Actualización automática, ejecución durante la importación y almacenamiento de scripts en el catálogo.

## Impact

Capa de comandos, catálogo, generación de mise en `open` y fijación de herramientas. El ADR-0019 complementa el ADR-0014.
