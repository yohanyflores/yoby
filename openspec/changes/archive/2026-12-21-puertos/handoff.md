# Handoff: puertos

## Revisión de la planificación
Rondas 1 y 2 del revisor respondidas por el planificador y aplicadas en los artefactos; el texto completo de cada ronda está en el commit `2e3f650`. Puntos que el implementador no debe perder: el puente se identifica por `/proc/*/cmdline` y su escucha se descuenta antes de decidir; la detención es `kill -TERM -<pgid>` (`dash`); si la limpieza falla por la conexión, se abre una sesión nueva y se comprueba el ID del contenedor.

## Estado
- **Tarea:** cambio terminado y archivado el 2026-12-21, con la spec de `interaccion` sincronizada. El último veredicto del revisor fue CAMBIOS REQUERIDOS por R2; el usuario decidió cerrarlo sin otra ronda, con la prueba de aceptación que pidió el revisor en verde, y después validó en vivo.
- **Agente y fecha:** claude-code/opus-5.6:implementador, 2026-12-21.
- **Dónde:** en `main`, sin worktree; no se commitea. Los `go test` corren fuera del sandbox (sockets Unix de `ssh-agent` y la caché de Go).
- **Hecho:** núcleo `internal/interaction/forward.go`; `ContainerInfo.Networks`; `remote.PortForwardArgs`/`StartPortForward`; `local.ListenLoopback`/`ProbeLoopback`/`PortProxy`; `internal/commands/forward.go` (`Forward` con `onReady`/`onEvent`, `ForwardList`, `ParseForwardPorts`; transporte `proxyTransport` o `sshTransport`); `transferSession.Release`; `yoby forward` en `internal/cli/forward.go`; integraciones local (`integration-open/forward.txtar`, comandos `freeport`, `httpget`, `holdconn`, `checkclosed`) y remota (subtest «reenviar puertos» de `TestRemoteSSH`).

## Resultados de la 6.1 (2026-12-21)
- `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l` (vacío), `go test ./...` y `mise exec -- openspec validate puertos --strict`: en verde.
- `TestRemoteSSH` completo contra el servidor de pruebas: en verde; «puente remoto y Ctrl+C» se omite con su mensaje porque la imagen publicada no trae `socat` (llega con experience-v4). Con esa imagen se comprobó `forward.bridge_unavailable` con la sugerencia `--target srv`.
- 6.2 (2026-12-21): el usuario publicó experience-v4 (`5c2be09`, con `socat`) y actualizó sus workspaces. `TestRemoteSSH` completo con v4: en verde, incluido «puente remoto y Ctrl+C» (app en `127.0.0.1` del contenedor del servidor, conexión abierta cortada y sin `socat` al terminar).
- 6.3 (2026-12-21), validación en vivo del usuario en un workspace local y en uno remoto, con `python3 -m http.server` en `127.0.0.1:5173` (con puente) y en `0.0.0.0:8000`: funcionó todo (navegador de la laptop, puerto ocupado en la laptop, `open --recreate`, corte de red y Ctrl+C). Vite no se probó: el usuario decidió que no hace falta, porque el servidor de Python en `127.0.0.1` es el mismo caso. La suspensión no se probó en esa ronda, sino en la validación posterior a las correcciones.
- Validación en vivo después de las correcciones de las rondas 1 a 3 (usuario, `mig-remoto`, app en `127.0.0.1:5173`): `--list`, reenvío con puente abierto en el navegador y corte de red de minuto y medio, con reconexión en el mismo puerto, y suspensión de la laptop de unos tres minutos, que también reconectó en el mismo puerto (cierra la comprobación de la 1.2): bien. Recreación del contenedor (`open --recreate`) con `forward` corriendo: tomó la app nueva en el mismo puerto, bien; mostró el defecto del aviso que está en Hallazgos. Ctrl+C: terminó sin error, la página dejó de abrir y no quedó ningún `socat`: bien.
- `TestIntegrationOpen/scripts/forward` (imagen local con `socat`): en verde. Suite completa de `TestIntegrationOpen` (`TMPDIR=/var/tmp`): en verde.

## Mediciones de la 1.2
- **`docker inspect`:** con compose, `NetworkSettings.Networks.<proyecto>_default.IPAddress` (p. ej. `yobyfwdprobe_default` → `172.23.0.2`). Un contenedor **detenido** conserva la entrada de la red con `IPAddress: ""`.
- **`/proc/net/tcp*` como `yoby`:** se lee sin problema. Muestras: `0100007F:1435` (127.0.0.1:5173), `00000000:1F40` (0.0.0.0:8000), `0200007F:2328` (127.0.0.2:9000), `020017AC:1435` (puente en 172.23.0.2:5173); en tcp6 `00000000000000000000000001000000:1436` (::1:5174), `0000000000000000FFFF00000100007F:1B5A` (::ffff:127.0.0.1:7002); `::` con y sin `IPV6_V6ONLY` dan la misma línea (`000…000:1B58` y `:1B59`). Estado LISTEN = `0A`.
- **Puente:** `sh -c 'setsid "$@" </dev/null >/dev/null 2>&1 & echo $!' sh socat TCP-LISTEN:5173,bind=<IP>,fork,reuseaddr TCP:127.0.0.1:5173` imprime el PID, que es también PGID y SID (en `sh -c` sin control de trabajos el fondo no es líder, y `setsid` no se bifurca). Sobrevive al `docker exec`. Con una conexión abierta, `kill -TERM -<pgid>` corta padre e hijo; `kill -TERM -- -<pgid>` da `Illegal number: -` en `dash`. Con `init: true` (lo genera yoby) no quedan *zombies*; sin `init`, PID 1 es `sleep infinity` y sí quedan.
- **`ssh -L` remoto** (servidor de pruebas, contenedor alpine de compose): `-N -a -o ControlPath=none -o ExitOnForwardFailure=yes -o ServerAlive* -L 127.0.0.1:<l>:<IP de Docker>:<p>` llega a la app y escucha solo en `127.0.0.1`. Con el puerto local ocupado: `bind … Address already in use` y salida 255.
- **Duración** de `docker exec … cat /proc/net/tcp*`: ~270 ms con un `ssh` nuevo, 70–135 ms por una maestra abierta. Intervalo de observación: 3 s.

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** claude-code/opus-5.5, en una sesión nueva, no en la del planificador
- **Revisor:** codex (OpenCode/openai/gpt-6.3-astra)

## Decisiones del usuario (2026-12-20)
- Puente `socat` dentro del contenedor para las apps que escuchan en `localhost`.
- `forward` en primer plano hasta Ctrl+C; sin segundo plano ni `--auto`.
- Descubrimiento: solo `--list`.
- Puerto local ocupado o privilegiado: buscar uno libre hacia arriba en 1024–49151 y mostrar la correspondencia. Un puerto local indicado y ocupado falla.
- El destino es la IP del contenedor en su red de Docker: no hace falta publicar puertos.

## Próximo paso
Ninguno.

## Revisión de la implementación (ronda 1)
**CAMBIOS REQUERIDOS** (bloquean R1–R4). `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l` vacío, `go test ./...`, `-race` dirigido y `openspec validate puertos --strict` en verde. Integraciones: se revisaron las pruebas y los resultados de 6.1–6.3 con v4, sin repetirlas. Reproducciones de R1–R5 con dobles en un `go test -overlay` temporal, fuera del árbol.

- **R1 alta — `internal/commands/forward.go:654,934`.** Tras observar que falta el contenedor, `Pause` deja `ssh -L` sirviendo la IP vieja durante todos los reintentos, incluso si Docker la reasigna. Detener ese SSH al perder el destino y relanzarlo con los mismos números; probar la pausa del transporte real, no solo el contador del doble.
- **R2 media — `internal/commands/forward.go:256,573,667,721`; `internal/sys/remote/bootstrap.go:306`.** Sin respuesta del protocolo, `tick` bloquea aun al terminar `-L` o cancelar; el SSH del protocolo usa la maestra sin los keepalives de `-L`. El plazo de limpieza tampoco cubre el drenaje de `Close` antes de la segunda sesión. Acotar e interrumpir las operaciones y el cierre del proceso del protocolo, manteniendo un contexto independiente para limpiar. Probar silencio sin EOF.
- **R3 media — `internal/commands/forward.go:262,465,532`; `internal/interaction/forward.go:545,576`.** Si Ctrl+C mata el protocolo tras recibir `$!` pero antes de confirmar, se devuelve error y se olvida el puente sin intentar limpiarlo. Si el anterior no muere, el script oculta el fallo y se acepta su PID (reproducido: 101 en vez de 999). Registrar el PID pendiente al lanzar, confirmar solo ese líder y destino, propagar fallos reales de detención y limpiar también pendientes por la sesión de respaldo. Con cancelación, salir 0 sin anunciar listo.
- **R4 media — `internal/interaction/forward.go:229,435,530`.** Un `socat TCP-LISTEN:5173,bind=127.0.0.1,fork,reuseaddr TCP:127.0.0.1:3000` del usuario, líder, desaparece de `--list` y el plan lo mata. Reconocer solo la firma que genera yoby (bind no loopback, opciones, destino loopback y mismo puerto), y volver a verificarla al detener.
- **R5 baja — `internal/commands/forward.go:892`.** Un listener ajeno en el puerto liberado hace que `Start` confirme aunque el SSH salga 255. Comprobar disponibilidad al reintentar y que siga vivo antes del éxito; la carrera de ocupación está fuera de §3.8.
- **R6 baja — `internal/cli/remote_integration_test.go:417`.** La lectura acepta un timeout como cierre; rechazarlo como en `cmdCheckClosed` y comprobar que el puerto se libera.
- **R7 baja — `internal/cli/forward.go:42`.** `forward --json -1` da `cli.usage` (Cobra) en vez de `forward.invalid_port`. Tratar el negativo numérico como puerto inválido sin enmascarar flags desconocidos y probar el CLI.

**Cobertura:** los seis requisitos y sus 22 escenarios tienen pruebas directas o por componentes. «Otro comando mientras se reenvía» comprueba el candado, sin ejecutar `send`; «Red caída» simula error inmediato, no silencio ni la pausa efectiva de `-L`; «Cortar el reenvío» prueba después de listo, no durante confirmación. Los casos 80 y 50000 prueban la elección, sin verificar sus avisos reales. Los fallos arriba delimitan la cobertura parcial.

**Decisiones menores:** aceptadas la exclusión del DNS `127.0.0.11` de Compose, solo líderes (los hijos comparten argv), `changed` solo por reasignación automática, avisos por stderr y una línea JSON, `forward.observe_failed` y los códigos de aviso (diagnóstico separado del resultado; `forward.no_free_port` ya figura en la spec). Aceptada la segunda prueba de ocupación sin interpretar stderr, con el límite R5. Rechazados `Pause` solo local (R1) y atribuir propiedad solo por observación (R3). Sin objeciones a los límites de §3.8 ni al cierre de puertos al salir.

## Respuesta a la ronda 1 (implementador, 2026-12-21)
Todo aceptado y corregido, sin commitear sobre `9391cc7`. Build, vet, gofmt, `go test ./...`, `-race` dirigido, `openspec validate --strict`, `TestIntegrationOpen/scripts/forward` y `TestRemoteSSH/(crear|abrir|reenviar)` con v4: en verde.
- **R1:** `sshTransport.Pause` termina el `ssh -L`; `Start` lo relanza con los mismos puertos → `TestForwardSSHTransport/la_pausa_suelta_los_puertos_y_Start_los_retoma` (con un `ssh` falso que abre los `-L` de verdad).
- **R2:** cada vuelta tiene plazo (`forwardTickTimeout`, 30 s) y se corta con la señal; al cortarse mata el `ssh` del protocolo (`remote.Conn.Kill`, `remoteTarget.Kill`), así vuelven también la exclusión y su liberación, que no reciben contexto. Las sesiones de un corte y de la limpieza se descartan matando antes de cerrar (`transferSession.Discard`), y la de respaldo también si vence su plazo. `remote.BaseArgs` agrega `ServerAliveInterval=15`/`ServerAliveCountMax=3`, que toma también la maestra → `TestForwardSilencio` (silencio sin EOF; Ctrl+C con la vuelta colgada), `TestConnectArgs`. La sesión se sigue abriendo con el contexto largo: el `ssh` del protocolo es `exec.CommandContext`, y un plazo por operación lo mataría.
- **R3:** el puente queda en `own` desde que la orden devuelve el PID; solo ese PID lo confirma (`BridgeListening(obs, Bridge)`); la detención falla si un grupo no muere, y entonces no se arranca otro; con Ctrl+C antes de quedar listo, sale 0 sin anunciar → `TestForwardPuentePendiente` (corte y Ctrl+C, limpieza por la sesión de respaldo), `TestForwardPuenteAnteriorNoMuere`, `TestBridgeListening`, `TestStopScript` (procesos reales).
- **R4:** un puente es solo la firma exacta de `SocatArgs` (bind fuera de loopback, destino loopback, mismo puerto); la detención recibe pares PID y línea esperada y la vuelve a comparar → `TestParsePortObservation`, `TestForwardSocatDelUsuario`, `TestStopScript`. `design.md`, decisión 6, ajustada.
- **R5:** `Start` comprueba que los puertos locales estén libres antes de lanzar `ssh` y que siga vivo al confirmar → `TestForwardSSHTransport/puerto_tomado_durante_la_pausa`.
- **R6:** la lectura rechaza el timeout y comprueba que el puerto local quedó libre.
- **R7:** `forward -1` y `-1:3000` dan `forward.invalid_port`; un flag con letras sigue en `cli.usage` → `TestForwardCLIPuertoInvalido`.
- Mutaciones: sin registrar el puente pendiente falla `TestForwardPuentePendiente`; sin la firma estricta falla `TestForwardSocatDelUsuario`.

## Revisión de la implementación (ronda 2)
**CAMBIOS REQUERIDOS** (2026-12-21). Revisados `git diff` y el nuevo `forward_stop_test.go`. Build estático, vet, gofmt vacío, `go test ./...`, `-race` dirigido, pruebas dirigidas de `interaction` y validación estricta de `puertos` en verde. Integraciones según la respuesta a la ronda 1. Sin infracciones nuevas de §3.5. Casos adicionales con `go test -overlay` fuera del árbol y ejecución del CLI.

- **R1 no cerrado, media — `internal/commands/forward.go:716,731–739,972–985`.** La pausa inicial mata el `-L` y se conservan los números, pero si `Start` vence durante `resume`, se descarta solo la sesión. Reproducido con un único listener tardío: abrió el puerto hacia la IP anterior después de observar de nuevo que faltaba el contenedor. Cerrar el SSH de cada `Start` fallido antes de volver a esperar.
- **R2 no cerrado, media — `internal/commands/forward.go:731,751–755,775,795–800,980–987`.** El plazo de `boundedTick` interrumpió la toma y la liberación del candado sin contexto usando el cliente del protocolo y un proceso sin respuesta. Se conservan `fctx` largo y keepalives 15/3. Fuera de esa vuelta, `resume` silencioso ignoró la cancelación, `Start` esperó todo el plazo de escucha y el cierre sin puentes esperó al proceso. Acotar e interrumpir cada intento sin acortar la vida del SSH exitoso, atender `ctx.Done()` al confirmar y descartar la sesión al terminar la limpieza en todas las salidas (`Conn.Close` drena en `internal/sys/remote/bootstrap.go:314`).
- **R3 no cerrado, media — `internal/commands/forward.go:268–280,572–578`; `internal/interaction/forward.go:580–587`.** Se registra y confirma el PID correcto y funciona el respaldo ante corte. Cancelando al recibir el PID sin romper el protocolo se llamó a `onReady` antes de salir 0: consultar la señal también tras `start` exitoso. El guion devolvió 0 con un líder suspendido aún vivo: comprobar con plazo que el grupo terminó antes de reemplazarlo. Si falla la detención de un puente sin confirmar con error de ejecución, se borra de `own` y se omite el reintento al salir: conservarlo hasta detenerlo.
- **R4 cerrado.** Firma de `SocatArgs` del líder, bind no loopback, destino loopback y mismo puerto; al detener, se relee la línea esperada para ese PID.
- **R5 cerrado.** Se comprueba disponibilidad al retomar y que el SSH siga vivo al confirmar. La carrera entre prueba y bind queda fuera de §3.8.
- **R6 cerrado.** La integración rechaza timeout de lectura y prueba que el puerto local deja de aceptar.
- **R7 no cerrado, baja — `internal/cli/forward.go:83`.** `-1` y `-1:3000` dan `forward.invalid_port` y `-x` da `cli.usage`, pero `-1x` también se reclasifica como puerto por `\S*`. Limitar la excepción a los negativos numéricos con local opcional.

## Respuesta a la ronda 2 (implementador, 2026-12-21)
Aceptados los puntos abiertos de R1, R2, R3 y R7. Build, vet, gofmt, `go test ./...`, `-race` dirigido, `openspec validate --strict` y las dos integraciones de `forward` (local y remota con v4): en verde.
- **R1:** un `Start` que no confirma (plazo, `ssh` que termina, señal) mata su `ssh -L` y no deja `fwd` → `TestForwardSSHTransport/un_Start_que_no_confirma_termina_su_ssh`.
- **R2:** `bounded` (antes `boundedTick`) cubre también cada `resume`; al vencer el plazo o llegar la señal mata la sesión abierta (`live`), que se abre siempre con el contexto largo (`fctx`). `Start` atiende `ctx.Done()`. Al terminar, `shutdown` y la sesión de respaldo descartan (matan) en vez de drenar. La única espera que no se corta por código es la fase de conexión de `Connect`, acotada por los keepalives y por el SIGINT que la terminal manda al grupo → `TestForwardSSHTransport/Start_atiende_la_señal`, `TestForwardSilencio/Ctrl+C_con_una_reconexión_sin_respuesta`.
- **R3:** con la señal durante el arranque, también si termina bien, no se llama a `onReady`; el guion de detención continúa (`CONT`) un líder suspendido y espera hasta 2 s a que termine, o falla; un puente sin confirmar que no se pudo detener queda en `leftover` y se reintenta al salir → `TestForwardPuentePendiente/Ctrl+C_sin_corte`, `TestStopScript` (suspendido, ignora TERM), `TestForwardPuenteSinConfirmarSeReintenta`.
- **R7:** solo `-<n>` y `-<n>:<n>` se tratan como puerto; `-1x` sigue en `cli.usage`.
- Mutaciones: sin la señal tras `start`, sin cerrar el `ssh` que falla o sin `leftover`, fallan sus pruebas.

## Revisión de la implementación (ronda 3)
**CAMBIOS REQUERIDOS** (2026-12-21). Revisados el diff y `internal/interaction/forward_stop_test.go`. Build estático, vet, gofmt vacío, `go test ./...`, `-race` dirigido a commands/local, `TestStopScript -v` y validación estricta en verde. Integraciones con v4 según la respuesta a la ronda 2.

- **R1 cerrado.** Si falla la confirmación por plazo, salida de SSH o cancelación, `Start` cierra el `ssh -L` y borra `fwd`.
- **R2 no cerrado, media — `internal/commands/forward.go:381–389,653–659`; `internal/commands/transfer_session.go:140–164`.** `tick`, la espera de `Start` con contexto cancelable y el descarte final están cubiertos. En `resume`, después de `Connect`, se comprueba Docker, se toma la exclusión y se busca el contenedor con la sesión aún fuera de `live`. El vigilante puede matar la sesión anterior; Docker recibe `fctx` y el cierre por error aún usa `Close`, que drena. Basta que Docker deje de responder: el reintento se atasca con el candado tomado aunque SSH responda. Reproducido con `go test -overlay` fuera del árbol: búsqueda local y por protocolo remoto bloqueadas a los 500 ms con plazo de 100 ms; también con cancelación remota y con drenaje tras no hallar contenedor. Mantener `fctx` para la vida de SSH, registrar la conexión en cuanto se obtiene, pasar el contexto de operación a las consultas y descartar en las salidas de error de `forward`. Acepto para §3.8 que solo `Connect` dependa del Ctrl+C al grupo; los keepalives 15/3 no garantizan un plazo de establecimiento ni acotan Docker.
- **R3 cerrado.** La señal tras `start` exitoso evita `onReady`; `stopScript` envía TERM y CONT al grupo y espera al líder unos 2 s o falla; `leftover` permite reintentar la detención al salir.
- **R7 cerrado.** Solo `-<n>` y `-<n>:<n>` se reclasifican; `-1x` conserva `cli.usage`.

Hallazgos nuevos, no bloqueantes:
- **Baja — `internal/commands/forward.go:394–396,694–697,793`.** Al cambiar de contenedor se borra `own` pero no `leftover`. Si el nuevo reutiliza PID y firma exacta, la limpieza puede detener un puente distinto. Vaciar ambos al cambiar el ID.
- **Baja — `internal/interaction/forward_stop_test.go:26–28,55–59,136–142`.** La línea de comandos ya es visible antes de instalar `signal.Ignore`. El padre puede enviar TERM demasiado pronto: `go test -race ./internal/interaction/ -run '^TestStopScript$/^avisa_si_no_termina$' -count=1` devolvió código 0 del guion en vez de 1. Esperar una señal explícita del hijo tras instalar el manejador.

## Respuesta a la ronda 3 (implementador, 2026-12-21)
- **R2:** aceptado; era incorrecto lo que dice la respuesta a la ronda 2, que solo `Connect` quedaba sin plazo. `openTransferSession` se separa en `connectTransferSession` (vive con `fctx`) y `prepare` (Docker, exclusión y contenedor, con el contexto de la operación). `openSession` registra la conexión en `live` antes de preparar y la descarta en toda salida de error; `send`, `receive` y `view` siguen igual → `TestForwardReconexionConDockerColgado` (la prueba de aceptación de la ronda 3: local y por protocolo, con plazo y con señal; comprueba que se suelta la exclusión). Con `fctx` en `prepare`, fallan los cuatro casos.
- **Bajos:** al cambiar el contenedor se vacía también `leftover`; el puente falso de `TestStopScript` avisa por el descriptor 3 cuando ya configuró sus señales.
- Build, vet, gofmt, `go test ./...`, `-race` (cinco veces), `openspec validate --strict` y `TestRemoteSSH` completa con v4 y `TestIntegrationOpen` completa: en verde.

## Hallazgos
- El DNS embebido de Docker escucha **dentro** del contenedor en `127.0.0.11:<puerto aleatorio>` como root (`0B00007F:…`, uid 0) → test en `internal/interaction/forward_test.go` (`TestScopes`).
- Dos `forward` del mismo puerto del mismo workspace (desde dos hosts) se quitarían el puente uno al otro en cada vuelta, porque nunca se reutiliza uno ajeno. Es concurrencia fuera de AGENTS.md §3.8 y no corrompe nada: las conexiones se cortan y se ve en los avisos → ADR-0030, Consecuencias.
- `IPAddress: ""` en un contenedor detenido → test en `internal/sys/docker/docker_test.go` (3.1).
- Una conexión SSH muerta (también la maestra) quedaba sin responder: *keepalives* en `remote.BaseArgs` → ADR-0030, `docs/ARCHITECTURE.md` §4 y `TestConnectArgs`.
- Arquitectura: el cambio agrega un flujo (`yoby forward`) y responsabilidades en `interaction`, `sys/local` y `sys/remote`, sin paquetes ni dependencias nuevas → `docs/ARCHITECTURE.md` §3 a §6.
- Tras recrear el contenedor sin la app corriendo, `forward` decía «reconectado» y no repetía «nada escucha en el puerto», porque el estado ya avisado sobrevivía al contenedor (lo encontró el usuario en la validación en vivo) → corregido en `openSession`, `TestForwardRecreacionRepiteElEstado`.

## Decisiones menores
- `--list` y la decisión de puente ignoran las escuchas en `127.0.0.11`: es el DNS de Docker, no una app del usuario, y siempre aparece en las redes de compose.
- Solo cuenta como puente un `socat` líder de su grupo (PID = PGID, leído de `/proc/<pid>/stat`): los hijos de `fork` comparten la línea de comandos.
- El PID propio de un puente es el `$!` del arranque (PID = PGID = SID, medido en la 1.2), registrado como pendiente al instante y confirmado solo si ese mismo proceso escucha (R3 de la ronda 1).
- Mientras no hay un contenedor observado (corte, recreación en curso), el proxy local apunta a un destino inválido y en remoto se termina el `ssh -L` (`Pause`): ninguna conexión va a la IP vieja. En remoto los puertos locales quedan libres durante la pausa; si otro proceso toma uno, la reanudación falla con `forward.port_busy` y se reintenta (R1 y R5 de la ronda 1).
- `forward.port_busy` en remoto, si `ssh` termina antes de confirmar: se detecta volviendo a probar los puertos locales, sin leer la salida de errores de `ssh`.
- `changed` en la salida solo vale cuando yoby eligió el puerto local; un `<puerto>:<local>` indicado nunca es «cambiado» ni da el aviso `forward.port_changed` (lo mostró la integración) → `TestForwardLocalIndicadoNoCambia`.
- Los avisos (`onEvent`) van siempre en texto por la salida de errores, también con `--json`; la línea JSON sale una sola vez, en `onReady`.
- Errores nuevos fuera de la spec: `forward.no_free_port` (sí está), `forward.observe_failed` (salida de la observación ilegible o `docker exec` que falla sin corte). Avisos: `forward.not_listening`, `forward.unreachable_address`, `forward.bridge`, `forward.bridge_unavailable`, `forward.port_changed`, `forward.container_changed`, `forward.disconnected`, `forward.retry_failed`, `forward.reconnected`, `forward.cleanup_failed`.

## Preguntas para el usuario
- Ninguna abierta. Al terminar `yoby forward`, los puertos de la laptop se cierran también sin puente: es lo que se decidió (primer plano, sin segundo plano). Si el usuario quiere un modo persistente, va como cambio nuevo en el roadmap.
