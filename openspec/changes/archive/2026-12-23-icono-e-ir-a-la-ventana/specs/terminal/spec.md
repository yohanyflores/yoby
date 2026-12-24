## ADDED Requirements

### Requirement: Ir a la ventana abierta
En Hyprland, `yoby open <ws>` sin `--here` ni `--recreate` SHALL buscar primero una ventana principal del workspace: la que tiene su clase y su título, nunca una de lane. Si hay una, SHALL enfocarla, aunque esté en otro escritorio virtual, sin conectarse al target ni abrir otra. Si hay varias, SHALL enfocar la usada más recientemente. Fuera de Hyprland SHALL abrir la ventana sin buscar. Si la búsqueda o el foco fallan, SHALL abrir una con un aviso.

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

### Requirement: Abrir otra ventana
`yoby open <ws> --new-window` SHALL abrir una ventana nueva aunque el workspace ya tenga una. Con `--here`, MUST fallar con código 2 sin modificar nada.

#### Scenario: Segunda ventana
- **WHEN** en Hyprland hay una ventana de `api-fix` y el usuario ejecuta `yoby open api-fix --new-window`
- **THEN** se abre una segunda ventana de `api-fix`

#### Scenario: Con --here
- **WHEN** el usuario ejecuta `yoby open api-fix --here --new-window`
- **THEN** el comando falla con código 2

### Requirement: Ícono de la ventana
Cuando `yoby open <ws>` abre una ventana o va a ella, SHALL dejar en este host, antes de abrirla o de enfocarla, una entrada de escritorio oculta para la clase de la ventana, con el ícono del proyecto del workspace. La barra del escritorio SHALL poder mostrar con ella el ícono en la ventana. La entrada MUST NOT aparecer en el lanzador de aplicaciones. Si no se puede escribir, `yoby open` SHALL terminar igual, con un aviso. `yoby workspace delete` SHALL quitarla.

#### Scenario: Ícono del proyecto
- **WHEN** el proyecto de `api-fix` tiene el ícono `shapes` con semilla `api` y el usuario ejecuta `yoby open api-fix`
- **THEN** en este host hay una entrada de escritorio oculta para `dev.yoby.ws-api-fix` con ese ícono

#### Scenario: No se puede escribir
- **WHEN** la carpeta de aplicaciones del usuario no se puede escribir y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre, el comando termina con código 0 y el resultado trae un aviso

#### Scenario: Cambia el ícono del proyecto
- **WHEN** el usuario cambia el ícono del proyecto de `api-fix` y vuelve a ejecutar `yoby open api-fix`
- **THEN** la entrada de escritorio tiene el ícono nuevo

#### Scenario: Borrar el workspace
- **WHEN** el usuario borra `api-fix` con `yoby workspace delete api-fix`
- **THEN** en este host no queda la entrada de escritorio de `api-fix` ni su ícono
