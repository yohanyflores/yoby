## Why

Desde el manager se abren, se apagan y se ajustan workspaces, pero para crear uno, para borrarlo o para crear el proyecto que necesita hay que salir al CLI. Con un catálogo sin proyectos, el manager solo nombra comandos. Es la segunda parte de la segunda entrega del manager, hacia la meta de manejar todo desde la TUI.

## What Changes

- **Nuevo workspace** (`n`, y en `espacio`): un formulario con proyecto, target, identidad, rama opcional y nombre sugerido. Crea el workspace como `yoby workspace create` sin bloquear el manager, y al terminar lo abre. Si falla, la fila queda con el error y `⏎` vuelve al formulario. Si la llave pide su passphrase, cede la terminal, igual que al abrir.
- **Nuevo proyecto** (en `espacio`, desde el campo proyecto del formulario anterior, y como primer paso cuando no hay ninguno): nombre, labels, identidades, repositorios (una URL, o una carpeta de este host elegida con el selector de carpetas, `ctrl+f`) y estilo del ícono, con su vista previa. Lo crea como `yoby project create`.
- **Borrar** (`espacio`, `d`): muestra la revisión de `yoby workspace delete` y pide confirmar eligiendo «borrar», con «cancelar» elegida de entrada. Si se perdería trabajo, pide escribir el nombre del workspace. Borra sin bloquear el manager.
- Los formularios ofrecen solo lo que el filtro deja ver, y un proyecto nuevo lleva por defecto las labels del filtro.
- Salir espera o cancela también las creaciones y los borrados en curso.

## Non-goals

- Editar o borrar proyectos, la ficha del proyecto, y crear targets o identidades: son de la entrega de administrar. Si falta un target o una identidad, el formulario remite al CLI.
- Un avance de la creación por pasos: `workspace create` no lo informa.
- Crear varios workspaces a la vez, y crear un workspace sin abrirlo.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `manager`: crear un workspace y un proyecto con formularios, borrar un workspace, el catálogo sin proyectos, salir con creaciones o borrados en curso, y la ayuda.

## Impact

- `internal/tui`: los formularios, la confirmación del borrado, filas que se están creando o borrando, teclas, mouse y ayuda. Reutiliza el selector de carpetas.
- `internal/commands`: sin comandos nuevos. `ProjectCreate` y `WorkspaceCreate` suman validar sin escribir, para que la TUI no copie sus reglas; se exportan la validación de los repositorios y la lista de estilos del ícono. El manager usa además `WorkspaceDelete`, `TargetList` e `IdentityList`.
- Sin ADR nuevo: sigue el [ADR-0038](../../../docs/adr/0038-manager-de-la-tui.md) y el [ADR-0033](../../../docs/adr/0033-apagar-y-borrar-workspaces.md).
