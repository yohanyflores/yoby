## Why

Abrir un workspace que ya tiene ventana lanza otra, y en la barra del escritorio todas las ventanas de yoby se ven con el mismo ícono genérico. Con varios workspaces abiertos cuesta encontrar el que se busca. Ahora que el manager existe, abrir desde él se usa todo el día.

## What Changes

- `yoby open <ws>` busca primero una ventana del workspace ya abierta. Si la hay, la enfoca, también en otro escritorio virtual, y no abre otra. Sin `--here` ni `--recreate`, y solo en Hyprland. En otro escritorio, abre como hoy.
- `yoby open <ws> --new-window` abre otra ventana aunque ya haya una.
- En el manager, `⏎` va a la ventana o la abre, y `o` abre otra.
- `yoby workspace list` dice, en Hyprland, si cada workspace tiene una ventana abierta en este host, y el manager lo muestra con `▣` en la fila y en la vista previa.
- Cada ventana de un workspace muestra el ícono de su proyecto en la barra del escritorio. yoby escribe en este host una entrada de escritorio oculta para la clase de la ventana, y `yoby workspace delete` la quita.
- Ir a la ventana cuenta como un uso: actualiza la última apertura.

## Non-goals

- Enfocar ventanas fuera de Hyprland (GNOME, KDE, sway, X11).
- Un acceso directo visible en el lanzador.
- Las ventanas de las lanes: `open` nunca las enfoca.
- Cambiar el ícono desde la pantalla.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `terminal`: ir a la ventana abierta, abrir otra con `--new-window` e ícono de la ventana.
- `workspaces`: `yoby open` puede ir a la ventana en vez de abrirla, lo dice su resultado, y eso cuenta como última apertura. `workspace list` dice si hay una ventana abierta.
- `manager`: `⏎` va a la ventana o la abre, `o` abre otra, y `▣` marca los que tienen ventana.

## Impact

- `internal/terminal`: elegir la ventana principal del workspace y el plan para enfocarla.
- `internal/sys/desktop` (ya existe) y `internal/sys/local`: listar y enfocar ventanas con `hyprctl`. La entrada de escritorio y su SVG se escriben con los pasos de plan que ya existen.
- `internal/config`: la carpeta de datos (`$XDG_DATA_HOME`).
- `internal/commands`: `open` (búsqueda previa, `--new-window`, resultado), `workspace list` (`window`), `workspace delete`.
- `internal/cli` y `internal/tui`: la opción, la tecla `o` y la señal `▣`.
- ADR nuevo con las decisiones sobre la ventana y su ícono.
