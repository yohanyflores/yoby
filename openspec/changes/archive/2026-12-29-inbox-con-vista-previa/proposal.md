# Proposal

## Why

La sección `inbox` de la ficha y del control solo lista nombres y limpia. Para saber qué es un archivo, usar su ruta o subir otro hay que salir a la terminal.

## What Changes

- **Vista previa** junto a la lista, que sigue al archivo elegido: la imagen, las primeras líneas del texto o, del resto, el tipo y el tamaño. En local y en remoto, también con el workspace apagado.
- **Copiar la ruta interna** (`/workspace/inbox/<nombre>`).
- **Copiar la ruta local**: en un servidor local, la real; en uno remoto, trae el archivo y copia dónde quedó.
- **Abrir en el host** con `⏎`, como `yoby receive --downloads --open`.
- **Subir** un archivo de este host, con el selector o desde el portapapeles.
- Limpiar deja `⏎` en la ficha y pasa al menú de acciones. En el control sigue en `c`.

**Non-goals**
- Comandos u opciones nuevas en la CLI.
- Vista previa de PDF, video o imágenes animadas.
- Subir carpetas o varios archivos con el selector, renombrar, o borrar un archivo suelto.
- Escribir en la sesión la ruta de lo que se sube.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `manager`: la pestaña `inbox` suma vista previa, rutas, abrir y subir, y `⏎` cambia.
- `control`: su sección `inbox` ofrece lo mismo.

## Impact

- `internal/commands` (vista previa, rutas, portapapeles, `Send`), el puerto del target y su copia remota (una lectura nueva), `internal/sys/local` (inbox), `internal/interaction` y `internal/tui`.
- Decisiones duraderas: [ADR-0048](../../../../docs/adr/0048-vista-previa-y-acciones-del-inbox.md). Dependencia nueva: `golang.org/x/image` (WebP y BMP).
