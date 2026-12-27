## Context

La lista de administrar (`adminList` en `internal/tui/admin_view.go`) dibuja una fila por línea con `admLine`, registra una zona del mouse de una línea por fila (`addHit(..., y, y, "arow", id)`) y desplaza con `scroll(n, at, room)`, que cuenta en líneas. Los íconos tienen dos tamaños (`smallW×smallH` = 2×1 y `bigW×bigH` = 8×4, en `icon.go`); el grande se recorta con `cut` cuando la ventana del manager no lo deja entero, y el chico solo se dibuja si entra completo (`images`). La maqueta está en `docs/exploraciones/tui/prototipos/filas-dos-lineas/`.

## Goals / Non-Goals

**Goals:** que la elección entre una y dos líneas sea estable (no salta al buscar ni al moverse) y que todo lo que hoy cuenta en filas (desplazamiento, zonas del mouse, posición de las imágenes) siga correcto con filas de dos líneas.

**Non-Goals:** generalizar a filas de N líneas o a las otras entidades.

## Decisions

1. **La forma se decide por entidad y por dibujo, con los elementos a la vista sin la búsqueda** (`adminAll`, no `adminRows`). Dos líneas si `2·len(all) ≤ alto útil` o si el alto de la terminal es ≥ 36. El alto útil es el de la lista sin las líneas de mensaje. Alternativa descartada: decidir con las filas que deja la búsqueda; la lista cambiaría de forma mientras se escribe.
2. **`scroll` sigue contando en filas lógicas**: con dos líneas, se le pasa `room/2`, y las líneas de «↑/↓ n más» siguen ocupando una línea cada una (se reservan antes de dividir). Así el elegido siempre queda a la vista sin una función nueva.
3. **Una zona del mouse de dos líneas por fila** (`addHit(x0, x0+w, y, y+1, "arow", id)`): el clic, el doble clic y la rueda ya trabajan con la zona, no con la línea.
4. **Ícono intermedio como tercer tamaño** (`midW×midH` = 4×2) con el mismo camino que el grande: imagen si la terminal la dibuja nítida, recortada con `cut` si la ventana no la deja entera, y si no, un bloque `████` de su color en las dos líneas. Se generaliza `cut` para recibir el tamaño en vez de suponer el grande.
5. **Las filas de dos líneas se arman aparte** (una función para workspaces y otra para proyectos que devuelven las dos líneas), sin tocar `adminRowSegs`, que sigue sirviendo a la forma de una línea y a las otras tres entidades. La cuenta a la derecha de la primera línea pasa al final de la segunda si no entra junto al nombre.

## Risks / Trade-offs

- [En 80×24 la segunda línea se corta casi siempre] → Es lo esperado; la ficha lo dice entero, y con muchas filas la regla vuelve a una línea.
- [Con 17 a 32 elementos en una terminal de 36 filas o más, la lista en dos líneas se desplaza más que en una] → Es la regla de la maqueta; si molesta al validarla en vivo, se ajusta el umbral sin cambiar el resto.
- [Las imágenes intermedias son más que las chicas (más datos al terminal)] → Se piden con la misma clave que el ícono (`res.Image` ya cargada); solo cambia el tamaño de celda, igual que el grande.
