# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, la spec de `interaccion`, el diseño y el ADR-0028 contra el código de `internal/terminal`, `internal/commands`, `internal/sys/remote`, `internal/sys/local` y `experience/zellij`. Son una o dos rondas (AGENTS.md §3.8), y los hallazgos bajos no bloquean. El revisor registra su dictamen en `handoff.md`.

## 1. Comprobaciones en vivo

- [x] 1.1 Hacer las comprobaciones de la decisión 1 del diseño con la imagen local (`experience/build.sh`) y anotar cada resultado en el handoff:
  - zellij reenvía el OSC 52 de un programa del panel;
  - `list-clients` y `write-chars`, con un cliente conectado y sin ninguno;
  - las opciones `clipboard_control` y `map … launch --type=background` de kitty;
  - `clipboard-read` de ghostty y que ghostty no tiene una acción que ejecute comandos;
  - la clase y el título que informa `hyprctl activewindow -j`;
  - si un OSC 5522 emitido dentro de zellij llega a kitty;
  - que `notify-send --action … --wait` devuelve el botón elegido.

  Sin abrir ventanas en el escritorio del usuario sin avisarle (AGENTS.md §4). Si algo contradice la spec, detenerse y consultar.

## 2. Núcleo

- [x] 2.1 Crear la slice `internal/interaction` (diseño, decisión 3), con:
  - la limpieza de nombres: caracteres fuera de `[A-Za-z0-9._-]` a `-`, prefijo para un nombre vacío o que empieza con `.`, y el sufijo `-N` antes de la extensión;
  - la lectura de una `text/uri-list` (comentarios, `file://` con escapes `%`, y rechazo si hay una URI que no es `file://`);
  - la elección entre archivos e imagen, donde una lista de `file://` siempre requiere confirmación, también junto a una imagen;
  - la extensión según el MIME;
  - el nombre `clipboard-<AAAAMMDD>-<HHMMSS>.<ext>`;
  - el texto de las rutas, separadas por espacios y con un espacio al final.

  Probar cada regla, incluidos los escenarios «Imagen copiada del navegador», «Archivos copiados en el gestor de archivos» y «Lista escrita por el workspace».

  Registrar `internal/interaction` y `internal/sys/clipboard`, con sus importadores permitidos, en las reglas de `internal/archtest/archtest_test.go`, y extender `targetPortRule` (en `internal/archtest/target_access_test.go`) a los comandos nuevos.
- [x] Tests: internal/interaction/interaction_test.go
- [x] Tests: internal/archtest/archtest_test.go
- [x] Tests: internal/archtest/target_access_test.go

## 3. Bordes del host y del target

- [x] 3.1 `internal/sys/clipboard` (diseño, decisión 3):
  - listar tipos y leer un tipo con `wl-paste` o `xclip`, según `WAYLAND_DISPLAY` y `DISPLAY`, siempre con `-selection clipboard` en `xclip`;
  - dejar texto en el portapapeles con `wl-copy` o `xclip -selection clipboard -i`, sin heredar los pipes;
  - `clipboard.unavailable` sin ninguno de los dos;
  - `notify-send` opcional, también con botones (`--action`, `--wait`);
  - la confirmación en la terminal;
  - `hyprctl activewindow -j`.

  Probar con binarios falsos en un `PATH` aislado, comprobando los argumentos de `xclip` en las tres operaciones.
- [x] Tests: internal/sys/clipboard/clipboard_test.go
- [x] 3.2 Escritura anclada en `inbox/`, en `internal/sys/local` (ADR-0028):
  - carpeta abierta sin seguir enlaces y `openat` con `O_CREAT|O_EXCL|O_NOFOLLOW` y `0644`;
  - el siguiente sufijo libre cuando el nombre está ocupado, también por un enlace (colgante o hacia un archivo de afuera);
  - borrado anclado del archivo a medio copiar, solo si sigue siendo el mismo (`dev:ino`);
  - un tope de intentos.

  Probar que el destino de un enlace plantado no cambia y que nada se escribe fuera de `inbox/`.
- [x] Tests: internal/sys/local/inbox_test.go
- [x] Tests: internal/sys/local/hostfiles_test.go
- [x] 3.3 Subcomandos ocultos `__target-send` y `__target-receive`, con pedido, encabezado y resultado enmarcados, los bytes por la entrada o la salida estándar y la línea de comandos sin datos del usuario. Los argumentos de `ssh -T -a -o ControlPath=none` se arman en `internal/sys/remote` (diseño, decisión 4). La lectura en el contenedor es un `docker exec` en flujo, en `internal/sys/docker`. Probar:
  - los argumentos, sin nombres ni rutas;
  - ruido de la shell de login antes de la marca, en los dos sentidos (`remote.SkipToMarker` sobre el mismo lector);
  - un lote largo de archivos;
  - un archivo de más de 64 MiB;
  - salida de errores de `docker exec` que no se mezcla con los bytes;
  - un error tipado que cruza, como `receive.invalid_file`;
  - un corte a la mitad, que no deja el archivo.
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/sys/remote/transfer_test.go
- [x] Tests: internal/commands/target_server_test.go

## 4. Comandos

- [x] 4.1 `yoby send` en `internal/commands` y `internal/cli` (diseño, decisiones 2, 5, 7 y 8):
  - el workspace por `--workspace` o `YOBY_WORKSPACE`, con `workspace.not_specified`;
  - `workspace.busy` por los dos puertos;
  - contenedor ausente, de otra raíz con las mismas etiquetas, o no listo, sin efectos;
  - el montaje de `inbox` con otra fuente;
  - `send.invalid_file` antes de enviar;
  - la confirmación de una lista del portapapeles: aceptada, cancelada (`send.cancelled`) y sin forma de confirmar (`send.confirmation_unavailable`), confirmando antes de tomar la exclusión;
  - envío por el puerto local y por el remoto;
  - rutas pegadas con `zellij action paste` solo con la sesión existente, un único cliente y sin destino ambiguo;
  - con dos clientes, con `YOBY_LANE` o en una ventana de lane, las rutas al portapapeles; sin portapapeles, solo informadas, con código 0;
  - `--notify`;
  - `--active-window`, con una ventana principal, una de lane, una ajena y sin Hyprland;
  - salida legible y `--json` con las rutas y dónde quedaron.
- [x] Tests: internal/commands/send_test.go
- [x] 4.2 `yoby receive`:
  - ruta relativa desde `/workspace`;
  - destino por defecto, como carpeta y como archivo;
  - `receive.exists` sin tocar el archivo;
  - `receive.invalid_file` para una ruta que falta, una carpeta o un FIFO;
  - lectura como el usuario del contenedor, por los dos puertos;
  - `workspace.busy` y la misma elección de contenedor que `send`;
  - un tamaño que no coincide o un corte (`target.ssh_failed`), que no dejan el archivo, y un reintento al mismo destino que funciona.
- [x] Tests: internal/commands/receive_test.go
- [x] 4.3 `testscript` del CLI con `wl-paste`, `xclip`, `wl-copy` y `notify-send` falsos en un `PATH` aislado: errores y códigos de salida de `send` y `receive` sin Docker (`workspace.not_specified`, `clipboard.empty`, `clipboard.unavailable`, `send.invalid_file`) y la ayuda de los dos comandos.
- [x] Tests: internal/cli/testdata/script/send-receive.txtar

## 5. Terminal

- [x] 5.1 `terminal.PlanLaunch` y la ventana de las lanes (diseño, decisión 6):
  - en kitty, `clipboard_control` sin lectura y el atajo `ctrl+alt+v` con la ruta absoluta del binario;
  - en ghostty, `clipboard-write` permitido y `clipboard-read` denegado.

  Probar los argumentos de las dos terminales y que `open.txtar` sigue viendo la clase, el título y `YOBY_WORKSPACE`. En la validación en vivo (7.2), comprobar que el proceso que lanza el atajo de kitty ve `YOBY_WORKSPACE` y, en una lane, `YOBY_LANE`.
- [x] Tests: internal/terminal/terminal_test.go

## 6. Integración

- [x] 6.1 Con Docker y la imagen local:
  - `send` de una imagen (portapapeles falso) y de dos archivos, con un nombre ocupado y un enlace plantado desde el contenedor;
  - la ruta al portapapeles falso sin cliente;
  - `receive` de un archivo y el rechazo de una carpeta.
- [x] Tests: internal/cli/testdata/integration-open/send-receive.txtar
- [x] 6.2 En `open_integration_test.go`, con PTY: `paste` con un único cliente conectado deja la ruta en el panel sin ejecutarla.
- [x] Tests: internal/cli/open_integration_test.go
- [x] 6.3 En `TestRemoteSSH`, que necesita SSH real con `YOBY_SSH_TARGET`, aunque sea `localhost`: un `send` y un `receive`. Si no hay un target SSH disponible, anotarlo en el handoff y pedírselo al usuario.
- [x] Tests: internal/cli/remote_integration_test.go

## 7. Verificación

- [x] 7.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, las integraciones de las tareas 6.1, 6.2 y 6.3, y `mise exec -- openspec validate portapapeles-e-imagenes --strict`. Anotar los resultados en el handoff.
- [x] 7.2 Validación en vivo con el usuario, que pulsa las teclas:
  - copiar con la selección de zellij y con micro, en local y en remoto;
  - `ctrl+alt+v` en kitty con una captura y con archivos copiados en el gestor de archivos, que piden confirmación con botones;
  - si el usuario lo pide, el atajo de Hyprland con ghostty.

  Anotar el resultado en el handoff, más lo que el usuario tendría que cambiar en su catálogo (por ejemplo, para nvim).

## 8. Documentación y cierre

- [x] 8.1 ADR-0028 → Aceptado. En el `Estado` del ADR-0006, agregar ADR-0028 a «Reemplazado en parte por»; en el del ADR-0023, «Reemplazado en parte por ADR-0028». En `docs/ROADMAP.md`, anotar el cambio dentro de «H6 · Interacción», que sigue abierto por `forward`.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- El cambio «Puertos» (`yoby forward`) cierra «H6 · Interacción».
- Si nvim no copia por OSC 52 con el LazyVim del usuario, ajustarlo en su catálogo, con él.
