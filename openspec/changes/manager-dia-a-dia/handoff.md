# Handoff: manager-dia-a-dia

## Estado
- **Tarea:** revisión aprobada (ronda 3, confirmación). Specs sincronizadas con `openspec/specs/` (crea `manager`, y agrega y modifica en `interfaz-de-comandos` y `workspaces`) y todo commiteado en `main`, ambas cosas a pedido del usuario. Falta archivar, con su autorización, y que el usuario valide el mouse en vivo.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-23

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** Claude Code/Opus 5.5
- **Revisor:** OpenCode/GPT-6.3 Astra (rondas 1 a 3)

## Próximo paso
Usuario: validar en kitty el mouse (clic, doble clic, rueda en la lista y en la vista previa, clics en menú, filtro y barra, shift y arrastrar) y los textos de salir; autorizar el archivado. Las specs ya están sincronizadas: al archivar, no volver a aplicarlas.

## Revisión, ronda 3 (confirmación)
**OpenCode/GPT-6.3 Astra:revisor, 2026-12-23. Veredicto: listo para archivar.** Confirmados los cinco puntos. Revisé `git diff`, `git status` y los archivos nuevos pertinentes en `main`. Pasaron `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida, `go test ./internal/tui` y `mise exec -- openspec validate manager-dia-a-dia --strict`.

Comprobé las regresiones con `go test -overlay` fuera del árbol, retirando cada arreglo por separado:

- **Configuración** (`internal/tui/model.go:635-644`): con `acme`, al abrir y apagar `api`, `config.local_invalid` oculta `nomina` y remite a `yoby catalog validate`. Sin el prefijo `config.`, fallan ambos casos «configuración local» de `TestCatalogErrorWhileFiltered`.
- **Menú** (`internal/tui/data.go:217-235`): al desaparecer `api`, el menú queda sin acción; varios `enter` no abren nada. Tras elegir con `↓`, `enter` abre `web`. `TestMenuOfVanishedWorkspace` falla si se cierra el menú o se conserva la acción: abre `web` sin elegirlo.
- **Último workspace** (`internal/tui/data.go:228-230`): sin filas se cierra el menú. Sin esa rama falla `TestMenuOfLastWorkspace`.
- **Vista previa** (`internal/tui/view.go:669-691`, `keys.go:166-169`, `mouse.go:41-50`, `model.go:230-235`): a 80×24, con el diagnóstico de `git.CloneWithEnv` (Git real y SSH simulado), un `avpág` muestra «and the repository exists», la nota sobre `~/.ssh/config` y el reintento sin cambiar `api`. Probé también `repág` y la rueda en ambos sentidos. Coincide con «Vista previa / Un error que no entra» de la spec delta. `TestLongErrorScrolls` falla al quitar el desplazamiento, `avpág`, la rueda hacia abajo o el reinicio al cambiar de workspace.
- **Filtro vacío** (`internal/tui/review2_test.go:76-89`): el clic en `key/enter` de la última fila quita el filtro. Al devolver solo esa barra a «f labels q salir», falla `TestEmptyFilterKeys`.

**Bajo de cobertura, no bloquea** (`internal/tui/review2_test.go:256-284`): `TestLongErrorScrolls` solo baja y cambia de workspace. Sigue pasando al quitar por separado `repág` o la rueda hacia arriba; ambos funcionan en la comprobación dirigida.

## Revisión, ronda 3
**OpenCode/GPT-6.3 Astra:revisor, 2026-12-23.** En `main`, revisé `git status`, `git diff` y los archivos nuevos de la ronda. Pasaron `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida, `go test ./internal/tui ./internal/commands` y `mise exec -- openspec validate manager-dia-a-dia --strict`.

**Cobertura.** Retiré cada arreglo por separado con `go test -overlay` fuera del árbol. Los tests detectaron las regresiones originales, con los límites de cobertura indicados abajo. Las dos guardas del filtro vacío se retiraron juntas: volvió el `panic` con índice `-1`.

- **Alto — `internal/tui/model.go:628-633`, `internal/tui/view.go:769-794`, `internal/commands/open.go:173-178`, `internal/commands/transfer_session.go:110-115`.** Con `acme` activa, la label repetida de `secreto` (`globex`, sin workspaces) ya se oculta al abrir y apagar. Sigue abierta la parte de configuración del mismo hallazgo: después de cargar la lista, crear `nomina` en `secreto` y poner `open_in = "x"` en `[interaction.workspaces.nomina]` de `local.toml`. Al abrir o apagar `api`, vi `interaction.workspaces.nomina.open_in` a 120×36 con ambos comandos reales en un catálogo aislado. `config.local_invalid` es `CategoryGeneral` y el nombre nuevo no está en memoria. Ocultar también ese detalle con filtro y remitir a `yoby catalog validate`; cubrir ambas acciones en `internal/tui/review2_test.go:19-43`.
- **Medio — `internal/tui/data.go:217-244`, `internal/tui/keys.go:153-176`, `internal/tui/review2_test.go:97-113`.** Con «abrir api» elegido, borrar `api` fuera y refrescar. Se cierra el menú y aparece «api ya no está», pero el `enter` destinado a esa acción cae en la lista y abre `web` sin elegirlo. Reproducido añadiendo la pulsación que falta al test. Mantener el menú sin acción elegida hasta otro gesto de selección y comprobar que ese `enter` no abre nada.
- **Medio — `internal/tui/view.go:77-82,106,634-635,669`, `internal/tui/review2_test.go:173-182`.** No acepto dejar el error sin forma de recorrerlo. La URL del test ya se lee entera. Probé además el diagnóstico de `git.CloneWithEnv` con Git real y SSH simulado que deniega la llave de `git@git.example.org:organizacion/producto/subproyecto/backend.git`. A 80×24 termina en «correct access rights»; desaparecen «and the repository exists» y la nota de yoby sobre `~/.ssh/config`. A 120×36 sí se leen. `ansi.Wrap` resuelve el ancho, pero `box` descarta el exceso de filas. La spec del manager, línea 43, exige el error completo. Dar acceso al final a 80×24 y probarlo; no hace falta adelantar toda la ficha.
- **Bajo — `internal/tui/data.go:222-230`, `internal/tui/keys.go:116-131`.** Si `api` era el último workspace, `fixSelection` vuelve sin cambiar el ID. El menú queda sobre el catálogo vacío y `esc` no lo cierra. Cerrar el menú al quedar sin filas y probar esa variante.
- **Bajo — `internal/tui/review2_test.go:67-79`, `internal/tui/view.go:372-375`.** Con cero labels el arreglo funciona, incluso con rueda y clic en «quitar filtro». Al devolver solo esa barra a `f labels q salir`, el test sigue pasando: encuentra `⏎` en el cuerpo y aplica por teclado. Comprobar la barra o hacer clic en `key/enter`. Con otras labels, `TestForgottenFilterWithOtherLabels` sí detecta la pérdida de «aplicar».

**Última apertura:** acepto restaurar sin candado (`internal/commands/host_state.go:77-84`). El subtest pierde la marca sin la comparación. También pasaron dos `openAt --here` sucesivos con fallo tardío del primero y el fallo inicial con y sin marca previa. Una escritura justo entre la comprobación y la restauración requiere la coincidencia excluida por §3.8.

**Resto verificado.** Aplicar `acme` limpia `/infra`; la siguiente búsqueda sobrescribe la selección de retorno. El doble clic en `w20` abre `w20`; sin `listTop`, el segundo elige `w11`. Verifiqué la fila y su zona al recorrer ambos grupos, redimensionar, buscar y reordenar. Pasaron los cuatro bajos de la ronda 2: fallo previo de `laptop`, respuesta vieja, rueda entre clics y ambas flechas. Tras un apagado fallido, `r` y `t`, probé ambos órdenes de respuesta: la vieja no libera la consulta nueva ni pisa `stopped`, y el siguiente `r` vuelve a actualizar.

**Veredicto: no está listo para archivar.** Bloquean el nombre de otro cliente en el error de configuración, la apertura de `web` y el diagnóstico incompleto a 80×24. Los bajos no bloquean.

## Revisión, ronda 2
**OpenCode/GPT-6.3 Astra:revisor, 2026-12-23.** Revisé `git diff` y los archivos nuevos de `git status -buall` en `main`. Pasaron `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida, `go test ./...`, `go test -race ./internal/tui`, `git diff --check` y `mise exec -- openspec validate manager-dia-a-dia --strict`. `internal/archtest` y `go list` confirman las fronteras: `os/exec` en producción solo en `internal/sys/*` y la TUI solo depende de `internal/commands` dentro del módulo.

**Ronda 1 y cobertura.** Comprobé con mutaciones individuales por `go test -overlay` fuera del árbol que las regresiones de los dos altos, los diez medios y los cuatro bajos corregidos fallan al retirar la protección correspondiente. Los casos originales pasan. Siguen abiertos los bordes de privacidad, desaparición del elegido, filtro vacío, diagnóstico largo, última apertura y consulta vieja que detallo abajo. Acepto diferir el bajo de cobertura: `TestQuitCancelsOpens` comprueba que se espera la cancelación, `Launch` usa `Setsid` y libera el proceso (`internal/sys/terminal/terminal.go:38-53`), y `open` gestiona el candado. Los dobles de TUI no demuestran la supervivencia de una ventana ni una reapertura real; no doy esos dos recorridos por verificados de punta a punta.

**Mouse y pruebas inestables.** A 80×24 y 120×36 probé también coordenadas tomadas del texto renderizado: la rueda mueve menú y filtro, el clic marca la label, «apagar» pregunta y el clic exterior cancela sin actuar en la fila de fondo. `TestMouseStopAsks` cubre la confirmación por la barra. No validé kitty en vivo. `TestCtrlCJustAfterCeding` falló al quitar por separado la gracia y el manejo de cada orden de señal y resultado; la prueba con pseudo-terminal también pasó en `-race`. `barrierApplier` mantiene ambas referencias hasta el lanzamiento y esperar `agent.order` exige que los servidores hayan registrado las dos publicaciones. Los dos tests de agentes conservan las comprobaciones de uso y limpieza; no encontré otro bloqueo en estos tres arreglos.

**Comprobación adicional.** Los dos clics en la misma celda de «apagar api» dejan la confirmación abierta sin ejecutar `Stop`. En ayuda y en la pregunta de salida, el clic exterior también equivale a `esc`. Los fallos de la lista larga y del filtro se reprodujeron con el mismo modelo que usan los tests de mouse. En el caso de privacidad verifiqué además el mensaje que devuelve `openAt` al cargar el TOML inválido.

**Casos adicionales reproducidos con `go test -overlay` fuera del árbol:**

- **Alto — `internal/tui/view.go:732-751`, `internal/commands/open.go:169-172`.** Con `acme` activa, un proyecto `secreto` de `globex` sin workspaces queda inválido después de cargar la lista (label repetida). Al abrir `api` de `acme`, la vista previa muestra `projects/secreto/project.toml` y `globex`. `private` solo inspecciona nombres derivados de `entries`; `hideDetails` solo protege la carga inicial. Con filtro, ocultar siempre el detalle de errores globales de catálogo/configuración también al abrir y apagar; remitir a `yoby catalog validate`. Incluir labels y proyectos sin workspace en la protección de otros diagnósticos.
- **Medio — `internal/tui/model.go:670-677`, `internal/tui/view.go:573-583`.** `/infra`, `↓`, `f`, elegir solo `acme` y aplicar: queda `⌕ infra` del cliente anterior en el título y la lista vacía. Al cambiar de filtro, limpiar la búsqueda anterior y su selección de retorno. Es texto escrito antes del cambio, no una consulta nueva del usuario bajo `acme`.
- **Medio — `internal/tui/keys.go:313-326`, `internal/tui/view.go:369-386`.** Filtro recordado sin labels en el catálogo: `f`, rueda abajo o `↓`, `espacio` provoca `panic: index out of range [-1]`. Además, siempre que desaparecen todas las labels recordadas, incluso si quedan otras para elegir, la barra del filtro sigue en `f labels q salir`: se puede marcar `acme` con el mouse pero no aplicar. Con cero labels ignorar movimiento y marcado, comprobar ambos límites y dar prioridad al modo filtro en la barra (`enter` aplica o quita, `esc` descarta).
- **Medio — `internal/tui/model.go:452-461`, `internal/tui/data.go:214-232`, `internal/tui/keys.go:82-88`.** Con «abrir api» elegido en el menú, borrar `api` externamente y refrescar: `act:open` pasa a «abrir web» y `enter` abre `web` sin elegirlo. Al desaparecer el workspace, invalidar la selección del menú hasta otro gesto explícito. `TestMenuFreezesSelection` y `TestChangesOutsideTheCatalog` cubren cada mitad por separado.
- **Medio — `internal/tui/view.go:501-511`, `internal/tui/mouse.go:81-98`.** A 80×24 con `w00` a `w29` apagados, `G` y dos clics en la misma celda de `w20` (fila 12 desde cero): el primero desplaza la lista, el segundo elige `w11`, no abre nada. Conservar el inicio del tramo visible mientras el elegido quepa, sin perder la comprobación del ID. `TestMouseSelectAndOpen` recalcula la posición y usa una lista corta.
- **Medio — `internal/tui/view.go:77-82,104,612-614,654-657`.** El mensaje de 220 letras de la ronda 1 ya cabe, pero a 80×24 una URL de clonado como `https://git.example.org/organizacion/producto/subproyecto/backend.git` queda en `…` y se pierde `backend.git` aun con espacio vertical. `Wordwrap` no divide palabras largas; `box` sigue descartando filas. Partir también por celdas y permitir recorrer el detalle cuando no quepa.
- **Medio — `internal/commands/open.go:683-684,695,705-709`.** Un `open api-fix --here` libera el candado, otra apertura de `api-fix` termina bien y, mucho después, se corta la primera sesión. `restoreOpened` borra la marca de la segunda o repone otra anterior. Reproducido con dos `openAt` y un fallo de `attach` posterior, sin requerir coincidencia temporal (§3.8). Guardar la hora escrita por el primer `open` y restaurar solo si sigue siendo la suya, bajo la exclusión existente. Mantener el caso de fallo inicial sin apertura posterior.
- **Bajo — `internal/tui/model.go:405-416,574-576`.** Si `laptop` ya tenía `target.ssh_failed`, se lanza `r`, luego `api` abre bien y llega el fallo viejo, vuelve «laptop no responde» con `t`: el retorno temprano conserva `st.err` anterior. Limpiar el diagnóstico anterior al comprobar que el target respondió; probar también con un fallo previo.
- **Bajo — `internal/tui/model.go:400-405,628-649`.** Tras fallar el apagado por SSH, `r` inicia una consulta lenta y `t` permite otra al mismo target. Si la segunda informa `stopped` y luego llega `running` de la primera, se vuelve a mostrar `running` hasta el próximo refresco. Reproducido entregando al modelo ambas respuestas en ese orden. Respetar `st.querying` también al reconectar tras apagar, o ignorar la respuesta cuyo `seq` ya no coincide con `st.started`.
- **Bajo — `internal/tui/mouse.go:36-47,53-87`.** Clic en `web`, rueda abajo y otro clic en `web` dentro de 500 ms abre la ventana. Invalidar el primer clic al intercalar rueda, teclado u otro clic que no sea de esa fila.
- **Bajo — `internal/tui/view.go:377-386,448-450`, `internal/tui/mouse.go:103-115`.** La barra dibuja `↑↓` y registra una sola zona que `pressOf` ignora. Un clic en `↓` del filtro no mueve la selección. Dar a cada flecha su zona y enviar `KeyUp` o `KeyDown`.

**Veredicto: no está listo para archivar.** Bloquean la exposición de datos de otro cliente en los errores y los seis medios: búsqueda heredada, filtro vacío, acción reasignada, doble clic con desplazamiento, diagnóstico truncado y pérdida de una apertura posterior. Los bajos no bloquean.

## Respuesta a la ronda 3
- **Después de la confirmación:** el bajo de cobertura quedó cubierto. `TestLongErrorScrolls` vuelve arriba con `repág` y con la rueda, y falla sin cualquiera de los dos (mutación con `-overlay`).
Claude Code/Opus 5.5:implementador, 2026-12-23. Cada test falla sin su arreglo: lo comprobé con siete mutaciones con `go test -overlay`. La barra del filtro vacío la comprobé quitando las dos barras del filtro, con lo que vuelve «f labels q salir», como describió el revisor.

- **Alto, configuración local:** un fallo con código `config.*` (por ejemplo `config.local_invalid`) se trata como uno del catálogo: con un filtro puesto no muestra su detalle y remite a `yoby catalog validate`. `TestCatalogErrorWhileFiltered`, con el caso «configuración local» (`interaction.workspaces.nomina.open_in`, un workspace que el manager no conoce). Ahora cada caso se prueba al abrir y al apagar.
- **Medio, menú de lo que desapareció:** el menú ya no se cierra. Queda abierto sin acción elegida, con el aviso «api ya no está», y el `enter` que iba a abrir `api` no hace nada hasta que el usuario elija otra con las flechas, escribiendo o con un clic. `TestMenuOfVanishedWorkspace`, ahora con ese `enter`.
- **Medio, error que no entra:** la vista previa se recorre. Si no entra, su última fila dice «↓ N más: avpág»; `avpág`/`repág` y la rueda sobre ella la mueven, y al llegar al final dice «↑ repág vuelve arriba». Elegir otro workspace la vuelve arriba, y recorrida no se dibuja el ícono. La ayuda lo dice, y la spec delta lo agrega al requisito «Vista previa», con el escenario «Un error que no entra». `TestLongErrorScrolls`: el error del revisor (Git, «correct access rights … repository exists» y la nota de yoby) a 80×24, con `avpág` y con la rueda.
- **Bajo, menú del último workspace:** si ya no queda ninguna fila, el menú se cierra. `TestMenuOfLastWorkspace`.
- **Bajo, barra del filtro vacío:** el test hace clic en `⏎` de la barra en vez de pulsarlo. `TestEmptyFilterKeys`.

**Verificación:** `gofmt` no lista nada; `CGO_ENABLED=0 go build ./...` y `go vet ./...`: bien. `go test ./... -count=1` fuera del sandbox: dos vueltas, los 27 paquetes en verde. `go test ./internal/tui -race -count=2`: en verde. `openspec validate manager-dia-a-dia --strict`: válido.

## Respuesta a la ronda 2
Claude Code/Opus 5.5:implementador, 2026-12-23. Tests en `internal/tui/review2_test.go`, salvo el de `open`. Cada uno falla sin su arreglo: lo comprobé con 13 mutaciones con `go test -overlay`, y la del filtro vacío deshaciendo sus dos guardas juntas, que da el `panic` del revisor.

**Alto**
- Errores del catálogo con un filtro puesto: un fallo de categoría `catalog_invalid`, al abrir o al apagar, nunca muestra su detalle y remite a `yoby catalog validate`. Además, `private` busca también los proyectos fuera del filtro (con o sin workspaces) y las labels que no están en él. `TestCatalogErrorWhileFiltered`: catálogo inválido, proyecto sin workspaces y label de otro cliente.

**Medios**
- Aplicar un filtro quita la búsqueda escrita antes. `TestFilterClearsSearch`.
- Filtro sin labels: moverse y marcar no se salen de la lista (las dos guardas). Con el filtro abierto, la barra dice sus teclas aunque las labels recordadas hayan desaparecido: «⏎ quitar filtro» sin labels, y «aplicar» si quedan otras. `TestEmptyFilterKeys`, `TestForgottenFilterWithOtherLabels`.
- Menú de un workspace que desaparece: el menú se cierra con el aviso «api ya no está», y `⏎` no actúa sobre otro. `TestMenuOfVanishedWorkspace`.
- Doble clic en una lista larga: la lista conserva el tramo a la vista mientras lo elegido entre en él (`listTop`), así que el primer clic no mueve la fila. `TestDoubleClickInLongList` (30 workspaces a 80×24).
- Palabras largas en la vista previa: `wrap` usa `ansi.Wrap`, que también parte dentro de una palabra, y un URL de clonado ya no se pierde en «…». `TestLongWordInPreview`. No agregué desplazamiento de la vista previa. El estado ya va primero (ronda 1) y con el corte por celdas el diagnóstico entra a 80×24; desplazarla exigiría darle foco, que es de la entrega de la ficha.
- `open --here` que se corta después de otra apertura: `restoreOpened` solo restaura si la última apertura anotada sigue siendo la que anotó este `open` (`recordOpenedAt` devuelve la hora). Lo hace sin candado: la carrera que queda exige dos comandos en el mismo instante y se descarta por §3.8. Subtest «--here que se corta después de otra apertura» de `TestOpenRecordsLastOpened`.

**Bajos**
- Fallo viejo del target y apertura que salió bien entretanto: se limpia el diagnóstico de antes. `TestOldTargetErrorClearedByFreshOpen`.
- La respuesta de una consulta vieja, llegada después de una más nueva al mismo target, se descarta (`msg.seq < st.started`). `TestOlderQueryAfterNewer`.
- La rueda, una tecla o un clic fuera de las filas separan dos clics. `TestWheelBreaksDoubleClick`.
- Cada flecha de `↑↓` en la barra tiene su zona y manda su tecla. `TestFooterArrows`.

**Verificación:** `gofmt` no lista nada; `CGO_ENABLED=0 go build ./...` y `go vet ./...`: bien. `go test ./... -count=1` fuera del sandbox: dos vueltas, los 27 paquetes en verde. `go test ./internal/tui -race -count=2`: en verde. `openspec validate manager-dia-a-dia --strict`: válido.

## Validación en vivo (5.2)
- Paso 1, en kitty, con el catálogo del usuario (captura del 2026-12-23): la lista sale en los dos grupos y los íconos se ven como imagen, grandes y chicos. Lo que se vio mal y se corrigió:
  - Las barras perdían el fondo del nombre de yoby y de las teclas: `paint` pisaba el fondo propio de cada trozo. Test: `TestBarsKeepTheirBackgrounds`.
  - En una terminal ancha las columnas de la lista se separaban de más. Ahora tienen tope. Test: `TestColumnsStayTogether`.
  - «consultando …» aparecía en cada refresco de 20 s. Ahora solo antes de la primera respuesta. Test: `TestRefreshIsQuiet`.
- El usuario dijo que no se parece mucho a lo hablado. Se le listó qué del prototipo queda para otras entregas y qué podía estar ya, y pidió agregarlo: tarea 4.8 (modo `DÍA` y los demás modos abajo, «f labels» en la lista, cabecera con el nombre en el color del proyecto y el glifo del estado, «ajustes» con identidad y último uso, `⏎ abrir ventana`, ayuda con `?`). La ayuda es un requisito nuevo en la spec delta del manager («Ayuda»). Estados más cortos para que entren a 80 columnas: «sin respuesta», «contenedor ajeno».
- Paso 2, captura del usuario en kitty después de la 4.8 (2026-12-23): se ven el modo `DÍA`, las teclas en cajitas, «f labels», la cabecera con el nombre en el color del proyecto y «ajustes». `mig` y `mig-remoto` figuran abiertos «hace 2 min» y el aviso de experiencia de `mig-remoto` sale en la vista previa. Abrir desde el manager quedó confirmado en el paso 4 (`⏎` desde la búsqueda).
- Ícono de la ventana del workspace: el usuario lo echó en falta en su waybar, donde sale una «D». Decidió hacerlo en un cambio aparte, después de cerrar este. Enfoque, el de yobydev: un `.desktop` oculto por workspace, con `StartupWMClass=dev.yoby.ws-<workspace>` e `Icon=` el SVG del proyecto. Al cerrar este cambio, anotarlo en el ROADMAP.
- Llave con passphrase: **no validado en vivo**, el usuario no tiene ningún perfil con passphrase. Lo cubren `TestOpenWithoutUsableKeys` (llave real con passphrase y la marca «sin preguntas») y los tests de `internal/tui/terminal_test.go` (pregunta en la pseudo-terminal, respuesta y `Ctrl+C`).
- Paso 3, filtro por labels (2026-12-23): el usuario confirmó que funciona y que se recuerda al volver a abrir el manager.
- Paso 4, buscar (2026-12-23): el usuario confirmó que reduce la lista, que `esc` vuelve a lo elegido antes (`yoby`) y que `⏎` abre. Le resultó confuso que mientras busca no valgan los atajos. Eligió la forma mixta: mientras escribe, `⏎` abre el primero que coincide; `↑↓` deja de escribir con la lista reducida y vuelven todas las teclas; con la búsqueda puesta, `esc` la quita y `/` sigue escribiendo. Lo buscado va en el título de la lista, como en el prototipo, con la lupa `⌕` (pedida por el usuario; está en DejaVu Sans Mono, Adwaita Mono y sus Nerd Font), y la esquina dice «N de M» con la búsqueda puesta. La barra de abajo dice `BUSCAR` mientras la búsqueda esté puesta, también después de `↑↓`, y vuelve a `DÍA` con `esc` (pedido por el usuario). El usuario confirmó en vivo que la forma mixta se comporta como se describió. Spec delta de «Buscar» actualizada (escenario «Buscar y actuar»). Test: `TestSearchThenAct`.
- Paso 5, apagar (2026-12-23): el usuario confirmó que apagó un workspace desde el manager. No detalló el aviso de `x` sola ni la pregunta de confirmación.
- Paso 6, cambio de afuera (2026-12-23): el usuario apagó el contenedor de `yoby` con `docker stop`, pulsó `r` y el manager lo mostró apagado. Servidor que no responde (red cortada): el usuario confirmó que a los ~20 s `mig-remoto` apareció con `?` rojo.
- Paso 7, dentro de zellij (2026-12-23): el usuario dice que los íconos «no se ven o no se ven bien». Causa, comprobada con un programa mínimo en una sesión de zellij 0.46.1 aislada: zellij responde a la consulta de imágenes de kitty, y Bubble Tea 2.4.1 elige kitty (solo reconoce tmux y screen como multiplexores), pero zellij no las dibuja. Arreglo: con `ZELLIJ` puesto, `runModel` fija `tea.WithImageProtocol(HalfBlocks)`: el grande va en bloques y el chico como cuadro, como pide la spec donde la terminal no admite imágenes. Test: `TestIconsInsideZellij` (pseudo-terminal que responde como kitty, con `ZELLIJ=0`; falla sin el arreglo). El usuario lo vio en vivo en zellij: ícono grande en bloques, cuadros de color en la lista, sin restos.
- Borde derecho: en la captura de zellij la vista previa cierra bien a la derecha; lo de las capturas anteriores era la captura, no la pantalla.
- Paso 8, salir con una apertura en curso (2026-12-23): el usuario confirmó que `q` muestra la pregunta con las tres opciones. Pulsó `c` esperando quedarse y el manager salió: es lo especificado (`c` cancela la apertura y sale), pero «c cancelar» se leía como cancelar la salida. Renombradas: «e esperar y salir», «c cancelar y salir», «esc no salir», y el texto dice «Para salir, esperar a que termine o cancelarla. esc vuelve sin salir.». Sin cambio de spec. Falta que el usuario lo vea.
- Paso 9, ghostty (2026-12-23): el usuario confirmó que se ve bien. No confirmó aparte los textos nuevos del diálogo de salir.
- No hay herramienta de captura de Wayland en el host (`grim` y similares): el agente no puede capturar kitty por su cuenta.

## Verificación (5.1, 2026-12-23; repetida después de la 4.8, todo en verde)
- `CGO_ENABLED=0 go build ./...`: bien.
- `go vet ./...`: bien.
- `gofmt -l` sobre los archivos rastreados y nuevos: ninguno.
- `go test ./...`, fuera del sandbox (los tests con agentes usan sockets Unix): todos los paquetes `ok`.
- `go test ./internal/tui -race -count=5`: bien.
- `mise exec -- openspec validate manager-dia-a-dia --strict`: válido.
- `go mod tidy` aplicado: agregó a `go.sum` hashes de los tests de las dependencias.

## Verificación final (2026-12-23, después de la validación en vivo)
- `gofmt` sobre los archivos rastreados y nuevos: no lista nada. `CGO_ENABLED=0 go build ./...` y `go vet ./...`: bien.
- `go test ./... -count=1`, fuera del sandbox (sockets Unix): los 27 paquetes en verde. `go test ./internal/tui -race -count=2`: en verde.
- `TestIconsInsideZellij` falla sin el arreglo (mutación con `-overlay`).
- `openspec validate manager-dia-a-dia --strict`: válido.

## Verificación de la ronda 1 (2026-12-23)
- `gofmt` no lista nada; `CGO_ENABLED=0 go build ./...` y `go vet ./...`: bien.
- `go test ./... -count=1`, fuera del sandbox: tres vueltas seguidas, los 27 paquetes en verde.
- `go test ./internal/tui -race`: en verde (los de pseudo-terminal, cuatro vueltas).
- `openspec validate manager-dia-a-dia --strict`: válido.

## Respuesta a la ronda 1
Claude Code/Opus 5.5:implementador, 2026-12-23. Cada arreglo tiene un test que falla sin él (comprobado deshaciéndolo con `go test -overlay`, uno por uno).

**Altos**
- Passphrase de lo que el filtro oculta: `opened` solo cede la terminal si el workspace sigue en el filtro; si no, queda el fallo, oculto. `TestHiddenPassphraseDoesNotCede`.
- Detalle que nombra lo oculto: con un filtro recordado, un catálogo que no se lee no muestra su detalle (`hideDetails`). Y un error, aviso o fallo de target que nombra, como palabra entera, un workspace, proyecto o target fuera del filtro se reemplaza por su código y el comando del CLI que lo muestra (`private` en `view.go`). `TestCatalogProblemWithRememberedFilter`, `TestFailureNamingHiddenTarget`.

**Medios**
- `t` después de un apagado fallido conecta con el target, nunca abre. `TestTerminalAfterStopFailure`.
- Abrir el menú fija lo elegido. Lo que el target ya no devuelve (borrado fuera) sale de la lista, solo si respondió entero, con el mismo filtro y sin acción en curso; lo creado fuera, entra. `TestMenuFreezesSelection`, `TestChangesOutsideTheCatalog`.
- En el menú, una acción coincide por lo que hace, sin el nombre del elegido: escribirlo lleva a «ir a». `TestMenuNameOfSelectedDoesNotOpen`.
- Una acción cancelada cuenta como cancelada aunque el error no lo diga: el mensaje lleva `canceled`, leído del contexto antes de soltarlo. `TestCancelledWithProcessError`.
- Esperar y salir no descarta la passphrase (la condición es el contexto, no `quitting`). `TestWaitingQuitStillAsksPassphrase`.
- `open --here` que no conecta devuelve la última apertura a la de antes (`restoreOpened`). Subtest «--here que no conecta» de `TestOpenRecordsLastOpened`.
- La última apertura en el manager es la hora de lanzarla, marcada como estimada; la que anotó yoby la reemplaza aunque sea anterior, si la consulta empezó después. `TestLastOpenedIsLaunchTime`.
- Error largo a 80×24: el estado (avance, error, avisos, target) va antes de repositorios y ajustes. `TestPreviewShowsTheWholeError`.
- Filtro recordado sin labels en el catálogo: `f` abre el filtro, que dice «El catálogo ya no tiene labels» y `⏎` lo quita. `TestFilterWithoutLabels`.
- Menú y filtro se desplazan para que lo elegido quede a la vista, con «↑ N más» y «↓ N más». `TestOverlaysScroll`.

**Bajos**
- Consulta vieja que falla después de una apertura que salió bien: no se anuncia. `TestOldQueryFailureAfterOpen`.
- Ocultar el nombre de la máquina conserva `target.unreachable` en `target_errors`. En `TestWorkspaceListByLabelWarning`.
- `manager.json` con una label vacía o `null` se lee como vacío. En `TestHostStateDamagedAndUnwritable`.
- Con la terminal chica, la pregunta de salir se ve en el aviso y responde a `e`, `c` y `esc`. `TestQuitWhileTooSmall`.
- Cobertura de «cerrar el manager no cierra ventanas» y «reabrir tras cancelar»: no se agregó. Los dobles no pueden probarlo; lo cubren los tests de `yoby open` (candado y ventana independiente), y se validó en vivo que `q` con una apertura en curso funciona.

**Tests inestables, encontrados al correr la suite completa varias veces:**
- `TestTwoOpensInOneProcess` (`open_concurrent_test.go`), un defecto del test. La ventana simulada confirma el traspaso pero no se queda con la referencia: la primera apertura apaga el agente y la segunda vuelve a cargar la llave. Ya pasaba antes de esta ronda. Ahora las dos aperturas se encuentran al lanzar la ventana (`barrierApplier`).
- `TestTerminalPassphraseCanceled` destapó una carrera del manager con dos caras. El mismo `Ctrl+C` mata la pregunta (`ssh-add` lo recibe por la terminal) y llega al manager como señal, y la pregunta puede terminar antes de que la señal se atienda. Si la señal llegaba con la terminal ya devuelta, cerraba el manager entero. Y si el error de `ssh-add` llegaba antes que la cancelación, el fallo no contaba como cancelado. Arreglo en `run.go` y `model.go`: un `SIGINT` dentro de los 2 s de devolver la terminal sigue siendo del comando que la tenía, y su apertura se marca cancelada llegue antes o después de su resultado (`interruptedMsg`). `TestCtrlCJustAfterCeding` falla sin cada una de las dos partes.
- `TestAgentInRemoteWindows`, subtest «Attach sin agente y después un open», con una carrera del test que ya existía. Esperaba a que hubiera dos sockets, pero el de la primera ventana existe antes de que su servidor la registre. Al cerrar la segunda, el target lo ve vivo y le apunta `agent.sock`; después, la primera corta su conexión antes de que el servidor salude, y nadie retira el socket (sshd tampoco lo hace). Apareció porque el binario de prueba enlaza ahora los paquetes de íconos y sus hijos tardan unos 4 ms más en arrancar: la inicialización de `jsonschema`. Comprobado: el último commit con solo esos paquetes enlazados falla 11 de 45; con el código actual, 9 a 14 de 45. Ahora el test espera a que las dos estén en `agent.order`: 0 de 45. En producción hace falta cerrar la ventana en los milisegundos en que su publicación arranca. Queda dentro del alcance de §3.8 («basta con no corromper en silencio»), y la publicación siguiente limpia el socket muerto.

**Además, pedido por el usuario:** mouse (requisito nuevo «Mouse» en la spec delta del manager): clic elige, doble clic abre, rueda, clics en el menú, el filtro y las teclas de la barra, y fuera de una ventana es `esc`; apagar sigue pidiendo confirmación. `internal/tui/mouse.go`, `TestMouse*`. Falta validarlo en vivo.

## Revisión
**OpenCode/GPT-6.3 Astra:revisor, 2026-12-23. Bloquea el archivado.** Revisé `git diff` y los nuevos de `git status -buall` en `main` frente a los tres deltas. El siguiente paso es del implementador: corregir los altos y medios con pruebas de regresión.

**Verificación propia:** `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida, `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `mise exec -- openspec validate manager-dia-a-dia --strict` en verde. Con `TMPDIR=/tmp/opencode` y `GOCACHE=$TMPDIR/go-build`, pasaron `go test -short -count=1` en `./internal/{tui,archtest,icon,sys/svg}` y los casos dirigidos de `commands` (estado, apertura, listado parcial, filtros, errores e íconos), `sys/local` (marca), `sys/remote` (`TestConnectArgs`, `TestForwardArgs`) y `cli` (`TestE2E/sin-argumentos` y `workspace-list`). La suite completa y las pruebas con sockets y PTY son las del implementador, no las repetí. Reproduje los fallos funcionales con `go test -overlay` temporal fuera del árbol, sin ventanas reales.

**Fronteras y aislamiento:** verifiqué imports también en tests de TUI, montaje de los drivers, `os/exec` en producción, `BatchMode`, ejecución sin terminal de Git y `ssh-add`, manejo de señales, imágenes y respaldo en zellij. No encontré escrituras de los tests al `HOME` o estado real del usuario. Los archivos de estado se reemplazan por `rename` desde la misma carpeta.

**Altos · bloquean** (pantalla compartida, ADR-0037):

- `internal/tui/model.go:476,493-495`: abrir `infra` de `globex`, aplicar `acme` antes de recibir `identity.passphrase_required`. Se cede la terminal, se imprime «abrir infra» y se repite el comando del cliente oculto. `TestFilterLateResponse` solo simula `clone.failed`.
- `internal/tui/model.go:195-200,297` y `internal/tui/view.go:239-249,665`: con `acme` recordada, un catálogo inválido muestra `projects/infra/...` antes de leer el filtro. Incluso con catálogo válido, si el target de `lejos` de `acme` no tiene alias SSH, `enter` muestra el `this_target` de otro cliente (`laptop`): `internal/commands/open.go:203-204` devuelve el motivo completo de `internal/target/resolve.go:67-70`, aunque el listado lo oculta.

**Medios · bloquean:**

- `internal/tui/model.go:531,562-575`: tras confirmar apagar `api` y fallar SSH, `t` ejecuta **Open** con la terminal cedida. Ignora que falló `actionStop`; puede abrir una ventana cuando se quería apagar.
- `internal/tui/model.go:386-405` y `internal/tui/keys.go:157-159`: si se abre el menú sobre `api` mientras falta un target, su respuesta puede cambiar «abrir api» por «abrir otra» sin intervención del usuario. Además, si se borra `api` fuera del manager y `r` ya no la devuelve, sigue elegida y accionable. `TestSelectionWhenHidden` solo cambia el filtro.
- `internal/tui/keys.go:55-68,99-103`: con `web` ya elegido, `espacio`, `web`, `enter` abre una ventana. «abrir web» precede a «ir a web». El escenario «Por nombre» exige elegir sin abrir; el test parte de `api`.
- `internal/sys/sshagent/sshagent.go:294-305` e `internal/tui/model.go:552`: al cancelar el contexto durante `ssh-add`, `AddKey` devuelve el error del proceso, sin `context.Canceled` (reproducido con un ejecutable sustituto: `signal: killed`). La vista presenta un fallo en vez de «Se canceló la apertura». El doble de `internal/tui/terminal_test.go:67-70` devuelve expresamente `ctx.Err()` y enmascara la diferencia.
- `internal/tui/model.go:493` y `internal/tui/keys.go:355-356`: `enter`, `q`, `e` antes de que llegue la petición de passphrase descarta el reintento por `m.quitting`. Sale sin preguntar y sin abrir pese a haber elegido esperar.
- `internal/commands/open.go:683,704-705`: `open --here` escribe la hora incluso si ni siquiera arranca `docker exec` y devuelve `workspace.attach_failed`. El test comprueba la escritura antes de conectar, pero no el fallo de conexión.
- `internal/tui/model.go:394-395,505` y `internal/commands/open.go:730-739`: la TUI usa la hora de respuesta en lugar de la del lanzamiento. Si `api` abre primero pero tarda más que `web` en confirmar la ventana, queda primera incluso tras `r`: se descartan las horas reales anteriores a las estimadas.
- `internal/tui/view.go:75-81,575-604`: a 80×24, con un repositorio y un fallo de clonado de unas 220 letras, desaparece el final del diagnóstico. No hay forma de desplazarse para leer la causa ni los avisos que queden debajo.
- `internal/tui/keys.go:113-114,185,205` y `internal/tui/model.go:584`: con filtro recordado y sin ninguna label en el catálogo, la pantalla pide `f`, pero la acción está deshabilitada. No se puede limpiar el filtro ni volver a ver los workspaces desde el manager.
- `internal/tui/view.go:715,727-739,770-773`: a 80×24, al bajar por 15 coincidencias del menú o 25 labels, la selección sale de la ventana. `enter` o `espacio` actúan sobre una opción invisible: se recorta desde arriba sin desplazar la lista.

**Bajos · no bloquean:**

- `internal/tui/model.go:372-391`: si una consulta antigua falla por SSH después de abrir bien, la fila conserva `running` pero reaparecen «no responde» y `t`. La secuencia protege el estado, no el diagnóstico.
- `internal/commands/workspace_list.go:176-186`: con `--label acme`, `this_target` definido y otro target sin alias, al ocultar el nombre de la máquina se pierde también el código: `target_errors` cambia de `target.unreachable` a `target.error`.
- `internal/commands/host_state.go:93-97`: `manager.json` con `{"labels":[null]}` se acepta como `[""]` en lugar de estado vacío. Entra en la pantalla de filtro desaparecido; el test de corrupción solo cubre JSON truncado.
- `internal/tui/keys.go:107-118` e `internal/tui/view.go:180-187`: al reducir a 79×24 durante una apertura se anuncia `q`, pero `q` deja un diálogo invisible que no recibe `c`, `e` ni `esc` hasta agrandar.
- **Cobertura:** `internal/tui/actions_test.go:226-257` y `internal/tui/terminal_test.go:399-443`: «Cerrar el manager» no comprueba que la ventana sobreviva a `q`, y «Apertura en curso» no vuelve a abrir el mismo workspace tras cancelar. Los dobles pasarían aunque se perdiera la ventana o quedara tomado el candado.

## Hallazgos
- Un `Ctrl+C` con la terminal cedida cancela el contexto de `cmd/yoby/main.go` → ADR-0038
- Bubble Tea 2.4.1 ya dibuja imágenes, con detección y respaldo: el código del protocolo de kitty del prototipo no hace falta → ADR-0039
- `ssh-add` recibe la terminal según la entrada estándar del proceso (`internal/sys/local/executor.go`, `newState`), así que dentro del manager preguntaría encima de la pantalla → tarea 2.1
- Sin nada que clonar, `openAt` convierte un fallo del agente en un aviso y abre la ventana sin él (`ensureAgent` en `internal/commands/open.go`) → tarea 2.2
- El clonado remoto usa una conexión propia, con `ControlPath=none`: autenticar la maestra no le sirve. Por eso se repite el comando entero con la terminal cedida → ADR-0038
- Dentro de zellij, Bubble Tea 2.4.1 elige las imágenes de kitty (zellij contesta la consulta) y zellij no las dibuja → `TestIconsInsideZellij`
- Un `SIGINT` puede llegar después de que la pregunta cedida terminó por el mismo `Ctrl+C` → `TestCtrlCJustAfterCeding`
- Un test que se relanza a sí mismo como servidor o ssh simulado se vuelve más lento al enlazar más paquetes; esperar un socket no basta, hay que esperar lo que el servidor registra → `TestAgentInRemoteWindows`
- Los tests que lanzan un hijo en una pseudo-terminal o un zellij propio tienen que quitar `ZELLIJ*`, `TMUX`, `STY` y `TERM*` del entorno: el agente puede correr dentro de zellij → `startChild` en `internal/tui/terminal_test.go`

## Decisiones menores
- Con `--here`, la última apertura se anota justo antes de conectar la sesión, no al terminar: la sesión puede durar horas.
- `workspace list` agrega la columna `ÚLTIMA APERTURA` al final, para no romper las columnas que ya leen los scripts; el estado sin consultar es `unchecked` («sin consultar»).
- Los tests aíslan `XDG_STATE_HOME` en `setupIsolatedEnv`; en el sandbox, `go test` necesita `GOCACHE=$TMPDIR/go-build`, y los tests con agentes o sockets Unix corren fuera de él.
- La marca «sin preguntas» vive en `internal/sys/local` (`WithoutPrompts`/`PromptsDisabled`), que ya decide si `ssh-add` y `git` tienen terminal; `commands.WithoutPrompts` la reexporta para el manager, y `remote.Options.BatchMode` y `remote.StartForward(..., batch)` la reciben explícita. `yoby forward`, `send`/`receive` y `attach` no la usan: el manager no los lanza.
- El test de la 2.2 está en `attach_agent_test.go` (allí está el entorno con agentes y llaves reales), no en `open_test.go`.
- El color del ícono necesita contraste WCAG ≥ 2 contra `#1E1E2E`; si ningún relleno lo tiene, `#A6ADC8`.
- `CREDITOS.md` lista los 14 estilos CC BY 4.0, los 5 con otra licencia (`avataaars`, `avataaars-neutral`, `bottts`, `bottts-neutral` e `icons`) y nombra los 50 CC0.
- `encendidos` y `últimos` llevan los mismos nombres que en el prototipo.
- El manager consulta cada 20 s: menos que los 30 s que dura la conexión maestra de SSH.
- La última apertura no se comparte entre hosts — un commit por apertura ensuciaría el catálogo.
- Apagar está solo en el menú, sin tecla directa: `espacio`, `x`, `enter`, `enter`.
- `workspace list` devuelve también `target_errors` (target, código y mensaje): el manager ofrece `t` solo ante `target.ssh_failed`, sin leer el texto del aviso.
- `yoby` sin argumentos: el CLI recibe el manager como función (`cli.RunWithManager`) y lo corre si la entrada y la salida son una terminal y no hay `--json`; si no, la ayuda.
- El manager se reparte en `internal/tui`: `data.go` (grupos, orden, filtro, selección), `model.go` (mensajes, consultas, abrir, apagar, ceder), `keys.go`, `view.go`, `icon.go` y `run.go` (señales y espera al salir).
- Mientras el usuario no eligió nada, lo elegido sigue al primero; cuando responde el último target de la primera vuelta, queda fijo.
- Con una ventana del manager abierta (menú, filtro, confirmar, salir) no se dibuja ninguna imagen: el ícono grande pasa a su bloque de color y los chicos a su cuadro.
- Los tests de `internal/tui` usan `harness_test.go`: `Commands` falsos con compuertas que retienen respuestas, y `settle`, que procesa mensajes hasta que no queda nada en curso fuera de ellas, sin esperas por tiempo. El refresco cada 20 s está apagado (`model.every = 0`) y se manda `tickMsg` a mano.
- Al empezar a abrirse, un workspace pasa a `encendidos`; donde se reordena es al terminar, porque su última apertura pasa a ser la más reciente.
- `commands.PromptsDisabled` lee la marca: la usan los tests de `internal/tui`, que no pueden importar `internal/sys/local`.
- `terminal_test.go` corre el manager en un proceso hijo (el mismo binario de tests, `TestTerminalChild`) cuya terminal de control es una pseudo-terminal, para que `Ctrl+C` llegue como SIGINT; la pregunta la hace un `sh` hijo, como haría `ssh-add`. Se comprobó rompiendo a propósito el manejo de SIGINT: el test de `Ctrl+C` falla.
- Bubble Tea elige kitty solo si el nombre de la terminal lo dice (`TERM`, `TERM_PROGRAM` o la respuesta a XTVERSION) además de responder a la consulta: el test de los íconos al salir usa `TERM=xterm-kitty` y responde `i=7577;OK`. Los hijos de esos tests no heredan `TMUX`, `STY` ni `ZELLIJ`.
- Las señales: el manager registra las suyas (SIGINT, SIGTERM, SIGHUP) y Bubble Tea no (`WithoutSignalHandler`). SIGINT con la terminal cedida cancela solo lo cedido; cualquier otra cancela todo, y al salir se espera lo que estaba en curso.

## Descartado
- Dibujar el SVG en Go puro — comparado en el ADR-0039; ni `shapes`, el estilo por defecto, sale bien.
- Clasificar el error de `ssh` para saber si pedía algo — los mensajes cambian entre versiones; se ofrece `t` siempre.

## Preguntas para el usuario
- Ninguna.
