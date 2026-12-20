## MODIFIED Requirements

### Requirement: Herramientas mínimas
La imagen de experiencia SHALL incluir `bash`, `git`, el cliente de OpenSSH, zellij y mise, en versiones fijadas por la experiencia. Git SHALL ser 2.48 o posterior en las nuevas imágenes. La shell del usuario del contenedor SHALL ser bash. La que abre zellij SHALL ser bash, salvo que la configuración de zellij del perfil fije otra, y SHALL tener mise activado. fish SHALL estar en el `PATH` del sistema, sin depender de que mise esté activado, para que zellij pueda abrirlo como shell.

#### Scenario: Herramientas disponibles
- **WHEN** el workspace está en marcha y el usuario ejecuta `git --version`, `ssh -V`, `zellij --version` y `mise --version` dentro del contenedor
- **THEN** los cuatro comandos terminan con código 0
- **AND** en la experiencia que admite lanes, `git --version` indica 2.48 o superior

#### Scenario: Shell del usuario
- **WHEN** el perfil no reemplaza la configuración de zellij y el usuario abre un panel nuevo en la sesión del workspace
- **THEN** el panel corre bash, y las herramientas de las capas de mise están en su `PATH`

#### Scenario: fish desde la configuración del perfil
- **WHEN** la configuración de zellij del perfil fija `default_shell "fish"` y el usuario abre un panel nuevo en la sesión del workspace
- **THEN** el panel corre fish, y las herramientas de las capas de mise están en su `PATH`

### Requirement: Configuración completa de zellij
La imagen SHALL traer una configuración de zellij completa y válida, con copiar al seleccionar activado, que yoby usa cuando el perfil no reemplaza la configuración de zellij. Con esa configuración, una sesión nueva MUST abrirse directamente en la shell, sin asistente de configuración, pantalla de bienvenida ni notas de versión.

#### Scenario: Configuración válida
- **WHEN** dentro del contenedor se ejecuta `zellij setup --check`
- **THEN** el comando informa que la configuración es válida

#### Scenario: Primera sesión
- **WHEN** el perfil no reemplaza la configuración de zellij y el usuario se conecta por primera vez a la sesión de un workspace recién creado
- **THEN** ve una shell, sin asistente de configuración ni pantallas de bienvenida

### Requirement: Básicos del sistema
La imagen SHALL incluir `python3` como lenguaje de script general, `curl`, `sqlite3`, `less`, las herramientas de procesos (`ps`), la descripción de terminal de kitty y de ghostty, y un locale UTF-8 activo. El locale `en_US.UTF-8` SHALL estar disponible, aunque no sea el activo por defecto.

#### Scenario: Básicos disponibles
- **WHEN** dentro del workspace se ejecutan `python3 -c 'print(1)'`, `curl --version`, `sqlite3 --version`, `ps -e`, `infocmp xterm-kitty` e `infocmp xterm-ghostty`
- **THEN** todos terminan con código 0, y `locale` informa un `LANG` con UTF-8

#### Scenario: Locale en_US.UTF-8
- **WHEN** dentro del workspace se ejecuta `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 locale`
- **THEN** el comando termina con código 0 y no escribe avisos en la salida de error

## ADDED Requirements

### Requirement: Configuración de zellij del perfil
Si el perfil despliega `~/.config/zellij/config.kdl` o la carpeta `~/.config/zellij` entera, yoby SHALL crear y conectar con `~/.config/zellij/config.kdl` del contenedor la sesión del workspace, local o remota, y las de sus lanes, que son solo locales. `mode = "absent"` no cuenta. yoby MUST NOT leer, validar ni modificar ese archivo. Lo decide el perfil del catálogo, no el home del contenedor.

#### Scenario: Perfil con su configuración de zellij
- **WHEN** el perfil declara `"~/.config/zellij/config.kdl" = { source = "zellij/config.kdl" }` y el usuario ejecuta `yoby open api-fix`
- **THEN** la sesión de zellij del workspace se crea con `~/.config/zellij/config.kdl` y no con la configuración de la imagen

#### Scenario: Configuración como plantilla de mise
- **WHEN** el perfil declara la configuración de zellij en el modo `template` de mise, con un valor tomado de sus `vars`, y el usuario ejecuta `yoby open api-fix`
- **THEN** `~/.config/zellij/config.kdl` del contenedor contiene ese valor ya reemplazado, y la sesión de zellij del workspace se crea con ese archivo

#### Scenario: Perfil que borra la configuración de zellij
- **WHEN** el perfil declara `"~/.config/zellij/config.kdl" = { mode = "absent" }` y el usuario ejecuta `yoby open api-fix`
- **THEN** la sesión de zellij del workspace se crea con la configuración de la imagen

#### Scenario: Perfil que deja de declararla
- **WHEN** el home del contenedor conserva `~/.config/zellij/config.kdl` de un `open` anterior, el perfil ya no reemplaza la configuración de zellij, y el usuario ejecuta `yoby attach api-fix` sobre una sesión nueva
- **THEN** la sesión se crea con la configuración de la imagen

### Requirement: Previsualizaciones de yazi
La imagen SHALL incluir los programas que yazi usa para previsualizar imágenes, videos, archivos comprimidos y PDF: `chafa`, `ffmpeg`, `7z` (7-Zip) y `pdftoppm` (poppler).

#### Scenario: Programas de previsualización disponibles
- **WHEN** dentro del workspace se ejecutan `chafa --version`, `ffmpeg -version`, `7z i` y `pdftoppm -v`
- **THEN** los cuatro comandos terminan con código 0
