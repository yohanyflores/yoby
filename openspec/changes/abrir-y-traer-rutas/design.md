# Design

## Context

Lo que sigue vigente después de archivar está en el [ADR-0031](../../../docs/adr/0031-abrir-y-traer-rutas-del-workspace.md): cómo se señala la ruta, cómo se resuelve, cómo se abre en el workspace y en el host, y dónde va la configuración. Este documento solo dice dónde va cada pieza y qué hay que verificar.

Lo que hay hoy:
- **`receiveAt`** (`internal/commands/receive.go`) abre la sesión de transferencia (`openTransferSession`: exclusión, contenedor listo), trae el archivo a un temporal y lo publica sin reemplazar. Con `--clipboard`, lo copia antes de soltar la exclusión.
- **`writeToSession`** (`send.go`) usa `workspace.SessionAction` y `port.DockerExec` para `list-clients` y `paste` dentro del contenedor.
- **La ventana de kitty** se arma en `internal/terminal/terminal.go`, con `-o map ctrl+alt+v launch --type=background <yoby> send --notify`.
- **Las notificaciones** (`Notify` y `NotifyConfirm`) y el portapapeles viven en `internal/sys/clipboard`.
- **`local.toml`** se lee en `internal/config/local.go` y se escribe con ediciones de texto que conservan el resto (`config/edit.go`).

## Goals / Non-Goals

**Goals:**
- Una sola resolución de rutas señaladas para `view` y `receive`, que pase siempre por el puerto del target.
- Ningún código nuevo con `os/exec` fuera de `internal/sys`.

**Non-Goals:**
- Cambiar el transporte de `receive` (ADR-0028).

## Decisions

1. **Núcleo puro, en `internal/interaction`:**
   - `ParsePointed(raw)`: separa el sufijo `:línea[:columna]` y devuelve las dos lecturas posibles, el nombre completo y el nombre sin el sufijo.
   - `ClipboardPath(text)`: aplica las reglas de forma de ruta del ADR.
   - `PointedCandidates(path, paneCwd, repos)`: arma los candidatos en orden.
   - `HostOpenKind(header, name)`: decide `viewer`, `text` o `none` por firma y extensión; reusa `ClipboardImageType` para las imágenes.
   - `FreeName(base, n)`: arma el nombre con `-n` antes de la extensión.
   - `HintsRegex`: el patrón de rutas para kitty.
2. **Resolución, en `internal/commands/pointed.go`:**
   - `list-clients` da el panel con foco, y el `pane_cwd` de ese panel sale de `list-panes -a -j`.
   - Los candidatos se comprueban en una sola llamada de `docker exec` como el usuario del contenedor, con un `sh -c` fijo que recibe las rutas como argumentos, nunca dentro del script.
   - El mismo `docker exec` lee los primeros bytes del elegido para detectar un binario en `view`.
   - El archivo se agrega a la regla `targetPortRule` de `internal/archtest`.
3. **`yoby view`, en `internal/commands/view.go`:**
   - Usa `openTransferSession(…, false)`: la exclusión y el contenedor listo.
   - Exige un único cliente con un panel `terminal_`.
   - Para `right` y `down`, primero enfoca ese panel (`action focus-pane-id`) y después corre `action edit --direction`, porque un `docker exec` no es un cliente y zellij podría no saber cuál es el panel actual (el mismo problema que llevó a `paste --pane-id`).
   - Para `floating`, corre `edit --floating`; para `tab`, `new-tab --name <archivo>` seguido de `edit --in-place --close-replaced-pane`.
   - Siempre con `--line-number` y `--cwd` (la carpeta del archivo).
4. **`receive`:**
   - Suma `--from-pane`, `--from-clipboard`, `--downloads`, `--open` y `--notify`.
   - Con `--downloads`, publica en un bucle: si `Publish` da `EEXIST`, prueba con `FreeName(base, n)`, hasta un tope.
   - **`--open` y la notificación corren después de `s.Close()`, sin la exclusión,** porque una notificación con botones espera al usuario. `--clipboard` no cambia.
5. **Host:**
   - El paquete nuevo `internal/sys/desktop` tiene:
     - `Open(path)`, con `xdg-open`;
     - `OpenAsText(path)`, con `xdg-mime query default text/plain` y `gtk-launch <app> <archivo>`;
     - `ShowFolder(dir)`, con `xdg-open` sobre la carpeta.
   - `internal/sys/clipboard` generaliza `NotifyConfirm` en `NotifyChoose(summary, body, acciones)`, que devuelve la acción elegida. `NotifyConfirm` pasa a usarla.
6. **Configuración:**
   - `config.LocalConfig` suma `Interaction`, con `OpenIn`, `DownloadsRoot`, `Keys` y `Workspaces`, validados al leer.
   - La carpeta por defecto sale de `ParseUserDirs`, que lee `~/.config/user-dirs.dirs` y reemplaza `$HOME`; si no, `~/Downloads`.
   - `config.FormatSetWorkspaceSetting(existing, ws, campo, valor)` agrega, cambia o quita una clave en `[interaction.workspaces.<ws>]` sin tocar el resto, y crea la tabla al final si falta.
   - `yoby workspace settings` (`internal/commands/workspace_settings.go`) no se conecta al target.
7. **kitty:**
   - `terminal.go` recibe los atajos ya resueltos y arma un `-o map` por cada atajo activo.
   - Con hints: `kitten hints --type=regex --regex <HintsRegex> --program 'launch --type=background <yoby> <acción> --notify'`.
   - Con `shift`, el atajo lanza `<yoby> <acción> --from-clipboard --notify` sin hints.
   - Cada palabra va con `kittyQuote`.

## Risks / Trade-offs

- [No está verificado cómo pasa `kitten hints --program launch …` la ruta elegida (como último argumento)] → Validarlo en vivo (tarea 7.3). Si no la pasa así, usar `--customize-processing` con un script de yoby.
- [Abrir junto al panel o en una pestaña desde un `docker exec` puede no seguir el foco del cliente] → Probarlo con zellij real en la integración, con la prueba de PTY de las lanes como modelo. Si falla, fijar el panel o la pestaña por id.
- [`pane_cwd` es la carpeta del proceso del panel, y puede no ser la del agente que imprimió la ruta] → Para eso existe la búsqueda en los repositorios, y la ambigüedad se informa.
- [`gtk-launch` con una aplicación de terminal (por ejemplo, `micro.desktop`) depende de la terminal por defecto del escritorio] → Validarlo en vivo. Si no abre nada, falla con `open.failed` con la ruta en el mensaje.
- [Una notificación con botones mantiene vivo el proceso] → Ya no tiene la exclusión, y cerrar la notificación lo termina.
- [La lista de tipos con visor puede quedarse corta] → Ampliarla es agregar firmas en el núcleo, sin cambiar el contrato.
- [El contenedor puede tener dos repositorios con la misma ruta relativa] → `path.ambiguous` con los candidatos.

## Migration Plan

No hay datos que migrar: `[interaction]` es opcional, y sin ella rigen los valores por defecto.
