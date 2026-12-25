# Propuesta: ícono propio de cada workspace

## Why

Los workspaces heredan el ícono de su proyecto ([ADR-0037](../../../docs/adr/0037-labels-e-icono-de-los-proyectos.md)), así que dos del mismo proyecto (`pr-32` en `laptop` y `pr-32-srv` en `srv`) se ven iguales en la barra del escritorio, y el usuario tiene que leer el título para encontrar su ventana. El ícono existe para reconocerla al instante. Se probaron marcas de color (marco, bolita, rombo) y se descartaron: con poca superficie, dos colores parecidos se confunden.

## What Changes

- Cada workspace tiene su propio ícono, `estilo:semilla` de DiceBear. Si no declara uno, es **la familia del ícono de su proyecto con el nombre del workspace como semilla**. Los workspaces que ya existen pasan a ese valor sin cambiar su archivo.
- La ventana del workspace (su entrada de escritorio) usa el ícono del workspace, no el del proyecto.
- `yoby workspace create --icon` y un comando nuevo, `yoby workspace edit <ws> --icon | --no-icon`. `workspace list --json` informa el ícono.
- El formulario de workspace del manager tiene un campo para el ícono: la familia (por defecto, la del proyecto) y la semilla (por defecto, el nombre).
- El manager muestra el ícono del workspace en la lista (delante de su nombre), la vista previa y la ficha, y conserva el del proyecto junto a su nombre en la lista y en la vista previa.

**Non-goals:** íconos con imágenes propias; cambiar el ícono desde el manager después de crear el workspace (va con la entrega de administrar; mientras, con `workspace edit`); labels por workspace.

## Capabilities

### New Capabilities
- Ninguna.

### Modified Capabilities
- `catalogo`: el ícono de un workspace en su archivo y su valor por defecto; la semilla de un ícono, también la del proyecto, deja de tener el límite de 64 caracteres.
- `workspaces`: `--icon` en `workspace create`, `workspace edit` y el ícono en `workspace list`.
- `terminal`: la entrada de escritorio usa el ícono del workspace.
- `manager`: el campo del ícono en el formulario de workspace y qué ícono se ve en la lista, la vista previa y la ficha.

## Impact

`internal/catalog` (campo `icon` del workspace, valor por defecto), `internal/workspace` (el archivo que escribe el plan de creación), `internal/commands` (`workspace create|edit|list`, entrada de escritorio en `open`), `internal/cli` (`workspace create --icon` y `workspace edit`) e `internal/tui` (formulario, lista, vista previa y ficha). Un ADR nuevo reemplaza en parte el ADR-0037 (herencia del ícono); el ADR-0041 sigue igual, porque solo dice que la ventana lleva «su ícono».
