## Context

Las decisiones que siguen vigentes después de archivar están en el [ADR-0041](../../../docs/adr/0041-ir-a-la-ventana-y-su-icono.md):
- Hyprland con `hyprctl`;
- la ventana principal, por clase exacta y título;
- en qué punto de `open` se busca;
- el formato y la ubicación de la entrada de escritorio.

Aquí van solo las decisiones de la implementación.

Hoy:
- `internal/terminal` ya tiene `WindowClass`, `WindowTitle` y `ParseWindow`. Esta última distingue la ventana principal de las de lane.
- `internal/sys/desktop` ya existe (ADR-0031): abre archivos con `xdg-open` y lee entradas de escritorio.
- `internal/sys/clipboard` lee la ventana activa con `hyprctl activewindow -j`.
- `internal/plan` ya tiene `MkdirStep`, `WriteFileStep` (con `Atomic`) y `RemoveStep`. Este último trata un archivo inexistente como hecho.
- `openAt` lanza la ventana con un `TerminalLaunchStep` que aplica `deps.hostApplier`. `Executor.Apply` aborta el plan entero si un paso falla.

## Goals / Non-Goals

**Goals:** que `open` vaya a la ventana sin tocar el target, y que todo quede probado sin un Hyprland real.

**Non-Goals:** mover `ActiveWindow` fuera de `internal/sys/clipboard`. Se puede hacer después, sin cambiar nada visible.

## Decisions

1. **Se amplía `internal/sys/desktop`; no hay paquete nuevo.**
   - `Windows(ctx)` lista las ventanas de Hyprland con `hyprctl clients -j`: clase, título, dirección y `focusHistoryID`, con un plazo propio de 1 s. Sin `HYPRLAND_INSTANCE_SIGNATURE` o sin `hyprctl` devuelve `ErrUnavailable`.
   - `Focus(ctx, address)` corre `hyprctl dispatch 'hl.dsp.focus({ window = "address:<a>" })'`, la forma de Lua de Hyprland 0.57 en adelante, y si no responde `ok`, la de antes: `hyprctl dispatch focuswindow address:<a>`. Un `ok` en la salida es éxito; cualquier otra cosa es error.
   - `internal/sys/local` pasa a importar `internal/sys/desktop`, para aplicar el paso de foco. Hay que sumarlo en `allowedInternalImports` de `internal/archtest/archtest_test.go`.
2. **Leer es del borde; enfocar y escribir, del plan.**
   - Listar las ventanas es una observación de `openAt`, mediante `deps.windows`.
   - Elegir la ventana es puro: `terminal.MainWindow(ws, windows)` usa `ParseWindow` y elige el `focusHistoryID` más bajo.
   - El único paso nuevo es `plan.WindowFocusStep{Address}`, que aplica `internal/sys/local`.
   - La entrada de escritorio la arma `terminal.PlanDesktopEntry(ws, svg, yobyExec, dataDir)` con los pasos que ya existen: `MkdirStep` (0755) para `applications/` y `yoby/icons/`, y `WriteFileStep` atómico (0644) para el `.desktop` y el SVG. `PlanRemoveDesktopEntry` usa dos `RemoveStep`.
   - `internal/terminal` no importa `internal/icon`. `internal/commands` genera el SVG con `icon.SVG(estilo, semilla, 256)` y se lo pasa.
3. **Dónde va `$XDG_DATA_HOME`:** `config.DefaultDataDir` y `config.ResolveDataDir`, como los de estado. Los pasos llevan rutas absolutas. Si la ruta tiene caracteres de control o `\`, `PlanDesktopEntry` no arma nada y devuelve un error que `open` convierte en aviso.
4. **El orden en `openAt`:**
   1. Validar el catálogo, `local.toml` y el workspace, y que el target no sea inalcanzable.
   2. Sin `NewWindow`, `Here` ni `Recreate`: `deps.windows`.
      - Si no hay Hyprland, se sigue sin aviso.
      - Si falla de otro modo, se sigue con aviso.
      - Si hay ventana:
        1. Aplicar el plan de la entrada en su propio `Apply`; un fallo es un aviso.
        2. Aplicar el plan del foco; si falla, aviso y se sigue abriendo, desde el paso 3.
        3. Si el foco salió bien: anotar la última apertura y devolver `Window: "focused"`.
   3. El camino de hoy, sin cambios hasta justo antes de `PlanLaunch`. Ahí se aplica el plan de la entrada en su propio `Apply`, con un fallo como aviso, y después el lanzamiento. El resultado lleva `Window: "opened"`.

   Cada plan de la entrada se aplica aparte, para que un fallo al escribirla no aborte la apertura. Se intenta una sola vez por `open`: si ya se intentó antes del foco fallido, no se repite al lanzar.
5. **El contrato de `OpenResult`:**
   - `Window string` (`json:"window"`), que vale `opened` o `focused`.
   - `Container *OpenContainerResult` (`json:"container,omitempty"`).
   - `ClonedRepos` y `Terminal` se omiten con `focused`. Al abrir, el JSON queda igual que hoy, más `window`. Si `omitempty` cambiara cómo sale `cloned_repositories` vacío, se usa un `MarshalJSON` propio.
   - `Text()` con `focused`: `<ws> (en <target>) ya tenía una ventana: se enfocó.`, seguido de los avisos como hoy.
6. **`--new-window` y `o`:**
   - `OpenOptions.NewWindow`. El CLI rechaza `--here --new-window` con un error de uso (código 2).
   - En el manager, `o` es la acción `act:open-new` del menú y de la ayuda, con la misma apertura en segundo plano que `⏎`.
   - `action` guarda `newWindow`, para que reintentar después de pedir la passphrase, o en la terminal tras `target.ssh_failed` (`retryInTerminal`, con `e.failure.act`), siga abriendo otra ventana.
   - Con un resultado `focused`, `opened()` actualiza `e.lastOpened` solo si es más reciente y sin marcarla como estimada, y no toca `e.changed` ni el estado de la fila, porque no se consultó el target, y no agrega aviso propio, porque el foco ya se ve. Los avisos del resultado van a la vista previa, como hoy.
7. **`workspace delete`** aplica `PlanRemoveDesktopEntry` con `deps.open.hostApplier`, junto a la última apertura. Un fallo es un aviso.
8. **La señal de ventana (`▣`):**
   - `WorkspaceListItem.Window *bool` (`json:"window,omitempty"`): `nil` fuera de Hyprland o si la búsqueda falló, sin aviso, porque el manager consulta cada pocos segundos. Se busca una vez por `workspace list`, también con `NoState`, con `deps.windows` y `terminal.MainWindow`, y vale para todos los targets: la ventana es de este host.
   - En el manager, `entry.window` se toma de cada lista que llega, con la misma regla que el estado: una consulta que empezó antes de una apertura no la pisa. Una apertura que terminó bien, también `focused`, lo pone en `true`.
   - La fila lleva una columna de dos celdas después del nombre (`▣ ` o vacía), y la vista previa dice `▣ con ventana` junto al estado.
9. **kitty se lanza con una sesión por la entrada** (`--session -`): `os_window_class`, `os_window_title` y `launch` con el comando, cada palabra entre comillas. Con `--class` y `--title` en la línea, kitty se los pone a toda ventana nueva del proceso (`add_os_window` en `boss.py`): una pestaña desacoplada, o `ctrl+shift+n`, quedaba igual a la principal y `yoby open` iba a ella. La sesión solo vale para la ventana que crea; las demás quedan con la clase `kitty`. Las pestañas que el usuario abre dentro de la ventana siguen en ella, y el panel del workspace, cuando llegue, será otra pestaña de la misma sesión.
   - `TerminalLaunchStep.Stdin`: el ejecutor escribe la entrada entera en un tubo y cierra la escritura antes de lanzar, así que no depende de que yoby siga vivo. Hasta 4 KiB, lo que cabe en un tubo sin lector.
   - ghostty sigue con `--class` y `--title`: en ghostty ambos son de toda la aplicación (el app id y el nombre de D-Bus), sin opción por ventana. Una ventana nueva del mismo ghostty (`ctrl+shift+n`) cuenta como la del workspace: es un límite conocido, validado en vivo y aceptado por el usuario.

## Risks / Trade-offs

- [Una barra no toma la entrada nueva sin recargarse] → escribirla antes de lanzar la ventana, y validarlo en vivo con la waybar del usuario. Si aun así hace falta recargar, se anota, sin código.
- [`hyprctl` lento o colgado] → el plazo de 1 s; al vencer, se abre otra ventana con aviso.
- [Los tests lanzan `hyprctl` real] → los de `internal/sys/desktop` usan un `hyprctl` falso en un `PATH` aislado, con la guarda de AGENTS.md §4. Los de `commands` usan un `deps.windows` falso. Ningún test enfoca ni escribe en el escritorio del usuario: `XDG_DATA_HOME` siempre aislado.
- [El título que da Hyprland para ghostty] → comprobarlo en vivo. `send --active-window` ya depende de él.

## Migration Plan

Ninguno: las ventanas abiertas antes del cambio ya tienen la clase y el título, y su entrada de escritorio se escribe en el primer `open`.
