## Why

Los agentes del workspace nombran archivos en pantalla (`internal/commands/inbox.go:42`, `out/diagrama.png`), pero para verlos hay que copiar la ruta y abrirla a mano. Y traer uno al host pide escribir un `yoby receive` completo. Desde la ventana del workspace, un gesto debería alcanzar para abrir o traer esa ruta.

## What Changes

- **`yoby view <ruta>[:línea]`:** abre la ruta con el editor en la sesión de zellij del workspace. El lugar por defecto es un panel flotante; también puede ir a la derecha, abajo o en una pestaña.
- **Rutas señaladas:** una ruta relativa se busca primero en la carpeta del panel con foco y después en los repositorios del workspace.
- **Ruta desde el portapapeles:** con `--from-clipboard`, la ruta sale del portapapeles del host (por ejemplo, la que copia yazi con `c c`). Se valida en el host antes de enviar nada.
- **`yoby receive --downloads`:** guarda en la carpeta de descargas del workspace (`~/Descargas/yoby/<ws>`) con un nombre libre.
- **`yoby receive --open`:** abre lo descargado en el host. Las imágenes, los PDF, el audio y el video van a su visor, y el texto al editor de texto. Cualquier otro tipo solo se descarga, y una notificación ofrece abrirlo como texto o mostrar la carpeta.
- **Atajos en la ventana de kitty:** con hints, `ctrl+alt+o` abre en el workspace, `ctrl+alt+d` descarga y abre, y `ctrl+alt+c` descarga y copia al portapapeles. Con `shift`, la ruta sale del portapapeles. Hay atajos extra para cada lugar, y todos se pueden cambiar.
- **`yoby workspace settings <ws>`:** muestra y cambia el lugar y la carpeta de descargas de un workspace, guardados en `local.toml`. Lo usará el panel del workspace.

## Non-goals

- ghostty, que no tiene hints: sus atajos de Hyprland quedan para después.
- Lanes: `view` no abre en la sesión de una lane.
- Hacer clicables las rutas o los links OSC 8 con el mouse.
- Limpiar la carpeta de descargas.
- La pantalla del panel del workspace.

## Capabilities

### New Capabilities
- Ninguna.

### Modified Capabilities
- `interaccion`: `view`, rutas señaladas, ruta desde el portapapeles, `receive --downloads` y `--open`, atajos de rutas en kitty y `workspace settings`.
- `catalogo`: la tabla `[interaction]` de `local.toml` y sus referencias a workspaces.

## Impact

- **Código:**
  - `internal/commands`: `view`, `receive` y `workspace settings`;
  - `internal/cli`: los comandos y flags nuevos;
  - `internal/terminal`: los atajos de kitty;
  - `internal/config`: el esquema y la escritura de `local.toml`;
  - `internal/interaction`: la lectura de rutas, la validación y los tipos;
  - `internal/sys`: abrir en el host y la carpeta de descargas.
- **ADR nuevo:** «Abrir y traer rutas del workspace», que complementa al ADR-0028.
