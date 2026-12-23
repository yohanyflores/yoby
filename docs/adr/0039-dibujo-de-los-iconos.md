# ADR-0039: Dibujo de los íconos

- **Estado:** Propuesto
- **Fecha:** 2026-12-23

## Contexto

El [ADR-0037](./0037-labels-e-icono-de-los-proyectos.md) guarda el ícono como estilo y semilla de DiceBear, y deja para quien lo dibuje cómo hacerlo y de dónde sale el color. DiceBear genera un SVG, y una terminal muestra píxeles. El binario se compila con `CGO_ENABLED=0`.

## Opciones Consideradas

**De SVG a píxeles**, comparadas con `rsvg-convert` sobre los 69 estilos y dos semillas (138 imágenes):

1. **`srwiley/oksvg`** (Go, BSD) — Sin nada que instalar / no dibuja tres estilos, y 49 de las 132 imágenes restantes difieren más de un 5 %, entre ellas las de `shapes`, el estilo por defecto.
2. **`tdewolff/canvas`** (Go) — Sin nada que instalar / no falla, pero en los ocho estilos mirados sale solo el fondo o una parte del dibujo.
3. **`kanrichan/resvg-go`** (WebAssembly) — Usa resvg, un motor completo / GPL v3 y sin versiones desde 2023.
4. **`rsvg-convert`** (binario del sistema) — Dibuja bien y es el criterio del [ADR-0002](./0002-lenguaje-y-runtime-del-launcher.md) para los procesos externos / hay que tenerlo instalado.

**De píxeles a la terminal**

1. **Protocolo de kitty escrito por yoby**, como en el prototipo — Control total / subir, borrar y volver a subir en cada cambio de pantalla, y nada fuera de kitty y ghostty.
2. **Las imágenes de Bubble Tea** — Detecta qué admite la terminal (kitty, Sixel, iTerm2), con bloques de color como respaldo, y las retira al salir o al ceder la terminal / depende de cómo lo resuelva la librería.

## Decisión

Elegimos **`rsvg-convert`** y **las imágenes de Bubble Tea**.

- **El SVG** lo genera la librería oficial de DiceBear para Go, con todos sus estilos dentro del binario, sin red. Lo hace `internal/icon`, código puro.
- **`rsvg-convert` es opcional.** Sin él no hay imagen: se muestra un cuadro del color del proyecto.
- **El color** sale del texto del SVG, sin dibujarlo, así que existe siempre: el relleno más usado que se distinga del fondo oscuro, y si no hay ninguno, un gris.
- **El ícono chico** (dos celdas) solo es imagen si la terminal dibuja imágenes de verdad: en bloques serían cuatro puntos, y el cuadro de color se reconoce mejor.
- **Sin caché en disco:** dibujar uno lleva unas centésimas de segundo, y se hace después de mostrar la lista.
- **Los estilos van como los publica DiceBear**, sin comprimir. Comprimirlos ahorraría unos 6 MB del binario a cambio de un archivo generado que hay que mantener.

## Consecuencias

- **Positivas:** Los 69 estilos se ven como en el sitio de DiceBear. yoby no tiene código de protocolos gráficos. Ningún ícono puede impedir que el manager funcione.
- **Negativas / Trade-offs:** El binario crece unos 14 MB contando Bubble Tea, y ese es también el que se copia a cada servidor. Quien no tenga `librsvg` ve cuadros de color. El color de un ícono puede cambiar si cambia la versión de DiceBear.
