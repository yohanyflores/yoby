# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, la spec de `interaccion`, el diseño y el ADR-0030 contra el código de `internal/commands`, `internal/sys/docker`, `internal/sys/remote`, `internal/sys/local` y `experience/`. Son una o dos rondas (AGENTS.md §3.8), y los hallazgos bajos no bloquean. El revisor registra su dictamen en `handoff.md`.

## 1. Imagen y comprobaciones en vivo

- [x] 1.1 `socat` en `experience/Dockerfile` (diseño, decisión 9). Comprobar con `experience/build.sh` que la imagen local lo trae.
- [x] 1.2 Hacer las comprobaciones de la decisión 1 del diseño, con la imagen de la 1.1, y anotar cada resultado en el handoff:
  - `ssh -L` hacia la IP de Docker contra el servidor del usuario (`YOBY_SSH_TARGET`, fuera del sandbox), con la imagen local cargada allí si hace falta (`docker save | ssh … docker load`);
  - el puente `setsid socat` lanzado con `docker exec` en segundo plano, con un Vite en `localhost`, y su detención por grupo con una conexión abierta;
  - `/proc/net/tcp*` como el usuario del contenedor, con `::` con y sin `IPV6_V6ONLY`;
  - la IP en `docker inspect`;
  - `ssh` al suspender la laptop, con la ayuda del usuario;
  - la duración de un `DockerExec` corto por el puerto remoto.

  Sin abrir ventanas en el escritorio del usuario sin avisarle (AGENTS.md §4). Si algo contradice la spec, detenerse y consultar.

## 2. Núcleo

- [x] 2.1 En `internal/interaction` (diseño, decisiones 3 y 5):
  - el análisis de `<puerto>[:<local>]`, con `forward.invalid_port` para 0, más de 65535, texto o un local vacío;
  - la lectura de `/proc/net/tcp` y `/proc/net/tcp6`, con muestras reales tomadas en la tarea 1.2 (IPv4, IPv6, `::ffff:127.0.0.1`, estados que no son LISTEN);
  - los cuatro alcances, incluidos la IP del contenedor y `127.0.0.2`;
  - la decisión de puente a partir de lo observado y del puente actual: arrancar, cambiar de `127.0.0.1` a `[::1]`, quitar, sin puente y «no escucha»;
  - la elección de los puertos locales con una prueba inyectada: el mismo, el siguiente libre, un privilegiado, uno alto libre (50000), un alto ocupado sin lugar (`forward.no_free_port`), uno indicado y ocupado (`forward.port_busy`), los indicados antes que los automáticos en los dos órdenes de argumentos, y dos automáticos que no chocan;
  - los argumentos de `socat`, hacia `127.0.0.1` y hacia `[::1]`.

  Si se agrega un paquete en `internal/sys`, registrarlo con sus importadores en `internal/archtest/archtest_test.go`, y extender `targetPortRule` (en `internal/archtest/target_access_test.go`) al comando nuevo.
- [x] Tests: internal/interaction/forward_test.go
- [x] Tests: internal/interaction/forward_stop_test.go
- [x] Tests: internal/archtest/archtest_test.go
- [x] Tests: internal/archtest/target_access_test.go

## 3. Bordes

- [x] 3.1 La IP en `ContainerInfo` desde `NetworkSettings.Networks` (diseño, decisión 4): una red, varias redes con la de compose, ninguna IP. Comprobar que cruza al remoto en la observación de contenedores.
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/commands/target_server_test.go
- [x] 3.2 `remote.PortForwardArgs` (diseño, decisión 7): `ControlPath=none`, `ExitOnForwardFailure`, `ServerAlive*`, un `-L` por puerto en `127.0.0.1` y el alias al final después de `--`.
- [x] Tests: internal/sys/remote/portforward_test.go
- [x] Tests: internal/sys/remote/bootstrap_test.go
- [x] 3.3 En `internal/sys/local` (diseño, decisiones 5 y 7): la prueba de un puerto libre y el proxy TCP. Probar con servidores en `127.0.0.1`: los bytes en los dos sentidos, el cierre de cada mitad, el cambio de destino sin cerrar el listener (las conexiones nuevas van al destino nuevo), y que no escucha en otras interfaces.
- [x] Tests: internal/sys/local/portproxy_test.go

## 4. Comando

- [x] 4.1 `yoby forward` en `internal/commands` (diseño, decisiones 2, 6, 7 y 8), con dobles del puerto del target, del transporte y del reloj:
  - el workspace por `--workspace` o `YOBY_WORKSPACE`, con `workspace.not_specified`;
  - `workspace.busy` al empezar, por los dos puertos, y la exclusión suelta mientras reenvía y mientras observa;
  - contenedor ausente, ajeno a la raíz o no listo, sin efectos;
  - un puerto que escucha en todas las interfaces, uno solo en `localhost` (con puente), uno que no escucha (aviso), uno en otra dirección (aviso);
  - al empezar, sin estado previo, un puente huérfano en la IP del contenedor junto a la app en `[::1]`: se descuenta, la app cuenta como «solo localhost», el huérfano se detiene y se arranca uno hacia `[::1]`;
  - un puente que no queda escuchando y un `ssh` que termina antes de confirmar: error tipado y ningún `onReady`; con dos puertos, sin `onReady` mientras el segundo no confirma;
  - `forward.bridge_unavailable` sin `socat` al empezar, con la sugerencia con workspace y `--target`, y solo un aviso si la necesidad aparece después;
  - con el transporte vivo: la app que aparece después (puente arrancado), también como uno de varios puertos reenviados, la app que vuelve en `[::1]` (puente cambiado) y un cambio de IP sin ningún fallo de conexión (destino nuevo o `ssh` relanzado, puentes rearmados);
  - el corte de la conexión con el target, con espera creciente, sin cambiar los puertos locales, y con la exclusión tomada o el contenedor ausente durante un intento;
  - el corte por la señal: la conexión con el target sigue viva para detener los puentes, con plazo; si la orden de limpieza falla por la conexión (por ejemplo, el `ssh` terminó con 255), una conexión nueva que comprueba el ID del contenedor y detiene los puentes; si tampoco responde, un aviso; código 0 en todos los casos;
  - `--list` sin tomar la exclusión, con el candado tomado por otro comando.
- [x] Tests: internal/commands/forward_test.go
- [x] 4.2 El comando en `internal/cli`: la salida lista en texto, con el aviso del puerto cambiado; una sola línea con `--json` solo después de `onReady`, con dos puertos solo cuando confirman los dos, y ninguna si falla antes; los avisos por la salida de errores; `--list` en texto y en `--json`.
- [x] Tests: internal/cli/forward_test.go
- [x] 4.3 `testscript` del CLI sin Docker: `forward.invalid_port` con código 2, `workspace.not_specified`, `forward.port_busy` y la ayuda del comando. Para ocupar un puerto, un comando nuevo del script (por ejemplo, `listentcp`) en `e2e_test.go`.
- [x] Tests: internal/cli/testdata/script/forward.txtar
- [x] Tests: internal/cli/e2e_test.go

## 5. Integración

- [x] 5.1 Con Docker y la imagen local de la 1.1: `forward` a una app que escucha en `0.0.0.0` y a otra en `127.0.0.1` dentro del contenedor (por ejemplo, `python3 -m http.server --bind`), una petición desde el host a cada puerto local, el corte con una conexión abierta, y que el grupo del puente ya no corre (tampoco el hijo de esa conexión). También `forward --list`. Para la petición, un comando del script (por ejemplo, `httpget`) en `open_integration_test.go`, sin agregar `curl` al `PATH` aislado.
- [x] Tests: internal/cli/testdata/integration-open/forward.txtar
- [x] Tests: internal/cli/open_integration_test.go
- [x] 5.2 En `TestRemoteSSH`, que necesita SSH real con `YOBY_SSH_TARGET` y usa la imagen publicada: un `forward` a una app en `0.0.0.0` del contenedor remoto y una petición desde el host, y `forward.bridge_unavailable` con una app en `localhost` mientras la imagen publicada no traiga `socat`. Cuando la imagen publicada traiga `socat` (después de la 6.2), el mismo test agrega un puente remoto: una conexión abierta, SIGINT al grupo de procesos de `yoby forward`, salida 0, y el puente y esa conexión terminados en el contenedor; antes, ese caso se salta con un mensaje que lo dice. Si no hay un target SSH disponible, anotarlo en el handoff y pedírselo al usuario.
- [x] Tests: internal/cli/remote_integration_test.go

## 6. Verificación

- [x] 6.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, las integraciones de las tareas 5.1 y 5.2, y `mise exec -- openspec validate puertos --strict`. Anotar los resultados en el handoff.
- [x] 6.2 El usuario publica `experience-v4` (ADR-0016) y actualiza sus workspaces con `yoby experience upgrade`.
- [x] 6.3 Validación en vivo con el usuario, con `experience-v4`: un Vite en `localhost` en su workspace remoto y en uno local, abierto en el navegador de la laptop; un puerto ocupado en la laptop; una recreación del contenedor y un corte de red con `forward` activo. Anotar el resultado en el handoff. Si `experience-v4` todavía no está publicada, validar sin puente en remoto y dejar el resto anotado en el roadmap como pendiente del usuario.

## 7. Documentación y cierre

- [x] 7.1 ADR-0030 → Aceptado. En el `Estado` del ADR-0006, agregar ADR-0030 a «Reemplazado en parte por». En `docs/ROADMAP.md`, cerrar «H6 · Interacción».
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
