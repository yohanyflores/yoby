# experiencia Specification

## Purpose

Define lo que yoby exige de la imagen de experiencia sobre la que corre cada workspace, y cómo la obtiene: qué usuario, herramientas, carpetas y configuración de zellij trae.

## Requirements

### Requirement: Construcción local de la experiencia
`experience/build.sh` SHALL construir, en el Docker local, la imagen que usa el canal `local`, sin publicarla en ningún registro. Repetirlo con las mismas fuentes SHALL dar una imagen con el mismo contenido.

#### Scenario: Construir y abrir
- **WHEN** `local.toml` declara `experience = "local"`, el usuario ejecuta `experience/build.sh` y después `yoby open api-fix`
- **THEN** `yoby open` encuentra la imagen y no falla con `experience.image_missing`

### Requirement: Usuario del contenedor
Los procesos del workspace SHALL correr con un usuario que no es root, cuyos UID y GID coinciden con los del usuario del target. Los archivos que ese usuario crea en una carpeta montada SHALL pertenecer, en el target, al usuario del target.

#### Scenario: Archivo creado dentro del contenedor
- **WHEN** dentro del workspace se crea un archivo en `/workspace/sandbox/`
- **THEN** en el target, el archivo está en `workspaces/<ws>/sandbox/` y su dueño es el usuario del target

#### Scenario: UID distinto del de la imagen
- **WHEN** el UID y el GID del usuario del target son `1234` y dentro del workspace se crea un archivo en `/workspace/sandbox/`
- **THEN** el usuario del workspace tiene UID `1234` y GID `1234`, y su home le pertenece
- **AND** en el target, el dueño del archivo es el usuario del target

### Requirement: Padres de los puntos de montaje
La imagen de experiencia SHALL traer creados todos los directorios padres de los puntos de montaje definidos por el ADR-0004, también los de capacidades que todavía no los montan, para que Docker nunca los cree. Todos MUST pertenecer al usuario del contenedor, también cuando su UID y su GID se ajustaron a los del usuario del target. La imagen SHALL preparar además el punto de montaje `/workspace/lanes`.

#### Scenario: Padre dentro del home
- **WHEN** el workspace está en marcha
- **THEN** `~/.local/share` existe dentro del contenedor y su dueño es el usuario del contenedor

#### Scenario: Padres con el UID ajustado
- **WHEN** el UID y el GID del usuario del target son `1234` y el workspace está en marcha
- **THEN** `/workspace`, `/persistent` y `~/.local/share` pertenecen, dentro del contenedor, al UID `1234` y al GID `1234`

#### Scenario: Punto de montaje de lanes antes de montar
- **WHEN** se inspecciona el sistema de archivos de la imagen de experiencia de L1
- **THEN** existe el directorio `/workspace/lanes`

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

### Requirement: Usuario ajustado antes de usarse
`yoby open` SHALL terminar con el usuario del contenedor ya ajustado al UID y GID del usuario del target: todo proceso que yoby ejecute después en el contenedor, incluida la sesión de zellij, SHALL correr con ese UID y ese GID.

#### Scenario: Proceso inmediato
- **WHEN** el UID del usuario del target es `1234`, el usuario ejecuta `yoby open api-fix` y, apenas termina, se ejecuta `id -u` en el contenedor con el usuario del workspace
- **THEN** el resultado es `1234`

### Requirement: Imagen compatible con el motor
Antes de modificar nada, cada comando MUST comprobar que la imagen que ejecutaría (la del workspace en `open`, el destino en `experience upgrade|rollback`, la actual de yoby en los demás, salvo el contenedor de Git de las lanes y de `workspace delete`) declara el contrato que espera su versión de yoby (ADR-0013) y las etiquetas de herramientas y de dotfiles. Si no, MUST fallar con código 1 y `experience.image_incompatible`, nombrando la imagen. El origen de una actualización no se valida.

#### Scenario: Imagen sin la versión del contrato
- **WHEN** `local.toml` declara `experience = "local"`, la imagen local no declara la versión del contrato, `api-fix` no tiene contenedor ni experiencia registrada, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere `experience/build.sh`
- **AND** no se creó ningún contenedor ni se modificó ninguna carpeta

#### Scenario: Canal main con otro contrato
- **WHEN** `local.toml` declara `experience = "main"` y la imagen de ese canal declara un contrato distinto del que espera yoby
- **THEN** `yoby experience upgrade api-fix` falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere actualizar yoby o quitar `experience` de `local.toml`

### Requirement: Herramientas declaradas por la experiencia
La imagen de experiencia SHALL declarar qué herramientas fija, de forma que yoby lo lea sin arrancar un contenedor. La lista MUST incluir `git`, `zellij`, `mise` y todas las herramientas de la experiencia, también las de Python, con el nombre con que el perfil las declararía en mise.

#### Scenario: Lista de herramientas
- **WHEN** yoby lee la imagen de experiencia
- **THEN** la lista de herramientas de la experiencia incluye `git`, `zellij`, `mise`, `ripgrep`, `fish`, `lazygit` y `posting`

### Requirement: Imagen de experiencia de cada versión
Por defecto, la experiencia actual de yoby SHALL ser la imagen de experiencia publicada que corresponde a su versión, referenciada por su digest, nunca por una etiqueta que pueda moverse. `yoby project lock`, `yoby profile lock`, `yoby agent install`, `yoby agent upgrade` y `yoby experience upgrade` SHALL usar la experiencia actual de yoby; `yoby open` usa la del workspace.

#### Scenario: Imagen del contenedor
- **WHEN** `local.toml` no elige un canal, `api-fix` no tiene contenedor ni experiencia registrada, y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor de `api-fix` usa la imagen cuyo digest trae fijado esa versión de yoby

### Requirement: Descarga de la imagen
Si la imagen que corresponde (la experiencia actual de yoby, o la del workspace en `yoby open`) no está en el Docker del target y tiene con qué descargarse, los comandos que la usan SHALL descargarla antes de modificar nada. Si la descarga falla, MUST fallar con código 1 y `experience.pull_failed`, indicando la imagen, sin crear ningún contenedor ni carpeta. Una imagen fijada por digest que ya está presente MUST NOT volver a descargarse.

#### Scenario: Primera apertura
- **WHEN** la imagen no está en el Docker del target y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby la descarga, y el contenedor de `api-fix` queda en marcha con ella

#### Scenario: Sin red
- **WHEN** la imagen no está en el Docker del target, no hay acceso a la red, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.pull_failed` y no se crea ningún contenedor ni carpeta

#### Scenario: Imagen del workspace borrada a mano
- **WHEN** la experiencia de `api-fix` es una imagen publicada con digest, el usuario la borró de Docker, y ejecuta `yoby open api-fix`
- **THEN** yoby descarga esa misma imagen por su digest, y el contenedor de `api-fix` la usa

### Requirement: Canal main
Con `experience = "main"` en `local.toml`, la experiencia actual de yoby SHALL ser la última imagen publicada en el canal `main`. Los comandos que usan la experiencia actual de yoby SHALL descargarla en cada uso si cambió, y la experiencia que queda registrada en un workspace SHALL guardar su digest del repositorio publicado, si Docker lo informa.

#### Scenario: Canal main actualizado
- **WHEN** `local.toml` declara `experience = "main"`, `api-fix` tiene la imagen anterior de `main`, se publica una imagen nueva en `main` y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** yoby descarga la imagen nueva y `api-fix` queda con ella, registrada por su digest

#### Scenario: Abrir con el canal main
- **WHEN** `local.toml` declara `experience = "main"`, la experiencia registrada de `api-fix` está en Docker, se publica una imagen nueva en `main`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor sigue con la experiencia registrada de `api-fix` y no se descarga ninguna imagen

### Requirement: Imagen local
Con `experience = "local"` en `local.toml`, la experiencia actual de yoby SHALL ser la imagen construida con `experience/build.sh`, y los comandos que la usan MUST NOT descargar ninguna. Si no existe, MUST fallar con código 1 y `experience.image_missing`, antes de crear ningún contenedor, sugiriendo `experience/build.sh`. Una construcción local SHALL registrarse solo por su identificador, aunque Docker le informe un digest de otro repositorio.

#### Scenario: Construcción local registrada sin digest
- **WHEN** `local.toml` declara `experience = "local"`, Docker informa un digest `localhost/yoby/experience@sha256:…` para la imagen local, `api-fix` no tiene contenedor ni experiencia registrada, y el usuario ejecuta `yoby open api-fix`
- **THEN** la experiencia registrada de `api-fix` tiene el identificador de la imagen local y ningún digest

#### Scenario: Imagen local ausente
- **WHEN** `local.toml` declara `experience = "local"`, la imagen local no existe, `api-fix` no tiene contenedor ni experiencia registrada, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_missing`, el mensaje sugiere `experience/build.sh`, y no se descarga ninguna imagen

#### Scenario: Imagen local reconstruida
- **WHEN** `local.toml` declara `experience = "local"`, el contenedor de `api-fix` usa una construcción local, el usuario reconstruye la imagen con `experience/build.sh` y ejecuta `yoby open api-fix --recreate`
- **THEN** el contenedor nuevo usa la construcción con la que estaba `api-fix`, y el resultado sugiere `yoby experience upgrade api-fix`

### Requirement: Publicación de la experiencia
Cada cambio en `experience/` integrado en `main` SHALL publicar la imagen en el canal `main` y con la etiqueta de su commit; cada etiqueta `experience-vN` del repositorio SHALL publicar esa versión. Toda imagen publicada SHALL ser pública, cubrir `linux/amd64` y `linux/arm64`, y llevar la procedencia de su construcción.

#### Scenario: Versión publicada
- **WHEN** se crea la etiqueta `experience-v3` en el repositorio y termina su publicación
- **THEN** la imagen de esa versión se descarga sin credenciales, existe para `linux/amd64` y `linux/arm64`, y `gh attestation verify` acepta su procedencia

### Requirement: Herramientas de la experiencia
La imagen SHALL incluir las herramientas de la experiencia, cuyos comandos enumera el escenario, fijadas por versión y checksum para `linux/amd64` y `linux/arm64`. Harlequin MUST incluir sus adaptadores de PostgreSQL y MySQL.

#### Scenario: Herramientas en el PATH
- **WHEN** el usuario abre un panel nuevo en la sesión del workspace
- **THEN** `nvim`, `micro`, `fish`, `rg`, `fd`, `fzf`, `bat`, `eza`, `jq`, `yq`, `delta`, `difft`, `yazi`, `lazygit`, `starship`, `zoxide`, `atuin`, `direnv`, `just`, `shfmt`, `shellcheck`, `xh`, `gum`, `glow`, `gomplate`, `resvg`, `ast-grep`, `gitleaks`, `watchexec`, `btop`, `hyperfine`, `hurl`, `slumber`, `atac`, `lazysql`, `csvlens`, `jnv`, `fx`, `lnav`, `dua`, `posting` y `harlequin` están en su `PATH`

### Requirement: Clientes de plataformas fuera de la imagen
La imagen MUST NOT incluir clientes de plataformas (`gh`, `gh-dash`, `glab`), ni declararlos entre sus herramientas. El perfil SHALL poder declararlos en su capa de mise sin que `yoby open` falle con `profile.experience_tool`.

#### Scenario: Perfil sin clientes de plataformas
- **WHEN** el workspace usa la experiencia nueva, ni el perfil ni el proyecto declaran `gh`, `gh-dash` o `glab`, y el usuario abre un panel nuevo en la sesión del workspace
- **THEN** `gh`, `gh-dash` y `glab` no están en su `PATH`

#### Scenario: Perfil que declara gh
- **WHEN** `api-fix` usa la experiencia nueva, el proyecto no declara `gh`, `profile/config.toml` declara `gh = "latest"`, `profile/mise.lock` lo fija, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 y `gh --version` muestra la versión fijada en `profile/mise.lock`

### Requirement: Básicos del sistema
La imagen SHALL incluir `python3` como lenguaje de script general, `curl`, `sqlite3`, `less`, las herramientas de procesos (`ps`), la descripción de terminal de kitty y de ghostty, un compilador de C (`cc`) con la biblioteca estándar de C, y un locale UTF-8 activo. El locale `en_US.UTF-8` SHALL estar disponible, aunque no sea el activo por defecto.

#### Scenario: Básicos disponibles
- **WHEN** dentro del workspace se ejecutan `python3 -c 'print(1)'`, `curl --version`, `sqlite3 --version`, `ps -e`, `infocmp xterm-kitty` e `infocmp xterm-ghostty`
- **THEN** todos terminan con código 0, y `locale` informa un `LANG` con UTF-8

#### Scenario: Locale en_US.UTF-8
- **WHEN** dentro del workspace se ejecuta `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 locale`
- **THEN** el comando termina con código 0 y no escribe avisos en la salida de error

#### Scenario: Compilador de C
- **WHEN** dentro del workspace se compila con `cc` un programa de C que incluye `stdio.h`
- **THEN** la compilación termina con código 0 y el programa resultante se ejecuta

### Requirement: Shell de la experiencia
La experiencia SHALL configurar la shell (mise, starship, zoxide, atuin, direnv y fzf) en los archivos de sistema de bash y de fish, no en el home del usuario, de modo que siga activa aunque el perfil reemplace `~/.bashrc`.

#### Scenario: Perfil que reemplaza ~/.bashrc
- **WHEN** el perfil reemplaza `~/.bashrc` con su propio archivo y el usuario abre un panel nuevo
- **THEN** en ese panel `type z` termina con código 0 y las herramientas de las capas de mise están en el `PATH`

#### Scenario: fish
- **WHEN** dentro del workspace el usuario ejecuta `fish -i -c 'functions -q z; and command -v rg'`
- **THEN** el comando termina con código 0

### Requirement: Defaults de la experiencia
La experiencia SHALL aplicar la configuración por defecto de sus aplicaciones en el home del usuario solo completando las claves que faltan. Una clave que el usuario o el perfil ya fijaron MUST NOT cambiar.

#### Scenario: Clave fijada por el perfil
- **WHEN** la experiencia trae un default para una clave de la configuración de lazygit, el perfil fija esa clave con otro valor con `merge = true`, y el usuario ejecuta `yoby open api-fix`
- **THEN** la clave tiene el valor del perfil

### Requirement: Dotfiles declarados por la experiencia
La imagen SHALL declarar los archivos del home del usuario a los que aplica defaults, de forma que yoby lo lea sin arrancar un contenedor.

#### Scenario: Lista de dotfiles
- **WHEN** yoby lee la imagen de experiencia
- **THEN** obtiene la lista de archivos del home a los que la experiencia aplica defaults, y la lista incluye la configuración de lazygit

### Requirement: Experiencia de cada workspace
Cada workspace SHALL recordar, en su target, su experiencia actual y la anterior, si la tiene. `yoby open`, con o sin `--recreate`, SHALL usar la experiencia actual del workspace, y MUST NOT cambiarla. Solo `yoby experience upgrade` y `yoby experience rollback` la cambian.

#### Scenario: yoby actualizado
- **WHEN** el contenedor de `api-fix` está en marcha con la experiencia `v1`, el usuario pasa a una versión de yoby que trae fijada la `v2`, compatible, y ejecuta `yoby open api-fix --recreate`
- **THEN** el contenedor nuevo de `api-fix` usa la experiencia `v1`

#### Scenario: Workspace nuevo
- **WHEN** `api-fix` no tiene contenedor ni experiencia registrada y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor usa la experiencia actual de yoby, que queda registrada como la de `api-fix`

### Requirement: Workspace sin experiencia registrada
Un workspace con contenedor y sin experiencia registrada SHALL tomar como actual la imagen de su contenedor, sin anterior. `yoby open` SHALL registrarla, como a la de un workspace nuevo, antes de crear o arrancar el contenedor; si después falla, el registro se conserva. `yoby experience upgrade` y `rollback` la usan como origen sin registrarla, salvo al aplicar. Un registro ilegible en el lote MUST hacerlos fallar con código 1 y `workspace.invalid`, sin modificar nada.

#### Scenario: Workspace creado antes de este cambio
- **WHEN** el contenedor de `api-fix` usa la experiencia `v1`, `api-fix` no tiene experiencia registrada, yoby trae fijada la `v2` y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor sigue siendo el mismo y la experiencia registrada de `api-fix` es la `v1`

#### Scenario: Primera apertura que falla después de registrar
- **WHEN** `api-fix` no tiene contenedor ni experiencia registrada, yoby trae fijada la `v1`, el usuario ejecuta `yoby open api-fix` y falla la aplicación de las capas
- **THEN** la experiencia registrada de `api-fix` es la `v1`, y el siguiente `yoby open api-fix` usa la `v1` aunque yoby ya traiga fijada otra

#### Scenario: Actualizar un workspace anterior a este cambio
- **WHEN** el contenedor de `api-fix` usa la `v1`, `api-fix` no tiene experiencia registrada, yoby trae fijada la `v2` y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** la experiencia registrada de `api-fix` es la `v2` y su anterior es la `v1`

#### Scenario: Registro ilegible
- **WHEN** el registro de la experiencia de `api-fix` no se puede leer y el usuario ejecuta `yoby experience upgrade`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.invalid`, nombra `api-fix`, y ningún workspace ni contenedor cambia

### Requirement: Experiencia del workspace incompatible
Si la experiencia actual del workspace no cumple el contrato que espera esta versión de yoby, `yoby open` MUST fallar con código 1 y `experience.image_incompatible` antes de modificar nada, sugiriendo `yoby experience upgrade <ws>`.

#### Scenario: Contrato nuevo
- **WHEN** la experiencia de `api-fix` declara el contrato `3`, esta versión de yoby espera el `4`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere `yoby experience upgrade api-fix`

#### Scenario: Actualizar desde una experiencia incompatible
- **WHEN** la experiencia de `api-fix` declara el contrato `3`, esta versión de yoby espera el `4` y trae fijada una experiencia que lo cumple, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el comando termina con código 0 y `api-fix` queda con la experiencia que trae yoby

### Requirement: Experiencia del workspace ausente
Si falta en Docker la experiencia actual del workspace y no tiene digest con que descargarla, como una construcción local borrada, `yoby open` MUST fallar con código 1 y `experience.image_missing` antes de modificar nada, sugiriendo pasar el workspace a la experiencia actual de yoby con `yoby experience upgrade <ws>`.

#### Scenario: Construcción local borrada
- **WHEN** la experiencia de `api-fix` es una construcción local que ya no está en Docker y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_missing` y el mensaje sugiere `yoby experience upgrade api-fix`

### Requirement: Otra experiencia disponible
Si la experiencia actual del workspace no es la experiencia actual de yoby, `yoby open` SHALL incluir un aviso que lo dice y sugiere `yoby experience upgrade <ws>`. Para saberlo, MUST NOT descargar ni consultar ningún registro: compara con el digest que trae fijado yoby o, con los canales `main` y `local`, con la imagen de ese canal que ya está en Docker. Si esa imagen no está, no avisa.

#### Scenario: Versión nueva de yoby
- **WHEN** la experiencia de `api-fix` es la `v1`, compatible, yoby trae fijada la `v2` y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 y el resultado incluye un aviso que sugiere `yoby experience upgrade api-fix`
- **AND** no se descarga la `v2`

#### Scenario: Canal main sin la imagen del canal
- **WHEN** `local.toml` declara `experience = "main"`, la imagen del canal `main` no está en Docker, la experiencia de `api-fix` sí, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0, no descarga ninguna imagen y no incluye el aviso de otra experiencia disponible

### Requirement: Revisar la actualización de la experiencia
`yoby experience upgrade [ws…]` sin `--yes` SHALL informar, por cada workspace del target de la operación (o solo de los nombrados), su experiencia de origen y la de destino, y MUST NOT modificar ningún workspace ni su contenedor. Puede descargar la experiencia actual de yoby. Un workspace sin contenedor ni experiencia registrada está al día: recibirá la actual en su primer `yoby open`.

#### Scenario: Revisión sin cambios
- **WHEN** `api-fix` tiene la experiencia `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade api-fix`
- **THEN** el comando termina con código 0, informa que `api-fix` pasaría de la `v1` a la `v2`, y ni la experiencia registrada ni el contenedor de `api-fix` cambian

#### Scenario: Workspace al día
- **WHEN** la experiencia de `api-fix` ya es la actual de yoby y el usuario ejecuta `yoby experience upgrade api-fix`
- **THEN** el comando termina con código 0 e informa que `api-fix` está al día

### Requirement: Contenedores temporales de la revisión
Para leer archivos de las imágenes, la revisión MAY crear contenedores temporales sin arrancarlos, fuera de los proyectos de compose de los workspaces. MUST eliminarlos antes de terminar, también si la lectura falla.

#### Scenario: Lectura que falla
- **WHEN** no se puede leer el lockfile de la experiencia de destino y el usuario ejecuta `yoby experience upgrade api-fix`
- **THEN** no queda ningún contenedor temporal de la revisión en Docker

### Requirement: Experiencia de destino fija en cada ejecución
En cada ejecución, `yoby experience upgrade` SHALL resolver una sola vez la experiencia de destino a una identidad que no cambia (su identificador y, si lo tiene, su digest), y usar esa misma para las diferencias, el registro y el contenedor, e informarla en el resultado. Con los canales `main` y `local`, un `--yes` aplica la imagen del canal en ese momento, aunque haya cambiado desde la revisión anterior, y su resultado informa sus diferencias.

#### Scenario: Canal local reconstruido entre la revisión y la aplicación
- **WHEN** `local.toml` declara `experience = "local"`, el usuario revisa con `yoby experience upgrade api-fix`, reconstruye la imagen con `experience/build.sh` y ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** `api-fix` queda registrado con el identificador de la imagen reconstruida, y el resultado informa ese identificador y las diferencias con esa imagen

### Requirement: Misma imagen validada y ejecutada
`yoby project lock`, `yoby profile lock`, `yoby agent install` y `yoby agent upgrade` SHALL ejecutar la misma imagen, por su identificador o su digest, que validaron, aunque la etiqueta de su canal cambie mientras corren.

#### Scenario: Canal local reconstruido durante un lock
- **WHEN** `local.toml` declara `experience = "local"`, `yoby project lock api` validó la imagen local, y el usuario la reconstruye mientras el comando corre
- **THEN** el comando ejecuta mise con la imagen que validó

### Requirement: Diferencias entre experiencias
La revisión SHALL informar, por cada workspace que cambiaría, si cambia la versión del contrato y qué herramientas de la experiencia entran, cuáles salen y cuáles cambian de versión, con la versión anterior y la nueva. Las versiones se informan cuando la experiencia las fija en su lockfile de mise. Lo que no se pueda leer de la experiencia de origen (su imagen, sus etiquetas o su lockfile) SHALL informarse como desconocido, sin impedir la actualización.

#### Scenario: Herramientas que cambian
- **WHEN** la `v1` trae `neovim` 0.12.7 y `jq`, la `v2` trae `neovim` 0.13.0, no trae `jq` y agrega `rd`, y el usuario ejecuta `yoby experience upgrade api-fix --json`
- **THEN** el JSON indica que entra `rd`, que sale `jq` y que `neovim` cambia de 0.12.7 a 0.13.0

#### Scenario: Origen que ya no está
- **WHEN** la experiencia de `api-fix` es una construcción local que ya no está en Docker y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el resultado informa como desconocidas las herramientas del origen, y `api-fix` queda con la experiencia actual de yoby

### Requirement: Choques con el perfil antes de actualizar
La revisión SHALL informar todos los choques entre el perfil y la experiencia de destino que harían fallar `yoby open`: herramientas que declaran los dos (`profile.experience_tool`), archivos con defaults de la experiencia que el perfil reemplaza (`profile.dotfile_conflict`), carpetas persistentes cuya base la experiencia no prepara (`profile.persist_unsupported`) y carpetas persistentes que son o contienen un archivo con defaults de la experiencia (`profile.persist_conflict`).

#### Scenario: Herramienta nueva que el perfil ya instala
- **WHEN** el perfil declara `lazydocker`, la `v2` lo agrega a la experiencia, y el usuario ejecuta `yoby experience upgrade api-fix`
- **THEN** el comando termina con código 0 e informa el choque con `lazydocker`, sugiriendo quitarlo del perfil

#### Scenario: Choques de los dos tipos
- **WHEN** el perfil declara `lazydocker` y reemplaza por completo `~/.config/yazi/yazi.toml`, la `v2` agrega `lazydocker` y aplica defaults a ese archivo, y el usuario ejecuta `yoby experience upgrade api-fix --json`
- **THEN** el JSON informa los dos choques

#### Scenario: Volver a una experiencia sin carpetas persistentes
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"`, la experiencia anterior de `api-fix` no declara bases persistibles, y el usuario ejecuta `yoby experience rollback api-fix`
- **THEN** el comando termina con código 0 e informa `profile.persist_unsupported` para `~/.local/share/nvim`

### Requirement: Contenedores que se eliminarán
La revisión SHALL indicar, por cada workspace que cambiaría, si tiene contenedor y si está en marcha, y que aplicar la actualización eliminará ese contenedor y cerrará sus sesiones.

#### Scenario: Contenedor en marcha
- **WHEN** el contenedor de `api-fix` está en marcha y el usuario ejecuta `yoby experience upgrade api-fix`
- **THEN** el resultado indica que el contenedor de `api-fix` está en marcha y que al aplicar se eliminará y se cerrarán sus sesiones

### Requirement: Aplicar la actualización de la experiencia
Con `--yes`, `yoby experience upgrade` SHALL, por cada workspace que cambiaría: registrar y confirmar su origen si no estaba registrado, eliminar el contenedor observado, si existe, y registrar el destino como actual y el origen como anterior. El siguiente `yoby open` crea el contenedor. Fuera de su registro, que nunca queda a medias, y de `.yoby/` si falta, MUST NOT modificar ninguna carpeta, archivo ni otro contenedor.

#### Scenario: Actualizar un workspace en marcha
- **WHEN** el contenedor de `api-fix` está en marcha con la `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** `api-fix` no tiene contenedor, su experiencia es la `v2` y su anterior es la `v1`, y el contenido de `repositories/`, `inbox/`, `sandbox/`, `state/` y `mise/` no cambió
- **AND** el siguiente `yoby open api-fix` crea un contenedor con la `v2`

#### Scenario: Actualizar solo un workspace
- **WHEN** `api-fix` y `web` tienen la `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** `api-fix` queda con la `v2` y `web` sigue con la `v1` y con el mismo contenedor

### Requirement: Carpeta de gestión inválida
Si `.yoby/` del workspace existe y no es una carpeta dentro del workspace, como un enlace hacia afuera o colgante, `yoby experience upgrade --yes` y `yoby experience rollback --yes` MUST fallar para ese workspace con `workspace.invalid` antes de leer su registro, sin tocar su registro ni su contenedor.

#### Scenario: Enlace hacia afuera
- **WHEN** `.yoby/` de `api-fix` es un enlace a una carpeta fuera del workspace que contiene un `experience.json` legible, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el comando falla con código 1, `api-fix` queda `failed` con `workspace.invalid`, y su contenedor y ese archivo no cambian

### Requirement: Fallo al aplicar
Un fallo o una interrupción de `--yes` en cualquier punto SHALL dejar cada workspace en uno de estos estados, nunca con un contenedor de una experiencia distinta de la registrada: sin cambios; origen registrado y contenedor intacto; origen registrado y sin contenedor; o destino registrado, origen como anterior y sin contenedor. Repetir `yoby experience upgrade --yes` SHALL completarlo, o informar al día si el destino ya es el registrado.

#### Scenario: Eliminación que falla
- **WHEN** `api-fix` tiene la `v1`, yoby trae fijada la `v2`, no se puede eliminar su contenedor, que sigue existiendo, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** `api-fix` sigue con la `v1` registrada y con su contenedor

#### Scenario: Registro que falla en un workspace anterior a este cambio
- **WHEN** el contenedor de `api-fix` usa la `v1`, `api-fix` no tiene experiencia registrada, yoby trae fijada la `v2`, el usuario ejecuta `yoby experience upgrade api-fix --yes`, y falla el registro después de eliminar el contenedor
- **THEN** `api-fix` no tiene contenedor y su experiencia registrada es la `v1`
- **AND** repetir `yoby experience upgrade api-fix --yes` la deja con la `v2` y la `v1` como anterior

#### Scenario: Respuesta perdida después de registrar
- **WHEN** `yoby experience upgrade api-fix --yes` registró la `v2` y se interrumpió antes de informar, y el usuario lo repite mientras la experiencia actual de yoby sigue siendo la `v2`
- **THEN** el comando termina con código 0 e informa `api-fix` al día

### Requirement: Fallos en un lote
Si un workspace del lote falla, los demás SHALL procesarse igual, y el comando MUST fallar con código 1 y `experience.upgrade_failed`, con el estado de cada uno en el detalle.

#### Scenario: Falla un workspace del lote
- **WHEN** `api-fix` y `web` tienen la `v1`, yoby trae fijada la `v2`, no se puede eliminar el contenedor de `web`, y el usuario ejecuta `yoby experience upgrade --yes --json`
- **THEN** el comando falla con código 1, `error.code` vale `experience.upgrade_failed`, el detalle informa `api-fix` como `updated` y `web` como `failed`, y `web` sigue con la `v1` y con su contenedor

### Requirement: Actualización con choques
Si la revisión encuentra choques con el perfil, `yoby experience upgrade --yes` y `yoby experience rollback --yes` MUST fallar con código 1, sin modificar ningún workspace ni contenedor. El código MUST ser el del primer tipo de choque presente, en este orden: `profile.experience_tool`, `profile.dotfile_conflict`, `profile.persist_unsupported` y `profile.persist_conflict`. El mensaje MUST nombrar todos los choques.

#### Scenario: Aplicar con un choque
- **WHEN** el perfil declara `lazydocker`, la `v2` lo agrega, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el comando falla con código 1, `error.code` vale `profile.experience_tool`, y `api-fix` sigue con la `v1` y con el mismo contenedor

#### Scenario: Volver atrás con carpetas persistentes
- **WHEN** el perfil declara `"~/.local/share/nvim" = "user"`, la experiencia anterior de `api-fix` no declara bases persistibles, y el usuario ejecuta `yoby experience rollback api-fix --yes`
- **THEN** el comando falla con código 1, `error.code` vale `profile.persist_unsupported`, y `api-fix` conserva su experiencia registrada y su contenedor

#### Scenario: Choques de varios tipos
- **WHEN** el perfil reemplaza un archivo con defaults de la experiencia de destino y declara una carpeta persistente cuya base esa experiencia no prepara, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** `error.code` vale `profile.dotfile_conflict` y el mensaje nombra el archivo y la carpeta

### Requirement: Contenedor de otro workspace
yoby SHALL observar todo contenedor del servicio `workspace` del proyecto de compose del workspace, sea cual sea su proyecto del catálogo, y considerarlo suyo solo si monta en `/workspace/repositories` la carpeta `repositories/` de ese workspace en la raíz actual. Antes de usarlo, adoptarlo, recrearlo o eliminarlo, `yoby open` y `yoby experience upgrade|rollback --yes` MUST comprobarlo; si no es suyo, MUST NOT tocarlo ni cambiar el registro, y fallan con `workspace.foreign_container`.

#### Scenario: Dos raíces con el mismo workspace
- **WHEN** otra raíz de yoby del mismo usuario tiene en marcha el contenedor de un workspace `api-fix`, la raíz actual también define `api-fix`, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el comando falla con código 1, el detalle informa `api-fix` como `failed` con `workspace.foreign_container`, ese contenedor sigue en marcha y el registro de `api-fix` no cambió

#### Scenario: Abrir con el contenedor de otra raíz
- **WHEN** otra raíz de yoby del mismo usuario tiene en marcha el contenedor de un workspace `api-fix`, `api-fix` de la raíz actual no tiene experiencia registrada, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.foreign_container`, no se registra ninguna experiencia y ese contenedor sigue en marcha

#### Scenario: Otra raíz con otro proyecto del catálogo
- **WHEN** otra raíz de yoby del mismo usuario tiene en marcha el contenedor de un workspace `api-fix` de su proyecto `web`, `api-fix` de la raíz actual pertenece al proyecto `api`, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.foreign_container`, y ese contenedor sigue en marcha con el mismo identificador

#### Scenario: Contenedor propio anterior a este cambio
- **WHEN** el contenedor de `api-fix` se creó antes de este cambio desde la raíz actual y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el contenedor se reconoce como de `api-fix` y se elimina

### Requirement: Comprobaciones antes de actualizar la experiencia
`yoby experience upgrade` y `rollback` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, el target (`--target` o la máquina actual declarada, `target.not_declared`), que cada workspace nombrado existe (`workspace.not_found`) y es de ese target (`workspace.other_target`), los permisos de la raíz, que Docker y su plugin de compose responden, y que el destino está presente o se pudo descargar, y es compatible.

#### Scenario: Workspace inexistente
- **WHEN** no existe `workspaces/nada.toml` y el usuario ejecuta `yoby experience upgrade nada`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_found` y no se descarga ninguna imagen

### Requirement: Workspace nombrado dos veces
Un workspace nombrado más de una vez en `yoby experience upgrade` SHALL contarse una sola vez.

#### Scenario: Nombre repetido
- **WHEN** `api-fix` tiene la `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade api-fix api-fix --yes`
- **THEN** el comando termina con código 0 y `api-fix` queda con la `v2`

### Requirement: Actualizaciones simultáneas
Con `--yes`, `experience upgrade` y `experience rollback` SHALL tomar los candados del lote antes de revisar y conservarlos hasta terminar de aplicar. Comparten candado con `open`, `lane open` y `lane close`, que lo toman antes de leer la experiencia del workspace y resolver su imagen si corresponde. Un comando que no consiga el candado MUST fallar con código 1 y `workspace.busy` sin modificar nada. La revisión sin `--yes` no toma candados.

#### Scenario: Actualizar mientras se abre
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** el segundo falla con código 1, `error.code` vale `workspace.busy`, y nada cambió

#### Scenario: Abrir mientras se actualiza
- **WHEN** un `yoby experience upgrade api-fix --yes` está en curso y el usuario ejecuta `yoby open api-fix`
- **THEN** el segundo falla con código 1 y `error.code` vale `workspace.busy`

#### Scenario: Volver a la experiencia anterior mientras se abre una lane
- **WHEN** `lane open` tiene el candado del workspace y se solicita `experience rollback --yes` para ese mismo workspace
- **THEN** el rollback falla con código 1 y `workspace.busy`, y conserva el registro y el contenedor

### Requirement: Volver a la experiencia anterior
`yoby experience rollback <ws>` SHALL revisar y, con `--yes`, aplicar el paso del workspace a su experiencia anterior, con la misma revisión y el mismo tratamiento del contenedor, de los choques y de los fallos que `yoby experience upgrade`. Al aplicar, la actual y la anterior MUST intercambiarse. Como es un intercambio, repetirlo vuelve a intercambiarlas: la revisión sin `--yes` muestra cuál quedaría.

#### Scenario: Volver atrás
- **WHEN** `api-fix` tiene la `v2` y su anterior es la `v1`, compatible, y el usuario ejecuta `yoby experience rollback api-fix --yes`
- **THEN** `api-fix` queda con la `v1`, su anterior es la `v2`, y el siguiente `yoby open api-fix` crea un contenedor con la `v1`

### Requirement: Sin experiencia anterior utilizable
`yoby experience rollback` MUST fallar con código 1 sin modificar nada si el workspace no tiene experiencia anterior (`experience.no_previous`), si la anterior no cumple el contrato que espera esta versión de yoby (`experience.image_incompatible`, indicando que no se puede volver a ella con esta versión de yoby), o si falta en Docker y no tiene digest con que descargarla (`experience.image_missing`).

#### Scenario: Sin anterior
- **WHEN** `api-fix` nunca se actualizó y el usuario ejecuta `yoby experience rollback api-fix`
- **THEN** el comando falla con código 1 y `error.code` vale `experience.no_previous`

#### Scenario: Anterior de otro contrato
- **WHEN** la experiencia anterior de `api-fix` declara el contrato `3` y esta versión de yoby espera el `4`
- **THEN** `yoby experience rollback api-fix` falla con código 1, `error.code` vale `experience.image_incompatible`, el mensaje indica que no se puede volver a ella con esta versión de yoby, y nada cambió

### Requirement: Imagen retirada al actualizar
Después de aplicar `yoby experience upgrade`, por cada workspace actualizado, yoby SHALL borrar del Docker del target la imagen que dejó de ser su anterior, si tiene digest con que volver a descargarla, ningún workspace de la raíz de yoby actual la registra, no es la experiencia actual de yoby y ningún contenedor la usa. Las construcciones locales MUST NOT borrarse. El resultado lista solo las borradas.

#### Scenario: Dos actualizaciones
- **WHEN** `api-fix` es el único workspace, tiene la `v2` y su anterior es la `v1`, yoby trae fijada la `v3`, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** `api-fix` queda con la `v3` y su anterior es la `v2`, la imagen de la `v1` ya no está en Docker y el resultado la lista como borrada

#### Scenario: Imagen que otro workspace todavía usa
- **WHEN** `api-fix` tiene la `v2` con la `v1` como anterior, `web` tiene la `v1`, yoby trae fijada la `v3`, y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** la imagen de la `v1` sigue en Docker y el resultado no la lista como borrada

#### Scenario: Imagen retirada durante otra apertura
- **WHEN** `yoby experience upgrade api-fix --yes` borra la imagen de la `v1` justo cuando un `yoby open web` en curso acaba de registrar la `v1` como experiencia de `web` y todavía no creó su contenedor
- **THEN** ese `yoby open web` falla con código 1 sin crear un contenedor con otra experiencia, la experiencia registrada de `web` sigue siendo la `v1`, y el siguiente `yoby open web` descarga la `v1` por su digest

#### Scenario: Imagen que otra raíz tiene como anterior
- **WHEN** otra raíz de yoby registra la `v1` como anterior de uno de sus workspaces, `api-fix` tiene la `v2` con la `v1` como anterior, ningún otro workspace de la raíz actual registra la `v1`, y el usuario actualiza `api-fix` a la `v3`
- **THEN** la imagen de la `v1` se borra, y esa otra raíz la vuelve a descargar por su digest si vuelve a ella

#### Scenario: Construcción local
- **WHEN** `local.toml` declara `experience = "local"`, la anterior de `api-fix` es una construcción local que ningún otro workspace usa, y el usuario aplica una actualización de `api-fix`
- **THEN** esa imagen sigue en Docker

#### Scenario: Borrado que falla
- **WHEN** la imagen que sale de la anterior de `api-fix` no se puede borrar
- **THEN** la actualización termina igual, el resultado incluye un aviso que la nombra y no la lista como borrada

### Requirement: Limpieza que no se puede completar
Si algún registro de experiencia de los workspaces de la raíz actual no se puede leer, yoby MUST NOT borrar ninguna imagen y SHALL avisarlo. Un fallo al borrar una imagen SHALL ser un aviso, sin hacer fallar la actualización.

#### Scenario: Registro ilegible de otro workspace
- **WHEN** el registro de `web` no se puede leer y el usuario ejecuta `yoby experience upgrade api-fix --yes`
- **THEN** `api-fix` se actualiza, ninguna imagen se borra y el resultado incluye un aviso que nombra `web`

### Requirement: Resultado de la actualización de la experiencia
`yoby experience upgrade` y `yoby experience rollback` SHALL informar, por cada workspace, su experiencia de origen y de destino, si quedó `up_to_date`, `pending` (revisión sin `--yes`), `updated` o `failed`, las diferencias, los choques y su contenedor, además de las imágenes borradas y los avisos. Con `--json`, en la forma estructurada de la interfaz de comandos; ante un error, en el detalle del error.

#### Scenario: Revisión en JSON
- **WHEN** `api-fix` está al día, `web` tiene la `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade --json`
- **THEN** el JSON informa `api-fix` como `up_to_date` y `web` como `pending`, con sus diferencias

#### Scenario: Fallo parcial en texto
- **WHEN** el usuario ejecuta `yoby experience upgrade --yes` sin `--json` y falla un workspace del lote
- **THEN** la salida de error nombra los workspaces que quedaron `updated` y los que quedaron `failed`

### Requirement: Capacidad de worktrees relativos de la experiencia
Las imágenes publicadas o construidas para L1 SHALL declarar mediante una etiqueta si su Git admite worktrees relativos, de modo que pueda comprobarse antes de arrancarlas. Las imágenes anteriores sin esa capacidad declarada SHALL seguir siendo elegibles para workspaces sin repositorios en ese formato, si cumplen las demás condiciones de compatibilidad.

#### Scenario: Capacidad comprobable sin arrancar la imagen
- **WHEN** yoby inspecciona una imagen de experiencia de L1
- **THEN** la imagen declara la capacidad de worktrees relativos y su Git permite usarlos

#### Scenario: Imagen anterior en un workspace sin worktrees relativos
- **WHEN** el workspace tiene registrada una experiencia anterior a L1, compatible con el motor, y ninguno de sus repositorios usa el formato relativo
- **THEN** la ausencia de la etiqueta de worktrees relativos no impide su apertura normal ni volver a ella

### Requirement: Destino de experiencia compatible con los repositorios
`experience upgrade` y `experience rollback` MUST rechazar con código 1 y `experience.image_incompatible` un destino sin capacidad de worktrees relativos si algún repositorio del workspace usa ese formato. SHALL indicar el workspace y la imagen de destino. La comprobación aplica a la revisión y a la aplicación bajo candado, antes de sustituir el registro o eliminar el contenedor.

#### Scenario: Volver a una imagen antigua después de cerrar todas las lanes
- **GIVEN** al crear una lane se activaron los worktrees relativos y después el usuario cerró la última lane
- **WHEN** el usuario ejecuta `yoby experience rollback <ws>`, con o sin `--yes`, hacia la imagen anterior con Git incompatible
- **THEN** el comando falla con código 1 y `experience.image_incompatible`, y conserva el registro y el contenedor actual

#### Scenario: Actualizar hacia un destino incompatible
- **WHEN** un repositorio usa el formato relativo y la imagen de actualización carece de esa capacidad
- **THEN** la revisión informa el problema de compatibilidad y, con `--yes`, no se elimina el contenedor ni se modifica el registro del workspace afectado

### Requirement: Experiencia del contenedor de Git de las lanes
`lane list`, `diff`, `apply` y `close` y `attach --lane` SHALL usar para su contenedor de Git la experiencia actual del workspace o, sin registro, la imagen de su propio contenedor, y MUST NOT descargarla ni usar la experiencia actual de yoby. `lane open` SHALL usar la que elige para el workspace. Al contenedor de Git solo le MUST exigir la capacidad de worktrees relativos, no el contrato del motor ni las etiquetas de herramientas y de dotfiles.

#### Scenario: Lanes con una experiencia de otro contrato
- **WHEN** la experiencia de `api-fix` declara un contrato anterior y la capacidad de worktrees relativos, y el usuario ejecuta `yoby lane list api-fix`
- **THEN** el contenedor de Git usa esa experiencia y el comando no falla por el contrato

### Requirement: Target de la actualización de la experiencia
`yoby experience upgrade` y `rollback` SHALL operar sobre el target que indica `--target <id>`, la máquina actual o uno remoto, y sin la opción, sobre la máquina actual. Un target que no existe en el catálogo MUST fallar con código 1 y `target.not_found`. Un workspace nombrado de otro target MUST fallar con código 1 y `workspace.other_target`, indicando su target. En los dos casos, MUST NOT modificar nada ni conectarse a ningún target, aunque otros workspaces nombrados sean del target elegido.

#### Scenario: Actualizar en un servidor
- **WHEN** `api-fix` está en el target remoto `server` con la `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade --target server --yes`
- **THEN** `api-fix` queda con la `v2` en `server` y los workspaces de la máquina actual no cambiaron

#### Scenario: Workspace de otro target
- **WHEN** `api-fix` está en `server` y el usuario ejecuta `yoby experience upgrade api-fix` sin `--target`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.other_target`, el mensaje sugiere `--target server` y no hubo conexión SSH a `server`

#### Scenario: Lote con un workspace de otro target
- **WHEN** `api-fix` está en `server`, `web` está en la máquina actual, y el usuario ejecuta `yoby experience upgrade api-fix web --target server --yes`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.other_target`, no hubo conexión SSH a `server` y ningún workspace cambió

#### Scenario: Target desconocido
- **WHEN** no existe `targets/nada.toml` y el usuario ejecuta `yoby experience upgrade --target nada`
- **THEN** el comando falla con código 1, `error.code` vale `target.not_found` y no hubo ninguna conexión SSH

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

### Requirement: Editor por defecto
La imagen SHALL fijar un editor por defecto que funcione también en los programas que corren sin mise activado, como zellij. Ese editor SHALL abrir los archivos con `$VISUAL` o `$EDITOR` de las capas de mise del workspace, leídos en cada uso, y si no declaran ninguno, con `nvim`. Una ruta relativa SHALL resolverse desde la carpeta donde se invocó. `scrollback_editor` de la configuración de zellij del perfil, si existe, MUST prevalecer en zellij.

#### Scenario: Historial de un panel con el editor del workspace
- **WHEN** la configuración de mise del workspace define `EDITOR=micro`, la de zellij no fija `scrollback_editor`, y el usuario edita el historial del panel desde el modo scroll
- **THEN** el historial se abre con `micro` en el lugar del panel, y al salir vuelve el panel original

#### Scenario: Historial de un panel sin editor configurado
- **WHEN** las capas de mise del workspace no definen `VISUAL` ni `EDITOR`, y el usuario edita el historial del panel desde el modo scroll
- **THEN** el historial se abre con `nvim`

#### Scenario: Cambio de editor con la sesión abierta
- **WHEN** la sesión de zellij ya existe, la configuración de mise del workspace pasa a definir `EDITOR=micro`, y el usuario edita el historial del panel
- **THEN** el historial se abre con `micro`, sin recrear la sesión

#### Scenario: Capa que declara el editor por defecto
- **WHEN** la configuración de mise del workspace define `EDITOR=yoby-editor`, no define `VISUAL`, y el usuario edita el historial del panel
- **THEN** el historial se abre con `nvim`

#### Scenario: Editor de git
- **WHEN** ni las capas de mise ni la configuración de git definen un editor, y se ejecuta `git var GIT_EDITOR` dentro del workspace
- **THEN** la salida es el editor por defecto de la imagen, y no `vi`

### Requirement: Previsualizaciones de yazi
La imagen SHALL incluir los programas que yazi usa para previsualizar imágenes, videos, archivos comprimidos y PDF: `chafa`, `ffmpeg`, `7z` (7-Zip) y `pdftoppm` (poppler).

#### Scenario: Programas de previsualización disponibles
- **WHEN** dentro del workspace se ejecutan `chafa --version`, `ffmpeg -version`, `7z i` y `pdftoppm -v`
- **THEN** los cuatro comandos terminan con código 0

### Requirement: Bases persistibles declaradas por la experiencia
La imagen de experiencia SHALL declarar, de forma que yoby lo lea sin arrancar un contenedor, qué bases del home prepara para las carpetas persistentes del perfil. Las imágenes nuevas MUST declarar `~/.config`, `~/.local/share`, `~/.local/state` y `~/.cache`. Una imagen que no lo declara SHALL seguir siendo compatible con el motor; solo no admite carpetas persistentes.

#### Scenario: Bases declaradas
- **WHEN** yoby lee la imagen de experiencia construida con `experience/build.sh`
- **THEN** las bases persistibles declaradas son `~/.config`, `~/.local/share`, `~/.local/state` y `~/.cache`, y la imagen declara que incluye la identidad de git

### Requirement: Bases persistibles creadas en la imagen
Cada base persistible que declara la imagen SHALL existir en ella y pertenecer al usuario del contenedor, también cuando su UID y su GID se ajustaron a los del usuario del target. La imagen SHALL traer creado el punto de montaje `/etc/yoby/git`; como se monta en solo lectura, su dueño dentro del contenedor es el de la carpeta del target.

#### Scenario: Bases con el UID ajustado
- **WHEN** el UID y el GID del usuario del target son `1234` y el workspace está en marcha con una experiencia que declara bases persistibles
- **THEN** `~/.config`, `~/.local/share`, `~/.local/state` y `~/.cache` existen y pertenecen, dentro del contenedor, al UID `1234` y al GID `1234`

#### Scenario: Punto de montaje de la identidad
- **WHEN** se inspecciona el sistema de archivos de una imagen que declara que incluye la identidad de git
- **THEN** existe el directorio `/etc/yoby/git`

### Requirement: Identidad de git incluida por la experiencia
La configuración de git del sistema de la imagen SHALL incluir el archivo de identidad que yoby monta en `/etc/yoby/git`, y git MUST funcionar igual si ese archivo no existe o está vacío. La imagen SHALL declarar, de forma que yoby lo lea sin arrancar un contenedor, que incluye la identidad.

#### Scenario: Identidad incluida
- **WHEN** el archivo de identidad montado declara `email = "ana@cliente.com"` en `[user]` y no hay otra identidad configurada
- **THEN** `git config user.email` dentro del contenedor devuelve `ana@cliente.com`

#### Scenario: Sin archivo de identidad
- **WHEN** no hay nada montado en `/etc/yoby/git`, o el archivo de identidad está vacío
- **THEN** `git status` en un repositorio del contenedor termina con código 0 y no escribe avisos sobre la configuración

### Requirement: Experiencia del contenedor de Git del borrado
`yoby workspace delete` SHALL usar para su contenedor de Git la experiencia registrada del workspace o, sin registro, la imagen de su propio contenedor, y MUST NOT descargarla ni usar la experiencia actual de yoby. Solo le SHALL exigir la capacidad de worktrees relativos. Si no hay ninguna de las dos, no está en Docker o no tiene esa capacidad, los repositorios SHALL quedar como no revisados (spec `workspaces`, «Repositorio que no se puede revisar»).

#### Scenario: Borrar con una experiencia de otro contrato
- **WHEN** la experiencia de `api-fix` declara un contrato anterior y la capacidad de worktrees relativos, y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión usa esa experiencia y no falla por el contrato
