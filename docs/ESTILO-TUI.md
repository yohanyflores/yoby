# Guía de estilo de la TUI

Cómo se ven y se manejan el manager y el control. Antes de dibujar algo, se busca aquí el patrón y se reutiliza. Si falta uno, se agrega primero a esta guía como regla general, no como caso de una sola pantalla. Los colores y la guía de los grupos están en `internal/tui/styles.go`; el resto, en las funciones que se nombran.

![Filas y grupos en la sección túneles del control](estilo-tui/filas-y-grupos.svg)

## Colores

| Color | Estilo | Significa |
| :--- | :--- | :--- |
| Naranja de yoby | `sBrand` | Lo elegido, el cursor, las teclas y el borde de una ventana. Nunca un estado. |
| Verde | `sOK` | Funciona: en marcha, abierto, listo. |
| Azul | `sInfo` | En curso, o un dato de este host, como a dónde se reenvía un puerto. |
| Amarillo | `sWarn` | Funciona a medias o pide atención: reintentando, desactualizado, espera una respuesta. |
| Rojo | `sDanger` | Falló, se borra algo, o es de producción. |
| Gris apagado | `sMuted` | Apagado o cerrado, el detalle y las guías. |

- El color nunca va solo: siempre lo acompaña una palabra («abierto», «producción»).
- Un proyecto tiene su propio color, que solo se usa en su ícono y su nombre.

## Filas

Una fila lleva, en este orden: **marca, nombre, dirección si tiene, estado y avisos**.

- **Marca** de estado, de una celda: `●` funciona, `◐` en curso o reintentando, `○` apagado, `◌` falta algo para arrancar, `◆` está, pero no como se espera, `✕` falló. En una lista de comprobaciones, `✓`, `!` y `✕`. Una lista sin estados, como la de tareas, no la lleva.
- **Nombre** en negrita (`sBold`), con ancho fijo (`col`) para que los estados queden en columna.
- **Estado** en palabras, del color de su marca. Después, los avisos, separados con ` · `.
- **Detalle** debajo, en gris apagado, dos celdas a la derecha del nombre. Un aviso largo va también ahí, con su color.
- **La elegida** lleva fondo (`cSel`) y `▌` naranja a la izquierda.
- Un texto que no entra se parte en más líneas (`wrap`, o `hardWrap` si es una dirección o un comando); solo un nombre se corta con `…`. Todo se prueba a 80 columnas.

## Grupos

- **Título** en negrita gris (`sTitle`) y, a dos espacios, un dato en gris apagado: `encendidos  3`, `puerto 15432  3 destinos, uno a la vez`. No se elige ni lleva marca de estado: el estado es de las filas.
- **Las filas que son alternativas o partes de lo mismo** se unen con la guía de árbol (`groupItem`, `groupLast`), que también muestra dónde termina el grupo. Lo que ya dice el título no se repite en cada fila.
- **Una lista partida en dos**, como `encendidos` y `últimos`, lleva solo los títulos.
- Un grupo de un solo elemento no es un grupo: va como una fila suelta.
- En un panel de detalle, el título de cada parte se completa con una línea: `repositorios ─────`.

## Ventanas

![Ventana que confirma abrir un túnel de producción](estilo-tui/ventana.svg)

- Van centradas, con borde naranja y el título en el borde, sobre la pantalla apagada (`over`, `dim`).
- El título dice la acción y sobre qué: «abrir pedidos-prod, de producción».
- **Orden del texto:** qué va a pasar, qué se pierde o se reemplaza, y al final qué hace `⏎` y qué hace `esc`.
- **Confirmar:** solo lo que borra, corta algo en uso o toca producción. Lo que viene elegido es no hacerlo cuando hay botones. Si se pierde trabajo, se pide escribir el nombre.
- La pregunta queda siempre a la vista; lo largo de arriba se recorre con `↑↓`.

## Teclas

| Tecla | Hace |
| :--- | :--- |
| `⏎` | Lo principal de la fila elegida. |
| `espacio` | Todas las acciones de la fila. |
| `esc` | Vuelve, o cancela sin hacer nada. |
| `↑↓` y `j` `k` | Moverse. |
| `←→` | Cambiar de pestaña o de sección. |
| `n` | Nuevo. |
| `y` | Copiar: la ruta de un archivo, o entero lo que se está leyendo. |
| `r` | Volver a consultar. |
| `t` | Repetir en la terminal, si hace falta responder algo. |

- La barra de abajo muestra las teclas que sirven **ahora**, con un verbo cada una. Primero, `⏎`.
- Una acción con tecla propia también está en `espacio`, y todo se puede hacer con el mouse.
- Toda entrada de texto tiene cursor, `←→`, inicio, fin y suprimir.

## Estados de una pantalla y textos

- Cada lista define cómo se ve **cargando** («consultando…»), **vacía** (qué falta y con qué tecla se agrega) y **con error** (qué falló y qué tecla lo reintenta).
- Lo que está en curso lo dice su propia fila («abriendo…»); la pantalla no se bloquea.
- Los textos van en español, en minúscula en títulos y estados, sin códigos internos. Un aviso dice qué pasó y qué hacer.
- Nada inventado: lo que se muestra sale de un comando de yoby.
- Todo cambio visual se renderiza y se mira antes de entregarlo.

## Lo que todavía no la cumple

Se corrige en un cambio aparte ([ROADMAP](ROADMAP.md)); lo nuevo no lo copia.

- La barra del control muestra `m` para las acciones, aunque `espacio` ya funciona.
- Con una ventana abierta, la barra del control sigue con las teclas de la sección.
- `repos` titula cada repositorio como si fuera una fila y no usa la guía de árbol.
- Los botones de confirmar se dibujan de dos formas: `[ cancelar ]` en administrar y ` cancelar ` al borrar un workspace.
