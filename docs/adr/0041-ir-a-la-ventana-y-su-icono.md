# ADR-0041: Ir a la ventana abierta y su ícono

- **Estado:** Reemplazado en parte por [ADR-0042](./0042-icono-de-cada-workspace.md) y [ADR-0045](./0045-control-del-workspace.md)
- **Fecha:** 2026-12-23

## Contexto

`yoby open` lanza la ventana y la suelta: no guarda nada que le permita encontrarla después. Abrir un workspace que ya tiene ventana lanza otra, y en Wayland la barra del escritorio busca el ícono de cada ventana por su clase en las entradas de escritorio, así que todas las de yoby se ven con uno genérico. Cada ventana ya tiene la clase `dev.yoby.ws-<ws>` y el título `yoby · <ws>`, o `yoby · <ws> · <lane>` si es de una lane. kitty y ghostty no dejan que el programa cambie un título dado con `--title`. El host del usuario usa Hyprland, y `yoby send --active-window` ya lee la ventana activa con `hyprctl`.

## Opciones Consideradas

**Encontrar y enfocar la ventana:**

1. **El compositor: Hyprland, con `hyprctl`** — Ve todas las ventanas, también las abiertas por el CLI o antes de yoby, y enfoca en cualquier escritorio virtual / solo Hyprland; cada compositor tiene su propia interfaz.
2. **El control remoto de la terminal** (`kitty @`) — Independiente del escritorio / exige `listen_on` en cada ventana, ghostty no tiene uno, y en Wayland el compositor puede negar el foco.
3. **`wmctrl` o `xdotool`** — Genéricos / solo X11.
4. **Que yoby recuerde las ventanas que abrió** — Sin consultar a nadie / una ventana no es un proceso que yoby siga, y se pierden las que se cierran o se abren por otro lado.

**El ícono:**

1. **Una entrada de escritorio oculta por workspace** (`NoDisplay=true`, `StartupWMClass` = la clase, `Icon=` el SVG) — Es lo que usan las barras para resolver el ícono de una ventana por su clase; ya funcionó en yobydev / es un archivo más por workspace en este host.
2. **El ícono de la ventana desde la terminal** — Sin archivos / ni kitty ni ghostty lo cambian por ventana en Wayland.
3. **Una entrada visible en el lanzador** — Sirve también como acceso directo / llena el lanzador con cada workspace.

## Decisión

Elegimos **el compositor, solo Hyprland por ahora**, y **la entrada de escritorio oculta**.

- **`yoby open` va a la ventana por defecto.** Sin `--here`, `--recreate` ni `--new-window`, busca la ventana principal del workspace después de comprobar el catálogo, `local.toml`, que el workspace existe y que su target es alcanzable, y antes de todo lo demás: la terminal, la conexión al target, la exclusión del workspace y Docker. Si la encuentra, la enfoca y termina. Ir a la ventana no cambia nada del workspace, así que no toma la exclusión ni falla con `workspace.busy`.
- **La ventana principal** es la de la clase exacta `dev.yoby.ws-<ws>` con el título `yoby · <ws>`. Comparar la clase entera evita que `mig` encuentre la de `mig-remoto`, y el título descarta las de lane. Si hay varias, se elige la usada más recientemente, y se enfoca por su dirección, no por la clase.
- **Fuera de Hyprland no se busca**: `open` abre como siempre, sin aviso, porque no hay nada que avisar. Si en Hyprland la consulta o el foco fallan, abre otra ventana y lo avisa.
- **`yoby workspace list` dice si hay ventana**, con la misma búsqueda: en Hyprland, si cada workspace tiene su ventana principal abierta en este host. Fuera de Hyprland, o si la búsqueda falla, no dice nada de las ventanas. El manager lo marca con `▣`, aparte del estado del contenedor: un workspace remoto puede estar en marcha sin ventana en este host.
- **Solo la ventana que yoby abre lleva la clase.** kitty recibe la clase y el título en una sesión, por su entrada, y no en la línea de comandos: así una pestaña desacoplada o una ventana nueva del mismo proceso no pasan por la del workspace. En ghostty, la clase y el título son de toda la aplicación y no hay opción por ventana: una ventana nueva del mismo ghostty sí pasa por la del workspace. Es un límite conocido, que se acepta mientras ghostty sea la terminal secundaria; reconocer la ventana por el `yoby attach` que corre dentro lo resolvería solo en parte, porque las ventanas de un mismo proceso no se distinguen.
- **Ir a la ventana cuenta como un uso**: actualiza la última apertura (ADR-0038).
- **La entrada de escritorio** va en `$XDG_DATA_HOME/applications/dev.yoby.ws-<ws>.desktop` (por defecto `~/.local/share`), y su ícono en `$XDG_DATA_HOME/yoby/icons/dev.yoby.ws-<ws>.svg`. El SVG lo genera `internal/icon` (ADR-0039), sin `rsvg-convert`. La entrada tiene un solo grupo, `[Desktop Entry]`, con estas claves:
  - `Type=Application`
  - `Name=yoby · <ws>`
  - `NoDisplay=true`, para que no aparezca en el lanzador.
  - `StartupWMClass=dev.yoby.ws-<ws>`, la clase de la ventana.
  - `Icon=` la ruta absoluta del SVG.
  - `Exec=<yoby> open <ws>`, con la ruta del binario si es segura, o `yoby` a secas.
- **Cuándo se escribe:** cada vez que `open` abre una ventana o va a ella, y antes de lanzarla o de enfocarla, para que la barra ya la encuentre cuando aparece la ventana. Así un ícono cambiado se ve en el siguiente `open`. `yoby workspace delete` borra los dos archivos. Un fallo al escribirlos o al borrarlos es un aviso, nunca un error, y una ruta con caracteres que una entrada de escritorio no admite no se escribe.
- Hablar con `hyprctl` y escribir la entrada son adaptadores en `internal/sys` (ADR-0009).

## Consecuencias

- **Positivas:** Abrir desde el CLI o el manager lleva a lo que ya estaba abierto, y sin conectarse al target es instantáneo. Cada ventana se reconoce en la barra por su ícono. Sumar otro compositor es otro adaptador, sin cambiar el comportamiento de `open`.
- **Negativas / Trade-offs:** Fuera de Hyprland, `open` sigue abriendo duplicadas. Ir a la ventana no comprueba que el contenedor siga en marcha: si la sesión se cayó con la ventana abierta, hay que cerrarla o usar `--new-window`. Las entradas de escritorio son por host: borrar un workspace desde otro host deja la de este hasta que se borre aquí. Algunas barras pueden necesitar recargarse para tomar un ícono nuevo.
