# Handoff: puertos

## Revisión de la planificación
Rondas 1 y 2 del revisor respondidas por el planificador y aplicadas en los artefactos; el texto completo de cada ronda está en el commit `2e3f650`. Puntos que el implementador no debe perder: el puente se identifica por `/proc/*/cmdline` y su escucha se descuenta antes de decidir; la detención es `kill -TERM -<pgid>` (`dash`); si la limpieza falla por la conexión, se abre una sesión nueva y se comprueba el ID del contenedor.

## Estado
- **Tarea:** hechas 1.1, 2.1, 3.1–3.3, 4.1–4.3, 5.1–5.2 y 6.1. Implementación lista para el revisor. 1.2 hecha salvo la suspensión de la laptop.
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-21.
- **Dónde:** en `main`, sin worktree; no se commitea. Los `go test` corren fuera del sandbox (sockets Unix de `ssh-agent` y la caché de Go).
- **Hecho:** núcleo `internal/interaction/forward.go`; `ContainerInfo.Networks`; `remote.PortForwardArgs`/`StartPortForward`; `local.ListenLoopback`/`ProbeLoopback`/`PortProxy`; `internal/commands/forward.go` (`Forward` con `onReady`/`onEvent`, `ForwardList`, `ParseForwardPorts`; transporte `proxyTransport` o `sshTransport`); `transferSession.Release`; `yoby forward` en `internal/cli/forward.go`; integraciones local (`integration-open/forward.txtar`, comandos `freeport`, `httpget`, `holdconn`, `checkclosed`) y remota (subtest «reenviar puertos» de `TestRemoteSSH`).

## Resultados de la 6.1 (2026-12-21)
- `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l` (vacío), `go test ./...` y `mise exec -- openspec validate puertos --strict`: en verde.
- `TestRemoteSSH` completo contra el servidor de pruebas: en verde; «puente remoto y Ctrl+C» se omite con su mensaje porque la imagen publicada no trae `socat` (llega con experience-v4). Con esa imagen se comprobó `forward.bridge_unavailable` con la sugerencia `--target srv`.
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
Revisión del revisor sobre el diff sin commitear en `main` (ronda 1). Después: la 6.2 (publicar experience-v4) y la 6.3 (validación en vivo, con la suspensión de la laptop), del usuario; la 7.1 (documentación y cierre), tras la revisión.

## Hallazgos
- El DNS embebido de Docker escucha **dentro** del contenedor en `127.0.0.11:<puerto aleatorio>` como root (`0B00007F:…`, uid 0) → test en `internal/interaction/forward_test.go` (`TestScopes`).
- Dos `forward` del mismo puerto del mismo workspace (desde dos hosts) se quitarían el puente uno al otro en cada vuelta, porque nunca se reutiliza uno ajeno. Es concurrencia fuera de AGENTS.md §3.8 y no corrompe nada: las conexiones se cortan y se ve en los avisos → pendiente, solo documentar si el revisor lo pide.
- `IPAddress: ""` en un contenedor detenido → test en `internal/sys/docker/docker_test.go` (3.1).

## Decisiones menores
- `--list` y la decisión de puente ignoran las escuchas en `127.0.0.11`: es el DNS de Docker, no una app del usuario, y siempre aparece en las redes de compose.
- Solo cuenta como puente un `socat` líder de su grupo (PID = PGID, leído de `/proc/<pid>/stat`): los hijos de `fork` comparten la línea de comandos.
- El PID propio de un puente es el que da la observación al confirmarlo, no el `$!` del arranque; el `$!` solo se usa para detener un puente que no quedó escuchando.
- Mientras no hay un contenedor observado (corte, recreación en curso), el proxy local apunta a un destino inválido (`Pause`) para no mandar conexiones a la IP vieja. En remoto, `Pause` no hace nada: relanzar `ssh` sin destino soltaría los puertos locales; queda la ventana que el diseño ya acepta.
- `forward.port_busy` en remoto, si `ssh` termina antes de confirmar: se detecta volviendo a probar los puertos locales, sin leer la salida de errores de `ssh`.
- `changed` en la salida solo vale cuando yoby eligió el puerto local; un `<puerto>:<local>` indicado nunca es «cambiado» ni da el aviso `forward.port_changed` (lo mostró la integración) → `TestForwardLocalIndicadoNoCambia`.
- Los avisos (`onEvent`) van siempre en texto por la salida de errores, también con `--json`; la línea JSON sale una sola vez, en `onReady`.
- Errores nuevos fuera de la spec: `forward.no_free_port` (sí está), `forward.observe_failed` (salida de la observación ilegible o `docker exec` que falla sin corte). Avisos: `forward.not_listening`, `forward.unreachable_address`, `forward.bridge`, `forward.bridge_unavailable`, `forward.port_changed`, `forward.container_changed`, `forward.disconnected`, `forward.retry_failed`, `forward.reconnected`, `forward.cleanup_failed`.

## Preguntas para el usuario
- Comprobación de la 1.2 que falta: con `yoby forward` activo hacia el servidor, suspender la laptop un par de minutos y volver. Se hará junto con la validación en vivo de la 6.3.
