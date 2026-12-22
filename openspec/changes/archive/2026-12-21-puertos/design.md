# Design

## Context

Las decisiones durables están en el [ADR-0030](../../../docs/adr/0030-reenvio-de-puertos.md). Este diseño solo fija cómo implementarlas.

Estado actual, observado en el código:

- `send` y `receive` resuelven el workspace con `workspaceFromEnv` y `resolveTransferTarget`, y abren `openTransferSession` (`internal/commands/transfer_session.go`): conexión con el target, exclusión del workspace y contenedor listo, elegido como en `attach`.
- El puerto del target (`targetPort`) ya tiene `DockerFindContainers` y `DockerExec`, que también cruzan al remoto por la copia de yoby del target.
- `docker.ContainerInfo` (`internal/sys/docker/docker.go`) no tiene la IP del contenedor. `parseInspectOutput` lee la salida de `docker inspect`, que sí la trae en `NetworkSettings.Networks`.
- El reenvío del agente ya arma un `ssh -N -a -o ControlPath=none -o ExitOnForwardFailure=yes -R …` en una conexión propia (`remote.ForwardArgs`, `remote.StartForward`, `internal/commands/agent_forward.go`). Es el patrón para `-L`.
- El compose que genera yoby no publica puertos ni declara redes: el contenedor queda en la red por defecto del proyecto.
- La imagen trae `procps` pero no `socat` (`experience/Dockerfile`). La imagen publicada es `experience-v3` (`internal/experience/published.go`).

## Goals / Non-Goals

**Goals:** el mismo flujo en local y en remoto, cambiando solo el transporte (proxy TCP o `ssh -L`); un núcleo puro con la lectura de `/proc/net/tcp`, la elección del puerto local y los argumentos del puente.

**Non-Goals:** reenvío en segundo plano; servicios de compose; UDP; un proceso supervisor aparte de `forward`.

## Decisions

1. **Comprobar primero, en vivo y antes de escribir código**, con una imagen local que ya trae `socat` (tarea 1.2, después de la 1.1):
   - `ssh -L 127.0.0.1:<l>:<IP de Docker>:<p>` contra el servidor real del usuario (`YOBY_SSH_TARGET`), con una app que escucha en todas las interfaces;
   - un puente `setsid socat TCP-LISTEN:<p>,bind=<IP>,fork,reuseaddr TCP:127.0.0.1:<p>` arrancado con `docker exec` en segundo plano, con un Vite que escucha en `localhost`: que sobrevive al final del `docker exec` que lo lanzó, y que `kill -TERM -<pgid>` desde el `sh` de la imagen (`dash`) corta también una conexión abierta (`kill -TERM -- -<pgid>` falla en `dash`);
   - el formato de `/proc/net/tcp` y `/proc/net/tcp6` leído como el usuario del contenedor, incluidas escuchas en `::` con y sin `IPV6_V6ONLY`;
   - dónde aparece la IP en `docker inspect` (`NetworkSettings.Networks.<proyecto>_default.IPAddress`) para un contenedor de compose;
   - qué pasa con `ssh` al suspender la laptop y volver, con `ServerAliveInterval=15` y `ServerAliveCountMax=3`;
   - cuánto tarda un `DockerExec` corto por el puerto remoto, para fijar el intervalo de observación (decisión 8).

   Lo que salga distinto se anota en el handoff y ajusta la tarea, sin cambiar la spec salvo que no haya alternativa.
2. **Comando.**
   - `yoby forward [--workspace <ws>] [--json] <puerto>[:<local>]…` y `yoby forward [--workspace <ws>] [--json] --list`.
   - Los argumentos se convierten en el borde a un tipo de dominio (puerto, puerto local, si el local fue indicado). Un error es `forward.invalid_port`, de uso (código 2), antes de leer el catálogo.
   - Orden: resolver el workspace (como `send`); elegir los puertos locales (decisión 5), para que `forward.port_busy` falle sin conectarse; abrir la sesión con `openTransferSession` (sin `checkInbox`); leer `/proc/net/tcp*`; decidir y arrancar los puentes y confirmar su escucha (decisión 6); soltar la exclusión; arrancar el transporte y confirmar que cada puerto local acepta conexiones (decisión 7); recién entonces avisar que está listo.
   - **Dos contextos:** el de la señal (SIGINT, SIGTERM, con `signal.NotifyContext` en el CLI) solo pide terminar. La conexión con el target y el transporte usan un contexto propio de `forward`, que no se cancela con la señal. Al terminar: se para el transporte y se detienen los puentes por la conexión abierta, con un plazo corto (decisión 6); recién después se cierra la sesión.
   - **Si la limpieza falla:** el `ssh` del protocolo es hijo de yoby y está en el grupo de procesos de la terminal, así que Ctrl+C también le llega y puede terminar con 255 (lo comprobó la revisión). Por eso, si la orden de limpieza falla por la conexión, por cualquier motivo, se abre una sesión nueva con el mismo plazo, se comprueba que el contenedor sigue siendo el mismo (su ID) y se detienen los puentes identificándolos por su línea de comandos, como en la decisión 6. No se cambia el grupo de procesos de los `ssh`, que pueden necesitar la terminal para autenticarse. Si tampoco responde, se avisa y se sale con código 0.
   - La exclusión se toma y se suelta con `LockWorkspace` del puerto, sin cerrar la conexión: `openTransferSession` se adapta, o `forward` arma una sesión equivalente que separa «soltar la exclusión» de «cerrar».
   - La capa de comandos recibe un `onReady` con la correspondencia y un `onEvent` para los avisos, que el CLI escribe en la salida de errores. Así la TUI podrá usar lo mismo después.
   - `--json` escribe una sola línea con el resultado listo (`workspace` y, por puerto, `port`, `local`, `changed`, `bridge`). Si falla antes, solo sale el error, como en cualquier comando. Los avisos siguen en texto por la salida de errores.
   - `--list` observa sin tomar la exclusión, como `attach`, y devuelve un resultado normal.
3. **Núcleo, en `internal/interaction`:**
   - el análisis de `<puerto>[:<local>]`;
   - la lectura de `/proc/net/tcp` y `/proc/net/tcp6`: solo el estado `0A` (LISTEN), direcciones en hexadecimal con el orden de bytes del kernel, IPv4 e IPv6, incluido `::ffff:127.0.0.1`;
   - la lista de puentes de yoby que ya corren en el contenedor (decisión 6), que llega en la misma observación;
   - el alcance de cada puerto: todas las interfaces (`0.0.0.0`, `::`), la IP del contenedor, solo `localhost` (`127.0.0.1`, `::1`, `::ffff:127.0.0.1`), u otra dirección (por ejemplo, `127.0.0.2`, que no se alcanza y solo se informa);
   - la decisión por puerto, a partir de lo observado y del puente actual: sin puente, arrancar, cambiar de destino (`127.0.0.1` ↔ `[::1]`), quitar, o «no escucha»;
   - la elección de los puertos locales con una función de prueba inyectada (decisión 5);
   - los argumentos de `socat` como lista, nunca como una línea de shell armada con datos.
4. **La IP del contenedor.**
   - `ContainerInfo` suma las redes observadas (nombre de red → IP) desde `NetworkSettings.Networks`. Cruza al remoto dentro de la misma observación de contenedores, sin un subcomando nuevo.
   - Se usa la red `<proyecto de compose>_default`; si el contenedor tiene una sola red, esa. Sin una IP válida, `forward` falla como un contenedor no listo, igual que `attach`.
5. **Puertos locales.**
   - Primero los indicados: si alguno está ocupado, `forward.port_busy`. Después, los automáticos en el orden de los argumentos: el mismo puerto si es ≥ 1024 y está libre; si no, el primero libre desde `max(puerto+1, 1024)` hasta 49151, saltando los ya elegidos en el mismo comando; sin ninguno, `forward.no_free_port`.
   - La prueba de un puerto libre es escuchar en `127.0.0.1:<p>`, en `internal/sys/local`. En local, el proxy se queda con ese listener, sin cerrarlo. En remoto se cierra y lo toma `ssh`; si otro proceso lo ocupa entre medio, `ExitOnForwardFailure` hace fallar `ssh`: al empezar es `forward.port_busy`, y en una reconexión, un intento fallido más.
6. **Puente.**
   - Arranque, con `DockerExec` como el usuario del contenedor: un `sh -c` fijo que recibe los argumentos como posicionales (`"$@"`), lanza `setsid socat …` con la entrada y las salidas en `/dev/null` e imprime el PID, que es también el del grupo.
   - **Identificar antes de decidir:** la misma observación que lee `/proc/net/tcp*` lista, desde `/proc/*/cmdline`, los `socat` líderes de su grupo cuya línea de comandos es exactamente la que genera yoby (`socat TCP-LISTEN:<puerto>,bind=<IP>,fork,reuseaddr TCP:127.0.0.1:<puerto>`, o la variante hacia `[::1]`, con el bind fuera de loopback), con su PID y su destino. Un `socat` del usuario con otras opciones u otro destino es una app más. El núcleo descuenta la escucha de esos puentes en la IP del contenedor antes de decidir el alcance de la app: un puente huérfano no hace parecer que la app escucha en la IP del contenedor, también al empezar y sin estado previo. Si el destino de un puente no es el que hace falta, o no hace falta, se detiene; nunca se reutiliza un puente, ni uno huérfano ni uno propio de un `forward` anterior.
   - Confirmación: después de arrancarlo, `/proc/net/tcp*` debe mostrar la escucha en `<IP>:<puerto>` en un par de segundos; si no (por ejemplo, otro proceso ocupa ese bind), al empezar es `forward.bridge_unavailable` con el motivo, y después un aviso.
   - Disponibilidad: `command -v socat`. Si falta y algún puerto lo necesita al empezar, `forward.bridge_unavailable` con la sugerencia `yoby experience upgrade <ws>`, más `--target <t>` en remoto, con el mismo formato que la sugerencia de `open` (`internal/commands/open.go`). Después, el mismo texto como aviso.
   - Detención, desde el `sh -c` fijo (`dash` en la imagen): `kill -TERM -<pgid>` solo si `/proc/<pid>/cmdline` sigue siendo exactamente ese `socat`, para cortar también las conexiones abiertas por `fork`; si el grupo no se puede detener, la orden falla y no se arranca otro puente encima. Un puente recién arrancado queda registrado como propio desde que la orden devuelve su PID, y solo ese PID lo confirma.
7. **Transporte.**
   - **Remoto:** `remote.PortForwardArgs(alias, correspondencias)`, con un solo `ssh -N -a -o ControlPath=none -o ExitOnForwardFailure=yes -o ServerAliveInterval=15 -o ServerAliveCountMax=3` y un `-L 127.0.0.1:<l>:<IP>:<p>` por puerto. Se lanza con el mismo runner y alias que el reenvío del agente. No se interpreta su salida de errores: solo se usa, acotada, para el mensaje si termina.
   - **Confirmación remota:** después de lanzarlo, cada `127.0.0.1:<l>` debe aceptar una conexión TCP (que se cierra enseguida) antes de un plazo, con `ssh` todavía vivo. Si `ssh` termina antes, al empezar es un error tipado con su motivo (`target.ssh_failed` o el que corresponda), sin línea de listo.
   - **Local:** un proxy en `internal/sys/local` con el listener de la decisión 5. Cada conexión abre `<IP>:<p>` con un plazo, copia en los dos sentidos y cierra cada mitad por separado. El destino se guarda de forma que un cambio de IP lo actualice sin cerrar el listener; las conexiones nuevas van siempre al destino vigente.
8. **Observar y reconectar.**
   - Cada pocos segundos (unos 3, según la tarea 1.2), por la conexión con el target que `forward` mantiene abierta y sin la exclusión: `DockerFindContainers` (ID e IP) y la lectura de `/proc/net/tcp*` con la lista de puentes.
   - **Cambio de ID o de IP:** en local se actualiza el destino del proxy; en remoto se relanza `ssh` con la IP nueva. En los dos casos se rearman los puentes, con la exclusión.
   - **Cambio en los puertos:** según la decisión del núcleo, se arranca, cambia o quita el puente, con la exclusión.
   - **Corte de la conexión con el target** (falla la observación, o termina `ssh`): se espera (1 s, duplicando hasta 30 s), se reabre la sesión, se vuelve a observar todo y se relanza el transporte con los mismos puertos locales.
   - Si la exclusión está tomada o el contenedor no existe, cuenta como un intento fallido y se espera el siguiente.
9. **Imagen.** `socat` en la lista de apt de `experience/Dockerfile`. La publicación de `experience-v4` la hace el usuario con la etiqueta, según el ADR-0016; el workflow actualiza `internal/experience/published.go`. Hasta entonces, las pruebas con puente usan la imagen local (tarea 5.1); en remoto, `TestRemoteSSH` prueba el camino sin puente y `forward.bridge_unavailable` con la imagen publicada.

## Risks / Trade-offs

- **Observar cada pocos segundos** cuesta un `docker exec` por la conexión con el target. Es aceptable para una persona; el intervalo se ajusta con lo medido en la tarea 1.2.
- **Un puente huérfano** queda si `forward` muere sin poder detenerlo. Es aceptable por el ADR-0030: no da poder nuevo y el siguiente `forward` lo reemplaza.
- **El puerto local entre la prueba y `ssh`** puede ocuparse: es una carrera fuera de §3.8 y basta con informarla.
- **Entre un cambio de IP y la siguiente observación** pasan unos segundos en los que una conexión nueva puede ir a la IP anterior. Es una ventana corta, fuera de §3.8.
