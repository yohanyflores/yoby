## ADDED Requirements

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

## MODIFIED Requirements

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
