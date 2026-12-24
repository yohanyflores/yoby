## 1. Ventanas en el host

- [x] 1.1 `internal/sys/desktop` (el paquete que ya existe): `Windows(ctx)` con `hyprctl clients -j` (clase, título, dirección, `focusHistoryID`), plazo de 1 s y `ErrUnavailable` sin `HYPRLAND_INSTANCE_SIGNATURE` o sin `hyprctl`; `Focus(ctx, address)` con `hyprctl dispatch 'hl.dsp.focus({ window = "address:<a>" })'` y, si no responde `ok`, `hyprctl dispatch focuswindow address:<a>` (Hyprland anterior a 0.57). Tests con un `hyprctl` falso en un `PATH` aislado.
- [x] Tests: internal/sys/desktop/desktop_test.go
- [x] 1.2 `internal/plan`: paso `WindowFocusStep{Address}`, con su descripción y su forma en `--json`.
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/workspace/mount_rule_test.go
- [x] 1.3 `internal/sys/local`: el ejecutor aplica `WindowFocusStep` con `desktop.Focus`. Sumar `internal/sys/desktop` en `allowedInternalImports["internal/sys/local"]`.
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/archtest/archtest_test.go

## 2. Elegir la ventana y armar los planes

- [x] 2.1 `internal/config`: `DefaultDataDir` y `ResolveDataDir` (`$XDG_DATA_HOME` o `~/.local/share`).
- [x] Tests: internal/config/config_test.go
- [x] 2.2 `internal/terminal`: `MainWindow(ws, windows)` (clase exacta, título principal, `focusHistoryID` más bajo); `PlanFocus`; `PlanDesktopEntry(ws, svg, yobyExec, dataDir)` con `MkdirStep` y `WriteFileStep` atómicos y el contenido del ADR-0041 (rechaza una ruta con caracteres de control o `\`); `PlanRemoveDesktopEntry` con `RemoveStep`.
- [x] Tests: internal/terminal/terminal_test.go

## 3. `yoby open` y `workspace delete`

- [x] 3.1 `openAt`, en el orden del design.md, decisión 4: búsqueda después de validar el target y antes de la terminal; entrada de escritorio en su propio `Apply`, antes del foco o del lanzamiento, con un fallo como aviso; foco fallido → aviso y abrir; última apertura al enfocar. Casos: ventana encontrada (sin conectarse, sin candado, sin Docker), solo de lane, `mig` frente a `mig-remoto`, búsqueda fallida, foco fallido, sin Hyprland, entrada que no se puede escribir, `--recreate` y `--here` sin búsqueda.
- [x] 3.2 `OpenResult` según el design.md, decisión 5: `window`, `container` omitido con `focused`, el JSON de una apertura igual que hoy más `window`, y el texto con `focused`.
- [x] Tests: internal/commands/open_test.go
- [x] 3.3 `workspace delete` aplica `PlanRemoveDesktopEntry` con `deps.open.hostApplier`; si no existen no es error, y un fallo es un aviso.
- [x] Tests: internal/commands/workspace_delete_test.go
- [x] 3.4 CLI: `--new-window` en `yoby open`, y el error de uso con `--here`.
- [x] Tests: internal/cli/testdata/script/open-terminal.txtar

## 4. Manager

- [x] 4.1 `⏎` sigue llamando a `Open`, y `o` llama a `Open` con `NewWindow` (acción `act:open-new` en el menú y en la ayuda). `action` guarda `newWindow` para el reintento con passphrase. Un resultado `focused` no toca `e.changed` ni el estado de la fila, y no agrega aviso propio.
- [x] Tests: internal/tui/window_test.go
- [x] Tests: internal/tui/help_test.go

- [x] 4.2 La señal `▣` (design.md, decisión 8): `window` en `workspace list`, en Hyprland y una sola búsqueda por lista; en el manager, la columna de la fila y la vista previa, tomadas de la lista y de una apertura que terminó bien.
- [x] Tests: internal/commands/workspace_list_test.go
- [x] Tests: internal/tui/window_test.go

- [x] 4.3 kitty con la sesión por la entrada (design.md, decisión 9), para que una pestaña desacoplada no herede la clase ni el título.
- [x] Tests: internal/sys/terminal/terminal_test.go

## 5. Verificación

- [x] 5.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate icono-e-ir-a-la-ventana --strict`. Anotar los resultados en el handoff.
- [x] 5.2 Validación en vivo con el usuario, un paso a la vez, en Hyprland (la lane se omitió: las lanes están en pausa; ghostty quedó con un límite conocido):
  - ir a una ventana abierta en otro escritorio;
  - `mig` con `mig-remoto` abierto;
  - una ventana de lane;
  - `--new-window` y `o`;
  - `▣` en el manager, y que se quite al cerrar la ventana;
  - el ícono en la barra del usuario (DMS), con y sin reiniciarla;
  - una pestaña desacoplada de kitty no cuenta como la ventana del workspace;
  - ghostty, también con una ventana nueva (`ctrl+shift+n`);
  - borrar un workspace.

  Anotar en el handoff solo lo confirmado.

## 6. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
