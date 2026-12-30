# Handoff: inbox-con-vista-previa

## Estado
- **Tarea:** archivado el 2026-12-29 con autorización del usuario, con las specs `manager` y `control` sincronizadas. Se trabajó en `main`, sin commitear.
- **Agente y fecha:** Claude Code/claude-opus-5-6:implementador, 2026-12-29
- **Comprobado (2026-12-29, después de corregir la ronda 2; `send-receive` es anterior):** `go test ./...`, `go vet ./...` y `gofmt` limpios; `-race` en `internal/tui`; con Docker real, `TestIntegrationOpen/pty_view_and_receive_from_pane` (subir sin escribir en la sesión y vista previa con el workspace apagado) y `scripts/send-receive`; `TestRemoteSSH` completo contra el servidor de pruebas.

## Roles
- **Planificador:** Claude Code/claude-opus-5-6
- **Implementador:** Claude Code/claude-opus-5-6 (sesión nueva, pedido del usuario del 2026-12-29)
- **Revisor:** Codex/gpt-6.3-astra (high), por `subagente-externo`

## Próximo paso
Commit en `main`, cuando el usuario lo autorice.

## Revisión del código
- **Ronda 1** (Codex/gpt-6.3-astra high, 2026-12-29): CAMBIOS REQUERIDOS, 3 altos, 4 medios y 1 bajo. Todos corregidos, cada uno con su test:
  - A1, un enlace elegido con el selector se subía sin decirlo → se confirma con su destino (`HostFile`; `TestHostFile`, `TestPickerUpload`).
  - A2, un nombre con secuencias llegaba a la pantalla en un error → escapado en `sys/local` y en la TUI (`TestInboxRead`, `TestFichaInboxErrorControls`).
  - A3, `t` sobre un archivo que no se abre colgaba la TUI → la notificación espera aparte (`TestFichaInboxRetryKept`).
  - M1, abrir y traer iban por nombre → `ReceiveOptions.Inbox` comprueba la identidad (`TestInboxTraerElElegido`, que cubre también B1).
  - M2, se perdía el elegido al cambiar de pestaña (`TestFichaInboxReusedAway`). M3, limpiar con otra sección a la vista no actualizaba (`TestControlInboxCleanAway`). M4, `t` no repetía limpiar (`TestFichaInboxCleanRetry`).
- **Ronda 2** (mismo revisor, 2026-12-29): CAMBIOS REQUERIDOS, 2 medios y 1 bajo nuevos; lo demás, resuelto. Corregidos, sin que el revisor los haya vuelto a ver; el usuario cerró la revisión con estas dos rondas (2026-12-29):
  - Abrir y traer no comprobaban que el montaje de `inbox/` fuera el del target → `openTransferSession` lo comprueba (`TestInboxTraerConOtroMontaje`).
  - En una terminal chica se confirmaba un enlace sin ver su destino → `uploadLines`; si no entra, `⏎` no sube (`TestControlInboxLinkSmall`).
  - Los registros de cancelación se acumulaban al abrir → se sueltan al terminar (sin test propio).

## Validación en vivo (5.2)
- **Paso 1** (2026-12-29), la vista previa en el inbox: confirmado por el usuario («se ve bien»).
- **Paso 2** (2026-12-29), `⏎`, `y` e `Y` en local: confirmado («los tres funcionan bien»).
- **Paso 3** (2026-12-29), subir con `u`, con `p` una captura y con `p` archivos (con `esc` y con `⏎`), en local: confirmado («los tres funcionan bien»).
- **Paso 4** (2026-12-29), la sección inbox del control en local (vista previa, `⏎`, `y`, `Y`, `u`, `p` y cambiar de sección): confirmado («el control funciona bien»).
- **Paso 5** (2026-12-29), lo mismo en un workspace remoto, en el control y en la ficha: confirmado («el remoto funciona bien»).

## Hallazgos
- Un SVG de 1 MB con una imagen comprimida adentro hizo ocupar 2,7 GB a `rsvg-convert`. → tope de memoria, ADR-0048 y test `TestUntrustedToPNG`
- El `ssh` de `send`/`receive` no llevaba `BatchMode`: desde la TUI preguntaría en la terminal. → test `TestTransferenciasSinPreguntas`
- El modo de archivos del selector ocultaba los `.pub`. → ahora es una opción de las llaves; tests `TestPickerUpload` y el de identidades
- `/tmp` (tmpfs) está casi lleno con restos de otras sesiones y la suite falla con «no space left». Sin borrar nada: `TMPDIR=/var/tmp GOTMPDIR=/var/tmp/<carpeta> go test -exec 'env -u GOTMPDIR' ./...`, con esa carpeta creada antes. → no se promueve: es el estado de este host, no una trampa del proyecto
- Fuera de este cambio, como fast-track pedido por el usuario: cada conexión remota calculaba la huella del binario de yoby (28 MB), un 5 % de un núcleo con un control abierto. → se guarda mientras el archivo sea el mismo (`internal/sys/remote/bootstrap.go`, `TestFingerprintCache`). Medido en vivo durante 60 s en el control de un workspace remoto (2026-12-29): 0,2 % propio y 0,6 % de sus procesos `ssh`

## Decisiones menores
- Del usuario (2026-12-28): panel al lado; copiar la ruta interna; en remoto, traer y copiar la ruta local; subir desde el selector y el portapapeles; todo en un solo cambio.
- Del usuario (2026-12-29): confirmó que `⏎` abre en vez de limpiar y que subir no escribe la ruta en la sesión, y pidió ver SVG, WebP y BMP como imagen.
- `golang.org/x/image` v0.49.0 subió `golang.org/x/sys` a v0.51.0 — lo exige su módulo.
- Una imagen se devuelve reducida a 1600 píxeles por lado — con hasta 20 en la caché, enteras ocuparían gigas.
- Las tabulaciones de un texto se muestran como espacios; los demás controles, escapados. La orientación EXIF de un JPEG no se aplica: la biblioteca estándar no la lee.
- `ReceiveOptions.Kept` avisa a la TUI dónde quedó un archivo que no se abre antes de esperar la notificación con botones, que puede tardar.
- Un archivo elegido que fue reemplazado se sigue por su nombre — la lista se ordena por fecha y si no, quedaría elegido otro.
- Si una acción del inbox falla, la lista no se vuelve a leer: sigue sirviendo. Solo se relee después de subir o limpiar.
- Lo que dejó la última acción queda fijo arriba de la lista, que se recorre debajo.
- Si los archivos del portapapeles llegan con otra pestaña o sección a la vista, no se abre la ventana: se avisa al volver.
- `testdata/inboxtool` corre en la integración lo que la TUI usa y el CLI no expone. Sin comandos nuevos en la CLI.
- Arquitectura: el cambio suma una lectura al puerto y usos nuevos de `rsvg-convert`, sin módulos nuevos. `docs/ARCHITECTURE.md` ya describe la vista previa, y el ADR-0048 está Aceptado y en su tabla.

## Descartado
- Vista previa con `receive` a un temporal: necesita el contenedor en marcha y trae el archivo entero.

## Preguntas para el usuario
- Ninguna.
