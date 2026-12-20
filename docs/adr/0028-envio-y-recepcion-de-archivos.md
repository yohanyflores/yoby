# ADR-0028: Envío y recepción de archivos

- **Estado:** Aceptado
- **Fecha:** 2026-12-20

## Contexto

El [ADR-0006](./0006-interaccion-entre-host-y-workspace.md) fijó `yoby send` y `yoby receive` con `cp` en local y `scp` en remoto, hacia `workspaces/<ws>/inbox/`. Después cambiaron dos cosas:

- El contenedor puede escribir `inbox/`, y el [ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md) prohíbe que yoby escriba por ruta en una carpeta así. Un `cp` o un `scp` siguen un enlace plantado por el contenedor y escriben fuera de la carpeta, en el target.
- El [ADR-0023](./0023-yoby-en-el-target-remoto.md) hace que todo lo del target pase por la copia de yoby del target, y limita qué viaja en la línea de comandos remota.

Además, el usuario quiere enviar desde el portapapeles las capturas y los archivos que copió en su gestor de archivos, con un atajo de teclado.

## Opciones Consideradas

1. **`scp` hacia `inbox/`, como decía el ADR-0006:** es simple, pero sigue enlaces, escribe por ruta en una carpeta del contenedor y se salta la copia de yoby.
2. **Operaciones del protocolo del target en trozos:** usa el canal que ya existe, pero cada trozo va en base64 dentro de un JSON y hay que retener un descriptor entre llamadas. Además, cada mensaje tiene un tope de 64 MiB.
3. **Subcomandos ocultos de la copia de yoby, con los bytes por la entrada y la salida de un `ssh` propio**, como el `attach` remoto. No tiene tope de tamaño, la escritura es anclada en la copia y en local corre el mismo código en el mismo proceso. Su costo es una conexión SSH más por envío.

## Decisión

Elegimos la **opción 3**.

- **Transporte.**
  - **En local,** yoby escribe y lee en el mismo proceso.
  - **En remoto,** el host ejecuta `ssh -T -a -o ControlPath=none -- <alias> <script fijo> <copia> <subcomando oculto>`. La línea de comandos no lleva datos del usuario: solo el nombre fijo del subcomando.
  - La salida de la copia empieza con la marca del protocolo, y el host descarta el ruido previo de la shell de login con el mismo tope (ADR-0023).
  - **Envío:** el pedido va enmarcado (tamaño y JSON) por la entrada estándar. Lleva la raíz, el workspace, los nombres propuestos y el tamaño de cada archivo, y le siguen los bytes. El resultado vuelve enmarcado.
  - **Recepción:** la respuesta va enmarcada, con el tamaño o un error tipado, y le siguen los bytes.
  - Esto amplía lo que el ADR-0023 permite en la línea de comandos remota con estos dos subcomandos, sin datos del usuario en ella.
- **Escritura en `inbox/`.**
  - Se ancla a la carpeta `inbox/` del workspace, abierta sin seguir enlaces.
  - Cada archivo se crea con `openat` y `O_CREAT|O_EXCL|O_NOFOLLOW`, con permisos `0644`. Si el nombre está ocupado, aunque sea por un enlace, se prueba el siguiente (`-1`, `-2`…, hasta un tope). Nunca se reemplaza ni se sigue lo que se encuentra.
  - Si la copia falla a la mitad, el archivo creado se borra con `unlinkat` sobre la carpeta anclada, solo si sigue siendo el mismo (`dev:ino`).
- **Nombres.**
  - **Archivo:** su nombre original, reducido a letras, dígitos, `.`, `_` y `-`. El resto de los caracteres pasa a `-`, y un nombre vacío o que empieza con `.` recibe un prefijo.
  - **Imagen del portapapeles:** `clipboard-<AAAAMMDD>-<HHMMSS>.<ext>`, con la extensión del tipo MIME.
  - Como los nombres no tienen espacios ni comillas, las rutas se escriben en la sesión sin escapar.
- **Recepción.**
  - Se lee dentro del contenedor, como su usuario, con `docker exec`: un enlace solo alcanza lo que el contenedor ya ve. Si la ruta no es un archivo regular, se rechaza.
  - Los bytes llegan por un flujo aparte de la salida de errores y no se acumulan en memoria. El tamaño se informa antes de los bytes.
  - En el host se escriben en un temporal de la carpeta de destino. Solo con el tamaño correcto y la lectura terminada bien, se publica con un renombrado que no reemplaza (`renameat2` con `RENAME_NOREPLACE`). Si no, el temporal se borra.
- **Portapapeles.**
  - Solo yoby lee el portapapeles del host, en el host y a pedido del usuario: la selección `CLIPBOARD`, con `wl-paste` en Wayland y `xclip -selection clipboard` en X11.
  - Las ventanas que abre yoby permiten que la sesión escriba en el portapapeles (OSC 52) y le niegan la lectura: en kitty con `clipboard_control`, en ghostty con `clipboard-write` y `clipboard-read`.
  - **Una lista de archivos del portapapeles no es confiable,** porque la sesión puede escribir en el portapapeles (kitty acepta tipos MIME arbitrarios con `write-clipboard`). Sus archivos solo se envían después de que el usuario confirme en el host la lista con las rutas reales: en la terminal si la hay, y si no, en una notificación con botones. Sin una forma de confirmar, no se envían. Una imagen del portapapeles se envía sin confirmar, porque solo vuelve al contenedor algo que ya pudo ver.
- **Rutas en la sesión.**
  - Se pegan con `zellij action paste --pane-id <panel>` dentro del contenedor, en el panel con foco del único cliente que informa `list-clients` (un pegado, no teclas: un programa que reconoce rutas pegadas, como un agente de código, las trata igual que si las pegara el usuario), solo si la sesión existe, tiene un único cliente conectado y el destino no es ambiguo (una ventana de lane lo es).
  - Si no, quedan en el portapapeles del host, y sin portapapeles solo se informan.
- **Atajos.**
  - **kitty:** la ventana de cada workspace es su propio proceso de kitty, y yoby le agrega el atajo con `-o map`.
  - **Otras terminales:** un atajo del escritorio del usuario ejecuta `yoby send --active-window`, que reconoce el workspace por la clase de la ventana activa y la lane por su título (en Hyprland, con `hyprctl`).
  - yoby nunca edita la configuración de la terminal ni la del escritorio.

## Consecuencias

- **Positivas:**
  - El contenedor no puede usar un envío para escribir fuera de `inbox/`.
  - No hay tope de tamaño.
  - Local y remoto comparten la escritura anclada.
  - La lectura del portapapeles queda siempre en manos del usuario, y ningún archivo del host sale por una lista del portapapeles sin su confirmación.
- **Negativas / Trade-offs:**
  - Cada envío remoto abre una conexión SSH.
  - El nombre final puede diferir del original.
  - El atajo para terminales sin comandos depende de cada escritorio: hoy, solo Hyprland.
  - Enviar archivos copiados pide un clic más.
- Reemplaza en parte el ADR-0006: `cp` y `scp` en «Archivos e imágenes», y amplía las líneas de comando remotas del ADR-0023.
