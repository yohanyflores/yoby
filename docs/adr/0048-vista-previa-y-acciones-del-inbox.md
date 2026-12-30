# ADR-0048: Vista previa y acciones del inbox en la TUI

- **Estado:** Aceptado
- **Fecha:** 2026-12-29

## Contexto

La ficha y el control van a mostrar el contenido de los archivos de `inbox/`, copiar sus rutas y subir otros. `inbox/` la escribe el contenedor, así que nombres y contenidos no son confiables, y ahora los procesa yoby en el host. Además, la TUI ocupa la terminal, donde `send` pregunta antes de enviar una lista de archivos del portapapeles ([ADR-0028](./0028-envio-y-recepcion-de-archivos.md)).

## Opciones Consideradas

**De dónde sale la vista previa**

1. **`receive` a un temporal** — Reusa todo / necesita el contenedor en marcha y la exclusión del workspace, y trae el archivo entero.
2. **Una lectura nueva del puerto del target, con tope** — Funciona con el workspace apagado y trae solo lo que se muestra / una operación más en la copia remota de yoby.

**Cómo se dibuja una imagen**

1. **Solo la biblioteca estándar de Go** — Sin dependencias / solo PNG, JPEG y GIF.
2. **Sumar `golang.org/x/image`** — También WebP y BMP, y lo mantiene el equipo de Go / una dependencia más que procesa contenido no confiable.

**Un SVG**

1. **Mostrarlo como texto** — No procesa nada / no se ve el dibujo.
2. **`rsvg-convert`**, como los íconos ([ADR-0039](./0039-dibujo-de-los-iconos.md)) — Se ve / un proceso del host recibe un documento que controla el contenedor.

## Decisión

Elegimos la **lectura nueva del puerto**, **`golang.org/x/image`** y **`rsvg-convert`**.

- **Lectura.** Se abre el archivo por el descriptor de `inbox/`, sin seguir enlaces, y solo si es regular y sigue siendo el que se listó (`dev:ino`, tamaño y fecha). No necesita el contenedor ni toma la exclusión. Primero se leen 64 KiB; el resto, solo si es una imagen que se dibuja.
- **Topes de una imagen:** 10 MiB y 40 megapíxeles, estos leídos de su encabezado antes de decodificarla. Si los supera o no se puede leer, se muestran su tipo y su tamaño.
- **Un SVG** (un XML cuyo primer elemento es `svg`) se dibuja con `rsvg-convert`, hasta 1024 píxeles por lado y con fondo blanco. El documento va por la entrada estándar, sin una ruta de base: así librsvg no lee los archivos del host que nombre. El proceso tiene 3 s y 1 GiB de memoria, tope que se pone antes de darle el documento, porque una imagen comprimida dentro de un SVG de 1 MB llegó a ocupar 2,7 GB. Si pesa más de 10 MiB, falta `rsvg-convert` o no puede con él, se ven sus primeras líneas y por qué.
- **El texto** va con los caracteres de control escapados: nada del archivo llega como secuencia a la terminal.
- **Rutas.** Un nombre con caracteres de control no se copia: al pegarlo en una shell, un salto de línea ejecutaría lo que sigue.
- **Subir desde la TUI solo sube.** No escribe la ruta en la sesión ni toca el portapapeles: el panel con foco no está a la vista de quien sube.
- **Confirmar una lista del portapapeles** se hace en una ventana de la TUI, que cumple la regla del ADR-0028: muestra las rutas reales, y se envían exactamente esas; si la terminal es tan chica que no se ven, no se puede confirmar. Se abren sin seguir enlaces y sin volver a leer el portapapeles. Una imagen se envía sin confirmar, y si al enviarla el portapapeles ya tiene otra cosa, falla.
- **Un enlace elegido con el selector** se confirma igual, con el archivo al que apunta: pudo ponerlo un workspace en un repositorio montado.
- **Traer y abrir** usan `receive --downloads`, y comprueban antes que el archivo de `inbox/` sigue siendo el que se listó y que esa carpeta es la que el contenedor tiene montada, de donde se lee. Necesitan el contenedor en marcha, y un nombre ocupado usa otro libre.

## Consecuencias

- **Positivas:** Se ve qué hay en `inbox/` sin traerlo ni encender el workspace. El binario crece unos 270 KB.
- **Negativas / Trade-offs:** `golang.org/x/image` es una dependencia más. Un WebP animado y las variantes raras de BMP no se ven. Sin `librsvg`, un SVG se ve como texto. Traer dos veces el mismo archivo deja dos copias en descargas. Subir, traer y abrir no funcionan con el workspace apagado.
