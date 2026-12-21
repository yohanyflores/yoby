# ADR-0031: Abrir y traer rutas del workspace

- **Estado:** Propuesto
- **Fecha:** 2026-12-20

## Contexto

Los agentes del workspace nombran archivos en pantalla, y el usuario quiere abrirlos en la sesión o traerlos al host con un gesto, desde la ventana del workspace. Hay tres restricciones:
- **El contenedor no puede ordenarle nada al host.** Solo le escribe texto al portapapeles por OSC 52 ([ADR-0028](./0028-envio-y-recepcion-de-archivos.md)).
- **Lo que se ve en pantalla lo controla el contenedor:** puede imprimir cualquier ruta.
- **El intento con clics no funcionó.** zellij captura el mouse, una ruta en texto plano no es un link, y un link `file://` lo abre el host, donde esa ruta no existe.

## Opciones Consideradas

1. **Clics sobre links OSC 8 o rutas, interceptados por la terminal:** depende del mouse que zellij captura, y del contenedor, que tendría que marcar cada ruta como link.
2. **Un canal del contenedor hacia el host** (una carpeta vigilada o una secuencia propia): exige un proceso que vigile, o que yoby se meta en el flujo de la terminal, y le da al contenedor una forma de pedir acciones en el host.
3. **Que el usuario señale la ruta desde el host:** eligiéndola en pantalla con hints de kitty, o copiándola al portapapeles. El host decide qué hacer con ella.

## Decisión

Elegimos la **opción 3**.

- **Cómo se señala la ruta.**
  - **kitty, con hints:** el usuario elige una ruta visible en la ventana, y kitty corre en segundo plano el binario de yoby que abrió la ventana, con la ruta como argumento. Esa ventana es su propio proceso de kitty, con el entorno del workspace, así que el comando sabe a qué workspace va, igual que `ctrl+alt+v`.
  - **El portapapeles del host:** yoby lee el texto de `CLIPBOARD`. Como puede haberlo escrito el contenedor, o puede ser cualquier cosa que copió el usuario, antes de conectarse a nada se exige que tenga forma de ruta: una línea sin caracteres de control, de 4096 bytes o menos, y con una `/` o una extensión. Solo un texto así sale del host, y solo cuando el usuario pulsa el atajo.
- **Cómo se resuelve, en el contenedor.**
  - Una ruta absoluta se usa tal cual.
  - Una relativa se busca primero en la carpeta del panel con foco del único cliente de la sesión, con `zellij action list-clients` y el `pane_cwd` de `zellij action list-panes --json`. Después se busca en cada repositorio de `/workspace/repositories`.
  - Un candidato cuenta solo si es un archivo regular para el usuario del contenedor, comprobado con `docker exec`. Así, una ruta solo alcanza lo que el contenedor ya ve. Si hay más de un candidato, se informan y no se elige ninguno.
- **Abrir en el workspace.**
  - Con `zellij action edit` dentro del contenedor, en la sesión del workspace, con su editor. Va en un panel flotante, junto al panel con foco (`--direction`) o en una pestaña nueva.
  - Solo con exactamente un cliente conectado, que es el que dio la orden.
  - Un archivo binario no se abre en el editor.
- **Traer al host.**
  - Con el transporte de `receive` del ADR-0028, hacia la carpeta de descargas del workspace.
  - Si el nombre está ocupado, se prueba con `-1`, `-2`… al publicar con el renombrado que no reemplaza.
  - El archivo queda con `0644`.
- **Abrir en el host.**
  - yoby decide el tipo por las firmas del contenido y exige que la extensión corresponda a ese tipo. No le pregunta al escritorio, porque sus herramientas no coinciden: en el host de desarrollo, `xdg-mime` dio `text/plain` para un `.sh` y `text/x-shellscript` para un `.txt` con shebang. `xdg-open` elige la aplicación por su cuenta.
  - **Con `xdg-open`:** imágenes, PDF, audio y video, en una lista cerrada de formatos.
  - **El texto** (UTF-8 sin bytes nulos) se abre siempre con la aplicación de `text/plain` del escritorio (`xdg-mime query default text/plain`, lanzada con `gtk-launch`), nunca con la de su propio tipo, que para un script o un HTML podría ejecutarlo.
  - **Lo demás no se abre.** Una notificación con botones ofrece abrirlo como texto o mostrar la carpeta.
- **Configuración.**
  - Va en `local.toml`, en `[interaction]`, con una tabla por workspace que la reemplaza. La carpeta de descargas es una ruta de cada máquina, y yoby ya escribe ese archivo sin commits ni catálogo.
  - `yoby workspace settings` la lee y la cambia, y la usará el panel del workspace.
  - Los atajos van a la línea `-o map` de kitty, así que solo se aceptan letras minúsculas, dígitos, `+`, `_` y `-`: un espacio permitiría agregar acciones a kitty.

## Consecuencias

- **Positivas:**
  - El contenedor no gana ningún poder en el host. Solo puede mostrar rutas de sus propios archivos, y nada se abre en el host con una aplicación que pueda ejecutarlo.
  - Abrir y traer comparten la resolución de rutas, en local y en remoto.
  - No hace falta ningún proceso que vigile, ni un canal nuevo.
- **Negativas / Trade-offs:**
  - Si el usuario copió una contraseña con `/` o con forma de extensión y pulsa el atajo, ese texto viaja a su target como ruta. Se acepta: el gesto es explícito, y el target es suyo.
  - Una ruta relativa que no está en la carpeta del panel ni en un repositorio no se encuentra.
  - Los hints son solo de kitty: ghostty queda sin atajos de rutas.
  - Un documento de oficina, un archivo comprimido o cualquier tipo fuera de la lista no se abre directo: pide un clic en «Mostrar carpeta».
- Complementa el ADR-0028: la recepción, el portapapeles y los atajos de kitty siguen sus reglas.
