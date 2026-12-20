# Handoff: portapapeles-e-imagenes

## Estado
- **Tarea:** archivado el 2026-12-20 con la autorización del usuario. Spec `interaccion` sincronizada a `openspec/specs/interaccion/spec.md`; ARCHITECTURE.md y ROADMAP.md al día.
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-20.

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** claude-code/opus-5.5, en una sesión nueva, no en la del planificador
- **Revisor:** OpenCode/openai/gpt-6.3-astra (rondas 1 a 3)

## Próximo paso
Ninguno en este cambio. Siguientes, fuera de él: el cliente de zellij colgado en remoto (fast-track) y las mejoras de `inbox/` y `receive --clipboard` (cambio nuevo), según docs/ROADMAP.md.

## Respuesta a la revisión (ronda 3)
- **Medio, `xclip` sin propietario:** `nothingCopied` reconoce `There is no owner for the CLIPBOARD selection` (xclip de Fedora); `Can't open display` sigue siendo no disponible. Prueba: `TestServidorGraficoInaccesible`, caso «xclip sin selección» con los dos mensajes; falla por mutación sin la corrección.

## Revisión (ronda 3)

**Dictamen: requiere una corrección.** Alcance: solo la respuesta a la ronda 2. Sin altos ni bajos nuevos.

- **Medio — `internal/sys/clipboard/clipboard.go:101–104,119–122`; `internal/commands/send.go:295–297`.** Con X11 accesible y `CLIPBOARD` sin propietario, [xclip de Fedora 44](https://src.fedoraproject.org/rpms/xclip/raw/f44/f/xclip.spec) [imprime](https://github.com/astrand/xclip/blob/11cba613840b0d0e76dc2ea6d4ec7cc5f23daf88/xcprint.c#L135-L167) `xclip: Error: There is no owner for the CLIPBOARD selection` y sale con 1. Reproducido con ese diagnóstico y un `xclip` falso en `go test -overlay` temporal (`TestRevision3SinPropietario`): `Types` devuelve `ErrUnavailable`, por lo que `send` informa `clipboard.unavailable` en vez de `clipboard.empty` (spec de `interaccion`:49,120–121). Reconocer esa línea exacta en `nothingCopied` y añadirla al caso «xclip sin selección» junto a `target TARGETS not available`, manteniendo `Can't open display` como no disponible.

**Cierres comprobados:** `wl-paste` 2.0–2.1 (`No selection`), 2.2–2.3 (`Nothing is copied`) y `xclip` de la etiqueta 0.13 están cubiertos. `confirmFiles` escapa el marcado antes de que `notifyBody` duplique cada barra; no queda un escape de C activo. `ResolveHostPath` evalúa los enlaces antes de normalizar y `clipboardItems` compara con la ruta original. El 255 de `Wait` conserva su prioridad y `receiveAt` envuelve el temporal inyectado en `destWriter`. Revisadas las ocho pruebas indicadas, incluidos los dos puntos de corte al pegar. Se tomó la verificación previa sin repetir la suite.

**Cierre (2026-12-20): aprobado.** Verificación estática del medio de `xclip`: `nothingCopied` reconoce los dos diagnósticos de selección vacía. `TestServidorGraficoInaccesible` exige una lista vacía sin error para ambos y `ErrUnavailable` para `Can't open display`.

## Respuesta a la revisión (ronda 2)
Todos aceptados (implementador, 2026-12-20). Cada prueba se comprobó por mutación: falla sin la corrección.
- **Alto, escapes del cuerpo de notify-send:** `notifyBody` duplica cada barra invertida al final (después de escapar el marcado), en `Notify` y `NotifyConfirm`. Prueba: `TestNotifyCuerpoConBarras`, que aplica a lo recibido un `g_strcompress` equivalente y lo compara con el cuerpo pedido.
- **Medio, solo «nada copiado» es vacío:** `nothingCopied` reconoce la falta de selección de cada backend (`Nothing is copied`, `No selection`, `target TARGETS not available`, o sin mensaje); cualquier otro fallo es `clipboard.unavailable`. Prueba: `TestWaylandSinSeat` (y `TestServidorGraficoInaccesible` sigue).
- **Bajo, `enlace/..`:** `ResolveHostPath` resuelve la ruta tal cual, sin `Clean` previo, y la confirmación compara con la ruta original. Prueba: `TestResolveHostPathEnlaceConPuntos`.
- **Bajo, 255 con fallo del destino:** `ReceiveFile` conserva un 255 de `Wait` y solo descarta la terminación provocada por `Kill`. Sin prueba propia (dos fallos coincidentes, §3.8).
- **Bajo, pruebas que no distinguían:** ruido de 4 MiB en `TestTransferSendRuidoSinMarca`; el disco lleno se provoca desde `receiveAt` con una dependencia nueva `createReceiveTemp` (`TestReceiveDiscoLleno`, local y remoto); `TestTransferSendLocalCancelado` cuenta las lecturas; `TestSendCorteAlPegar` corta en `list-clients` y en `paste`; `TestSoloWlCopy` comprueba la escritura con un `wl-copy` hecho de internos de sh.

## Revisión (ronda 2)

**Dictamen: requiere correcciones.** Pruebas puntuales con `go test -overlay` temporal y un servicio de notificaciones en un bus D-Bus aislado. Se tomó la verificación 7.1 registrada.

- **Alto — `internal/sys/clipboard/clipboard.go:206–209`, `internal/commands/send.go:320–328,357–364`.** Con la fixture de `send` y `notify-send` 0.8.9, el enlace `inbox/foto.png\000 → …/privado.txt` llegó por D-Bus como `inbox/foto.png`; al aceptar se enviaron los bytes de `privado.txt`. Sin carreras: el binario interpreta escapes del cuerpo, incluidos `\n` y octales que reintroducen marcado. Duplicar las barras invertidas al pasar el cuerpo a `notify-send` después de escapar el marcado. `TestDisplayPath` solo prueba el texto previo: verificar también lo recibido por el notificador.
- **Medio — `internal/sys/clipboard/clipboard.go:95–104,118–120`.** Con la conexión Wayland cerrada, `wl-paste --list-types` 2.3.0 salió con 1 y `The compositor does not seem to implement seat…`. `Types` lo interpreta como vacío. Reconocer solo la ausencia de selección de cada backend como vacío y propagar los demás fallos como `clipboard.unavailable`.
- **Bajo — `internal/sys/local/hostfiles.go:56`, `internal/commands/send.go:321`.** Si `alias` apunta a `carpeta/sub`, `alias/../foto` envió `foto` en vez de `carpeta/foto`, sin mostrar la diferencia. `Clean` elimina `..` antes de resolver el enlace. Pasar la ruta original a `EvalSymlinks` y comparar con la original al mostrarla. Ruta rebuscada (§3.8).
- **Bajo — `internal/commands/transfer.go:435–437,492–495`.** Con `ENOSPC` y un 255 real simulado, `ReceiveFile` borró el 255 y devolvió `receive.invalid_destination`. Conservar el 255 de `Wait` y descartar solo la terminación provocada por `Kill`. Dos fallos coincidentes (§3.8); cada uno por separado se clasifica bien.
- **Bajo — `internal/commands/target_server_test.go:1523–1524,1547–1559,1562–1575`, `internal/commands/send_test.go:612–623`.** Por mutación siguieron pasando las pruebas sin `Kill` en envío (el lector de 64 KiB absorbe los 68 KiB en dos lecturas), sin instalar `destWriter` en `receiveAt`, sin `ctxReader` y sin propagar el corte de `paste`. Con 4 MiB de ruido la prueba sí distingue la versión sin `Kill`. Usar ese volumen, provocar el fallo desde `receiveAt`, contar lecturas y simular el corte en ambos comandos de zellij.

**Cierres comprobados:** resolución de enlaces normales (también en carpetas), apertura sin enlaces y confirmación en terminal; ruido excesivo en ambos sentidos, cancelación local y en `serveTargetSend`, error de destino aislado y corte SSH aislado; corte en `list-clients` y `paste`, alternativa por sesión ausente, clientes o plugin y OR con `YOBY_LANE`; solo `wl-copy` y preferencia de `xclip` con `DISPLAY` sin `wl-paste`; reinicio del destino del CLI y estado de `ARCHITECTURE.md`. `TestSoloWlCopy` comprueba capacidad, no la escritura: usar internos de sh en lugar de `cat` en su `PATH` aislado si se prueba `WriteText` (`internal/sys/clipboard/clipboard_test.go:306–320`).

## Revisión (ronda 1)

**Dictamen: requiere correcciones.** Los bajos no bloquean. Reproducidos el alto y los medios con `go test -overlay` temporal sobre las fixtures del cambio, sin escritorio ni red. Los bajos son de revisión estática. Se tomó la verificación 7.1 ya registrada.

- **Alto — `internal/commands/send.go:293–296`, `internal/sys/local/hostfiles.go:27`.** La confirmación mostró solo `inbox/imagen.png`, un enlace ya presente en el workspace local; al aceptar, se enviaron los bytes de `privado.txt` fuera del workspace. Sin carreras. Rechazar enlaces en la ruta del portapapeles o confirmar la ruta efectiva y vincular la lectura al archivo confirmado (ADR-0028:47).
- **Medio — `internal/commands/transfer.go:331–333`.** Si `SkipToMarker` rechaza el ruido antes de que el otro extremo lea el pedido, el host espera al escritor sin drenar la salida. Reproducido con `transferRunner` y tuberías del SO (4 MiB de ruido y archivo de 4 MiB): solo terminó al matar el proceso. Ante error de protocolo, cortarlo antes de esperar al escritor y recoger su salida/estado.
- **Medio — `internal/commands/transfer.go:171–172,428–429,461–483`.** Con `ENOSPC` al escribir el temporal, `receive` devuelve un error sin tipo en local (`internal.error` en el CLI) y `target.ssh_failed` en remoto, sin corte de red. Tipar el fallo de escritura del host como `receive.invalid_destination` en ambos puertos, distinguiéndolo de un corte real y de la terminación provocada por el propio host.
- **Medio — `internal/commands/transfer.go:511–514,94–117`.** Cancelar durante el primer archivo local dejó los dos en `inbox/` y devolvió éxito. Pasar el contexto a la copia, comprobarlo por bloques y antes de confirmar el lote, y usar el mismo aborto anclado al cancelar.
- **Medio — `internal/commands/send.go:366–376`.** Un `target.ssh_failed` durante `list-clients` o `paste` se convierte en `false`, éxito y notificación de rutas en el portapapeles. Propagar el corte por `deliverPaths` y `sendRun`, indicando que la copia ya terminó (`openspec/specs/targets/spec.md:61`).
- **Medio — `internal/commands/send.go:177`.** `--active-window` con título principal pisa `YOBY_LANE` y permite pegar en la sesión principal. Combinar ambas señales con OR.
- **Medio — `internal/sys/clipboard/clipboard.go:85–92`.** Con `DISPLAY` inaccesible y `xclip` que indica `Can't open display`, la lista vuelve vacía sin error. Clasificar como `clipboard.empty` solo la ausencia de selección; propagar el fallo de conexión como `clipboard.unavailable`.
- **Bajo — `internal/interaction/interaction.go:111–114`, `internal/commands/send.go:317–324`.** Los controles codificados en una URI se muestran literalmente; un salto de línea puede presentar una ruta como varias. Mostrar cada ruta de forma inequívoca, escapando controles y el marcado que interprete el notificador.
- **Bajo — `internal/cli/interaction.go:46–50`.** En la misma `App`, `receive a informe` seguido de `receive b` conserva `informe` como destino. Inicializar el destino en cada ejecución.
- **Bajo — `internal/sys/clipboard/clipboard.go:61–73`, `internal/commands/send.go:347–353`.** Con Wayland y solo `wl-copy`, un envío explícito sin cliente solo muestra las rutas porque abrir el portapapeles exige `wl-paste`. Detectar la capacidad de escritura por separado.
- **Bajo — `docs/ARCHITECTURE.md:5`.** El estado aún declara toda la interacción pendiente y termina en el ADR-0027, aunque §§5–6 ya incluyen `send`/`receive` y el ADR-0028. Actualizar el resumen y precisar qué falta de H6.

## Respuesta a la revisión (ronda 1)
Todos aceptados (implementador, 2026-12-20):
- **Alto, enlace en la lista:** cada ruta de la lista se resuelve (`local.ResolveHostPath`), la confirmación muestra `ruta → efectiva` si difieren, y se lee ese archivo con `openat2(RESOLVE_NO_SYMLINKS)` (`local.OpenResolvedHostFile`): si algo cambia un enlace después de confirmar, falla en vez de leer otro. Pruebas: `TestSendListaConEnlace`, `TestOpenResolvedHostFile`.
- **Medio, espera al escritor:** sin respuesta legible, `SendFiles` y `ReceiveFile` cortan el ssh antes de esperar al escritor. Prueba: `TestTransferSendRuidoSinMarca`.
- **Medio, disco lleno:** `receive` envuelve el temporal en `destWriter`, que tipa el fallo como `receive.invalid_destination` en los dos puertos. Prueba: `TestTransferReceiveDestinoFalla`.
- **Medio, cancelación:** `writeInbox` recibe el contexto, corta la copia por bloques y lo comprueba antes de confirmar el lote; el aborto anclado borra lo creado. Prueba: `TestTransferSendLocalCancelado`.
- **Medio, corte al pegar:** `writeToSession` y `deliverPaths` devuelven el corte de SSH; `send` lo informa como `target.ssh_failed` diciendo que los archivos ya están en inbox/. Prueba: `TestSendCorteAlPegar`.
- **Medio, ventana principal con `YOBY_LANE`:** las dos señales se combinan con OR. Prueba: `TestSendVentanaPrincipalConLane`.
- **Medio, `DISPLAY` inaccesible:** «Can't open display» de xclip y «Failed to connect to a Wayland server» de wl-paste son `clipboard.unavailable`; solo la falta de selección es vacío. Prueba: `TestServidorGraficoInaccesible`.
- **Bajo, controles en las rutas:** `interaction.DisplayPath` cita y escapa una ruta con controles, y el cuerpo de la notificación escapa el marcado. Prueba: `TestDisplayPath`.
- **Bajo, destino de `receive` en la misma `App`:** se reinicia en cada ejecución (`internal/cli/interaction.go`). Sin prueba: es una asignación en el RunE y el CLI no expone otra forma de ejecutar dos veces la misma `App`.
- **Bajo, solo `wl-copy`:** `Open` acepta Wayland con solo `wl-copy` (si no hay `xclip` con `DISPLAY`): no lee, pero deja las rutas. Prueba: `TestSoloWlCopy`.
- **Bajo, estado de ARCHITECTURE:** la línea de estado incluye la interacción con el portapapeles y los archivos, y el ADR-0028; quedan `forward`, túneles, identidades remotas y TUI.

## Validación en vivo (7.2, 2026-12-20, workspace `yoby` en kitty)
- Proyecto `yoby` creado en el catálogo del usuario con la copia local como repositorio (`llave-prueba` no entra a GitHub); `local.toml` pasado a `terminal = "kitty"` durante la prueba (copia en la carpeta temporal de la sesión): **volver a `ghostty` al terminar**.
- kitty: argumentos y `YOBY_WORKSPACE=yoby` en el proceso, comprobados. `ctrl+alt+v` con una captura: llega al prompt, con notificación. Con `paste`, Claude Code la toma como imagen.
- El usuario validó la copia desde zellij y desde micro, y los archivos del gestor con los botones Enviar/Cancelar (2026-12-20). En remoto (`mig-remoto` en `yohany@192.168.1.18`): `yoby send --workspace mig-remoto` desde ghostty y `ctrl+alt+v` en kitty pegan la ruta en bash, después de quitar el cliente colgado. La copia por OSC 52 desde zellij y micro en la ventana remota llega al host (confirmado por el usuario). nvim también copia al host (`"+yy` y `y` en modo visual), sin cambios en el catálogo del usuario. Con los agentes instalados en `srv` (por el usuario, con `yoby agent install … --target srv`), el portapapeles funciona también con un agente en el workspace remoto.
- `ctrl+alt+v` solo existe en ventanas abiertas por un yoby con este cambio: la que abrió el binario instalado anterior no lo tenía.

## Comprobaciones en vivo (1.1, 2026-12-20)
- **zellij 0.46.1 (imagen `:dev`):** reenvía al cliente el OSC 52 de un programa del panel, y la selección con el mouse sale como OSC 52. **No** reenvía OSC 5522 (0 secuencias en la salida del cliente).
- **`list-clients`:** encabezado `CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND` y una fila por cliente; sin clientes, solo el encabezado (rc 0); sesión inexistente: rc 1, `Session '<s>' not found`.
- **`write-chars`:** sin cliente devuelve rc 0 enseguida y el texto se pierde; con un cliente deja el texto en la línea sin ejecutarlo.
- **kitty 0.51.1:** `-o clipboard_control=write-clipboard write-primary` (sin `read-*` la lectura responde `EPERM`); `no-append` ya no existe y se quita. `-o map ctrl+alt+v launch --type=background <yoby> send --notify` se parsea (mods ctrl+alt); la ruta se cita con comillas. El proceso en segundo plano hereda el entorno del proceso de kitty (`default_env`): se verifica en vivo en 7.2.
- **ghostty 1.4.0:** `--clipboard-read=deny` y `--clipboard-write=allow` (valores `ask|allow|deny`). Ninguna de sus 88 acciones ejecuta comandos. Soporta OSC 5522.
- **`hyprctl activewindow -j`:** campos `class` y `title` (sin ventanas de yoby abiertas para verlo con una real: 7.2).
- **`notify-send` 0.8.9:** `--action=NOMBRE=Texto` implica `--wait` e imprime el NOMBRE elegido; el demonio (quickshell) anuncia `actions`. El clic real necesita al usuario: pasa a 7.2.

## Hallazgos
- **Fuera de este cambio (attach remoto):** al cerrar la ventana de un workspace remoto, el cliente de zellij sigue vivo dentro del contenedor (cortar `docker exec` no mata el proceso de adentro); en local sí se limpia. Con ese cliente colgado, la sesión tiene dos clientes y `send` deja la ruta en el portapapeles en vez de pegarla. Visto en la 7.2 con `mig-remoto` (2026-12-20; se mató a mano el PID colgado). → el usuario decidió dejarlo para después de este cambio: anotado en docs/ROADMAP.md, «Pendiente sin hito asignado».
- `clipboard.empty` con solo texto en el portapapeles ahora lo dice («solo tiene texto…»), probado en `send_test.go`.
- En la 7.2, Claude Code convertía en imagen una ruta pegada pero no la que llegaba con `write-chars` (teclas) → las rutas se pegan con `zellij action paste` (ADR-0028 y diseño actualizados; promovido a ADR-0028). Validado en vivo: Claude Code la convierte en `[Image #N]`, también con el espacio final.
- `zellij action paste` sin `--pane-id` no llega al panel cuando el cliente se conecta desde el host (`docker exec -it … attach`); con un cliente dentro del contenedor sí. Con `--pane-id` (el panel con foco que da `list-clients`) llega siempre → `send.go`, `send_test.go`, la integración con PTY (pty_here_and_attach_detach) y AGENTS.md §4 (zellij).
- `zellij action dump-screen` recorta los espacios finales de cada línea: el espacio final del pegado no se ve en la captura → test `open_integration_test.go` (pty_here_and_attach_detach).
- `go test -run 'A/(b/c|d)$'` no selecciona `A/b/c`: Go separa el patrón por `/` aunque esté entre paréntesis. Usar `-run 'A/(b|d)$/^c$'`. → no se promueve: es del propio `go test` y §4 está en su tope.
- Un default de micro chocaría con el reemplazo completo de `settings.json` del perfil en `dot apply` → sin defaults de micro ni nvim (diseño del cambio).
- El protocolo limita cada marco a 64 MiB y JSON reemplaza UTF-8 inválido → bytes por SSH propio (ADR-0028).

## Decisiones menores
- kitty: la ruta del binario va entre comillas simples en el `map`, que kitty separa como una shell.
- `terminal.ParseWindow`: una ventana de yoby cuyo título no es el principal (una lane, o un programa que lo cambió) se trata como lane: las rutas van al portapapeles.
- Códigos nuevos de los comandos: `workspace.inbox_mismatch` (el montaje de inbox no viene de inbox/), `receive.invalid_destination`, `window.unavailable`. La preparación común (catálogo, target, exclusión y contenedor listo) está en `commands/transfer_session.go`, que también cubre `targetPortRule`.
- Los comandos de zellij sobre la sesión (`SessionAction`, `SessionClients`) viven en la slice `workspace`, junto a `PlanAttach`.
- Transferencias: los bytes viajan en trozos (`remote.ChunkWriter`/`ChunkReader`, 4 bytes de tamaño, trozo 0 al final), así no hay tope de tamaño ni hace falta rellenar si un archivo cambia; `receive` cierra con un mensaje final con el error de la lectura. Los pedidos se escriben en una goroutine en los dos sentidos.
- El puerto suma `SendFiles` y `ReceiveFile`; el núcleo del target (`writeInbox`, `readContainerFile`, en `commands/transfer.go`) es el mismo en local y en la copia remota. Códigos nuevos: `send.failed`, `receive.failed`, `receive.size_mismatch`, `target.transfer_invalid`.
- Ayudantes del host en `sys/local/hostfiles.go`: `OpenHostFile` (abre con `O_NONBLOCK` para que un FIFO no cuelgue) y `CreateReceiveTemp`/`Publish` con `RENAME_NOREPLACE`.
- Prefijo de un nombre vacío o con punto inicial: `file` (`.bashrc` → `file.bashrc`); nombre limpio acotado a 200 bytes conservando la extensión; tope de sufijos `-999`.
- `terminal.ParseWindow` reconoce workspace y lane desde la clase y el título: la slice `terminal` ya es dueña de esa identidad. `internal/interaction` no importa nada del módulo.
- La confirmación en terminal pregunta por la salida de errores (requiere stdin y stderr terminal) para no ensuciar `--json`.
- `--workspace` deja los posicionales de `send` para archivos. `LockWorkspace` protege la operación y `O_EXCL` la creación de cada archivo.
- `YOBY_LANE`: rutas al portapapeles. Hyprland opcional para ghostty; el usuario acepta que el atajo no actúe en ventanas ajenas y pide `xclip` además de `wl-paste`.

- Hallazgo 1 (2026-12-20): el usuario eligió confirmar en el host la lista de archivos del portapapeles (terminal o notificación con botones). Las capturas se envían sin confirmar.

## Descartado
- `scp` sigue enlaces y elude la copia de yoby; trocear en JSON exige base64 y retener descriptores (ADR-0028). El usuario eligió `ctrl+alt+v` frente a `ctrl+v` inteligente.

## Preguntas para el usuario
- Ninguna.

## Respuesta a la ronda 1

Todos aceptados (planificador, 2026-12-20):
1. **Lista de archivos falsa (alto):** confirmación en el host con las rutas reales, elegida por el usuario. Es un requisito nuevo en la spec, y está en el ADR («Portapapeles»), en el diseño (decisiones 2 y 3) y en las tareas 2.1, 3.1, 4.1 y 7.2. La tarea 1.1 comprueba OSC 5522 y `notify-send --action`.
2. **Exclusión:** `LockWorkspace` en `send` y `receive`; la confirmación ocurre antes de tomarla (decisión 2, spec, tareas 4.1 y 4.2).
3. **Contenedor:** `observeWorkspaceContainers` y `ReadyContainer` como en `attach`, más `MountMatches` de `inbox` (decisión 2, tarea 4.1).
4. **`receive`:** flujo aparte de la salida de errores, temporal y `RENAME_NOREPLACE` tras comprobar el tamaño (ADR, decisión 4, escenario «Corte a la mitad», tareas 3.3 y 4.2).
5. **Línea de comandos:** sin datos del usuario; pedido enmarcado por la entrada; `Marker` y `SkipToMarker` sobre el mismo lector (ADR, decisión 4, tarea 3.3).
6. **`xclip`:** `-selection clipboard` en las tres operaciones; sin portapapeles, las rutas se informan con código 0 (spec, decisiones 3 y 5, tareas 3.1 y 4.1).
7. **Copia:** garantía acotada a configuraciones que no la desactivan; ghostty con `--clipboard-write=allow` (spec, decisión 6, riesgos). Si falla el reenvío, se detiene en 1.1.
8. **Destino ambiguo:** un único cliente, `YOBY_LANE` o una ventana de lane por título, y en esos casos al portapapeles (spec, decisiones 5 y 8, tarea 4.1).
9. **archtest:** en la tarea 2.1, con su línea de Tests.
10. **Pruebas:** comprobar el entorno del hijo de kitty en 7.2; nueva tarea 6.2 con `open_integration_test.go`; 6.3 anota que `TestRemoteSSH` necesita `YOBY_SSH_TARGET`.

## Revisión 0.1, ronda 1

**Veredicto: rechazado.** OpenCode / `openai/gpt-6.3-astra` · revisor · 2026-12-20. Revisión estática; 1.1 pendiente. `spec.md` = `specs/interaccion/spec.md`.

1. **Alto — `spec.md:45`, `design.md:75`, ADR-0028:42–50.** Kitty 0.51.1 permite MIME arbitrarios por OSC 5522 con `write-clipboard` (`kitty/clipboard.py:303–312,451–460,521–525`). Si el contenedor publica `text/uri-list`, el atajo para una captura podría entregarle archivos del host que no podía leer. Autorizar las rutas efectivas en el host antes de abrirlas. Probar lista no confiable sola y junto a PNG.
2. **Medio — `design.md:36`, `tasks.md` 4.1–4.2.** `O_EXCL` no excluye `open --recreate` ni otro envío (ADR-0024). Tomar `targetPort.LockWorkspace` desde antes de observar hasta terminar la transferencia. Probar `workspace.busy` por ambos puertos.
3. **Medio — `design.md:37`, `spec.md:19`.** Dos raíces pueden compartir etiquetas; `Running` incluye `starting`. Reutilizar `observeWorkspaceContainers` y `ReadyContainer` como en `open.go:737–760`. Probar rechazo sin efectos de raíz ajena, contenedor no listo y bind de `inbox` incorrecto al enviar.
4. **Medio — ADR-0028:39–41, `design.md:54`, `tasks.md` 3.3 y 4.2.** `DockerExec` mezcla stderr y stdout en memoria (`sys/docker/exec.go:156–168`). Un `receive` truncado bloquea el reintento. Separar bytes, comprobar tamaño y éxito antes de publicar sin reemplazo. Probar >64 MiB, stderr, corte SSH (`target.ssh_failed`) y reintento al mismo destino.
5. **Medio — ADR-0028:27–30, `design.md:53–56`.** Los nombres en argv y encabezado arriesgan exceder el límite de un argumento. Dejarlos solo en el encabezado. Usar `remote.Marker` y `SkipToMarker` con el mismo lector (ADR-0023:43); probar ruido de login en ambos sentidos y lote largo.
6. **Medio — `spec.md:64`, `design.md:46–50`.** `xclip -i` escribe en PRIMARY. Probar `-selection clipboard` al listar, leer y escribir. Sin cliente y sin `wl-copy`/`xclip`, informar y probar las rutas ya enviadas en texto y JSON.
7. **Medio — `proposal.md:7`, `spec.md:4–16`, `design.md:64,79`.** El perfil puede desactivar la copia (ADR-0025, `compose.go:536–549`). Acotar la garantía a configuración compatible y programas que emiten OSC 52. Si falla el reenvío, parar según 1.1. Ghostty separa permisos: fijar `--clipboard-write=allow` y probar escritura y lectura denegada en ambas terminales.
8. **Medio — `spec.md:64`, `design.md:58–71`.** Hyprland no hereda `YOBY_LANE` de la ventana; la clase coincide con la principal (`terminal.go:103–119`). Puede escribir en otra sesión. Definir y probar destino con lane activa, sesión inexistente y clientes con focos distintos; usar portapapeles ante ambigüedad.
9. **Bajo — `tasks.md` 2.1, 3.1 y 4.** Registrar `interaction`, `sys/clipboard` e importadores en `internal/archtest/archtest_test.go:154–178` para pasar las fronteras; extender `targetPortRule` a los comandos nuevos.
10. **Bajo — `tasks.md` 5.1, 6.1–6.2.** Verificar `YOBY_WORKSPACE`/`YOBY_LANE` en el hijo real de kitty (ADR-0006:70). Añadir `Tests: internal/cli/open_integration_test.go` para el PTY; `TestRemoteSSH` requiere SSH real con `YOBY_SSH_TARGET`, aunque sea localhost.

## Revisión 0.1, ronda 2

**Veredicto: aprobado.** OpenCode / `openai/gpt-6.3-astra` · revisor · 2026-12-20. Revisión estática final de los cierres; las comprobaciones en vivo corresponden a 1.1.

1. **Cerrado.** El host exige confirmar las rutas reales por terminal o botones, incluso con PNG junto a la lista; sin confirmación no salen archivos. La imagen sola se envía sin confirmar.
2. **Cerrado.** Ambos comandos toman `LockWorkspace` tras la posible confirmación y antes de observar, hasta terminar; 4.1 y 4.2 cubren `workspace.busy`.
3. **Cerrado.** Se reutilizan `observeWorkspaceContainers` y `ReadyContainer` de `attach`; `send` comprueba además el origen de `inbox` con `MountMatches`.
4. **Cerrado.** `receive` separa stderr y publica el temporal con `RENAME_NOREPLACE` solo tras comprobar tamaño y éxito; 3.3 y 4.2 cubren más de 64 MiB, corte y reintento.
5. **Cerrado.** El pedido viaja enmarcado por stdin, sin nombres en argv; se conserva el lector de `SkipToMarker` y 3.3 prueba ruido en ambos sentidos y un lote largo.
6. **Cerrado.** Las tres operaciones de `xclip` usan `-selection clipboard`; si no se pueden copiar las rutas, se informan en texto y JSON con código 0.
7. **Cerrado.** La garantía se limita a configuraciones compatibles y programas que emiten OSC 52; 5.1 prevé probar los argumentos que permiten escribir y deniegan leer en ambas terminales.
8. **Cerrado.** Solo se escribe en una sesión existente con un cliente y destino inequívoco; `YOBY_LANE` o el título de lane desvían las rutas al portapapeles.
9. **Cerrado.** 2.1 incluye paquetes, importadores y `targetPortRule`. Nota baja de trazabilidad: esta regla está en `internal/archtest/target_access_test.go:82`, cuya línea `Tests:` falta en 2.1.
10. **Cerrado.** 5.1 remite a 7.2 para verificar el entorno del hijo real de kitty; 6.2 identifica el test con PTY y 6.3 exige SSH real con `YOBY_SSH_TARGET`.
