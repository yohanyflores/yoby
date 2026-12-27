## Why

Las listas de administrar son angostas (24 columnas en 80×24, 30 en 120×36): el ícono chico apenas se distingue y, en 80 columnas, la fila de un workspace pierde su proyecto. El usuario decidió, con la [maqueta](../../../docs/exploraciones/tui/prototipos/filas-dos-lineas/README.md), filas de dos líneas solo en las listas de workspaces y proyectos.

## What Changes

- En administrar, las listas de **workspaces** y **proyectos** usan filas de dos líneas con un **ícono intermedio** de 4×2 celdas, cuando la lista entra entera así o la terminal tiene 36 filas o más; si no, siguen en una línea, como hoy.
- **Workspace**: arriba, el estado, el nombre y `▣`; abajo, el proyecto y el servidor.
- **Proyecto**: arriba, el nombre y cuántos workspaces tiene a la vista; abajo, sus labels a la vista y cuántos repositorios tiene.
- Lo que no entra se corta con «…»; la ficha sigue diciéndolo todo.
- Sin imágenes en la terminal, el ícono intermedio va en un bloque de su color, como el grande.
- Clic, doble clic y rueda funcionan igual sobre cualquiera de las dos líneas.

## Non-goals

- Dos líneas en servidores, agentes e identidades: sin ícono, ganan poco.
- Cambiar la lista del día a día, la vista previa o la ficha.
- Elegir una o dos líneas a mano (tecla o ajuste).

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `manager`: cuándo las listas de workspaces y proyectos de administrar van en dos líneas, qué dice cada fila con el ícono intermedio, y la cantidad de repositorios en la fila de un proyecto.

## Impact

- `internal/tui`: la lista de administrar (`admin_view.go`, `admin_projects.go`), el ícono intermedio y su respaldo sin imágenes (`icon.go`), y las zonas del mouse de una fila de dos líneas. Sin cambios en comandos, catálogo ni CLI: la cantidad de repositorios ya llega en `project list`.
