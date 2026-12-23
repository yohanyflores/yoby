# Manager: el día a día

## Why

Para entrar a un workspace hay que recordar su nombre y escribir un comando, y nada muestra de un vistazo qué está encendido ni qué se usó por última vez. El usuario eligió el diseño del manager ([prototipo](../../../docs/exploraciones/tui/prototipos/elegido/README.md)), y Codex y Agy lo revisaron. Esta es la primera de sus [cinco entregas](../../../docs/exploraciones/tui/prototipos/elegido/revision-respuesta.md): la que se usa todos los días.

## What Changes

- `yoby` sin argumentos, en una terminal, abre el manager.
- Lista de workspaces encendidos y últimos, con vista previa, el ícono del proyecto, filtro por labels y búsqueda.
- Abrir sin bloquear la pantalla, apagar con confirmación, y un menú con todas las acciones en `espacio`.
- Si abrir necesita una passphrase, el manager cede la terminal y vuelve.
- yoby registra la última apertura de cada workspace en este host.
- `yoby workspace list` muestra ese dato y acepta `--target` y `--no-state`.

## Non-goals

- Administrar entidades, crear, borrar y cambiar cuentas: entregas 2 a 5.
- Volver a una ventana ya abierta, el trabajo sin subir y la rama: hoy ningún comando los da.
- Elegir el ícono desde la pantalla.

## Capabilities

### New Capabilities

- `manager`: la pantalla interactiva de yoby.

### Modified Capabilities

- `workspaces`: última apertura y consultas parciales en el listado.
- `interfaz-de-comandos`: `yoby` sin argumentos.

## Impact

- `internal/tui` (nuevo), `internal/commands`, `internal/cli` e `internal/sys`. Dependencias: Bubble Tea v2, Lip Gloss v2 y DiceBear; `rsvg-convert` opcional. [ADR-0038](../../../docs/adr/0038-manager-de-la-tui.md) y [ADR-0039](../../../docs/adr/0039-dibujo-de-los-iconos.md).
- El binario pasa de 13 a unos 28 MB, también en la copia de cada servidor; la mitad de lo que crece son los estilos de los íconos.
