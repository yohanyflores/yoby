# Diseño: ícono propio de cada workspace

## Context

Las decisiones duraderas están en el [ADR-0042](../../../docs/adr/0042-icono-de-cada-workspace.md): de quién es el ícono, su valor por defecto calculado y que la familia sale siempre del proyecto. Aquí solo va cómo se implementa.

Hoy el ícono es solo del proyecto (`catalog.Project.Icon()`). Lo usan `applyDesktopEntry` en `internal/commands/open.go`, `project list` y el manager. El manager guarda los íconos en `m.icons` por id de proyecto, y la cabecera del formulario ya usa claves `raw:<estilo>:<semilla>`.

## Goals / Non-Goals

**Goals:** un solo lugar calcula el ícono de un workspace, y el manager lo recibe hecho de `workspace list` o de `Check`; el formulario solo compone la vista previa.

**Non-Goals:** cambiar el ícono desde la ficha del manager; tocar el formulario de proyecto.

## Decisions

- **El cálculo vive en el catálogo:** `Workspace.Icon(project Project) Icon` devuelve el declarado o `estilo del proyecto : id del workspace`. La semilla no tiene largo máximo (ADR-0042): se quita `maxIconSeed` de `ParseIcon`, así que el ícono resuelto siempre es válido y `ProjectIcon` lo dibuja sin cambios. Todos lo llaman con el proyecto ya cargado. Se descartó guardar el valor resuelto en `Workspace`, porque dejaría de seguir al proyecto.
- **`WorkspaceListItem.Icon`** (`icon` en `--json`, no en el texto, como en `project list`) trae el ícono resuelto. El manager pide la imagen con `commands.ProjectIcon(raw)` y la guarda con la clave `raw:<ícono>`, armada en una sola función: hoy `formHeader` pasa la clave ya armada a `formIconColor`, que le vuelve a anteponer `raw:`, y eso se corrige con la caché única. Así dos workspaces con el mismo ícono (`pr-32` y su proyecto) comparten la imagen, y el ícono del proyecto, que ya trae `project list`, usa la misma caché.
- **Escritura:** `workspace create --icon` escribe el campo solo si difiere del valor por defecto; el archivo lo arma `catalog.FormatWorkspaceTOML`, desde el plan de `internal/workspace/create.go`. `workspace edit` usa un editor de una línea, como `EditTargetTOML` (`setStringRootKey` + relectura), sin tocar el resto del archivo. Si `icon` no está en una sola línea, falla con `workspace.edit_unsupported`, como el de proyecto. Un `--icon` igual al valor por defecto se trata como `--no-icon`. «Sin cambios» se decide como en `project edit`: si el archivo ya tiene lo pedido pero no está commiteado (un corte antes del commit), se commitea.
- **`workspace edit` frente a otro comando sobre el mismo workspace:** la exclusión de un workspace vive en su target (ADR-0024), pero `edit` solo cambia la ficha del catálogo de este host, como `workspace settings` con `local.toml`: no se conecta al target y funciona con el target apagado. Como cada host tiene su clon del catálogo, el choque posible es en el mismo host. Hay un candado local de la ficha (`acquireLockFile` con un target propio, `_ficha`, que no choca con un id, y el id del workspace), que se toma sin esperar: si está tomado, `workspace.busy`. Lo toman los tres comandos que escriben la ficha, **al empezar su parte exclusiva y hasta terminar**: `edit`, antes de leer la ficha y hasta su commit; `delete`, junto a `connectWorkspace`, antes de revisar el trabajo, confirmar o tocar el target, y hasta su commit; y `create`, antes de escribir la ficha y hasta su commit o su reversión. `delete` y `create` conservan además la exclusión del target. Como `edit` nunca toma la del target, no puede haber un ciclo de espera. Se descartó tomar la exclusión del target: obligaría a conectarse para cambiar un ícono.
- **El formulario de workspace** suma dos campos después del nombre: `ícono`, una opción de una línea con los estilos (`←→`), y `semilla`, texto. Los dos siguen a su origen (el proyecto, el nombre) hasta que el usuario los toca, igual que hoy el nombre sigue al proyecto y a la rama. Se descartó un solo campo de texto `estilo:semilla`: obliga a conocer los estilos. El formulario compone su vista previa con sus campos, pero no decide el valor efectivo: siempre manda el ícono elegido con `SetIcon`, y es `WorkspaceCreate` (y su `Check`) quien lo valida y lo omite si coincide con el valor por defecto, y la validación previa (`Check`) rechaza una semilla inválida al aceptar, antes de crear.
- **Filas que se crean o fallaron:** todavía no están en `workspace list`, así que la fila pendiente guarda el ícono que devuelve `Check` (el formulario ya recibe su resultado en `formChecked`). Al reabrir el formulario para reintentar, se conservan, además de `named`, las marcas de familia y semilla tocadas, para no pisar lo que eligió el usuario.
- **Lo que se ve:** la cabecera del formulario y la lista, la vista previa y la ficha usan el ícono del workspace. La fila de la lista lleva dos íconos chicos (2×1): el del workspace, nuevo, delante de su nombre, y el del proyecto, donde está hoy, junto al nombre del proyecto. Las 3 columnas que suma salen del ancho que se reparte entre las columnas de la fila. La vista previa suma el ícono chico del proyecto delante de su nombre.

## Risks / Trade-offs

- [El color de un workspace ahora sale de su ícono, y el cuadro de color de la lista cambia para quien no ve imágenes] → es el comportamiento pedido: distinguir los workspaces.
- [Una semilla escrita en el formulario que no es kebab-case] → `Check` la rechaza al aceptar, con el mismo mensaje del catálogo, y el campo queda elegido.

## Migration Plan

No hay migración: los workspaces sin `icon` toman el valor calculado al leer. Volver a un yoby anterior exige quitar los `icon` de los workspaces (`workspace edit --no-icon`) y acortar a 64 caracteres las semillas de proyecto que lo superen, porque ese yoby rechaza las dos cosas.
