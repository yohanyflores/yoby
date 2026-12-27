## Why

El manager ya cubre el día a día, la ficha y crear y borrar, pero dos rutinas siguen pidiendo el CLI: apagar al final del día los workspaces encendidos, y revisar y actualizar la experiencia de cada workspace. Es la tercera entrega del manager (ROADMAP, H8).

## What Changes

- **Apagar todos los encendidos** desde el menú `espacio` (`X`): antes de confirmar dice cuáles no puede tocar, apaga uno por uno sin frenar ante un fallo, muestra cómo le fue a cada uno y permite reintentar solo lo pendiente. Con un filtro de labels, solo los de esas labels.
- **Pestaña `experiencia` en la ficha:** la revisión de `experience upgrade` del workspace (de qué experiencia a cuál, diferencias, choques con el perfil y su contenedor, que se elimina al aplicar y se crea al abrir), aplicarla, y volver a la anterior con `experience rollback`.
- **Actualizar la experiencia de todos** desde el menú `espacio` (`U`): revisa por servidor los workspaces a la vista, dice qué cambiaría y qué contenedores encendidos se eliminan, aplica con confirmación y muestra el mismo balance que apagar todos.
- En el menú, la tecla de una acción distingue mayúsculas: `x` apaga uno, `X` apaga todos.

## Non-goals

- La marca `↑` en la lista («hay experiencia nueva»): hoy solo la da la revisión completa, que puede descargar imágenes. Espera una consulta liviana.
- Comandos nuevos o cambios de comportamiento: se usan `workspace stop`, `experience upgrade` y `experience rollback` como están; en `internal/commands` solo se exporta lo que la TUI necesita para mostrar sus resultados.
- Otras acciones de a varios (borrar, abrir).

## Capabilities

### New Capabilities

(ninguna)

### Modified Capabilities

- `manager`: apagar todos, actualizar la experiencia de todos, la pestaña `experiencia` de la ficha, el balance de una acción de a varios, y teclas del menú que distinguen mayúsculas.

## Impact

- `internal/tui`: menú, ficha (pestaña nueva), una ventana de confirmación y balance para las acciones de a varios, y la ayuda.
- `internal/tui` usa además `commands.ExperienceUpgrade` y `commands.ExperienceRollback`, por la misma capa que el CLI.
- `internal/commands`: exportaciones mínimas, sin cambiar comportamiento ni JSON. Sin cambios en el catálogo ni el formato.
