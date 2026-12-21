# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, la spec de `interaccion`, el diseño y el ADR-0029 contra el código de `internal/commands` (`transfer.go`, `send.go`, `receive.go`, `target_*.go`), `internal/sys/local/inbox.go` e `internal/sys/clipboard`. Son una o dos rondas (AGENTS.md §3.8), y los hallazgos bajos no bloquean. El revisor registra su dictamen en `handoff.md`.

## 1. Núcleo

- [x] 1.1 En `internal/interaction` (diseño, decisión 4), agregar:
  - `ParseAge`: acepta `<n>d`, `<n>h` y `<n>m` con `n > 0`, y rechaza lo demás;
  - `SelectOld`: elige por fecha de modificación contra un corte, o todos con `all`;
  - `ReusableName`: solo letras, dígitos, `.`, `_` y `-`, sin `.` inicial;
  - `ClipboardImageType`: reconoce las firmas de PNG, JPEG, GIF, WebP y BMP, y da `""` para lo demás;
  - `FileURIList`: arma `file://` con los escapes `%` de los caracteres reservados y termina en `\r\n`.

  Probar cada regla, con un plazo inválido (`7x`, `0d`, `-1h`), nombres con espacio, salto de línea o `.` inicial, una ruta con espacios o `%`, y un archivo `.png` que no es una imagen.
- [x] Tests: internal/interaction/interaction_test.go

## 2. Bordes

- [x] 2.1 En `internal/sys/local/inbox.go` (diseño, decisión 2), agregar:
  - `Inbox.Entries`: abre `.` por `openat` desde el descriptor en cada recorrido, y devuelve los archivos regulares de primer nivel con nombre, tamaño, fecha y `dev:ino`, sin seguir enlaces;
  - `Inbox.FindSame`: el mismo tamaño y SHA-256, solo entre candidatos con `ReusableName`, abiertos sin seguir enlaces y regulares sobre el descriptor, excluyendo un `dev:ino` dado y prefiriendo un nombre dado; un candidato ilegible no cuenta;
  - una observación de identidad que devuelve error, compartida por `InboxFile.Abort` e `Inbox.Remove`;
  - `Inbox.Remove`: valida el nombre como un componente, y distingue borrado, omitido (otro `dev:ino` o ausente) y error al observar o borrar.

  Probar:
  - dos listados seguidos sobre el mismo `Inbox`, con una creación entre ellos;
  - un enlace plantado con el mismo contenido (no se reusa ni se borra su destino) y una carpeta (se omite);
  - un candidato sin permiso de lectura (no cuenta);
  - un archivo reemplazado por renombrado entre `Entries` y `Remove` (omitido);
  - `FindSame` no encuentra el propio archivo excluido, aunque tenga el nombre preferido;
  - un error al observar inyectado (no solo un `unlinkat` fallido) en `Remove` y en `Abort`: los dos devuelven error;
  - un nombre con `/` o `..` (rechazado);
  - la preferencia por el nombre propuesto.
- [x] Tests: internal/sys/local/inbox_test.go
- [x] 2.2 En `internal/sys/clipboard`, agregar `WriteData(ctx, mime, r)` con `wl-copy --type <mime>` o `xclip -selection clipboard -t <mime> -i`, que no espera al hijo que queda en segundo plano, igual que `WriteText`. Probar con binarios falsos hechos de internos de sh:
  - que reciben los bytes completos, incluida la cabecera de una imagen;
  - que un escritor que sale con error devuelve el error;
  - el caso con solo `wl-copy`.
- [x] Tests: internal/sys/clipboard/clipboard_test.go

## 3. Contenido repetido en `send`

- [x] 3.1 En `writeInbox` (diseño, decisión 1): mapa de hash a nombre para todo el envío, `FindSame` después de `Commit`, `Abort` del nuevo repetido (y sacarlo de `created`), `send.failed` si `Abort` falla, y `Reused` alineado con `Names`. Corre igual en local y en `__target-send`. Probar con el `transferRunner` de `target_server_test.go`, en local y en remoto:
  - un primer envío sin igual (el archivo queda, sin reuso);
  - la misma captura dos veces;
  - el mismo contenido con otro nombre (solo sobrevive el anterior);
  - el mismo nombre con otro contenido (`-1`);
  - un igual con un nombre que yoby no crearía (no se reusa);
  - dos iguales en el mismo envío, que no estaban;
  - `a.png` y `b.png` iguales que ya estaban (un solo nombre);
  - un fallo después de reusar un preexistente (sigue intacto);
  - un fallo después de reusar algo creado en el mismo envío (no queda nada);
  - un `Abort` que falla al observar o al borrar (`send.failed`, sin reuso anunciado, y el preexistente intacto).
- [x] Tests: internal/commands/target_server_test.go
- [x] 3.2 En `send.go`: llevar `Reused` a `SentFile` (`"reused": true` en `--json`, y «ya estaba» en el texto) y dejar una sola ruta por contenido en `paths`, en lo que se pega y en lo que va al portapapeles. Probar los escenarios «La misma captura dos veces», «Repetidos en un mismo envío» y «Dos iguales ya en inbox».
- [x] Tests: internal/commands/send_test.go

## 4. `inbox list` e `inbox clean`

- [x] 4.1 Puerto del target (diseño, decisión 3): `ListInbox` y `RemoveInbox`, con su resultado por entrada, en `targetPort`, `localTarget`, `remoteTarget` y el servidor del target (`list_inbox`, `remove_inbox`). Probar con el ssh falso:
  - el viaje remoto con nombres con espacios y saltos de línea;
  - borrado, omitido y fallido en la misma llamada, local y remoto;
  - que no poder abrir `inbox/` falla la operación entera;
  - que un corte durante `remove_inbox` sigue siendo `target.ssh_failed`.
- [x] Tests: internal/commands/target_server_test.go
- [x] 4.2 `internal/commands/inbox.go` (diseño, decisión 5):
  - `InboxList` e `InboxClean`, con el workspace del argumento o de `YOBY_WORKSPACE`, sin exigir el contenedor;
  - `clean` toma la exclusión del workspace;
  - el plazo por defecto es de 7 días, con `--older-than` y `--all`, que son excluyentes;
  - sin `--yes`: con terminal pregunta, y sin terminal o con `--json` solo informa;
  - un borrado parcial falla con `inbox.clean_failed`, con borrados, omitidos y fallidos en `error.details`.

  Extender `targetPortRule` (en `internal/archtest/target_access_test.go`) a `inbox.go`. Probar todos los escenarios de «Envío fallido con contenido repetido» (en 3.1) y de «Workspace de inbox», «Listar inbox», «Limpiar inbox», «Borrado parcial de inbox» y «Confirmación de la limpieza», y además:
  - sin workspace (`workspace.not_specified`);
  - sin carpeta `inbox/`;
  - `list` con otro comando en curso (funciona: no toma la exclusión);
  - `--json` con terminal y sin `--yes` (solo informa);
  - un nombre con salto de línea: escapado en la confirmación y en el mensaje del error, real en `error.details` y en `list --json`;
  - borrado, omitido y fallido juntos, local y remoto, y reintentar después.
- [x] Tests: internal/commands/inbox_test.go
- [x] Tests: internal/archtest/target_access_test.go
- [x] 4.3 CLI: `yoby inbox list [<ws>]` y `yoby inbox clean [<ws>] [--older-than] [--all] [--yes]` en `internal/cli/interaction.go`, con `--json`. Probar de punta a punta con testscript (sin Docker, con una raíz local):
  - listar;
  - revisar sin `--yes`;
  - limpiar con `--yes`;
  - plazo inválido;
  - los dos flags juntos.
- [x] Tests: internal/cli/testdata/script/inbox.txtar

## 5. `receive --clipboard`

- [x] 5.1 En `receive.go`: con `--clipboard`, después de publicar el archivo, leer su cabecera, elegir el tipo con `ClipboardImageType` y escribir con `WriteData` los bytes de la imagen o la `FileURIList` de la ruta guardada. Sin portapapeles, o si el escritor falla, fallar con `clipboard.unavailable` dejando el archivo guardado y su ruta en el mensaje. Informar el tipo en la salida y en `--json`. Probar los tres escenarios de «Recibir al portapapeles», en local y en remoto, con un portapapeles falso que guarda los bytes recibidos, y un `WriteData` que falla después de publicar: `clipboard.unavailable`, la ruta en el mensaje y el archivo del host intacto.
- [x] Tests: internal/commands/receive_test.go
- [x] 5.2 CLI: el flag `--clipboard` de `receive`. El testscript sin Docker solo cubre la validación del flag; el éxito se prueba en la integración (6.1).
- [x] Tests: internal/cli/testdata/script/send-receive.txtar

## 6. Integración y verificación

- [x] 6.1 Con Docker real, en `internal/cli/testdata/integration-open/send-receive.txtar`, con `wl-copy` falso en un `PATH` aislado:
  - enviar dos veces el mismo archivo deja una sola copia;
  - `inbox list` e `inbox clean --all --yes` funcionan sobre el workspace real;
  - `receive --clipboard` de una imagen deja sus bytes en el `wl-copy` falso.
- [x] Tests: internal/cli/testdata/integration-open/send-receive.txtar
- [x] 6.2 En remoto, en `internal/cli/remote_integration_test.go`, con `YOBY_SSH_TARGET` y fuera del sandbox: un envío repetido se reusa, y `inbox list` y `inbox clean` funcionan contra el servidor de pruebas. Si el servidor no está disponible, registrarlo en el handoff y no marcar esta tarea.
- [x] Tests: internal/cli/remote_integration_test.go
- [x] 6.3 Verificación: `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt` sin salida, `go test ./...`, la integración con Docker (`YOBY_INTEGRATION=1`) y `mise exec -- openspec validate mejoras-de-inbox --strict`.
- [ ] 6.4 Validación en vivo con el usuario: pegar dos veces la misma captura con `ctrl+alt+v`, `yoby inbox list` y `yoby inbox clean`, y `yoby receive --clipboard` de una imagen pegada en otra aplicación. Los comandos sobre el entorno del usuario los corre el usuario.

## 7. Documentación y cierre

- [x] 7.1 ADR-0029 → Aceptado. En `docs/ROADMAP.md`, anotar el cambio en «H6 · Interacción» y quitar las mejoras de la nota de H6.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- El cambio «Puertos» (`yoby forward`) cierra «H6 · Interacción».
- La pantalla de `inbox/` de la TUI usa `inbox list --json` e `inbox clean --yes`.
