# ADR-0031: Abrir y traer rutas del workspace

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0046](./0046-worktrees-del-workspace.md)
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
  - **El portapapeles del host:** yoby lee el texto de `CLIPBOARD`. Como puede haberlo escrito el contenedor, o puede ser cualquier cosa que copió el usuario, antes de conectarse a nada se exige que tenga forma de ruta: una línea sin caracteres de control ni separadores de línea o párrafo de Unicode, de 4096 bytes o menos, y con una `/` o una extensión. Solo un texto así sale del host, y solo cuando el usuario pulsa el atajo.
- **Cómo se resuelve, en el contenedor.**
  - Una ruta absoluta se usa tal cual.
  - Una relativa se busca primero en la carpeta del panel con foco del único cliente de la sesión: `zellij action list-clients` da `terminal_N`, y el `pane_cwd` sale de la entrada de `zellij action list-panes --json` con `id` N que no es un plugin. Si ahí hay un archivo regular, gana. Si no, se busca en cada repositorio de `/workspace/repositories`, y ahí más de un candidato es ambiguo.
  - Un candidato cuenta solo si es un archivo regular para el usuario del contenedor, comprobado con `docker exec`. Así, una ruta solo alcanza lo que el contenedor ya ve. Si hay más de un candidato, se informan y no se elige ninguno.
- **Abrir en el workspace.**
  - Con `zellij action new-pane` (flotante o con `--direction`) o `zellij action new-tab`, dentro del contenedor, con un comando inicial fijo. No se usa `zellij action edit`, porque depende del `EDITOR` del servidor de zellij, que la imagen no define. Una prueba con la imagen v3 devolvió 0 sin abrir nada.
  - El comando fijo es `mise --cd /workspace exec -- sh -c '…'`, con las capas cargadas siempre desde `/workspace`, aunque el archivo esté fuera; la carpeta del archivo se toma dentro del script. Elige `$VISUAL`, después `$EDITOR` del entorno de mise del workspace, y si no hay ninguno, `nvim`, que trae la imagen. La línea y la ruta le llegan como argumentos, nunca dentro del script.
  - **Éxito.** El id que devuelve zellij solo acredita que el panel se creó. Antes de crearlo, yoby comprueba que el editor elegido existe en el entorno de mise del workspace. Después, que el panel de ese id, o un panel de esa pestaña, sigue vivo. Si no, falla, porque con `--close-on-exit` un editor que no arranca deja la sesión como estaba (lo comprobó la revisión del plan).
  - Ningún lugar cierra ni reemplaza un panel que ya estaba.
  - Solo con exactamente un cliente conectado, que es el que dio la orden.
  - Un archivo binario no se abre en el editor.
- **Traer al host.**
  - Con el transporte de `receive` del ADR-0028, hacia la carpeta de descargas del workspace, que crea el adaptador del host.
  - Si el nombre está ocupado, se reintenta con `-1`, `-2`… el renombrado que no reemplaza, sobre el mismo temporal, que solo se borra si se agotan los intentos.
  - El archivo queda como mucho con `0644`, recortado por la umask del usuario: nunca ejecutable.
  - **La exclusión del workspace** se mantiene hasta publicar el archivo y, con `--clipboard`, copiarlo. Abrir en el host y mostrar la notificación ocurren después de soltarla, también si fallan, porque una notificación con botones espera al usuario.
- **Abrir en el host.**
  - yoby decide el tipo por las firmas del contenido y exige que la extensión del nombre publicado corresponda a ese tipo. El texto se valida en el archivo entero: UTF-8 válido y sin bytes nulos. No le pregunta al escritorio, porque sus herramientas no coinciden: en el host de desarrollo, `xdg-mime` dio `text/plain` para un `.sh` y `text/x-shellscript` para un `.txt` con shebang. `xdg-open` elige la aplicación por su cuenta.
  - **Con `xdg-open`:** imágenes, PDF, audio y video, en una lista cerrada de formatos.
  - **Un tipo con visor gana al texto:** un PDF puede ser solo ASCII y debe ir a su visor. Que un texto con la firma y la extensión de un tipo con visor llegue al visor no le da al contenedor un poder nuevo: ese visor ya recibe sus archivos de ese tipo. Por la misma razón, la firma de un contenedor como MP4 (`ftyp`) no exige además una marca conocida.
  - **El texto** (UTF-8 sin bytes nulos) que no es de un tipo con visor se abre siempre con la aplicación de `text/plain` del escritorio (`xdg-mime query default text/plain`, lanzada con `gtk-launch`), nunca con la de su propio tipo, que para un script o un HTML podría ejecutarlo.
  - **Un SVG** (texto con extensión `.svg`) se previsualiza con la aplicación de `image/png`, lanzada con `gtk-launch`, nunca con la de `image/svg+xml`: suele ser un navegador, que ejecutaría el JavaScript de un archivo que controla el contenedor. Si la de `image/png` es un navegador (categoría `WebBrowser` en su `.desktop`) o no existe, no se abre. «Abrir como texto» tampoco lanza un navegador: si la aplicación de `text/plain` lo es, no se abre. El código se ve con `yoby view`.
  - **Lo demás no se abre.** Una notificación con botones ofrece abrirlo como texto o mostrar la carpeta.
  - **Las notificaciones** dicen qué pasó y en qué workspace, y en lenguaje llano qué archivo, dónde quedó y qué hacer, sin códigos de error ni tipos MIME: son para quien acaba de pulsar un atajo; los códigos están en `--json`. Un `view.binary` ofrece «Descargar y abrir», que corre el mismo `receive --downloads --open`.
- **Configuración.**
  - Va en `local.toml`, en `[interaction]`, con una tabla por workspace que la reemplaza. La carpeta de descargas es una ruta de cada máquina, y yoby ya escribe ese archivo sin commits ni catálogo.
  - `yoby workspace settings` la lee y la cambia, y la usará el panel del workspace.
  - **Atajos.** Van a la línea `-o map` de kitty, así que solo se aceptan letras minúsculas, dígitos, `+`, `_` y `-`, sin un `-` al principio: un espacio permitiría agregar acciones, y un `-` inicial kitty lo lee como opción de `map`.
  - **El programa de cada atajo** termina en `--`, para que la ruta elegida nunca se lea como opción.
  - **El binario de yoby** se cita en la línea, pero kitty expande variables en dos lecturas. Por eso los atajos de rutas solo se agregan si su ruta tiene letras, dígitos, `/`, `.`, `_`, `+` y `-`.

## Consecuencias

- **Positivas:**
  - El contenedor no gana ningún poder en el host. Solo puede mostrar rutas de sus propios archivos. yoby solo despacha por tipo los formatos de la lista, y para esos, `xdg-open` elige la aplicación del escritorio. El texto va siempre a la aplicación de `text/plain`.
  - Abrir y traer comparten la resolución de rutas, en local y en remoto.
  - No hace falta ningún proceso que vigile, ni un canal nuevo.
- **Negativas / Trade-offs:**
  - Si el usuario copió una contraseña con `/` o con forma de extensión y pulsa el atajo, ese texto viaja a su target como ruta. Se acepta, porque el gesto es explícito y el target es suyo, y lo dice la ayuda del comando. Lo copiado nunca se repite en un mensaje: ni el texto rechazado ni una ruta copiada que no se encuentra.
  - Una ruta relativa que no está en la carpeta del panel ni en un repositorio no se encuentra.
  - Los hints son solo de kitty: ghostty queda sin atajos de rutas.
  - Un documento de oficina, un archivo comprimido o cualquier tipo fuera de la lista no se abre directo: pide un clic en «Mostrar carpeta».
- Complementa el ADR-0028: la recepción, el portapapeles y los atajos de kitty siguen sus reglas.
