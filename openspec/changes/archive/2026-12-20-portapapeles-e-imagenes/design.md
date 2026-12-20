# Design

## Context

Las decisiones durables están en el [ADR-0028](../../../docs/adr/0028-envio-y-recepcion-de-archivos.md). Este diseño solo fija cómo implementarlas.

Estado actual, observado en el código:

- `terminal.PlanLaunch` abre kitty con `--class dev.yoby.ws-<ws> --title … yoby attach <ws>` y `YOBY_WORKSPACE` en el entorno, y ghostty con `--class=…`. Cada ventana es un proceso propio de la terminal.
- La imagen deja zellij con `copy_on_select true` y sin `copy_command`, de modo que copia por OSC 52 (`experience/zellij/config.kdl`). No trae una configuración de micro ni de nvim. Agregar un `settings.json` de micro por defecto chocaría con el perfil del usuario, que lo reemplaza completo (AGENTS.md §4, mise).
- La carpeta `workspaces/<ws>/inbox/` se crea en `workspace create` y se monta con escritura en `/workspace/inbox`.
- El puerto del target ya tiene `DockerExec` y `DockerFindContainers`, que también cruzan al remoto. El `attach` remoto ya usa un subcomando oculto con el paso en base64url (`target_hidden.go`, `remote.AttachArgs`).
- La sesión de zellij del workspace se llama como el workspace y corre como `ContainerRemoteUser`. Las lanes usan otro `ZELLIJ_SOCKET_DIR`.

## Goals / Non-Goals

**Goals:** el mismo código de escritura anclada en local y en remoto; un adaptador del host para el portapapeles, las notificaciones y `hyprctl`, con un `PATH` aislado en las pruebas.

**Non-Goals:** las sesiones de las lanes; macOS; carpetas; un puente permanente entre el contenedor y el host.

## Decisions

1. **Comprobar primero, en vivo y antes de escribir código:**
   - que zellij 0.46.1 reenvía a la terminal un OSC 52 de un programa del panel;
   - qué imprime `zellij --session <s> action list-clients` con y sin clientes conectados, y si `write-chars` sin cliente falla o se queda esperando;
   - la sintaxis de `-o clipboard_control=…` y `-o map ctrl+alt+v launch --type=background …` de kitty;
   - el nombre exacto de la opción `clipboard-read` de ghostty;
   - que ghostty no tiene una acción de atajo que ejecute comandos;
   - la clase y el título que informa `hyprctl activewindow -j` para kitty y para ghostty;
   - si un OSC 5522 de kitty (tipos MIME arbitrarios) emitido dentro de zellij llega a kitty: la confirmación se exige igual, pero el resultado se anota;
   - que `notify-send --action=… --wait` devuelve el botón elegido con el demonio de notificaciones del usuario.

   Lo que salga distinto se anota en el handoff y ajusta la tarea, sin cambiar la spec salvo que no haya alternativa.
2. **Comandos.**
   - **`yoby send [--workspace <ws>] [--notify] [--active-window] [<archivo>…]`.**
   - **`yoby receive [--workspace <ws>] <ruta> [<destino>]`.**
   - El workspace va con una bandera, y no como posicional, porque los posicionales son archivos.
   - Los dos toman `targetPort.LockWorkspace` desde antes de observar el contenedor hasta terminar la transferencia y las rutas (ADR-0024: un segundo comando falla con `workspace.busy`). Si hay que confirmar una lista del portapapeles, se confirma antes de tomar la exclusión, para no retenerla mientras el usuario decide.
   - El contenedor se elige igual que en `attach` (`open.go`): `observeWorkspaceContainers` y `workspace.ReadyContainer`, con los mismos errores para un contenedor ausente, ajeno a la raíz o no listo. `send` además comprueba con `MountMatches` que la fuente del montaje `/workspace/inbox` es la carpeta `inbox/` del workspace.
3. **Núcleo y bordes.**
   - **Núcleo puro, en una slice nueva, `internal/interaction`:**
     - limpiar los nombres;
     - elegir entre archivos e imagen;
     - leer la `text/uri-list`;
     - elegir la extensión según el MIME;
     - armar el texto de las rutas.
   - **Bordes, en `internal/sys`:**
     - el portapapeles del host, en `internal/sys/clipboard`, siempre sobre la selección `CLIPBOARD`: `wl-paste --list-types` y `--type`; `xclip -selection clipboard -t TARGETS -o` y `-t <tipo> -o`; y para dejar las rutas, `wl-copy` y `xclip -selection clipboard -i`;
     - `notify-send`, para avisos y para la confirmación con botones (`--action` y `--wait`);
     - la confirmación en la terminal, si la entrada y la salida son una terminal;
     - `hyprctl`;
     - la escritura anclada en `inbox/`, en `internal/sys/local`.
   - `wl-copy` y `xclip -i` se quedan en segundo plano sirviendo el portapapeles. Se lanzan sin heredar los pipes del comando, con la salida en `/dev/null`, para no colgar `Wait`.
4. **Remoto.**
   - **Subcomandos ocultos, sin datos del usuario en la línea de comandos:**
     - `__target-send` recibe por la entrada estándar el pedido enmarcado (raíz, workspace, nombres propuestos y tamaños) y después los bytes de cada archivo. Responde con un resultado enmarcado: los nombres finales o un error tipado.
     - `__target-receive` recibe el pedido enmarcado (raíz, workspace, contenedor y ruta) y responde con un encabezado enmarcado (tamaño o error) y después los bytes.
   - La salida de la copia empieza con `remote.Marker`. El host la busca con `remote.SkipToMarker` sobre el mismo lector que después lee el resultado o los bytes, para no perder lo que quedó en el búfer.
   - **Lectura en el contenedor:** un `docker exec` propio en `internal/sys/docker`, con la salida estándar en un flujo aparte de la de errores, sin acumular en memoria. Primero averigua el tipo y el tamaño, y después copia. `DockerExec` no sirve, porque mezcla las dos salidas en un búfer.
   - **Publicación en el host:** un temporal en la carpeta de destino y `renameat2(RENAME_NOREPLACE)` solo si el tamaño coincide y la lectura terminó bien.
   - Los argumentos de `ssh` los arma `internal/sys/remote`, igual que `AttachArgs`, pero con `-T`.
   - Los errores cruzan con el mismo esquema que el protocolo (`target_wire.go`).
5. **Rutas en la sesión.**
   - Por el puerto, con `DockerExec` como `ContainerRemoteUser`: primero `list-clients`, y solo si la sesión existe y tiene exactamente un cliente con foco en un panel de terminal, `paste --pane-id <panel> -- "<rutas> "` (un pegado: un agente de código trata la ruta como pegada por el usuario; con `write-chars` llegaba como teclas y Claude Code no la convertía en imagen).
   - Con `YOBY_LANE` en el entorno, o con `--active-window` en una ventana cuyo título no es `yoby · <ws>`, no se escribe en la sesión: las rutas van al portapapeles del host.
   - Sin `wl-copy` ni `xclip`, las rutas solo se informan, en texto, en `--json` y con `--notify`, y el comando termina bien.
6. **Atajo de kitty y lectura del portapapeles.**
   - `terminal.PlanLaunch` agrega, solo en kitty:
     - `-o clipboard_control=write-clipboard write-primary` (kitty 0.51.1 ya no admite `no-append`);
     - `-o map ctrl+alt+v launch --type=background <yoby> send --notify`.
   - En ghostty agrega `--clipboard-write=allow` y `--clipboard-read=deny`.
   - Lo mismo vale para las ventanas de las lanes, que comparten `planLaunchWithArgs`.
7. **`--notify`:** al terminar, muestra con `notify-send` el resumen (rutas o código de error). Si `notify-send` no está, no muestra nada. El código de salida no cambia.
8. **`--active-window`:**
   - lee la clase y el título de `hyprctl activewindow -j`;
   - si coincide con `dev.yoby.ws-<ws>`, usa ese workspace;
   - si es otra ventana, termina con código 0;
   - sin `HYPRLAND_INSTANCE_SIGNATURE` o sin `hyprctl`, falla con `window.unavailable`.

## Criterio de amenaza

El contenedor controla `inbox/` y lo que hay en él. Con la escritura anclada y `O_EXCL`, un enlace o un archivo plantado solo hace que se elija otro nombre. Un archivo que el contenedor cambia después de recibirlo no le da ningún poder nuevo, porque ya podía escribir allí. `receive` lee con el usuario del contenedor y solo entrega en el host lo que ese usuario ya puede leer. El portapapeles del host solo se lee en el host, cuando el usuario lo pide, y la terminal niega la lectura por OSC 52. El contenedor sí puede escribir en el portapapeles, incluso una lista de archivos falsa (hallazgo 1 de la ronda 1). Por eso una lista nunca se envía sin que el usuario confirme en el host las rutas reales.

## Risks / Trade-offs

- **zellij podría no reenviar el OSC 52 de un programa del panel.** El texto copiado con la selección de zellij sí llega. Si pasa, el implementador se detiene y lo consulta (tarea 1.1).
- **Un perfil puede desactivar la copia** en su `config.kdl` (ADR-0025). La garantía cubre la configuración de la imagen y las que no la desactivan.
- **Un escritorio sin notificaciones con botones** no puede confirmar desde el atajo. Se informa con `send.confirmation_unavailable`, y queda `yoby send <archivo>` desde la terminal.
- **nvim y LazyVim:** que copien por OSC 52 depende de la configuración del usuario, en su catálogo. Se le avisa del resultado; yoby no lo toca.
- **Un `ctrl+alt+v` en una ventana que no es de yoby,** con el atajo de Hyprland, no hace nada. Se acepta.
- **Archivos muy grandes en remoto:** no hay tope, y el comando muestra el tamaño enviado. No hay barra de progreso en esta versión.
