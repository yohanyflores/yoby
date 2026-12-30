# terminal Specification

## Purpose

Elige la terminal del host personal (kitty o ghostty) y abre en ella ventanas con la identidad del workspace, conectadas a su sesión.

## Requirements

### Requirement: Terminal declarada
Si `local.toml` declara `terminal`, `yoby open` SHALL abrir la ventana con esa terminal. Si la terminal declarada no está instalada, MUST fallar con código 1 y el código de error `terminal.not_found` antes de modificar nada, indicando la terminal.

#### Scenario: Terminal declarada e instalada
- **WHEN** `local.toml` declara `terminal = "ghostty"`, kitty y ghostty están instaladas, y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre con ghostty

#### Scenario: Terminal declarada sin instalar
- **WHEN** `local.toml` declara `terminal = "kitty"`, kitty no está en el `PATH` y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `terminal.not_found` y no se crea ninguna carpeta ni contenedor

### Requirement: Terminal sin declarar
Si `local.toml` no declara `terminal`, `yoby open` SHALL usar kitty o ghostty si solo una de las dos está instalada. Si están las dos o ninguna, MUST fallar con código 1 y el código de error `terminal.not_configured` antes de modificar nada, y sugerir declarar `terminal` en `local.toml`.

#### Scenario: Una sola terminal instalada
- **WHEN** `local.toml` no declara `terminal`, solo kitty está instalada y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre con kitty

#### Scenario: Las dos terminales instaladas
- **WHEN** `local.toml` no declara `terminal`, kitty y ghostty están instaladas y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `terminal.not_configured` y el mensaje sugiere declarar `terminal = "kitty"` o `terminal = "ghostty"`

### Requirement: Identidad de la ventana
La ventana que abre `yoby open <ws>` SHALL tener el título `yoby · <ws>`, la clase (o *app ID*) `dev.yoby.ws-<ws>` y la variable de entorno `YOBY_WORKSPACE=<ws>`, igual en kitty y en ghostty. SHALL ejecutar `yoby attach <ws>` con el mismo binario de yoby que la abrió.

#### Scenario: Ventana de un workspace
- **WHEN** el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana tiene el título `yoby · api-fix`, la clase `dev.yoby.ws-api-fix` y `YOBY_WORKSPACE=api-fix`
- **AND** ejecuta `yoby attach api-fix` con la ruta absoluta del binario que ejecutó `yoby open`

### Requirement: Ventana independiente
La ventana SHALL abrirse como un proceso propio de la terminal, sin pasar por una instancia de la terminal que ya esté abierta. `yoby open` SHALL terminar sin esperar a que se cierre la ventana. Cerrar la ventana MUST NOT detener el contenedor ni la sesión de zellij.

#### Scenario: Cerrar la ventana
- **WHEN** el usuario cierra la ventana de `api-fix`
- **THEN** el contenedor de `api-fix` sigue en marcha y un nuevo `yoby attach api-fix` vuelve a la misma sesión

### Requirement: Ir a la ventana abierta
En Hyprland, `yoby open <ws>` sin `--here` ni `--recreate` SHALL buscar primero una ventana principal del workspace: la que tiene su clase y su título, nunca una de lane. Si hay una, SHALL enfocarla, aunque esté en otro escritorio virtual, sin conectarse al target ni abrir otra. La excepción es una ventana de kitty con socket a la que, según ese socket, le falta el tab del workspace (quedó solo el control): entonces, además de enfocarla, SHALL abrirle ese tab con el arranque normal de `open`, con su candado y el agente del perfil. Si el socket no responde, SHALL solo enfocarla. Si hay varias, SHALL enfocar la usada más recientemente. Fuera de Hyprland SHALL abrir la ventana sin buscar. Si la búsqueda o el foco fallan, SHALL abrir una con un aviso.

#### Scenario: Ventana ya abierta
- **WHEN** en Hyprland hay una ventana de `api-fix` en otro escritorio y el usuario ejecuta `yoby open api-fix`
- **THEN** esa ventana queda enfocada, no se abre otra y no se conecta con el target

#### Scenario: Solo una ventana de lane
- **WHEN** en Hyprland está abierta solo la ventana de la lane `fix` de `api-fix` y el usuario ejecuta `yoby open api-fix`
- **THEN** se abre una ventana principal nueva

#### Scenario: Otro workspace con un nombre que empieza igual
- **WHEN** en Hyprland hay una ventana de `mig-remoto`, ninguna de `mig`, y el usuario ejecuta `yoby open mig`
- **THEN** se abre una ventana de `mig`, y la de `mig-remoto` no recibe el foco

#### Scenario: La búsqueda falla
- **WHEN** en Hyprland `hyprctl` no responde y el usuario ejecuta `yoby open api-fix`
- **THEN** se abre una ventana y el resultado trae un aviso de que no se pudo buscar la que ya estaba

#### Scenario: El foco falla
- **WHEN** en Hyprland se encontró la ventana de `api-fix`, pero se cerró antes de enfocarla
- **THEN** se abre una ventana nueva y el resultado trae un aviso

#### Scenario: Ventana con solo el control
- **WHEN** en Hyprland la ventana de `api-fix` quedó solo con el tab `control` y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana queda enfocada con un tab nuevo del workspace, que arranca el contenedor si hace falta y se conecta a la sesión

### Requirement: Abrir otra ventana
`yoby open <ws> --new-window` SHALL abrir una ventana nueva aunque el workspace ya tenga una. Con `--here`, MUST fallar con código 2 sin modificar nada.

#### Scenario: Segunda ventana
- **WHEN** en Hyprland hay una ventana de `api-fix` y el usuario ejecuta `yoby open api-fix --new-window`
- **THEN** se abre una segunda ventana de `api-fix`

#### Scenario: Con --here
- **WHEN** el usuario ejecuta `yoby open api-fix --here --new-window`
- **THEN** el comando falla con código 2

### Requirement: Ícono de la ventana
Cuando `yoby open <ws>` abre una ventana o va a ella, SHALL dejar en este host, antes de abrirla o de enfocarla, una entrada de escritorio oculta para la clase de la ventana, con el ícono del workspace. La barra del escritorio SHALL poder mostrar con ella el ícono en la ventana. La entrada MUST NOT aparecer en el lanzador de aplicaciones. Si no se puede escribir, `yoby open` SHALL terminar igual, con un aviso. `yoby workspace delete` SHALL quitarla.

#### Scenario: Ícono del proyecto
- **WHEN** el proyecto de `api-fix` tiene el ícono `shapes:api`, `api-fix` no declara uno y el usuario ejecuta `yoby open api-fix`
- **THEN** en este host hay una entrada de escritorio oculta para `dev.yoby.ws-api-fix` con el ícono `shapes:api-fix`

#### Scenario: Dos workspaces del mismo proyecto
- **WHEN** el usuario abre `pr-32` y `pr-32-srv`, del mismo proyecto y sin ícono propio
- **THEN** la entrada de `pr-32` tiene el ícono `dogs:pr-32` y la de `pr-32-srv`, `dogs:pr-32-srv`, si el proyecto tiene `dogs:pr-32`

#### Scenario: No se puede escribir
- **WHEN** la carpeta de aplicaciones del usuario no se puede escribir y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre, el comando termina con código 0 y el resultado trae un aviso

#### Scenario: Cambia el ícono del proyecto
- **WHEN** `api-fix` no declara un ícono, el usuario cambia el estilo del ícono de su proyecto y vuelve a ejecutar `yoby open api-fix`
- **THEN** la entrada de escritorio tiene el ícono con el estilo nuevo y la semilla `api-fix`

#### Scenario: Cambia el ícono del workspace
- **WHEN** el usuario cambia el ícono de `api-fix` con `yoby workspace edit` y vuelve a ejecutar `yoby open api-fix`
- **THEN** la entrada de escritorio tiene el ícono nuevo, en un archivo con otra ruta que el anterior, y el anterior ya no está, para que una barra que guarda la imagen según su ruta muestre el nuevo

#### Scenario: Borrar el workspace
- **WHEN** el usuario borra `api-fix` con `yoby workspace delete api-fix`
- **THEN** en este host no queda la entrada de escritorio de `api-fix` ni su ícono

### Requirement: Tab de control en kitty
Con kitty y una ventana con socket de control remoto, si el workspace no tiene un control vivo en este host, la ventana que abre `yoby open <ws>` SHALL nacer con dos tabs: `control`, que corre `yoby control <ws>`, y el del workspace, que corre `yoby attach <ws>` y tiene el foco. Si ya hay un control vivo, SHALL abrirse solo con el tab del workspace. Con ghostty, o sin socket, la ventana MUST abrirse como antes.

#### Scenario: Primera ventana
- **WHEN** la terminal es kitty y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana tiene el tab `control` y el tab del workspace, con el foco en el del workspace

#### Scenario: Segunda ventana
- **WHEN** la ventana de `api-fix` con su control está abierta y el usuario ejecuta `yoby open api-fix --new-window`
- **THEN** la ventana nueva tiene solo el tab del workspace

#### Scenario: ghostty
- **WHEN** la terminal es ghostty y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre sin tab de control

#### Scenario: Título con el control enfocado
- **WHEN** la ventana de `api-fix` tiene el foco en el tab `control` y el usuario ejecuta `yoby open api-fix` en Hyprland
- **THEN** la ventana sigue titulada `yoby · api-fix`, queda enfocada y no se abre otra

### Requirement: Atajo del control
Salvo con un binario de ruta insegura o sin socket de control remoto, la ventana de kitty de yoby SHALL traer `ctrl+alt+y`, que corre `yoby control --toggle`: desde cualquier tab enfoca el control, desde el control vuelve al tab anterior y, si el control no existe y el workspace no tiene otro vivo, lo abre en un tab nuevo. El atajo SHALL poder cambiarse o desactivarse con `control` en `[interaction.keys]` de `local.toml`.

#### Scenario: Ir y volver
- **WHEN** el usuario está en el tab del workspace, pulsa `ctrl+alt+y` y lo vuelve a pulsar
- **THEN** primero queda en el tab `control` y después de vuelta en el tab del workspace

#### Scenario: Control cerrado
- **WHEN** el usuario cerró el tab `control` de `api-fix` y pulsa `ctrl+alt+y`
- **THEN** se abre un tab `control` nuevo con el control de `api-fix`

#### Scenario: Atajo cambiado
- **WHEN** `local.toml` declara `control = "ctrl+alt+k"` en `[interaction.keys]`
- **THEN** la ventana de kitty trae el atajo del control en `ctrl+alt+k` y no en `ctrl+alt+y`

#### Scenario: Control en otra ventana
- **WHEN** el control de `api-fix` corre en su primera ventana y el usuario pulsa `ctrl+alt+y` en una segunda ventana de `api-fix`
- **THEN** no se abre otro control, y una notificación dice que el control de `api-fix` está en otra ventana

#### Scenario: Ventana sin socket
- **WHEN** no hay `XDG_RUNTIME_DIR` y el usuario abre `api-fix` con kitty
- **THEN** la ventana se abre sin tab de control y sin el atajo del control

### Requirement: Emoji en los tabs de yoby
Cada tab de kitty que abre yoby en la ventana de un workspace SHALL llevar un emoji delante de su título, para distinguirlo de un vistazo: ⚙️ el control, 💻 el del workspace, 🌿 el de un worktree y 🔌 el de los reenvíos, cuyos paneles llevan el título `reenvío <puertos>`. El título que nombran las demás especificaciones (`control`, el workspace, `<nombre>`, `reenvíos`) va después del emoji y un espacio. yoby MUST NOT reconocer un tab por su título: lo reconoce por sus variables de kitty.

#### Scenario: Tabs de una ventana nueva
- **WHEN** el usuario ejecuta `yoby open api-fix` con kitty y el socket de la ventana
- **THEN** la barra de tabs muestra `⚙️ control` y `💻 api-fix`

#### Scenario: Tab de un reenvío y de un worktree
- **WHEN** el usuario reenvía el 5173 de `api-fix` en su ventana y abre el worktree `fix-login`
- **THEN** la ventana suma los tabs `🔌 reenvíos`, con el panel `reenvío 5173`, y `🌿 fix-login`

### Requirement: Recrear en la misma ventana
En Hyprland, `yoby open <ws> --recreate` SHALL seguir en la ventana de kitty del workspace que quedó solo con el tab `control`, porque el del workspace se fue con su contenedor: SHALL abrirle ese tab y enfocarla, sin abrir otra. Con `--new-window`, o si no queda una ventana así, SHALL abrir una nueva.

#### Scenario: Recrear con el control abierto
- **WHEN** en Hyprland la ventana de `api-fix` tiene el control y el workspace, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** esa ventana queda enfocada, con el mismo control y un tab nuevo del workspace, y no se abre otra

#### Scenario: Recrear sin el control
- **WHEN** la ventana de `api-fix` tiene solo el workspace y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** se abre una ventana nueva
