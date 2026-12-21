# Handoff: mejoras-de-inbox

## Estado
- **Tarea:** revisión independiente aprobada en la ronda 2 (casilla marcada en `tasks.md`). Corregido el bajo nuevo de la ronda 2 y commiteado en `main` a pedido del usuario, sobre `d99c041`: con entrega `none`, el texto dice «Las rutas no se pegaron en la sesión ni se copiaron al portapapeles del host.» (prueba `TestSendSinEntregaConEscritorFallido`). Verificado: build, `go vet`, `gofmt`, `go test ./...` fuera del sandbox y `openspec validate --strict`. Binario reinstalado.
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-20.

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** claude-code/opus-5.5 (asignado por el usuario el 2026-12-20)
- **Revisor:** OpenCode/openai/gpt-6.3-astra (plan e implementación)

## Próximo paso
- **Usuario:** tarea 6.4 con el binario instalado: pegar dos veces la misma captura, probar `inbox list` e `inbox clean`, y pegar en otra aplicación una imagen recibida con `receive --clipboard`.
- **Implementador, con autorización del usuario para archivar:** promover los hallazgos durables (casilla «Handoff») y archivar.

## Hallazgos
- `TestE2E` recompila yoby: pasar `-overlay` también por `GOFLAGS` al `go build` hijo, con las claves de `go list -f '{{.Dir}}'` desde las rutas lógica y física del repo (pueden diferir). → para el archivado, AGENTS.md §4.
- `internal/sys/local` no puede importar `internal/interaction` (archtest): `Inbox.FindSame` recibe el criterio de nombre (`eligible func(string) bool`) y `writeInbox` le pasa `interaction.ReusableName`. → pendiente (queda en el código)
- Probar bytes binarios con un escritor falso de sh: sh no conserva NUL en variables, así que el script solo hace `exec "$FAKE_SELF"` (interno) y el binario de pruebas, por `TestMain`, copia la entrada a un archivo (`clipboard_test.go`). → test

- En remoto, los nombres viajan como cadenas JSON: un nombre que no es UTF-8 válido (solo lo puede crear el contenedor) llega con U+FFFD; `RemoveInbox` lo da por omitido (no existe ese nombre) y nunca borra otro archivo, por la comprobación de `dev:ino`. → pendiente (no se corrige: fuera del alcance de §3.8, no corrompe en silencio)
- Dentro del sandbox, los paquetes que crean sockets Unix fallan (`operation not permitted`) y la caché de Go en `~/.cache` es de solo lectura: usar `GOCACHE=$TMPDIR/gocache` para los paquetes tocados y la suite completa fuera del sandbox. → pendiente (entorno de la sesión)

## Respuesta a la ronda 1 (implementador, 2026-12-20)

1. Corregido: `--older-than` presente y vacío es `cli.usage` antes de conectar (`cmd.Flags().Changed`). Prueba en `inbox.txtar`: `--older-than=` y `--older-than ''` salen con 2 y conservan un archivo de 10 días (comando nuevo `ageday` en `e2e_test.go`).
2. Corregido: la pregunta corre en una goroutine y `confirmWithContext` vuelve en cuanto se cancela el contexto, con `inbox.cancelled` (la exclusión se suelta al volver). Además se comprueba `ctx.Err()` justo antes de `RemoveInbox`. Pruebas en `TestInboxCorteDuranteLaPregunta`, en local y en remoto: corte con la lectura todavía bloqueada (vuelve sin más entrada, conserva el archivo y libera el candado), corte al responder y contexto cancelado con `--yes`.
3. Corregido: el entorno solo se usa sin argumentos (`inboxWorkspaceArg`); un argumento vacío es `cli.usage` en `list` y `clean`. Prueba en `inbox.txtar`.
4. Corregido: una línea por ruta, con «ya estaba» y/o «repetido en el envío», y sin la lista `Rutas:` duplicada cuando no se pega. Prueba en `TestSendTextoRepetidos`, con las tres formas de entrega.
5. Corregido en `design.md` (Riesgos): un candidato se lee una vez por cada contenido distinto del mismo tamaño.
6. `TestInboxExclusionDuranteLaPregunta` (local y remoto) comprueba `workspace.busy` durante la pregunta y que la exclusión se suelta al volver. `TestInboxPlazoPorDefectoEnElCorte` fija el reloj, con archivos un segundo antes del corte, justo en el corte y un segundo después.
7. En `TestTargetServerRemoveInbox`, el fallo va en medio de una sola llamada con cuatro entradas (borrado, fallido, omitido, borrado) en los dos puertos.
8. `TestSendCorteAlPegar` lee los bytes de `foto.png` después del error.

Mutaciones por overlay (compilan y fallan por la razón esperada): cortar `RemoveInbox` tras el primer fallo, soltar la exclusión antes de listar, plazo de 1 día, quitar el `ctx.Err()` previo al borrado, preguntar sin contexto y borrar `foto.png` al cortar el pegado. Todas las atrapan las pruebas nuevas.

## Revisión de la implementación (ronda 2)

**Dictamen: aprobado, 2026-12-20.** Alcance: `80a0ea9..d99c041` en `main` (el diff sin commitear estaba vacío). Los tres medios tienen pruebas que fallan sin la corrección. Sin altos ni medios nuevos dentro de §3.8.

1. **Medio resuelto — plazo vacío.** Con `vieja.png` de 10 días, `--older-than=` y `--older-than ''` con `--yes --json` dieron `cli.usage` (2) y conservaron los bytes. También fallan antes de resolver el target, incluso sin catálogo. Sin el flag solo se borró la vieja. Quitar la guarda hizo fallar `inbox.txtar:63` (salida 0 y `removed:true`).
2. **Medio resuelto — Ctrl+C.** En pseudoterminal, otro `clean` dio `workspace.busy` durante `[s/N]`. Con `SIGINT` el proceso salió con 1 sin más entrada; una «s» tardía no borró nada y otro `clean --json` informó `pending`. La lectura pendiente es aceptable en este CLI: solo entrega la respuesta por un canal con búfer y `main` sale con `os.Exit` al volver de `RunContext`. `TestInboxCorteDuranteLaPregunta` verificó `inbox.cancelled` y liberación local y remota; con `inbox.go` de la base agotó la espera en ambos puertos. Anular solo `ctx.Err()` antes de `RemoveInbox` hizo fallar el caso `--yes`.
3. **Medio resuelto — workspace vacío.** Con `YOBY_WORKSPACE=api-fix`, `list ""` y `clean "" --all --yes` dieron `cli.usage` (2) sin tocar los archivos. Sin argumento se usó el entorno y sin ambos se obtuvo `workspace.not_specified` (1). Quitar la guarda hizo fallar `inbox.txtar:69` por borrar el contenido de la ventana.
4. **Bajo resuelto — repetidos.** `TestSendTextoRepetidos` falló con el texto anterior en las tres entregas. Verifiqué también ambas marcas juntas en una sola línea por ruta en `session`, `clipboard` y `none`; JSON conserva los dos orígenes con `reused:true` y una sola ruta en `paths`.
5. **Bajo resuelto — coste.** `design.md:56` refleja la búsqueda por contenido distinto, no por envío. `chosen` evita repetirla y `FindSame` lee como máximo una vez por búsqueda cada candidato del mismo tamaño, hasta encontrar coincidencia.
6. **Bajo resuelto — exclusión y plazo.** `TestInboxExclusionDuranteLaPregunta` detectó soltar antes de listar en ambos puertos. Una sonda temporal confirmó `workspace.busy` al entrar en `ListInbox`, durante la pregunta y al entrar y salir de `RemoveInbox`; al volver quedó libre. `TestInboxPlazoPorDefectoEnElCorte` detectó cambiar 7 días por 1; solo se borra lo estrictamente anterior al corte.
7. **Bajo resuelto — fallo parcial.** `TestTargetServerRemoveInbox` detectó cortar tras el primer fallo en ambos puertos: dos resultados en lugar de cuatro. Comprueba también el borrado posterior y que el reemplazo se conserva.
8. **Bajo resuelto — corte al pegar.** `TestSendCorteAlPegar` detectó eliminar `foto.png` en `list-clients` y en `paste`. Comprueba los bytes `PNG`, la ruta y `target.ssh_failed`.

**Verificación:** pasaron `go test ./...`, `go vet ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (sin salida) y `mise exec -- openspec validate mejoras-de-inbox --strict`. Las nueve mutaciones independientes (siete de `commands` y dos del CLI) pasaron `go vet -overlay` y fallaron en la prueba esperada con `go test -count=1 -overlay`, con claves de `go list -f '{{.Dir}}'`.

**Nuevo, bajo — `internal/commands/send.go:104,418–437`.** «Rutas en la sesión», entrega `none`. Reproducido con `newSendFixture`: un cliente conectado, `YOBY_LANE=ui` y un escritor disponible cuyo `WriteText` falla. `send` informa correctamente las rutas y `delivery:"none"`, pero afirma que no hay sesión con cliente ni portapapeles. La lane hace ambiguo el destino y el fallo del escritor no implica que falte. Sugerencia: «Las rutas no se pegaron en la sesión ni se copiaron al portapapeles del host».

## Revisión de la implementación (ronda 1)

**Dictamen: requiere correcciones, 2026-12-20.** Referencia: `80a0ea9` en `main`. Sin altos; tres medios bloqueantes y cinco bajos. Pasaron `go test ./...`, `go vet ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (sin salida) y `mise exec -- openspec validate mejoras-de-inbox --strict`. Las integraciones opcionales de Docker y SSH constan en la verificación del implementador.

1. **Medio — `internal/cli/interaction.go:98–105`, `internal/commands/inbox.go:235–244`.** «Limpiar inbox / Plazo inválido» (`specs/interaccion/spec.md:104–108`, tareas 4.2–4.3). En un catálogo temporal, con `vieja.png` de 10 días, `yoby inbox clean api-fix --older-than= --yes --json` salió con 0, informó `removed:true` y borró el archivo. También con `--older-than ''`. El valor vacío explícito se confunde con la ausencia del flag y elude `ParseAge`. Distinguir la presencia con `cmd.Flags().Changed("older-than")` y rechazar el vacío con `cli.usage` (salida 2) antes de conectar. Probar ambos casos en `internal/cli/testdata/script/inbox.txtar` comprobando que se conserva un archivo de más de 7 días.

2. **Medio — `internal/commands/inbox.go:132–134,253–257,275–289`, `internal/sys/clipboard/clipboard.go:266–274`, `cmd/yoby/main.go:16–22`.** «Confirmación de la limpieza» (`specs/interaccion/spec.md:138–146`) y corte de un comando (ADR-0024:23). En una pseudoterminal, enviar `SIGINT` al aparecer `[s/N]` en `yoby inbox clean api-fix`. La señal cancela el contexto, pero la lectura sigue bloqueada: otro `clean` obtiene `workspace.busy`. Escribir `s` después del corte todavía borra el archivo y devuelve 0. Hacer cancelable la espera, devolver `inbox.cancelled` y soltar la exclusión al cancelar; comprobar también el contexto antes de iniciar `RemoveInbox`. Probar que al interrumpir la pregunta el comando termina sin más entrada, conserva el archivo y libera el candado.

3. **Medio — `internal/cli/interaction.go:78–81,97–101,112–117`, `internal/commands/inbox.go:160–166`.** «Workspace de inbox» (`specs/interaccion/spec.md:82`). Con `YOBY_WORKSPACE=api-fix`, `yoby inbox clean "" --all --yes --json` salió con 0 y borró `nueva.txt` de `api-fix`; `list ""` también eligió ese workspace. Un argumento explícito vacío (p. ej., `"$ws"` sin valor) no es la ausencia de argumento. Usar el entorno solo si `len(args) == 0`, rechazar el argumento vacío en ambos subcomandos y probar que no se limpia el workspace de la ventana.

4. **Bajo — `internal/commands/send.go:69–90`, `internal/commands/send_test.go:447–461,731`.** «Contenido repetido en inbox» (`specs/interaccion/spec.md:40,58–60`, tarea 3.2). Con `inbox/` vacía y `a.png` y `b.png` idénticos, `send a.png b.png` marca el segundo como reusado en JSON, pero el texto omite esa marca. Sin sesión ni escritor (`DeliveryNone`), además imprime `/workspace/inbox/a.png` dos veces: en la lista y en `Rutas:`. Agrupar por ruta antes de imprimir, distinguir «reusado en el envío» de «ya estaba» y evitar repetir las rutas al indicar que no se pegaron. Probar las tres formas de entrega.

5. **Bajo — `design.md:56`, `internal/commands/transfer.go:135–142`, `internal/sys/local/inbox.go:234–262,283–288`.** Coste de «Contenido repetido». Al registrar las lecturas de `sameContent` con un overlay, con `previa.png` de 3 bytes y un lote de tres archivos distintos de 3 bytes, se leyó `previa.png` tres veces y el primer archivo nuevo dos. El mapa evita repetir la búsqueda del mismo contenido, pero no garantiza una lectura por candidato y envío. Corregir esa afirmación del diseño para reflejar el coste por contenido distinto del mismo tamaño.

**Cobertura.** Mutaciones independientes en `/tmp`, con `go test -count=1 -overlay … ./internal/commands` y claves de `go list -f '{{.Dir}}'`. Las siguientes pasaron pese a introducir la regresión indicada:

6. **Bajo — `internal/commands/inbox_test.go:195–211,232–245`.** «Otro comando en curso» y «Plazo por defecto» (4.2). `-run '^TestInbox'` pasó al cambiar `defer release()` por `release()` antes de listar y, por separado, al cambiar 7 días por 1. Verificar la exclusión desde `ListInbox` hasta `RemoveInbox`, incluida la pregunta, y fijar el reloj con archivos justo en el corte de 7 días y a ambos lados.
7. **Bajo — `internal/commands/target_server_test.go:1858–1866`, `internal/commands/inbox_test.go:375–398`.** «Fallo parcial» (4.1–4.2). `-run '^(TestInbox|TestTargetServer.*Inbox)'` pasó al cortar el bucle de `localTarget.RemoveInbox` tras el primer `removeFailed`: el fallo va al final o se llama de a una entrada. Poner el fallo en medio de una única llamada y comprobar el borrado posterior y los tres resultados en ambos puertos.
8. **Bajo — `internal/commands/send_test.go:640–655`.** «Envío fallido con contenido repetido» (`specs/interaccion/spec.md:71`). `-run '^TestSendCorteAlPegar$'` pasó al eliminar `foto.png` en el doble de Docker antes de devolver el corte, tanto en `list-clients` como en `paste`. Leer y comparar los bytes de `foto.png` tras el error, además de comprobar la ruta en el mensaje.

**Verificado:** el envío local y `__target-send` comparten elección por contenido, exclusión del inodo propio, descarte y reversión. El listado y el borrado son anclados; los dos puertos distinguen omisión, fallo por entrada y error global. Se comprobaron el escape de nombres, los detalles de error, la publicación antes de `WriteData`, los bytes y tipos del portapapeles y las mutaciones de `targetPortRule`. Los escenarios del delta tienen pruebas en las rutas indicadas o en la cobertura previa de envío y X11, con las limitaciones señaladas arriba.

## Revisión del plan (ronda 3)

**Dictamen: aprobado, 2026-12-20.** Revisión limitada a los seis hallazgos de la ronda 2. Pendientes: 0 altos, 0 medios, 0 bajos. Sin correcciones adicionales. `go test ./...` y `mise exec -- openspec validate mejoras-de-inbox --strict` pasaron. Las pruebas nuevas se verificaron como requisitos del plan.

- **Alto resuelto** (`ADR-0029:33`, `design.md:22`, `tasks.md:23,32,45–48`, `specs/interaccion/spec.md:66–68`): `FindSame` excluye el `dev:ino` nuevo incluso con nombre preferido. Se prevén primer envío sin reuso y coincidencia con otro nombre en ambos puertos.
- **Medios resueltos** (`ADR-0029:33–35`, `design.md:23,32`, `tasks.md:24–25,33,53–55`, `specs/interaccion/spec.md:4–8,39–40,62–79`): `Abort` y `Remove` propagan el error de observación; solo un descarte exitoso retira la copia de `created`. Se genera un nombre libre si no hay candidato reusable y se elige una ruta por contenido. El fallo de escritura revierte lo creado, incluido `a` si `b` lo reusó y falló `c`, sin tocar lo preexistente. El corte al pegar conserva lo enviado.
- **Bajos resueltos** (`tasks.md:33,62–66,73–81,94`, `ADR-0029:45–47`, `design.md:35`): se exige inyectar el error de observación, probar resultados mixtos y reintento local y remoto, distinguir nombres escapados en texto de los reales en JSON y simular `WriteData` fallido tras publicar en ambos puertos, con `clipboard.unavailable`, ruta y archivo intacto. El ADR reserva el error global de `RemoveInbox` para apertura o transporte.

## Revisión del plan (ronda 2)

**Dictamen: requiere correcciones.** Revisión estática de la respuesta a la ronda 1, 2026-12-20. `go test ./...` y `mise exec -- openspec validate mejoras-de-inbox --strict` pasaron. Los bajos no bloquean.

- **Alto — `design.md:22–23,31`; `tasks.md:23,42`; `internal/sys/local/inbox.go:65,88–95`.** `Commit` solo cierra: con `inbox/` vacío, `FindSame(size, sum, preferido)` encuentra el propio archivo recién creado, que además tiene el nombre preferido. `Abort` lo borraría y se devolvería una ruta inexistente. Pasar a la búsqueda el `InboxFile` actual o su identidad para excluirlo antes de elegir. En 2.1 y 3.1 probar primer envío sin igual (archivo presente, sin reuso) y con un igual de otro nombre (solo sobrevive el anterior), local y remoto.
- **Medio — `design.md:23,32`; `tasks.md:24,42,51`; `internal/sys/local/inbox.go:99–110`; `internal/sys/local/clones.go:382–387`.** Si al descartar el duplicado falla la observación de su identidad (p. ej. `EIO`), `sameEntry` devuelve `false` y `Abort` devuelve éxito sin borrar. El plan distingue el error solo en `Remove`. Compartir esa comprobación con `Abort`, propagar el fallo, sacar el nuevo de `created` solo tras descartarlo y probar el error de observación además del de borrado: `send.failed` sin anunciar reuso, conservando el preexistente.
- **Medio — `specs/interaccion/spec.md:4–12,19–27,40,62–68`; ADR-0029:29–35; `tasks.md:48–50`.** Los MODIFIED están completos, pero «Nombre libre» aún exige `-1` si `mi-captura.png` difiere aunque `otra.png` coincida. La línea 40 exige un único archivo y prohíbe borrar cualquier reusado: ya puede haber dos iguales, o `b` reusar el `a` creado por el lote y fallar `c`. Condicionar nombres nuevos y escenarios a que no haya candidato legible y elegible; exigir una elección por contenido, conservar todos los preexistentes y revertir lo creado si falla la escritura, incluido `a`. Acotar al fallo de escritura: un corte **al pegar** conserva lo enviado (`internal/commands/send.go:237–245`).
- **Bajo — `tasks.md:24–32,58–76`; `internal/cli/cli.go:230–241`.** Un `unlinkat` fallido no prueba un error al observar; `error.details` tampoco prueba el texto (el CLI imprime solo `Message`). En 2.1 inyectar el fallo de observación; en 4.1/4.2 comprobar local y remoto con borrado, omitido y fallido juntos, reintento, nombres escapados en el mensaje y reales en `details` y `list --json`.
- **Bajo — `tasks.md:34–37,89`; `specs/interaccion/spec.md:138–150`.** 2.2 prueba un escritor que falla, pero los tres escenarios de 5.1 solo prueban como error la falta de escritor. Simular también `WriteData` fallido tras publicar, en ambos puertos, y comprobar `clipboard.unavailable`, ruta en el mensaje y bytes intactos en el host.
- **Bajo — `design.md:34–37`; ADR-0029:41–50; `AGENTS.md:35–38`.** La respuesta por entrada y el reparto ya están en el ADR, pero solo el diseño reserva el error global de `RemoveInbox` para transporte o apertura. Si no se puede abrir `inbox/`, ese contrato importa tras archivar. Mover esa distinción al ADR y dejar en diseño la ubicación de las operaciones.

**Resuelto:** `ReusableName` excluye controles, espacios y marcado antes de pegar; `DisplayPath` sirve para texto sin modificar el nombre en JSON. Son coherentes la reapertura de `.` desde `O_PATH`, la elección estable por contenido, el descarte de ilegibles en el ADR, `dev:ino` acotado y el resultado por entrada (`inbox.clean_failed` con `error.details`, observación fallida ≠ omisión, corte `target.ssh_failed`). 6.1 pide Docker y bytes reales; 6.2 exige `YOBY_SSH_TARGET` o registrar el bloqueo sin marcarla.

## Respuesta a la revisión del plan (ronda 2)
Todos aceptados (planificador, 2026-12-20):
1. **Alto, `FindSame` encuentra el archivo recién creado:** la búsqueda recibe el `dev:ino` del nuevo y lo excluye (ADR, «La copia nueva»; diseño, 1). Pruebas: `FindSame` no devuelve el excluido aunque tenga el nombre preferido (2.1); primer envío sin igual y el mismo contenido con otro nombre, local y remoto (3.1). Escenario «Primer envío de un contenido».
2. **Medio, `Abort` traga el error al observar:** una observación de identidad que devuelve error, compartida por `Abort` y `Remove`; el nuevo sale de `created` solo si el descarte terminó bien. Pruebas con error de observación inyectado en los dos (2.1) y `Abort` que falla al observar o al borrar (3.1).
3. **Medio, escenarios y reversión:** «Nombre libre» exige que no haya un reusable; el requisito dice «una sola ruta por contenido» en vez de «un solo archivo»; «MUST NOT borrar» se acota a lo que ya estaba. Requisito nuevo «Envío fallido con contenido repetido», acotado al fallo de escritura (un corte al pegar conserva lo enviado), con el escenario `a`/`b`/`c`.
4. **Bajo, pruebas de observación y de texto:** 2.1 inyecta el fallo de observación; 4.1 y 4.2 prueban borrado, omitido y fallido juntos, local y remoto, el reintento, y nombres escapados en el mensaje y reales en `details` y `list --json`.
5. **Bajo, `WriteData` que falla en 5.1:** agregado, en los dos puertos, con `clipboard.unavailable`, la ruta en el mensaje y el archivo intacto.
6. **Bajo, contrato de errores de `RemoveInbox`:** pasó al ADR («Resultado del borrado»); el diseño lo enlaza.

## Respuesta a la revisión del plan (ronda 1)
Todos aceptados (planificador, 2026-12-20):
1. **Alto, nombres ajenos en las rutas:** solo se reusan nombres que yoby podría crear (`ReusableName`: letras, dígitos, `.`, `_`, `-`, sin `.` inicial), así que la ruta pegada es siempre una palabra sin controles. En texto, listado y confirmación muestran los nombres escapados (`DisplayPath`); `--json` da el nombre real. En la spec: «Nombre que yoby no crearía» y «Nombre con un salto de línea». En el ADR: «Candidatos» y «Cómo se muestran los nombres». En las tareas: 1.1, 2.1, 3.1 y 4.2.
2. **Medio, `O_PATH`:** `Entries` y `FindSame` abren `.` por `openat` en cada recorrido (diseño, 2), con una prueba de dos listados seguidos con una creación intermedia (2.1).
3. **Medio, elección por lote:** mapa de hash a nombre para todo el envío, con preferencia por el nombre propuesto y, si no, el primero por nombre (ADR, «Elección por contenido»; diseño, 1). Escenario «Dos iguales ya en inbox» y prueba en 3.1.
4. **Medio, contradicción con «Enviar archivos» y el portapapeles:** los dos requisitos, MODIFIED completos, dicen «salvo contenido repetido». El escenario del reuso pide que no *quede* copia.
5. **Medio, fallo parcial de `clean`:** `RemoveInbox` devuelve un resultado por entrada (borrado, omitido, fallido), y el error es solo de transporte o de abrir `inbox/`. El comando falla con `inbox.clean_failed`, con los tres grupos en `error.details`. Un fallo al observar cuenta como fallido, no como omitido. Requisito nuevo «Borrado parcial de inbox», ADR y pruebas locales y remotas (4.1, 4.2).
6. **Medio, candidato ilegible y `Abort` que falla:** el ilegible no cuenta; si `Abort` falla, `send.failed` sin anunciar reuso; un fallo borra solo lo creado en el envío, también lo reusado dentro de él, y nunca un preexistente. Escenario «Envío que falla después de un reuso», ADR y pruebas en 3.1.
7. **Medio, contratos en el ADR:** el ADR fija la respuesta de `__target-send` (nombre y reuso por entrada; el enmarcado no cambia), el reparto host/target de la limpieza y el resultado por entrada. El diseño solo ubica las piezas.
8. **Bajo, alcance de `dev:ino`:** el ADR lo acota a un reemplazo visible al comprobar, y `Remove` valida el nombre como un componente. Prueba del reemplazo por renombrado (2.1).
9. **Bajo, `receive --clipboard`:** el éxito se prueba en la integración con Docker y un `wl-copy` falso (6.1), y en `receive_test.go` con un portapapeles falso que guarda los bytes (5.1). `WriteData` prueba bytes completos, un escritor que falla y solo `wl-copy` (2.2).
10. **Bajo, tareas:** la 6.2 exige `YOBY_SSH_TARGET` fuera del sandbox o registrar el bloqueo, y la 4.2 lista los casos extra.

## Revisión del plan (ronda 1)

**Dictamen: requiere correcciones.** Revisión estática, 2026-12-20. Los bajos no bloquean. `spec.md` es el delta de `interaccion`.

1. **Alto — ADR-0029:25–30; ADR-0028:36–39; `internal/interaction/interaction.go:236–244`; `internal/commands/send.go:159,231–240,384–400`; `spec.md:77`.** El contenedor puede dejar un regular idéntico llamado `mi foto.png`: al reusarlo, `PathsText` pega dos palabras. Un salto de línea en el nombre puede simular otra entrada en la confirmación de borrado o introducir un salto en el panel pese al contrato «sin Enter». Definir en ADR y spec cómo entregar como una sola ruta los nombres ajenos a yoby sin insertar controles ni cambiar el nombre real. Mostrar y confirmar con escapes, proteger el marcado de notificaciones y probar espacios y saltos de línea en ambos puertos.
2. **Medio — `design.md:20`; `internal/sys/local/inbox.go:24–33`; `internal/sys/local/anchored.go:55–69`.** `OpenInbox` devuelve `O_PATH`: `ReadDir` sobre un duplicado falla con `EBADF`. Incluso duplicar un descriptor legible comparte la posición. Abrir `.` por `openat` desde el ancla con `O_RDONLY|O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC` en cada recorrido. Probar dos listados sobre el mismo `Inbox`, con una creación intermedia.
3. **Medio — `spec.md:21,35–37`; ADR-0029:29; `design.md:18,37`; `tasks.md:32–39`.** Si ya existen `a.png` y `b.png` idénticos, `send a.png b.png` prefiere un nombre distinto por entrada. Quitar rutas repetidas no elimina esas dos rutas distintas. Fijar una elección por contenido para todo el lote, con preferencia inicial y desempate determinista; conservar la correspondencia por origen y una ruta por contenido en `paths` y la entrega. Probar este caso y distinguir en el aborto lo preexistente de lo creado en el lote.
4. **Medio — `spec.md:4–12,21,27–29`; `openspec/specs/interaccion/spec.md:54–63`.** «Enviar archivos» sí conserva los tres escenarios, pero si `foto.png` está ocupado por otros bytes y `otra.png` coincide, exige un sufijo y a la vez reusar `otra.png`. La captura ya existente también contradice el nombre obligatorio con fecha. Condicionar los nombres nuevos y sufijos a que no haya coincidencia, modificando también el requisito completo del portapapeles. En el escenario del reuso pedir que no *quede* copia: `Create` sí la crea transitoriamente.
5. **Medio — `spec.md:58,77`; `design.md:20–25`; `internal/commands/target_server.go:383–387`; `internal/cli/cli.go:201–207`.** Si `clean` borra `a` y falla al borrar `b`, devolver nombres junto con `error` pierde los nombres en remoto y en el CLI. Definir cómo informar borrados, omitidos y fallos en texto y JSON (por ejemplo, error tipado con `Details`), preservando `target.ssh_failed` si se corta el transporte. Probar fallo parcial y reintento local y remoto. `sameEntry` también convierte un fallo de observación en `false` (`internal/sys/local/clones.go:382–387`): distinguirlo de un reemplazo.
6. **Medio — `design.md:18`; `tasks.md:21–25,32–37`; `internal/commands/transfer.go:86–101,118–127`.** Falta decidir qué pasa si un candidato del mismo tamaño no se puede leer o falla `Abort` al retirar el duplicado. No anunciar reuso exitoso dejando otra copia. Definir el error y probar la limpieza del lote en ambos puertos. `fail` solo recorre `created`: un reusado anterior al lote está protegido si se conserva el `InboxFile` original sin renombrarlo ni sustituirlo por el elegido. Retirar del registro el nuevo ya descartado. Si `a` se creó en el lote y `b` lo reusó, un fallo posterior debe deshacer `a`; aclarar esa excepción en ADR y spec.
7. **Medio — `design.md:14,18,20–25`; ADR-0029:14,37; `AGENTS.md:35–38`.** El contrato de respuesta sí cambia: `Names` y `Reused` alineados por entrada, aunque el enmarcado y el flujo de bytes sigan iguales. También quedan solo en diseño los datos de selección que vuelven al target y el reparto host/target. Pasar esos contratos duraderos al ADR, corregir «no cambia el protocolo» y dejar en diseño las tácticas y referencias, sin repetir la política del ADR.
8. **Bajo — `spec.md:58`; ADR-0029:35; `internal/sys/local/clones.go:382–387`.** `dev:ino` detecta un reemplazo por otro inodo visible al comprobar, pero no el reciclado de inodo ni un cambio entre comprobación y `unlinkat`. Acotar la garantía a esa comprobación y probar reemplazo por renombrado, sin mecanismos nuevos para carreras fuera de §3.8. Validar el nombre remoto como componente único antes de operar por descriptor.
9. **Bajo — `tasks.md:27,60–63`; `internal/cli/testdata/script/send-receive.txtar:1–2,74–78,99–106`; `internal/sys/clipboard/clipboard.go:61–79,155–172`.** El script sin Docker solo llega a errores previos a la recepción. Pasar el éxito del flag a la integración con contenedor o simular también Docker. Verificar bytes completos (incluida la cabecera), no solo argumentos, y un escritor instalado que sale con error: `clipboard.unavailable` con la ruta ya publicada. Probar también solo `wl-copy`.
10. **Bajo — `tasks.md:44–55,69–71`; `internal/cli/remote_integration_test.go:31–35`.** `YOBY_INTEGRATION=1` no activa `TestRemoteSSH`: exigir `YOBY_SSH_TARGET` en 6.2 o registrar el bloqueo. Explicitar en 4.2 los casos sin workspace, sin `inbox/`, `list` sin candado y `--json` con terminal, que no cubre «probar todos los escenarios». Las rutas `Tests:` son concretas; `internal/commands/inbox_test.go` e `internal/cli/testdata/script/inbox.txtar` son nuevas.

**Encaje comprobado:** `connectAnyTarget` comprueba el formato de raíz; usarlo sin `openTransferSession` (exige Docker), con `LockWorkspace` desde antes de listar hasta terminar `clean`. Las dos operaciones caben en `targetPort` y su servidor. La comparación posterior puede respetar los ADR-0022/0028 con apertura relativa sin enlaces, comprobación de regular sobre el descriptor, exclusión del recién creado y borrado anclado solo del propio archivo.

## Decisiones menores
Las cuatro primeras, decididas por el usuario el 2026-12-20:
- **Repetidos:** se reusa el archivo existente aunque tenga otro nombre, y se compara contra todo `inbox/`.
- **`inbox clean`:** por defecto borra lo de más de 7 días; `--older-than` cambia el plazo y `--all` borra todo; confirma salvo `--yes`.
- **`receive --clipboard`:** guarda donde hoy (carpeta actual o destino).
- **`inbox list`:** entra en este cambio.

Las siguientes, del planificador:
- **`clean` sin `--yes` y sin terminal (o con `--json`) solo informa,** como `experience upgrade` sin `--yes` — Así no se cuelga sin terminal, y la TUI decide con su propia confirmación.
- **El workspace de `inbox` es posicional, con `YOBY_WORKSPACE` como respaldo** — Como `attach`; dentro de la ventana del workspace basta `yoby inbox list`.
- **`list` y `clean` no necesitan el contenedor, y `list` no toma la exclusión** — Leen y borran en el target; la limpieza sirve con el workspace detenido.
- **El tipo para el portapapeles se decide por el contenido** — Un `.png` que no es una imagen va como referencia al archivo.

Del implementador (2026-12-20):
- **Códigos:** no poder abrir o leer `inbox/` es `inbox.failed` (la operación entera); `--older-than` inválido o junto con `--all` es `cli.usage` (código de salida 2); un fallo al leer el archivo ya guardado para `receive --clipboard` también es `clipboard.unavailable` con la ruta — Son los únicos casos que la spec no nombraba.
- **Formas de salida:** `SentFile.reused`; `InboxFile` con `path`, `name`, `size`, `mod_time`, `removed`, `status` (`pending`/`removed`/`skipped`/`failed`) y `reason`; `InboxCleanResult` con `total` y `confirmed`; `ReceiveResult.clipboard_type`; `error.details` de `inbox.clean_failed` con `removed`, `skipped` y `failed` (`name`, `reason`) — Lo que va a consumir la TUI.
- **Texto de `send`:** una línea por ruta, con «ya estaba» si el primer archivo con esa ruta reusó uno que ya estaba en `inbox/` — Así una ruta aparece una sola vez también en el texto.
- **Costuras de prueba:** `discardRepeated` (variable en `transfer.go`) simula un descarte fallido en local y en remoto, e `inboxDeps.connect` deja envolver el puerto real para provocar un `unlinkat` fallido en un solo archivo — `inboxObserveHook` está en `sys/local` y no llega desde `commands`.
- **archtest:** `local.OpenInbox` queda prohibido en los archivos de la regla del puerto, con mutaciones para `inbox.go` — Así `inbox` no puede saltarse el puerto.

## Descartado
- **Que el host mande el hash antes que los bytes** — Cambia el protocolo y abre una carrera (ADR-0029).
- **Comparar con un archivo temporal antes de crear el nombre final** — Agrega un renombrado anclado (diseño, decisión 1).

## Preguntas para el usuario
- (ninguna)
