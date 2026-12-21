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
   - `ClipboardPath(text)`: quita un salto de línea final y aplica las reglas de forma de ruta del ADR. Su error no incluye el texto.
   - `PointedCandidates(path, paneCwd, repos)`: devuelve el candidato del panel aparte de los de los repositorios.
   - `HostOpenKind(header, name)`: decide `viewer` o «quizás texto» por firma y extensión; reusa `ClipboardImageType` para las imágenes.
   - `TextChecker`: valida en flujo que todo el archivo sea UTF-8 válido sin bytes nulos, incluidos los caracteres que caen entre dos bloques.
   - `FreeName(base, n)`: arma el nombre con `-n` antes de la extensión. `sys/local` no puede importar `interaction`, así que `commands` le pasa a `PublishFree` una función de candidatos hecha con `FreeName`.
2. **Resolución, en `internal/commands/pointed.go`:**
   - `list-clients` da `terminal_N`, y el `pane_cwd` sale de la entrada de `list-panes -a -j` con `id` N e `is_plugin` falso.
   - Los candidatos se comprueban en una sola llamada de `docker exec` como el usuario del contenedor, con un `sh -c` fijo que recibe las rutas como argumentos, nunca dentro del script. El mismo patrón ya usa `transfer.go`, en local y en remoto.
   - Si el candidato del panel es regular, gana; si no, se miran los de los repositorios, y si hay más de uno, es ambiguo.
   - El mismo `docker exec` lee los primeros bytes del elegido para detectar un binario en `view`.
   - `pointed.go` y `view.go` se agregan a la regla `targetPortRule` de `internal/archtest`, cada uno con su mutación.
3. **`yoby view`, en `internal/commands/view.go`:**
   - Usa `openTransferSession(…, false)`: la exclusión y el contenedor listo.
   - Exige un único cliente con un panel `terminal_`.
   - Para un panel, corre `zellij action new-pane` con `--floating` o `--direction right|down`; para una pestaña, `new-tab --name <archivo>`. En los dos casos, con `--close-on-exit` y el comando fijo `mise --cd /workspace exec -- sh -c 'cd "$3" || exit 1; exec ${VISUAL:-${EDITOR:-nvim}} "+$1" "$2"' sh <línea> <ruta> <carpeta del archivo>`.
   - **Las capas siempre desde `/workspace`** (`workspace.LayersWorkDir`), en la comprobación y en el arranque: con `--cwd` en la carpeta del archivo, un archivo fuera de `/workspace` (`/tmp/informe.txt`) perdía la capa del proyecto, y arrancaba otro editor. La carpeta del archivo se toma dentro del script, por argumento.
   - **No reenfoca:** `focus-pane-id` sobre el panel que ya tiene foco termina con error.
   - **Antes de crear el panel**, comprueba con `mise --cd /workspace exec -- sh -c` fijo que la primera palabra de `${VISUAL:-${EDITOR:-nvim}}` es un ejecutable (`command -v`). Va en el mismo `docker exec` que la resolución, si se puede.
   - **Después**, exige el id que devuelve zellij (`terminal_<n>` o el número de la pestaña). Tras una espera corta y fija, comprueba con `list-panes -a -j` que sigue el panel de ese id, o un panel `terminal` de ese `tab_id`. Si no, `view.failed`.
   - La espera es táctica: cubre un editor que termina enseguida, no uno que muere más tarde.
4. **`receive`:**
   - Suma `--from-pane`, `--from-clipboard`, `--downloads`, `--open` y `--notify`.
   - **Sin `--downloads`,** el control de destino ocupado antes de conectarse sigue igual.
   - **Con `--downloads`:**
     - primero se resuelve la fuente, y su nombre da el del archivo;
     - la carpeta se crea con un adaptador del host en `internal/sys/local`;
     - se publica con `ReceiveFile.PublishFree(candidatos, tope)`, que reintenta el renombrado sin reemplazo sobre el mismo temporal, devuelve el nombre elegido y borra el temporal solo al agotar el tope. La interfaz `receiveTemp` y su doble `fullTemp` suman el método.
   - Un `view.binary` con `--notify` muestra «Descargar y abrir» con `NotifyChoose`, después de soltar la exclusión de `view`, y al elegirlo corre `receiveAt` con la ruta resuelta, `--downloads`, `--open` y `--notify`.
   - Publicar y `copyReceived` siguen bajo la exclusión. **`--open` y la notificación corren después de `s.Close()`,** también cuando abrir falla. El tipo se decide sobre el archivo publicado, con su nombre final.
5. **Host:**
   - El paquete nuevo `internal/sys/desktop` se registra en `allowedInternalImports` (sin dependencias del módulo), y `internal/commands` lo agrega a sus importaciones permitidas. Tiene:
     - `Open(path)`, con `xdg-open`;
     - `OpenAsText(path)`, con `xdg-mime query default text/plain` y `gtk-launch <app> <archivo>`;
     - `OpenAsImage(path)`, igual con `image/png`, que rechaza una aplicación cuyo `.desktop` (en `$XDG_DATA_HOME` y `$XDG_DATA_DIRS`) declara `WebBrowser` o no aparece (`ErrNoImageApp`); `receive` lo trata como un tipo que no se abre;
     - `ShowFolder(dir)`, con `xdg-open` sobre la carpeta.
   - `internal/sys/clipboard` generaliza `NotifyConfirm` en `NotifyChoose(summary, body, acciones)`, que devuelve la acción elegida. `NotifyConfirm` pasa a usarla.
   - Las rutas en mensajes se escapan con `DisplayPath`. En el cuerpo de una notificación, además, con `interaction.EscapeMarkup`.
6. **Configuración:**
   - `config.LocalConfig` suma `Interaction`, con `OpenIn`, `DownloadsRoot`, `Keys` y `Workspaces`, validados al leer.
   - La carpeta por defecto sale de `ParseUserDirs`, que lee `~/.config/user-dirs.dirs` y reemplaza `$HOME`; si no, `~/Downloads`.
   - `config.FormatSetWorkspaceSetting(existing, ws, campo, valor)` agrega, cambia o quita una clave en `[interaction.workspaces.<ws>]` sin tocar el resto, y crea la tabla al final si falta.
   - `yoby workspace settings` (`internal/commands/workspace_settings.go`) no se conecta al target.
7. **kitty:**
   - `HintsRegex` vive en `internal/terminal`, que no puede importar `interaction`.
   - `terminal.go` recibe los atajos ya resueltos y arma un `-o map` por cada atajo activo, solo si la ruta del binario cumple el alfabeto del ADR.
   - Con hints: `kitten hints --type=regex --regex <HintsRegex> --program 'launch --type=background <yoby> <acción> --notify --'`. kitty agrega la ruta elegida como último argumento, porque el patrón no tiene grupos con nombre (`kittens/hints/main.py`, kitty 0.51.1).
   - Con `shift`, el atajo lanza `<yoby> <acción> --from-clipboard --notify` sin hints.
   - Cada palabra va con `kittyQuote`.

## Risks / Trade-offs

- [`new-pane --direction` desde un `docker exec`, que no es un cliente, puede no partir el panel con foco: en una prueba del revisor, `down` partió el vecino] → La prueba de PTY de la tarea 4.2 usa dos paneles y comprueba la geometría en los dos ejes. Si no sigue el foco, el planificador replantea el lugar antes de seguir.
- [`mise exec` y el editor del perfil, desde un panel nuevo de zellij] → La prueba de PTY usa la imagen por defecto, un archivo y una línea reales.
- [`pane_cwd` es la carpeta del proceso del panel, y puede no ser la del agente que imprimió la ruta] → Para eso existe la búsqueda en los repositorios, y la ambigüedad se informa.
- [`gtk-launch` con una aplicación de terminal (`micro.desktop`, `Terminal=true`) acredita el lanzamiento, no que el archivo se vea] → Validarlo en vivo (tarea 7.3).
- [La lista de tipos con visor puede quedarse corta] → Ampliarla es agregar firmas en el núcleo, sin cambiar el contrato.

## Migration Plan

No hay datos que migrar: `[interaction]` es opcional, y sin ella rigen los valores por defecto.
