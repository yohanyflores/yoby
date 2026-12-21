# Design

## Context

Los contratos que siguen vigentes después de archivar están en el [ADR-0029](../../../docs/adr/0029-contenido-repetido-y-limpieza-de-inbox.md): qué se reusa, cómo responde `__target-send`, el reparto host/target de la limpieza y cómo se informa un borrado parcial. Este documento solo dice dónde va cada pieza.

Hoy, `writeInbox` (`internal/commands/transfer.go`) crea cada archivo con su nombre final por el descriptor de `inbox/` (`local.Inbox.Create`). Corre en el mismo proceso en un target local, y en la copia de yoby del target en uno remoto (`__target-send`). `local.OpenInbox` guarda un descriptor `O_PATH` de la carpeta. El puerto del target (`targetPort`) tiene una versión local y una remota, que llama al servidor del target por operaciones con nombre (`target_server.go`).

## Goals / Non-Goals

**Goals:**
- Reusar la escritura anclada de `internal/sys/local` para leer, comparar y borrar en `inbox/`.
- Que `send`, `inbox` y `receive` sigan el mismo camino en local y en remoto.

**Non-Goals:**
- Cambiar el enmarcado o el flujo de bytes de `__target-send` y `__target-receive`.

## Decisions

1. **`writeInbox`:**
   - mantiene un mapa de SHA-256 a nombre elegido, para todo el envío;
   - mientras copia cada archivo, calcula su hash; después de `Commit`, consulta el mapa y, si no está, `Inbox.FindSame(size, sum, preferido, excluir)`, donde `excluir` es el `dev:ino` del archivo recién creado;
   - si hay un igual, llama a `Abort` sobre el nuevo, que comparte con `Remove` una observación de identidad que devuelve error (en vez de convertirlo en «otro archivo»); solo si el descarte termina bien lo saca de `created`; si falla, devuelve `send.failed` y deshace el lote;
   - `sendResult` suma `Reused []bool`, alineado con `Names`.

   El host (`send.go`) lleva `Reused` a `SentFile` y quita las rutas repetidas antes de pegar o de dejarlas en el portapapeles.
   - Alternativa descartada: comparar antes de `Create`, con un archivo temporal. Evita que el nombre `-1` aparezca por un instante, pero agrega un renombrado anclado que hoy no existe.
2. **Lectura de la carpeta:**
   - `Inbox.Entries()` abre `.` por `openat` desde el descriptor de `inbox/` (`O_RDONLY|O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC`) en cada recorrido, porque un `O_PATH` no se puede leer y un duplicado comparte la posición;
   - usa `fstatat(AT_SYMLINK_NOFOLLOW)` por entrada;
   - `FindSame` recorre igual y abre cada candidato con `O_RDONLY|O_NOFOLLOW|O_NONBLOCK`, comprobando que sea regular sobre el descriptor;
   - `Inbox.Remove(name, id)` valida el componente, compara `dev:ino` con un `fstatat` que distingue «otro archivo» de «error al observar», y borra con `unlinkat`.
3. **Puerto:**
   - `ListInbox(root, ws) ([]inboxEntry, error)`;
   - `RemoveInbox(root, ws, []inboxEntry) ([]removeOutcome, error)`, con el contrato de errores del ADR-0029.

   En remoto, son las operaciones `list_inbox` y `remove_inbox` del servidor del target, como `ReadRootFormat`.
4. **Núcleo puro en `internal/interaction`:**
   - `ParseAge`;
   - `SelectOld`;
   - `ReusableName` (el nombre que yoby podría crear);
   - `ClipboardImageType` (firmas de PNG, JPEG, GIF, WebP y BMP);
   - `FileURIList` (`file://` con escapes `%` y `\r\n`);
   - para mostrar nombres, `DisplayPath`, que ya existe.
5. **Comandos:**
   - `InboxList` e `InboxClean` van en `internal/commands/inbox.go`, con un `inboxDeps` inyectable;
   - el workspace sale de `connectAnyTarget`, que comprueba el formato de la raíz, sin `openTransferSession`, que exige Docker;
   - `clean` toma `LockWorkspace` desde antes de listar hasta terminar;
   - la confirmación usa `clipboard.InteractiveTerminal` y `clipboard.TerminalConfirm`;
   - `receive --clipboard` termina `receiveAt` con un `clipboard.WriteData(ctx, mime, r)` nuevo, con `wl-copy --type <mime>` o `xclip -selection clipboard -t <mime> -i`, que no espera al hijo en segundo plano, igual que `WriteText`.
6. **CLI:** `yoby inbox list [<ws>]` y `yoby inbox clean [<ws>] [--older-than <dur>] [--all] [--yes]`, con `--json` global, en `internal/cli/interaction.go`; `receive` gana `--clipboard`.

## Risks / Trade-offs

- [El nombre `-1` existe por un instante antes de borrarse por repetido] → Solo lo ve un proceso del contenedor que mire `inbox/` en ese momento, y el borrado comprueba `dev:ino`.
- [Una `inbox/` con muchos archivos del mismo tamaño] → Solo se hashean los de igual tamaño. Cada contenido distinto del envío hace una búsqueda, así que un candidato se lee una vez por cada contenido distinto del mismo tamaño (también un archivo creado antes en el mismo envío); un contenido repetido en el envío no vuelve a buscar.
- [`TestRemoteSSH` depende del servidor de pruebas y de `YOBY_SSH_TARGET`] → Las pruebas unitarias del puerto remoto usan el ssh falso de `target_server_test.go`. La prueba real se corre con `YOBY_SSH_TARGET`, fuera del sandbox; si el servidor no está disponible, se registra en el handoff.
