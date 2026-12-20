## MODIFIED Requirements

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

## ADDED Requirements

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
