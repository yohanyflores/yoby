## Why

En la validación del envío de archivos aparecieron tres faltas. Pegar la misma captura dos veces deja dos copias en `inbox/`. `inbox/` crece sin forma de limpiarla. Y lo que se trae con `yoby receive` hay que abrirlo a mano para pegarlo en otra aplicación.

## What Changes

- **`yoby send` no duplica:** si el contenido ya está en algún archivo de `inbox/`, aunque tenga otro nombre, reusa ese archivo y pega su ruta, sin dejar una copia nueva.
- **`yoby inbox list [<workspace>]`:** lista los archivos de `inbox/` con su tamaño y su fecha. Admite `--json`.
- **`yoby inbox clean [<workspace>]`:**
  - Por defecto borra lo que tiene más de 7 días; `--older-than` cambia el plazo y `--all` borra todo.
  - Pregunta en la terminal antes de borrar; sin terminal, o con `--json`, solo informa qué borraría, salvo con `--yes`.
  - La TUI lo usará después.
- **`yoby receive --clipboard`:** guarda el archivo donde hoy y además lo deja en el portapapeles del host. Una imagen va con su tipo, lista para pegar en otra aplicación; otro archivo, como referencia al archivo guardado.
- Todo funciona en local y en remoto.

## Non-goals

- Que la deduplicación evite transferir los bytes: el contenido se compara después de recibirlo.
- Limpiar `inbox/` automáticamente, sin un comando.
- Subcarpetas de `inbox/`: solo cuentan sus archivos de primer nivel.
- La pantalla de la TUI.

## Capabilities

### New Capabilities
- Ninguna.

### Modified Capabilities
- `interaccion`: contenido repetido en `inbox/`, listar y limpiar `inbox/`, y recibir al portapapeles.

## Impact

- **Código:**
  - `internal/commands`: `send`, `receive`, los comandos nuevos `inbox list` y `inbox clean`, y dos operaciones nuevas del puerto del target.
  - `internal/cli`: los comandos y flags nuevos.
  - `internal/sys/local`: la lectura, la comparación y el borrado anclados en `inbox/`.
  - `internal/sys/clipboard`: escribir una imagen o una lista de archivos en el portapapeles.
  - `internal/interaction`: el tipo de una imagen según su contenido y el plazo de `--older-than`.
- **ADR nuevo:** «Contenido repetido y limpieza de inbox», que complementa el ADR-0028 sin reemplazarlo.
