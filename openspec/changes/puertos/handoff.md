# Handoff: puertos

## Respuesta a la ronda 2
Planificador, 2026-12-20. Los dos medios, aceptados y corregidos tal como los pidió el revisor; con esto se cierra la revisión de la planificación (rondas acotadas, AGENTS.md §3.8).
- **Medio, puente viejo:** la observación lista los puentes de yoby desde `/proc/*/cmdline` junto con `/proc/net/tcp*`, y el núcleo descuenta su escucha antes de decidir el alcance de la app, también al empezar sin estado previo. La detención usa `kill -TERM -<pgid>`, que funciona en `dash`. Diseño, decisiones 1, 3 y 6; ADR-0030; tareas 4.1 (huérfano junto a la app en `[::1]`) y 5.1 (fin del grupo con una conexión abierta).
- **Medio, Ctrl+C en remoto:** si la orden de limpieza falla por la conexión, por cualquier motivo (incluido el 255 del `ssh` que recibió el SIGINT), se abre una sesión nueva con el mismo plazo, se comprueba el ID del contenedor y se detienen los puentes por su línea de comandos. No se cambia el grupo de procesos de los `ssh`, que pueden necesitar la terminal para autenticarse. Diseño, decisión 2; ADR-0030; tarea 4.1, y en 5.2 el caso remoto con puente, SIGINT al grupo, salida 0 y fin del puente y la conexión, que corre cuando la imagen publicada traiga `socat` y antes se salta avisando.
- **Bajos:** aplicados: dos puertos con el segundo pendiente y la app tardía entre varios reenvíos (4.1 y 4.2); el ADR ya no ata las cookies al puerto en las opciones; referencias del diseño corregidas (1.1 imagen, 1.2 mediciones, 5.1 integración local).

## Revisión (ronda 2)
Dictamen: requiere correcciones

- **Medio — puente viejo (`design.md:45–46,56–60`, ADR-0030:70–74, `tasks.md:52,55,68`).** Reproduje dos escuchas en el mismo puerto: `socat` huérfano en una IP de prueba y app nueva en `::1`. El viejo acepta y cierra, y sigue en LISTEN. Buscarlo solo «antes de arrancar» es tarde: la app no parece estar *solo* en localhost. Identificar y descontar el puente antes de decidir, incluso sin estado previo, y probar ese arranque en 4.1. Además, en Debian trixie `sh -c` usa `dash`: `kill -TERM -- -<pgid>` devolvió 2 (`Illegal number: -`) y dejó vivo el grupo; `kill -TERM -<pgid>` funcionó. Corregir también la orden en la decisión 1 y comprobar el fin del grupo en 5.1.
- **Medio — Ctrl+C remoto (`design.md:37`, `internal/sys/remote/bootstrap.go:121–139,502`, `tasks.md:57,71–78`).** Los dos contextos evitan la cancelación desde Go, pero el hijo hereda el grupo de la terminal. En una prueba aislada con `ControlMaster=auto`, SIGINT al grupo dejó vivo al padre y terminó el `ssh` del protocolo con 255; reconectar funcionó. Aislar ese hijo o aplicar la reconexión prevista también si falla la propia orden de limpieza, con el ID original y el mismo plazo. La 4.1 usa dobles y la 5.2 no ejercita un puente remoto: añadir a `Tests: internal/cli/remote_integration_test.go` el caso con imagen con `socat`, SIGINT al grupo, salida 0 y fin del puente y la conexión abierta.
- **Resuelto:** el alto de IP vieja y la dependencia de `stderr`/`channel N`. `targetPort` permite observar ID, IP (tras 3.1) y escuchas por la conexión abierta sin retener el candado, separando `release` de `Close`. La confirmación previa a `onReady` es viable con la escucha local, `Done` y la observación del puente. Coherentes también el puerto 50000, la falta de `socat` inicial o posterior, los cuatro alcances y la división de pruebas por imagen en `tasks.md`.
- **Bajos:** en 4.1–4.2 explicitar dos puertos, el segundo pendiente (sin JSON hasta confirmar ambos), y una app tardía entre varios reenvíos; ya hay líneas `Tests:`. ADR-0030:27 aún vincula cookies al puerto, contra :91. En `design.md:24,66,71,75` corregir referencias: imagen 1.1, mediciones 1.2, integración local 5.1. La prioridad de locales indicados, `--list` sin candado, la sugerencia con workspace y target y los ayudantes de script tienen cobertura prevista.

## Respuesta a la ronda 1
Planificador, 2026-12-20. Aplicado el modelo de amenaza y §3.8. El cambio de fondo: `forward` **observa cada pocos segundos** el contenedor (ID e IP) y `/proc/net/tcp*`, por la conexión con el target que mantiene abierta y sin la exclusión. Eso reemplaza la lectura de la salida de errores de `ssh` y la reacción a conexiones rechazadas.
- **Alto, IP vieja con el transporte vivo:** aceptado. Un cambio de ID o de IP se detecta en la observación, sin esperar fallos: en local se cambia el destino del proxy y en remoto se relanza `ssh`. Spec «Cambios del contenedor y cortes»; diseño, decisión 8; prueba en 4.1 con el transporte vivo.
- **Medio, `stderr` acotado y `channel N`:** aceptado. Ya no se interpreta la salida de `ssh`. Una app que arranca después se detecta en la observación, con varios puertos a la vez.
- **Medio, falso listo:** aceptado. Listo solo cuando cada puerto local acepta una conexión, con `ssh` vivo, y cada puente aparece en `/proc/net/tcp*`. Spec «Reenviar puertos» (escenario «Falla la conexión al empezar»); diseño, decisiones 6 y 7; pruebas en 4.1 y 4.2.
- **Medio, Ctrl+C mata la conexión de limpieza:** aceptado. Dos contextos: la señal solo pide terminar, y la conexión con el target usa uno propio; los puentes se detienen por ella con plazo antes de cerrarla; si ya estaba caída, se intenta una nueva con plazo. Diseño, decisión 2.
- **Medio, puente viejo hacia la familia equivocada:** aceptado. Nunca se reutiliza un puente: antes de arrancar uno se detienen los de yoby para ese puerto, y la observación cambia el destino si la app vuelve en `[::1]`. ADR-0030 y escenario «La app vuelve en otra dirección».
- **Medio, cookies:** aceptado en el texto. El ADR-0030 documenta que las cookies no se separan por puerto, por qué se acepta (el usuario reenvía y abre la página) y la salida de otro perfil del navegador. El aviso de puerto cambiado queda solo para OAuth.
- **Medio, `forward 50000`:** aceptado. El mismo puerto se usa si es ≥ 1024 y está libre; solo la búsqueda alternativa se acota a 49151.
- **Medio, sin `socat` al empezar o después:** aceptado. La spec separa los dos casos en dos escenarios.
- **Medio, alcances:** aceptado. Cuatro alcances: todas las interfaces, la IP del contenedor, solo `localhost` y otra dirección (no se alcanza, solo se informa). `::` con `IPV6_V6ONLY` queda como limitación documentada en el ADR-0030.
- **Medio, imágenes de prueba:** aceptado. La imagen va primero (1.1) y las comprobaciones después (1.2). `TestRemoteSSH` prueba el camino sin puente y `forward.bridge_unavailable` con la imagen publicada; el puente remoto se valida en vivo con `experience-v4` (6.2 y 6.3).
- **Bajos:** aplicados todos: detención por grupo de procesos con una conexión abierta; indicados antes que automáticos; `--list` sin exclusión, explícito en la spec; sugerencia con workspace y `--target`; comandos de script `listentcp` y `httpget` y líneas `Tests:` para `e2e_test.go`, `open_integration_test.go` e `internal/cli/forward_test.go`.

## Revisión (ronda 1)
Dictamen: requiere correcciones

- **Alto — `design.md:62–63`, `specs/interaccion/spec.md:57–61`.** Tras `open --recreate` con otra IP, falla el canal pero `ssh -L` sigue vivo; si la IP anterior responde, el proxy local incluso puede entregar tráfico a otro contenedor. Detectar ID/IP sin depender de esos fallos y probar con el transporte vivo.
- **Medio — `design.md:59–62`, `tasks.md:38–39`.** El runner descarta `stderr` tras 128 KiB (`internal/sys/remote/bootstrap.go:73–87,169–186`). Se pierde el rechazo de una app tardía; `channel N` tampoco identifica cuál de varios `-L` falló. Probar detección continua y reobservación multipuerto.
- **Medio — `design.md:36–38,54,59`, `tasks.md:55–58`.** Ni el PID ni `Runner.Start` confirman escucha. Un fallo de bind de `socat` o de autenticación SSH puede dar falso éxito JSON. Probar en el CLI una sola emisión tras confirmar todas las escuchas, sin exigir que la app exista.
- **Medio — `design.md:36,57`, `tasks.md:53,68`.** Ctrl+C cancela el SSH del protocolo (`internal/sys/remote/bootstrap.go:121–122,502`); `transferSession.Close` también lo cierra (`internal/commands/transfer_session.go:30–37`). Un contexto nuevo no lo revive. Prever conexión de limpieza con plazo al contenedor original; probar salida 0 y fin del puente remoto.
- **Medio — `design.md:56,62`, `docs/adr/0030-reenvio-de-puertos.md:73–74`.** Queda un puente a `127.0.0.1:5173`; la app vuelve en `[::1]:5173`. Reproduje con `socat` que acepta y luego cierra: solo él ve el rechazo. El siguiente `forward` lo reutiliza indefinidamente. Verificar el destino y probar el cambio de familia.
- **Medio — `docs/adr/0030-reenvio-de-puertos.md:64–65,87`, `specs/interaccion/spec.md:23`.** Las cookies no se aíslan por puerto. Al abrir `127.0.0.1:5173`, el contenedor puede recibir cookies de `127.0.0.1:8000` aplicables a `/`, incluso `HttpOnly`. Corregir el riesgo y el aviso: ocurre aun sin reasignación, a diferencia del cambio de origen para OAuth.
- **Medio — `design.md:51`, `specs/interaccion/spec.md:4,23`.** `forward 50000` con 50000 libre debe conservarlo; el recorrido hasta 49151 está vacío. Probar primero el original no privilegiado y acotar solo la búsqueda alternativa.
- **Medio — `specs/interaccion/spec.md:42`, `tasks.md:50`, `docs/adr/0030-reenvio-de-puertos.md:75`.** Sin `socat`, si Vite arranca después, la spec exige fallar y la tarea exige avisar y seguir. Separar arranque y rechazo posterior en la spec y probar ambos.
- **Medio — `design.md:42–44`, `specs/interaccion/spec.md:79`.** Una escucha solo en la IP de Docker no cabe en los dos alcances de `--list`; `127.0.0.2` tampoco se alcanza reenviando a `.1`. Además comprobé que `::` con y sin `IPV6_V6ONLY` se ve igual en `/proc/net/tcp6` pero solo uno acepta IPv4. Delimitar alcances y destinos soportados y probar estos casos.
- **Medio — `tasks.md:12,62,68–75`.** 1.1 presupone la imagen de 5.1 y `TestRemoteSSH` descarga la publicada (`internal/cli/remote_integration_test.go:189`), aún v3 sin `socat` (`internal/experience/published.go:8`). Preparar imágenes de prueba con puente antes de 1.1 y 6.2, sin depender de publicar v4.
- **Bajo — `design.md:57`, `tasks.md:66`.** Comprobé que matar solo al padre de `socat …,fork` deja al hijo transmitiendo si la conexión sigue abierta. Probar Ctrl+C con una conexión persistente, no solo tras terminar `curl`.
- **Bajo — `design.md:51–52`, `tasks.md:25`.** Con 5173 ocupado, `forward 5173 8000:5174` asignaría 5174 al primero y fallaría en el segundo aunque 5175 esté libre. Definir la prioridad de los locales explícitos y probar ambos órdenes.
- **Bajo — `design.md:39`, `specs/interaccion/spec.md:68,79`.** Durante `open --recreate`, `forward --list` observa sin exclusión según el diseño; la regla general exige `workspace.busy`. Explicitar si el listado queda exceptuado y probarlo con el candado tomado.
- **Bajo — `specs/interaccion/spec.md:54`, `tasks.md:75`.** Ante una imagen remota sin `socat`, `yoby experience upgrade` a secas revisa la máquina actual. Indicar el workspace y `--target` en la sugerencia, y distinguir la revisión de la aplicación con `--yes` (`internal/cli/experience.go:16–35`).
- **Bajo — `tasks.md:55–58,66–67`.** Los scripts carecen de ayudante para ocupar TCP (`internal/cli/e2e_test.go:120–125`) y de `curl` en el PATH (`internal/cli/open_integration_test.go:197–200`). Faltan líneas `Tests:` para esos archivos si se amplían y para la salida del CLI si va en otro archivo: `commands/forward_test.go` solo cubre los callbacks.

## Estado
- **Tarea:** 0.1 cerrada. Ronda 1 y ronda 2 del revisor respondidas; `mise exec -- openspec validate puertos --strict` pasa. La planificación queda lista para implementar.
- **Agente y fecha:** claude-code/opus-5.5:planificador, 2026-12-20.
- **Dónde:** en `main`, sin worktree, por decisión del usuario. En paralelo, otra sesión implementa `mejoras-de-inbox` en `main` (incluye `internal/interaction`): no tocar sus archivos ni descartar cambios ajenos, y agregar al índice solo por nombre. Conviene empezar cuando esa sesión termine.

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
El implementador, en una sesión nueva, empieza por la tarea 1.1 (`socat` en la imagen) y sigue con las comprobaciones en vivo de la 1.2.
