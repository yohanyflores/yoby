# Handoff: servicios-y-tuneles

## Estado
- **Tarea:** implementación terminada (bloques 1 a 6, ADRs y documentos); bloque 8 hecho, con lo que el usuario pidió después (8.8 a 8.10); las dos rondas de revisión corregidas. Build, `gofmt`, `go vet`, `go test ./...`, la integración del cambio y `TestRemoteSSH`, en verde con todo (2026-12-30). Todo está en `main`, sin commitear
- **Agente y fecha:** Claude Code/claude-opus-5-6:implementador, 2026-12-30

## Roles
- **Planificador:** Claude Code/claude-opus-5-6
- **Implementador:** Claude Code/claude-opus-5-6
- **Revisor de la propuesta:** OpenCode/gpt-6.3-astra (high) y Agy/gemini-4-neon (high), elegidos por el usuario
- **Revisor de la implementación:** OpenCode/gpt-6.3-astra (high) y Agy/gemini-4-neon (high), elegidos por el usuario; primera ronda lanzada el 2026-12-30

## Próximo paso
Ninguno: archivado el 2026-12-30 con autorización del usuario, con las specs sincronizadas. Lo que la TUI no cumple de su guía de estilo quedó en `docs/ROADMAP.md`.

Nota: lo que pidió el usuario el 2026-12-30 después del bloque 8 (editar los servicios y cuándo arrancan desde el control, y que cada panel de túnel diga cuál es) está en las tareas 8.8 a 8.10. No lo revisó nadie más: la segunda ronda leyó el código de antes.

## Hallazgos
- Lo observado en las pruebas está en `docs/exploraciones/servicios-y-tuneles/README.md` → promovido a: ADR-0049 y ADR-0050
- `docker compose stop` no detiene los servicios con `profiles`: detener por contenedor → ADR-0049
- mise evalúa las plantillas de la capa del proyecto antes que `config.local.toml`: la contraseña va en `conf.d/00-yoby.toml` → ADR-0049
- Recrear solo `compose.json` con servicios en marcha escribe un aviso de contenedores huérfanos: no es un error, y nunca usar `--remove-orphans` → protegido por `internal/sys/docker/docker_test.go`
- `compose config` resuelve `include` y `extends` y los quita del resultado, y deja un `name` fijo en los volúmenes: comprobar las claves antes y armar los volúmenes desde cero → ADR-0049
- compose 2.24 quita las claves `x-*` de `compose config`: `x-yoby.start` sale del YAML, no del JSON → protegido por el test de integración de `internal/sys/docker/services_test.go`
- El panel de un túnel se reconoce por el comando que muestra zellij, no por su título → protegido por los tests de `internal/workspace` y `internal/commands/tunnel_test.go`
- Cada túnel usa su propio archivo de configuración y de `known_hosts`, y `tunnels.json` guarda también el puerto y el destino: así uno que ya no se declara se puede mostrar y cerrar → código
- `Ctrl+C` en el panel de un túnel reintenta enseguida; para cerrarlo está `tunnel down` → código
- El `PATH` del panel no trae las herramientas de mise: un `command` que las usa va con `mise exec --` → comentario del archivo inicial de `edit-tunnels`
- kitty: `set-tab-color --match "var:^nombre$"` busca por el nombre de la variable aunque no se dé un valor, y `NONE` devuelve el color. Está leído en el código de kitty, sin probar → **confirmar en vivo (7.2)**
- `TestAgentReferences` es inestable con la máquina cargada, y es ajeno a este cambio → sin promover

## Lo comprobado
- **Integración con Docker, 2026-12-30:** `servicios`, `tuneles` (con un bastión de prueba que se corta y vuelve), `workspace-delete` y `capas`, y `TestRemoteSSH` completo contra el servidor de pruebas, con servicios y túneles.
- **Compose mínimo:** `TestIntegrationComposeConfig` pasa con el 2.24.0 y con el instalado (`YOBY_MIN_COMPOSE=<carpeta con cli-plugins/docker-compose>`).
- **Integración completa, en rojo por algo ajeno:** de todos los guiones fallan dos, `experiencia` y `open-recreate`, en «imagen reconstruida» (`experience.image_missing`). `open-recreate` falla igual sobre el código anterior (`d465f0f`). Docker 29.10.2 con el almacén de containerd borra una imagen al quitarle su etiqueta, aunque un contenedor la use; se reprodujo sin yoby. Afecta a `experience = "local"` al reconstruir `:dev`, no a las imágenes publicadas, que se vuelven a descargar por su digest. Se arregla aparte.
- **Sin comprobar:** nada se vio todavía en una ventana real de kitty: el color de los tabs, el foco del panel y las dos secciones del control.

- **Con el bloque 8, 2026-12-30:** otra vez los guiones `servicios`, `tuneles`, `capas`, `workspace-delete` y `forward`, y `TestRemoteSSH`. `tuneles` prueba además el mismo `yoby forward` vivo al cambiar de túnel, y uno directo a un servicio apagado que se enciende después. Al armarlo, una corrida cortada por un error del guion mostró «nada escucha en el puerto 15432» con el túnel abierto; no se repitió en siete corridas y no se buscó la causa.

- **En vivo, visto por el usuario el 2026-12-30:** el panel de un túnel por un bastión de `sga-prueba-ssh` (en `srv`) pregunta por la clave del servidor, porque el `known_hosts` de `srv` no la tiene; la de la laptop no cuenta. Es lo previsto. **Confirmado por el usuario:** conectó.
- **Encontrado por el usuario en vivo el 2026-12-30:** ir al panel de un túnel que ya tenía el foco daba `tunnel.focus_failed`, porque zellij termina con código 2 («is already focused»). Corregido: ante un error se mira qué panel tiene el foco → protegido por `TestTunnelFocusAlreadyFocused`. **Confirmado por el usuario.**
- **Orden del usuario el 2026-12-30:** la pestaña `red` se llama `puertos`, en el control y en la ficha (tarea 8.11). El nombre interno `tabNetwork` y los ADR anteriores no cambian.
- **`openspec validate --strict` da cinco avisos de largo** desde el renombre: son requisitos vigentes de `manager` y `control` que ya pasaban de 500 caracteres y se copiaron con solo la palabra cambiada. Sin `--strict`, el cambio es válido.
- **Confirmado por el usuario en vivo el 2026-12-30:** uno de producción (`prueba`) pide confirmación, y las pestañas de kitty se pintan de rojo.
- **Pedido del usuario el 2026-12-30:** los paneles de la pestaña `túneles`, apilados por defecto y que se vean bien. Tarea 8.13. Hallazgo (zellij 0.46.1): `new-pane` con un comando pone el comando entero como título y tapa el que escribe el programa; con `-n ""` lo respeta → lo protege la integración. Paquetes tocados e integración de túneles, en verde el 2026-12-30. La lista de títulos queda en vertical, el valor por defecto de zellij: en horizontal entra un solo título. **Decidido por el usuario el 2026-12-30:** los túneles, en vertical.
- **Encontrado por el usuario en vivo el 2026-12-30:** `open --recreate` dejaba el control en la ventana vieja y abría otra sin control. Con su OK, sigue en la misma ventana (tarea 8.14). **Confirmado por el usuario:** sigue la misma ventana. Suite completa, integración de servicios y túneles, y `TestRemoteSSH`, en verde el 2026-12-30 con todo lo anterior. **Confirmado por el usuario:** al recrear, `ami` se reabrió solo y `prueba`, de producción, no.
- **Confirmado por el usuario en vivo el 2026-12-30:** DBeaver, en su laptop, conecta al PostgreSQL de `sga-prueba` reenviado desde el control.
- **Confirmado por el usuario en vivo el 2026-12-30:** con el 15432 reenviado, cambió de `local` a `prueba` y DBeaver reconectó sin tocar su conexión. La notificación a producción le llegó (15:08). En una segunda prueba no hubo avisos: el reenvío del 15432 había terminado a las 15:11, su ventana se volvió a abrir a las 15:18 y el cambio de túnel fue a las 15:19, ya sin reenvío, que por la spec no se notifica («Puerto sin reenviar»). Al repetirlo con el puerto reenviado, el usuario confirmó que las notificaciones funcionan bien: antes probaba sin reenviar. El escritorio (DMS), además, descarta un aviso idéntico a otro que siga en pantalla.
- **Encontrado por el usuario en vivo el 2026-12-30:** su Oracle (`oracle-db`, 21c, a pedido) no arrancó: `ORA-00972`, porque la contraseña tenía 32 caracteres y Oracle admite 30. Lo dedujo el usuario. Corregido: 24 (tarea 8.18). Comprobado con su imagen en un contenedor desechable: con 24 queda sana en 57 s y responde en `POOL`; con 32 da el mismo error. Un workspace que ya tiene una de 32 la conserva: para cambiarla, borrar `.yoby/services-password.json` y vaciar sus servicios → protegido por `internal/workspace/services_test.go`.
- **Confirmado en vivo el 2026-12-30:** con la contraseña renovada, su Oracle arranca (`DATABASE IS READY TO USE!`, sano) y el workspace llega a `oracle-db:1521`. El usuario lo da por bueno («si vale eso funciona»); no dijo si lo probó desde su aplicación.
- **Encontrado por el usuario en vivo el 2026-12-30:** no se podía copiar la salida de un servicio desde el control, que captura el mouse. Agregado `y` (tarea 8.19). Suite completa en verde con todo lo anterior; integración `servicios|tuneles` en verde (241 s), corrida antes de agregar `y`.
- **Confirmado por el usuario en vivo el 2026-12-30:** servicios en remoto: DBeaver, en su laptop, llega al PostgreSQL de `sga-prueba-ssh`, en `srv`, por el reenvío del servicio. Puso una contraseña que no era, y lo dio por suficiente.
- **Dado por validado por el usuario el 2026-12-30:** el túnel con comando propio: `prueba` (socat) abre y conecta, y `ami` conecta por su bastión SSH. No tiene un script aparte que probar.
- Con eso termina la validación en vivo (7.2). El uso desde su aplicación lo dio por bueno sin decir qué probó; la contraseña y la dirección desde el workspace las cubre la integración (`servicios.txtar`). Las tareas 8.8 a 8.19 no pasaron por una revisión externa.
- **Pedido del usuario el 2026-12-30:** ver el compose final (tarea 8.17). Los servicios se arman con lo declarado hoy y con la variable en vez de la contraseña; el del workspace se lee del target.
- **Pedido del usuario el 2026-12-30:** que se note que los túneles de un mismo puerto son un grupo (tarea 8.15). La primera versión inventaba un encabezado; el usuario pidió seguir un patrón. Aprobó el puerto como título, igual que los grupos del manager, con guía de árbol, y una guía de estilo en `docs/ESTILO-TUI.md` (tarea 8.16). Lo que no la cumple va en un cambio aparte.
- **Orden del usuario el 2026-12-30:** avisar cuando un túnel puede estar esperando una respuesta en su panel (tarea 8.12). Se deduce del tiempo (5 s sin escuchar), no se lee lo que pregunta: un bastión lento también lo muestra. Suite completa e integración de servicios, túneles y borrado, en verde el 2026-12-30. **Confirmado por el usuario en vivo el 2026-12-30:** creó con el formulario un túnel que solo pregunta, vio el aviso en amarillo y `⏎` lo llevó a su panel.

## Revisión de la propuesta (dos rondas, 2026-12-29 y 30)
OpenCode/gpt-6.3-astra y Agy/gemini-4-neon, los dos en `high`. Las dos rondas pidieron cambios, y todo lo alto y lo medio se corrigió en los artefactos.
- **Primera:** 5 altos y 11 medios (OpenCode), 5 altos y 10 medios (Agy), con seis en común.
- **Segunda:** 1 alto y 8 medios nuevos (OpenCode), 4 medios nuevos (Agy), uno en común. Las correcciones de esta ronda no las revisó nadie más.
- **Matiz:** la contraseña en la descripción de una tarea o en `service logs` no se oculta — la escribe el usuario o su programa, y quien la ve ya está en el workspace. yoby la oculta en sus propios errores y avisos.
- **Sin delta de `interaccion`:** `forward --list` y lo que muestra la pestaña `puertos` no cambian.

Informes: `/var/tmp/subagente-externo/*-servicios-y-tuneles/respuesta.md`.

## Revisión de la implementación
**Primera ronda (2026-12-30), las dos piden cambios.** OpenCode: 6 altos, 7 medios, 2 bajos. Agy: 1 medio (en común con OpenCode) y 4 bajos. Los altos y medios se corrigieron, cada uno con su test:
- **Altos:** `service reset` y `workspace delete` borran solo los datos que se mostraron al confirmar (`service.reset_changed`, `workspace.delete_changed`); un túnel que era de producción se confirma y se señala aunque ya no se declare así; la confirmación vale para el destino que se mostró (`tunnel.changed`); una base encendida con una contraseña perdida no se acepta como dependencia ni se cita su salida; `task.list_failed` oculta la contraseña.
- **Medios:** un volumen con el nombre del servicio que no creó yoby no se monta; se vuelve a mirar la salud de una dependencia después de descargar; la reapertura sigue con los túneles que faltaban si el workspace se ocupó; apagar y reiniciar un servicio con fallas desde el control; un panel del usuario que nombra `yoby-tunnel` no se cierra; la capa de la contraseña se quita aunque falte su archivo; tests de `include`/`extends` y de los errores de mise.
- **Bajos corregidos:** los avisos guardados se copian; `${YOBY_PASSWORD}` se rechaza en `uid`/`gid` de un config; `TestTunnelWrapperRetries` no se cuelga con `nohup`.
- **Bajos que quedan así:** los puertos de un servicio se recortan a 50 sin avisar; los puertos de una imagen se recuerdan por su nombre mientras vive el proceso; la revisión de paneles antes de apagar usa la configuración de zellij de la imagen, porque solo los lista.
- **Comprobado después de corregir:** suite completa, los guiones `servicios`, `tuneles`, `capas` y `workspace-delete`, y `TestRemoteSSH`.

**Segunda ronda (2026-12-30), sobre las correcciones y el bloque 8; las dos piden cambios.** OpenCode: 2 altos, 9 medios, 2 bajos. Agy: 2 medios, 4 bajos, cuatro en común. Corregidos, cada uno con su test:
- **Altos:** dos comandos que solo difieren en dónde se parten sus argumentos ya no se muestran ni se comparan igual, así que confirmar uno no abre el otro; `task.list_failed` omite la cita del programa si se perdió el archivo de la contraseña.
- **Medios:** volver a abrir solo los pendientes no reemplaza al que el usuario eligió para ese puerto; un destino como `127.1` se rechaza; el aviso de servicio apagado sigue aunque cambie la declaración del túnel abierto; se notifica un túnel que pasa a ser de producción y un puerto local nuevo; un solo aviso por puerto, sin importar el orden de las consultas; el destino vacío se dice en su campo; los tests de vaciar y de los paneles ajenos ya fallan sin su corrección.
- **Bajos corregidos:** el puerto del servicio se sugiere en el formulario; el encabezado de un puerto distingue abierto de reintentando; las flechas de la barra del formulario responden al mouse.
- **Descartado — guardar el formulario con un clic en `⏎` de la barra:** así funcionan todos los formularios, y la spec pide el teclado solo para borrar, vaciar y abrir producción.
- **Descartado — otro programa que toma el puerto mientras el túnel anterior conecta:** es una carrera que `AGENTS.md` §3.8 deja fuera, y el que se cierra tampoco podía escuchar.
- **Bajo que queda así:** repetir `project tunnel --delete` después de un corte antes del commit dice que no existe; `edit-tunnels` lo registra.

Informes: `/tmp/subagente-externo/20261230-12591*/respuesta.md`.

## Decisiones menores
- Salida posible, dicha por el usuario y **no decidida**: si se complica, un túnel de producción no podría compartir su puerto. Por ahora sí puede.
- El aviso de que un programa del host se conectará con las credenciales que tenga va en la confirmación de producción, y yoby no impone nada más — lo decide el usuario según su uso.
- Decidido por el usuario el 2026-12-30: el formulario de túneles, varios destinos para un puerto con uno solo abierto, el túnel directo, el reenvío que sigue al túnel y la notificación al cambiar. Una aplicación con otras credenciales en cada base las cambia por su cuenta.
- Decididas por el usuario en menús, el 2026-12-29: fragmento de compose; contraseña de yoby; cada servicio dice si arranca solo; datos propios de cada workspace; llegar a un servicio desde el host, reenviándolo; túneles en una pestaña de zellij, con el agente del perfil; producción con confirmación y en rojo; y todo en **un solo cambio**: no proponer partirlo.
- La carpeta `services/` del workspace se conserva vacía y se sigue revisando al borrar — quitarla cambiaría la estructura sin ganar nada.
- Sin formato nuevo de la raíz — un yoby viejo deja volúmenes sueltos al borrar; el nuevo los detecta y avisa.
- Una llamada de `forward` lleva un solo servicio — así el transporte sigue con una sola IP.
- Una sección por tema en el control, y nada nuevo en la ficha — la ficha ya tiene el tope de seis pestañas.
- En el control, `servicios` y `túneles` van al final (6 y 7) — las otras cinco conservan su número. Los nombres completos entran en 80 columnas; con « ajustes », se acortan.
- Teclas de `servicios`: `⏎` enciende, o muestra la salida si corre; `f` reenvía, `o` salida, `s` apaga, `R` reinicia, `v` vacía, `p` cambia entre arrancar con el workspace y a pedido, `e` edita el archivo, `m` o espacio todas. De `túneles`: `⏎` abre o va al panel, `d` cierra.
- Al abrir y al salir, el control devuelve su color a los tabs — uno que murió de golpe pudo dejarlos en rojo.
- Si al reabrir los túneles falta la terminal, el workspace está ocupado o se cortó la conexión, no cuenta como intento: se repite en la próxima consulta. Cualquier otro error cuenta, y se dice.
- `workspace list --json` suma `production_tunnels`; en el manager, la fila dice `PROD` en rojo y la vista previa nombra el túnel.

## Descartado
- Datos en carpetas del workspace — las imágenes las dejan a nombre de otro usuario, y las que no arrancan como root no pueden escribir.
- Todos los servicios en `compose.json` — un servicio roto haría fallar la apertura.

## Preguntas para el usuario
- Ninguna.
