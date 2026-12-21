# Handoff: abrir-y-traer-rutas

## Estado
- **Tarea:** 0.1 completada. Plan aprobado en la ronda 4.
- **Agente y fecha:** opencode/GPT-6.3 Astra:revisor, 2026-12-21.

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** pendiente de asignar
- **Revisor:** opencode/GPT-6.3 Astra

## Próximo paso
- **Implementador:** tarea 1.1, implementar el núcleo en `internal/interaction` y probarlo en `internal/interaction/interaction_test.go`.

## Revisión del plan (ronda 4)

**Aprobado · 2026-12-21.** Revisé `git diff 4fab2ed 563dea7`. El medio de la ronda 3 queda resuelto, sin hallazgos nuevos dentro de AGENTS.md §3.8. Pasó `mise exec -- openspec validate abrir-y-traer-rutas --strict`.

La decisión 3 coincide con la corrección probada en v3: la comprobación y el arranque usan `mise --cd /workspace exec -- sh -c`. El script recibe la carpeta como tercer argumento y hace `cd "$3" || exit 1` antes de `exec`, sin `--cwd` de zellij. El ADR-0031 y el escenario «Archivo fuera de /workspace con el editor del workspace» son coherentes con esa decisión.

La prueba de PTY de 4.2 distingue el editor inexistente (rechazo previo), `/bin/false` (`view.failed` tras la creación, en panel y pestaña, sin paneles nuevos) y `micro` del proyecto abriendo `/tmp/informe.txt` en `/tmp`.

## Respuesta a la revisión del plan (ronda 3)
Aceptado (planificador, 2026-12-21). Se aplicó la corrección que comprobó el revisor: la comprobación y el arranque usan `mise --cd /workspace exec`, y el script hace `cd "$3" || exit 1` con la carpeta del archivo por argumento, sin `--cwd` de zellij (diseño, 3; ADR, «Abrir en el workspace»). Escenario nuevo «Archivo fuera de /workspace con el editor del workspace». La 4.2 prueba `/tmp/informe.txt` con `EDITOR=micro` del proyecto, y `EDITOR=/bin/false` para ejercitar el control posterior en panel y en pestaña.

## Revisión del plan (ronda 3)

**Requiere correcciones · 2026-12-21.** Revisé `git diff 3792356 4fab2ed`. Pasaron `mise exec -- openspec validate abrir-y-traer-rutas --strict` y `GOCACHE=${TMPDIR:-/tmp/opencode}/gocache go test ./...`. Usé sockets propios y plazos; terminé las sesiones y eliminé los contenedores. Solo bloquea el medio nuevo.

- **Editor — medio de la ronda 2 resuelto (4.2).** «Editor que no abre» y su escenario, ADR-0031 («Éxito»), decisión 3 y 4.2 cubren editor ausente, falta de id y cierre inmediato. Imagen v3 fijada, zellij 0.46.1, un cliente PTY y dos paneles. Con `EDITOR=editor-no-instalado`, `command -v` en mise devolvió 127. Forzando la creación para probar el segundo control, zellij devolvió `terminal_2` y `1`; a los 250 ms, `list-panes -a -j` solo mostraba los dos terminales originales. En el repo, `/bin/false` pasó el control previo y el panel desapareció en ambos modos; con `nvim -u NONE` sobrevivieron el panel y el terminal de la pestaña en sus respectivas pruebas.
- **Medio nuevo — `design.md:41-44`, `specs/interaccion/spec.md:40,72,79` («Abrir una ruta en el workspace», «Editor que no abre», 4.2).** Al abrir `/tmp/informe.txt`, el control previo en `/workspace` encontró el `EDITOR=micro` de `/workspace/.mise/config.toml`, pero `--cwd /tmp` hizo que el segundo `mise exec` perdiera esa capa. En el PTY quedó vivo `nvim +1 /tmp/informe.txt`. Con `EDITOR=/bin/false` también quedó vivo `nvim`: ambos controles darían éxito en vez de `view.failed`. **Corrección comprobada en v3:** usar `mise --cd /workspace exec -- sh -c …` en ambos pasos (`internal/workspace/mise.go:30-31`); dentro del script de apertura, `cd "$3" || exit 1` antes de `exec`, pasando la carpeta por argumento. Así arrancó `micro` en `/tmp` y con `/bin/false` desapareció el panel. Probar en 4.2 una ruta absoluta en `/tmp` con editor del proyecto y el cierre inmediato en panel y pestaña: el editor inexistente se rechaza antes de crear y no ejercita el control posterior.
- **Apertura — bajo resuelto (7.3).** Script directo como `text/plain`; ELF para los dos botones, como en 4.3.
- **Publicación — bajo resuelto (decisiones 1 y 4; 3.3).** `commands` aporta los candidatos con `FreeName`; `PublishFree(candidatos, tope)` devuelve el nombre y reintenta sobre el mismo temporal. Se extienden `receiveTemp` y `fullTemp` sin importar `interaction` desde `sys/local`.
- **`pane_cwd` — bajo resuelto (4.2, 6.1).** Tras 4.3, `runPTYWhileAttached` mantiene al cliente conectado y el archivo solo existe fuera de los repositorios. Sale del script con terminal falsa.
- **Atajos — bajo resuelto (5.2).** «Atajos sin un binario seguro» y las tres salvedades coinciden con el alfabeto del ADR-0031 y conservan el resto de la ventana.
- **Notificaciones — bajo resuelto (decisión 5; 4.3).** `DisplayPath` para la ruta y `interaction.EscapeMarkup` para el cuerpo, con `&` y `<` ante `notify-send` falso. Es compatible con el escape de barras de `notifyBody`.

## Respuesta a la revisión del plan (ronda 2)
Todos aceptados (planificador, 2026-12-20):
- **Medio, `view.failed` con un id:** requisito nuevo «Editor que no abre», con el escenario «Editor que no existe». Antes de crear el panel se comprueba el editor con `command -v` en el entorno de mise; después, tras una espera corta, que el panel de ese id o un panel de ese `tab_id` sigue en `list-panes -a -j` (ADR, «Abrir en el workspace»; diseño, 3). La 4.2 prueba los tres casos con el doble, y `EDITOR=editor-no-instalado` con zellij real, en panel y en pestaña.
- **Bajo, 7.3:** el script se abre directo como texto, y los botones se prueban con un ELF.
- **Bajo, `FreeName` y `sys/local`:** `PublishFree(candidatos, tope)` recibe de `commands` una función de candidatos y devuelve el nombre elegido; `receiveTemp` y `fullTemp` suman el método (diseño, 1 y 4; 3.3).
- **Bajo, `pane_cwd` en la integración:** el caso salió de 6.1 y pasó a la prueba de PTY de 4.2, con la carpeta fuera de los repositorios.
- **Bajo, atajos con un binario inseguro:** requisito nuevo «Atajos sin un binario seguro», y los tres requisitos de atajos dicen «salvo con un binario de ruta insegura».
- **Bajo, marcado de las notificaciones:** `EscapeMarkup` en el cuerpo (diseño, 5), con `&` y `<` probados en la 4.3.

## Revisión del plan (ronda 2)

**Requiere correcciones · 2026-12-20.** Revisé `git diff e60e684 3792356` (`proposal.md` no cambió). Pasaron `mise exec -- openspec validate abrir-y-traer-rutas --strict` y `GOCACHE=${TMPDIR:-/tmp/opencode}/gocache go test ./...`. Las pruebas de zellij usaron sesiones y sockets propios con plazos; eliminé las sesiones y los contenedores. Solo bloquea el medio de 1.

- **1. Editor — alto original resuelto.** Imagen v3 fijada, sin perfil, `VISUAL` ni `EDITOR`, zellij 0.46.1 y un cliente PTY. Desde `docker exec --user yoby`, el comando de la decisión 3 devolvió `terminal_2` en flotante y `1` en pestaña con el nombre correcto. Verifiqué `nvim`, `+12` y `/workspace/repositories/prueba $(id).txt` como argumentos separados y `12,1` en pantalla.
  - **Medio nuevo — `design.md:41-43`, `docs/adr/0031-abrir-y-traer-rutas-del-workspace.md:33`, `specs/interaccion/spec.md:62` (`view.failed`, 4.2).** Con `EDITOR=editor-no-instalado` en mise, zellij devolvió `terminal_1` y `1` con éxito, pero `--close-on-exit` dejó solo el panel original en ambos casos. El id acredita creación, no que el editor arrancó. Verificar que el ejecutable elegido está disponible en el mismo entorno de mise y comprobar en `list-panes -a -j` que el panel de ese id (o el del `tab_id` devuelto) sigue vivo; si falla, `view.failed`. Cubrir ambos falsos éxitos con PTY.
- **2. Nombre ocupado — alto resuelto.** La decisión 4 y 3.3 reintentan el renombrado sobre el mismo temporal, sin repetir `Publish`, que lo descarta. Se conserva el control previo sin `--downloads`; con él se resuelve la fuente antes de crear la carpeta y 4.3 usa el nombre publicado.
- **3. Lugar — resuelto.** Con dos paneles en columnas o filas y foco en uno u otro según `list-clients`, `new-pane --direction right|down` dividió el enfocado en el eje pedido; el vecino conservó su geometría y ambos sobrevivieron. Sin reenfocar. La 4.2 exige `runPTYWhileAttached` y comprueba los cuatro lugares.
- **4. Apertura — medio resuelto.** `TextChecker` cubre el archivo entero y los cortes entre bloques. La extensión es la del nombre publicado; 1.1 y 4.3 distinguen texto, visor y ELF. **Bajo residual — `tasks.md:131` (7.3):** la prueba manual aún espera botones para un script. Comprobar apertura directa con `text/plain` y usar un ELF para los botones.
- **5. Exclusión — medio resuelto.** El MODIFIED conserva los tres escenarios vigentes y añade la espera con botones. ADR-0031:40, decisión 4 y 4.3 mantienen publicación y `copyReceived` bajo el candado y dejan el escritorio tras `Close`, también si falla.
- **6. Fronteras — medio resuelto.** 3.1 registra `sys/desktop` y su uso por `commands`; 5.2 deja `HintsRegex` en `terminal`; 4.1 y 4.2 exigen una mutación por archivo en `targetPortRule`.
  - **Bajo nuevo — `design.md:31,50`, `internal/archtest/archtest_test.go:37` (1.1, 3.3, 4.3).** `sys/local` no puede importar `interaction` para usar `FreeName`. Pasar desde `commands` un generador de candidatos a `PublishFree` y devolver el nombre elegido; extender `receiveTemp` y su doble `fullTemp`.
- **7. Precedencia — medio resuelto.** El panel gana; solo se comparan repositorios si falla ese candidato. La spec y 4.1 cubren ambigüedad, ausencia, nombre literal antes del sufijo y cruce de `terminal_N` con `id=N` no plugin.
  - **Bajo residual — `tasks.md:119-121` (6.1), `internal/cli/testdata/integration-open/send-receive.txtar:15-29`.** El script usa una terminal falsa, sin cliente para observar `pane_cwd`. Ejecutar ese caso dentro de `runPTYWhileAttached` de 4.2, en una carpeta fuera de los repositorios con el archivo solo allí.
- **8. Atajos — bajo resuelto en el diseño.** Hints conserva `launch ` y añade la ruta tras `--`; 2.1 rechaza `-` inicial y 5.2 cubre el alfabeto del binario. **Bajo nuevo — `specs/interaccion/spec.md:160,170,177` (5.2):** los tres requisitos prometen los atajos incluso cuando el binario no cumple el alfabeto. Explicitar la excepción del ADR-0031:51.
- **9. Portapapeles — bajo resuelto.** 1.1 cubre 4096/4097 bytes; 4.4, un salto final, rechazo sin eco antes del catálogo, vacío e inaccesible; 4.3, `path.not_found` notificado; 5.1, la advertencia. **Bajo residual — `design.md:58` (4.3–4.4):** `DisplayPath` escapa controles, pero no el marcado de las notificaciones. Aplicar además `interaction.EscapeMarkup` al cuerpo (`internal/interaction/interaction.go:256-272`) y probar `&` y `<` con `notify-send` falso.

## Respuesta a la revisión del plan (ronda 1)
Todos aceptados (planificador, 2026-12-20):
1. **Alto, editor:** `view` ya no usa `action edit`. Usa `action new-pane` o `new-tab` con un comando fijo (`mise exec -- sh -c 'exec ${VISUAL:-${EDITOR:-nvim}} "+$1" "$2"'`), con la línea y la ruta como argumentos. El éxito se acredita con el id que devuelve zellij; sin él, `view.failed`. Están en la spec («Abrir una ruta en el workspace», escenario «Sin editor configurado», `view.failed`), en el ADR y en el diseño (3). La prueba con zellij real, imagen por defecto, archivo y línea reales pasó a la 4.2.
2. **Alto, nombre ocupado:** `ReceiveFile.PublishFree` reintenta sobre el mismo temporal (3.3, `hostfiles_test.go`). El control previo de `receive` sin `--downloads` no cambia, y con `--downloads` se resuelve primero la fuente (diseño, 4). La 4.3 comprueba el nombre final en `--json`, `--clipboard` y `--open`.
3. **Medio, lugar:** sin `focus-pane-id`, con `new-pane --direction` y `new-tab` con comando inicial; ningún lugar cierra ni reemplaza un panel (spec). La 4.2 usa `runPTYWhileAttached` (`open_integration_test.go`) con dos paneles, la geometría en los dos ejes, el id y el nombre de la pestaña y el panel original vivo. En remoto, con un cliente conectado (6.2). Si `--direction` no sigue al foco, se replantea (diseño, Riesgos).
4. **Medio, apertura:** `TextChecker` valida el archivo entero en flujo, y la firma se compara con el nombre publicado (diseño 1 y 4, ADR). Las pruebas siguen la decisión del usuario: un script y un HTML son `text`, y los botones se prueban con un ELF (1.1, 4.3). La 7.3 comprueba que `micro.desktop` muestra el archivo.
5. **Medio, exclusión:** MODIFIED «Workspace de send y receive», con la excepción de `receive --open` y un escenario; el límite durable está en el ADR («Traer al host»). Publicar y `copyReceived` siguen bajo la exclusión, y abrir o notificar va después de `Close`, también si falla (diseño, 4; 4.3).
6. **Medio, fronteras:** `sys/desktop` en `allowedInternalImports` y en las importaciones de `commands` (3.1, `archtest_test.go`). `HintsRegex` pasó a `internal/terminal` (5.2). `view.go` y `pointed.go` en `targetPortRule`, cada uno con su mutación. La carpeta de descargas la crea un adaptador de `sys/local` (3.3).
7. **Medio, precedencia:** la carpeta del panel gana, y la ambigüedad solo cuenta entre repositorios. Requisito nuevo «Ruta señalada que no se resuelve» y escenario «La carpeta del panel gana a los repositorios», en la spec y en el ADR. La 4.1 cruza `terminal_N` con `id` N que no es un plugin, y prueba con la carpeta del panel fuera de los repositorios.
8. **Bajo, atajos:** el programa termina en `--`; un atajo no puede empezar con `-` (spec de `catalogo`); los atajos de rutas solo se agregan si la ruta del binario cumple un alfabeto seguro, porque kitty expande variables en dos lecturas (ADR, diseño 7). La 5.2 prueba un binario con `$` y el argv partido como kitty.
9. **Bajo, portapapeles:** un salto final se quita y el texto rechazado no se repite; la 4.4 prueba el rechazo antes del catálogo con un catálogo roto, 4096/4097 bytes, vacío e inaccesible; la 4.3 prueba `path.not_found` notificado; las rutas en mensajes se escapan con `DisplayPath`; la ayuda de `--from-clipboard` advierte el riesgo (5.1). La garantía del ADR quedó acotada al despacho que controla yoby.

La política de apertura directa del texto la confirmó el usuario el 2026-12-20 («sí, así me sirve»). No está pendiente.

## Revisión del plan (ronda 1)

**Requiere correcciones · 2026-12-20.** Pasaron `mise exec -- openspec validate abrir-y-traer-rutas --strict` y `GOCACHE=${TMPDIR:-/tmp/opencode}/gocache go test ./...` sobre el código actual. Rutas del plan relativas a este cambio; ADR-0031 = `docs/adr/0031-abrir-y-traer-rutas-del-workspace.md`.

- **Alto — `design.md:37-42`, `experience/Dockerfile:153-162,194` · Abrir en el workspace (4.2, 6.1).** En la imagen fijada v3, sin perfil, con un cliente PTY y `docker exec` como yoby, `edit --floating --line-number 12` devolvió 0 sin ID, panel ni editor. No hay `EDITOR`/`VISUAL` ni editor en el PATH de zellij; mise se activa en la shell. Con `EDITOR` absoluto al iniciar la sesión sí abrió nvim con `+12`. Definir un editor de respaldo disponible para la sesión respetando el del perfil, contemplar sesiones ya vivas y no anunciar éxito sin apertura. Probar imagen por defecto, archivo y línea reales.
- **Alto — `design.md:45`, `internal/sys/local/hostfiles.go:138-179` · Descargar, nombre ocupado (4.3).** Ante `EEXIST`, `Publish` borra el temporal y cierra el descriptor del directorio; repetirlo no publica `out-1.png`. Además `internal/commands/receive.go:71-84` rechaza el nombre antes de conectarse. Conservar ese control sin flags; para descargas, resolver primero la fuente y reintentar el renombrado sin reemplazo sobre el mismo temporal antes de descartarlo. Probar colisiones y limpieza en `internal/sys/local/hostfiles_test.go` y el nombre final al copiar/abrir en `receive_test.go`.
- **Medio — `design.md:40-41,67`, `tasks.md:91-98` · Lugar de `view` (4.2, 6.1–6.2).** Con zellij 0.46.1 y editor disponible, `focus-pane-id` sobre el foco actual dio 2 («already focused»); `right` funcionó, `down` llegó a dividir el vecino y `new-tab` seguido del reemplazo dio `Tab not found`. `--tab-id` es incompatible con `--in-place`. Evitar el reenfoque redundante y validar una secuencia dirigida, sin cerrar un panel previo (p. ej., probar la pestaña con comando inicial). Incluir `internal/cli/open_integration_test.go:2047` (`runPTYWhileAttached`; el `.txtar` no tiene ese ayudante), cliente conectado también en remoto, dos paneles, geometría en ambos ejes, ID/nombre de pestaña y supervivencia del original.
- **Medio — `design.md:29`, `specs/interaccion/spec.md:104-126`, `tasks.md:19,106,111` · Apertura (1.1, 3.1, 4.3, 7.3).** Una cabecera no demuestra UTF-8 sin NUL hasta el final. Validar en flujo, probar NUL/UTF-8 inválido tardío y caracteres entre bloques; cotejar firma con el nombre **publicado**, incluso con destino renombrado. Según ADR-0031:39-42, HTML y script de texto van a `text/plain`, no a `none` ni a botones como piden las pruebas. Alinear según decisión del usuario; probar botones con ELF, nunca `xdg-open` para texto y verificar `viewer/text/none` en texto y JSON. En vivo comprobar que `micro.desktop` (`Terminal=true`) muestra el archivo: el éxito de `gtk-launch` solo acredita el lanzamiento.
- **Medio — `openspec/specs/interaccion/spec.md:25`, `design.md:46` · Workspace de send y receive (4.3).** Sigue vigente «hasta terminar» y la prueba exige el candado libre al abrir/notificar. Añadir el MODIFIED completo con esa excepción y registrar el límite durable en el ADR (§3.2). Mantener publicación y `copyReceived` bajo exclusión (`internal/commands/receive.go:90-117`); cerrar la sesión antes del escritorio también en errores.
- **Medio — `tasks.md:39,49,59,82`, `internal/archtest/archtest_test.go:18-48` · Fronteras (3.1, 4.1–4.2, 5.2).** El paquete `sys/desktop` y su importación por `commands` fallarán en `TestArchitecturalBoundaries`. Registrarlos; pasar `HintsRegex` desde comandos o ubicarlo en `terminal`, que no puede importar `interaction`. Incluir también `view.go` en `targetPortRule` (`internal/archtest/target_access_test.go:82-101`) y su mutación; crear descargas mediante adaptador del host.
- **Medio — `specs/interaccion/spec.md:49-61,68`, `tasks.md:49-56` · Rutas señaladas (1.1, 4.1, 6.1).** Con foco en `api`, el mismo archivo aparece por panel y por repo; con otro `README.md` en `web`, «primero» y «más de uno» no deciden si gana el panel. Fijar precedencia y deduplicación en ADR/spec; probar ambos casos y nombre literal frente a sufijo. `pane_cwd` sí siguió un `cd` real: probar fuera de los repos para que el respaldo no oculte fallos, cruzando `terminal_N` con `id=N` y `!is_plugin`, no solo `is_focused`.
- **Bajo — `design.md:60-62`, `specs/catalogo/spec.md:32` · Atajos (5.2, 7.3).** Kitty 0.51.1 (`kittens/hints/main.py:419-430`) añade el match como argumento salvo grupos nombrados. Terminar el programa fijo en `--` para que Cobra no lea opciones impresas; mantener el prefijo literal `launch `. `kittyQuote` solo cubre una capa: ambos análisis de `to_cmdline` expanden variables (comprobado con `$USER`). Proteger el binario en cada capa y verificar argv real con espacios, comillas y `$`. El alfabeto evita separar acciones, pero rechazar también el prefijo `--` que kitty lee como opción de `map`.
- **Bajo — `specs/interaccion/spec.md:79-90,163-168`, `tasks.md:59-67,78` · Portapapeles y notificación.** Falta probar `path.not_found` notificado y rechazo **antes del catálogo**. Usar catálogo roto, portapapeles falso y `notify-send` falso: texto plano válido, vacío, inaccesible, 4096/4097 bytes, salto final y sin eco del texto rechazado. Escapar rutas en mensajes (`internal/interaction/interaction.go:256-271`); `Notify` solo protege barras. La forma acepta también secretos con `/` o extensión (ADR-0031:55); documentarlo en la ayuda.

**Alcance.** Los dos MODIFIED conservan los escenarios vigentes, incluido el corte de `receive` sin flags. Distinguir `receive.invalid_file` ordinario de `path.not_found` señalado (`specs/interaccion/spec.md:4,49`). El script fijo y las rutas por argv encajan con `internal/commands/transfer.go:189-203`; mantenerlos también en remoto. La división es viable con los ajustes anteriores; adelantar la prueba PTY a 4.2. La lista cerrada excluye formatos no ejecutables y `xdg-open` elige la aplicación: acotar la garantía de ADR-0031:51 al despacho que controla yoby. La preferencia no bloquea la revisión técnica. Quedan para 7.3 los gestos en kitty y el escritorio real.

## Hallazgos
- zellij 0.46.1 (el de la imagen): `action list-panes -a -j` da `pane_cwd`, y `action new-pane` y `new-tab` aceptan un comando inicial y devuelven el id. `action edit` no sirve sin un `EDITOR` en el servidor de zellij, que la imagen no define (lo comprobó el revisor). → ADR-0031
- kitty 0.51: `kitten hints` admite `--type regex|path|linenum|hyperlink`, `--program launch …` y `--multiple`. Lo dice el manual instalado; falta ver en vivo cómo pasa la ruta (tarea 7.3). → pendiente
- En el host del usuario, `xdg-mime query filetype` decide por el contenido (un `.sh` con texto da `text/plain`, y un `.txt` con shebang da `text/x-shellscript`), y `xdg-open` es un envoltorio propio en `~/.local/bin`. Por eso el ADR decide el tipo por firma y extensión. → ADR-0031
- zellij no arranca dentro del sandbox: no puede crear su socket. Una prueba con zellij real va fuera del sandbox, con un `ZELLIJ_SOCKET_DIR` propio y plazos. → pendiente (entorno de la sesión)

## Decisiones menores
- **Decidido por el usuario (2026-12-20):**
  - todo en un solo cambio, en `main`, antes del cambio `puertos`;
  - solo kitty, sin ghostty, y sin lanes;
  - un atajo por acción, y con `shift` la ruta sale del portapapeles;
  - flotante por defecto, configurable, con atajos extra de lugar que también se pueden cambiar;
  - descargas en `~/Descargas/yoby/<ws>`;
  - la ruta relativa se busca primero en la carpeta del panel y después en los repositorios;
  - no hay acción «solo descargar»;
  - la configuración va en `local.toml`, con el comando `workspace settings` para el panel;
  - el comando se llama `yoby view`.
- **Abrir en el host con una lista cerrada:** el usuario pidió abrir «todo salvo ejecutables», con un botón para abrirlo como texto. El plan lo cumple con una lista de tipos seguros (imagen, PDF, audio, video y texto como texto), y todo lo demás lleva los botones «Abrir como texto» y «Mostrar carpeta». Un denylist dependería de cómo cada escritorio decide el tipo (ver Hallazgos). Un script, un `.desktop` o un HTML son texto, así que se abren directo con la aplicación de `text/plain`: es lo mismo que pulsar «Abrir como texto», sin el paso de la notificación. El usuario lo confirmó el 2026-12-20. Si el usuario quiere más tipos con visor, se agregan firmas.
- **`--open` y la notificación corren sin la exclusión:** la notificación espera al usuario.
- **Forma de ruta del portapapeles:** se exige una `/` o una extensión, para que una palabra suelta (una contraseña) no salga del host.
- **ADR-0031:** el número 0030 ya lo usa el cambio `puertos`, que está sin rastrear.

## Descartado
- Clics sobre links OSC 8 o rutas, y un canal del contenedor hacia el host — ver ADR-0031, Opciones.
- Partir el cambio en dos (el portapapeles después): el usuario lo pidió todo junto.
