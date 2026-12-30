## Why

Un proyecto necesita programas encendidos al lado del workspace (PostgreSQL, MySQL, Redis, S3, Oracle) y caminos a servicios privados. Hoy los servicios no existen y los túneles son scripts que el usuario corre a mano.

## What Changes

- **Servicios** ([ADR-0049](../../../../docs/adr/0049-servicios-del-workspace.md)): el proyecto los declara con un fragmento de compose y yoby lo homologa: red, nombres, puertos, datos y contraseña. `yoby service list|start|stop|restart|logs|reset`.
- **Arranque:** con el workspace, o a pedido si el servicio lo dice. Uno que falla no impide abrir.
- **Contraseña** generada, una por workspace.
- **Desde el host:** `yoby forward <servicio>:<puerto>`.
- **Túneles** ([ADR-0050](../../../../docs/adr/0050-tuneles-del-workspace.md)): por SSH, directo a un servicio o con un comando propio, en una pestaña `túneles` de zellij, y se reconectan solos. `yoby tunnel list|up|down`.
- **Varios destinos para un puerto:** la base local, la de QA y la de producción pueden compartir el 15432. Solo uno está abierto; abrir otro lo reemplaza, y la aplicación no cambia de puerto.
- **Formulario de túneles** en el control y en administrar, y `yoby project tunnel`.
- **El puerto en el host:** el reenvío de un puerto sigue al túnel abierto; el control dice adónde lleva y lo notifica al cambiar.
- **Producción:** confirmación al abrir y señal roja.
- **Control:** secciones de servicios y de túneles.
- **Datos** en volúmenes de Docker, propios de cada workspace.

## Non-goals

- Construir imágenes o montar carpetas en un servicio.
- Compartir datos entre workspaces, y respaldarlos.
- Plantillas, y un formulario para declarar servicios.
- Cambiar las credenciales de la aplicación al cambiar de destino.
- Llaves dedicadas para túneles.
- Reabrir túneles sin el control (ghostty).

## Capabilities

### New Capabilities

- `servicios`: declarar, encender y usar los servicios.
- `tuneles`: declarar, abrir y cerrar los túneles.

### Modified Capabilities

- `control`: las dos secciones nuevas, el formulario de túneles, el destino de un puerto reenviado y la señal de producción.
- `manager`: la señal de producción, editar las declaraciones, los túneles de un proyecto y los datos en la revisión del borrado.
- `workspaces`: apagar y borrar incluyen los servicios.
- `terminal`: recrear sigue en la ventana que tiene el control, que es quien vuelve a abrir los túneles.
- `catalogo`: el fragmento de compose no se valida con el catálogo.
- `capas`: la capa del workspace trae la contraseña, y `project lock` la admite.

## Impact

`internal/catalog`, `internal/workspace`, `internal/sys/docker`, `internal/plan`, `internal/commands` (también el servidor remoto), `internal/sys/terminal`, `internal/cli` e `internal/tui`. Una dependencia nueva: `go.yaml.in/yaml/v3`.
