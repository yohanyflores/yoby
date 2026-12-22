# Editor del workspace para zellij y git

## Why

En el modo scroll de zellij, la tecla `e` debería abrir el historial del panel en el editor, y no hace nada. El servidor de zellij arranca sin mise activado, no ve el `EDITOR` del perfil y busca `vi`, que no está en la imagen. Un `git commit` sin `EDITOR` en las capas falla por lo mismo.

## What Changes

- La imagen de experiencia trae el comando `yoby-editor`, que abre los archivos con el editor del workspace: `VISUAL` o `EDITOR` de las capas de mise, o `nvim`.
- La imagen fija `EDITOR=yoby-editor` como valor por defecto.

## Non-goals

- Cambiar atajos o textos de la barra de zellij.
- Abrir el historial en la posición del scroll.
- Modificar la configuración de zellij del perfil.
- Instalar `vi` en la imagen.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `experiencia`: editor por defecto de la imagen.

## Impact

- `experience/Dockerfile` y un script nuevo; hace falta publicar una versión nueva de la experiencia. El código de yoby no cambia, salvo el digest fijado.
- Un ADR nuevo: [ADR-0034](../../../../docs/adr/0034-editor-por-defecto-de-la-experiencia.md).
