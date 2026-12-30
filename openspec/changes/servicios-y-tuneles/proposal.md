## Why

Un proyecto necesita programas encendidos al lado del workspace (PostgreSQL, MySQL, Redis, S3, Oracle) y caminos a servicios privados. Hoy los servicios no existen y los túneles son scripts que el usuario corre a mano.

## What Changes

- **Servicios** ([ADR-0049](../../../docs/adr/0049-servicios-del-workspace.md)): el proyecto los declara con un fragmento de compose y yoby lo homologa: red, nombres, puertos, datos y contraseña. `yoby service list|start|stop|restart|logs|reset`.
- **Arranque:** con el workspace, o a pedido si el servicio lo dice. Uno que falla no impide abrir.
- **Contraseña** generada, una por workspace.
- **Desde el host:** `yoby forward <servicio>:<puerto>`.
- **Túneles** ([ADR-0050](../../../docs/adr/0050-tuneles-del-workspace.md)): por SSH o con un comando propio, en una pestaña `túneles` de zellij, y se reconectan solos. `yoby tunnel list|up|down`.
- **Producción:** confirmación al abrir y señal roja.
- **Control:** secciones de servicios y de túneles.
- **Datos** en volúmenes de Docker, propios de cada workspace.

## Non-goals

- Construir imágenes o montar carpetas en un servicio.
- Compartir datos entre workspaces, y respaldarlos.
- Plantillas y formularios para declarar servicios o túneles.
- Llaves dedicadas para túneles.
- Reabrir túneles sin el control (ghostty).

## Capabilities

### New Capabilities

- `servicios`: declarar, encender y usar los servicios.
- `tuneles`: declarar, abrir y cerrar los túneles.

### Modified Capabilities

- `control`: las dos secciones nuevas y la señal de producción.
- `manager`: la señal de producción, editar las declaraciones y los datos en la revisión del borrado.
- `workspaces`: apagar y borrar incluyen los servicios.
- `catalogo`: el fragmento de compose no se valida con el catálogo.
- `capas`: la capa del workspace trae la contraseña, y `project lock` la admite.

## Impact

`internal/catalog`, `internal/workspace`, `internal/sys/docker`, `internal/plan`, `internal/commands` (también el servidor remoto), `internal/sys/terminal`, `internal/cli` e `internal/tui`. Una dependencia nueva: `go.yaml.in/yaml/v3`.
