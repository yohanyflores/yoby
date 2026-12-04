## ADDED Requirements

### Requirement: Imagen de experiencia de cada versión
Por defecto, yoby SHALL usar la imagen de experiencia publicada que corresponde a su versión, referenciada por su digest, nunca por una etiqueta que pueda moverse. Los comandos que usan la imagen (`yoby open`, `yoby project lock`, `yoby profile lock`, `yoby agent install` y `yoby agent upgrade`) SHALL usar la misma.

#### Scenario: Imagen del contenedor
- **WHEN** `local.toml` no elige un canal y el usuario ejecuta `yoby open api-fix`
- **THEN** el contenedor de `api-fix` usa la imagen cuyo digest trae fijado esa versión de yoby

### Requirement: Descarga de la imagen
Si la imagen que corresponde no está en el Docker del target, esos comandos SHALL descargarla antes de modificar nada. Si la descarga falla, MUST fallar con código 1 y `experience.pull_failed`, indicando la imagen, sin crear ningún contenedor ni carpeta. Una imagen fijada por digest que ya está presente MUST NOT volver a descargarse.

#### Scenario: Primera apertura
- **WHEN** la imagen no está en el Docker del target y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby la descarga, y el contenedor de `api-fix` queda en marcha con ella

#### Scenario: Sin red
- **WHEN** la imagen no está en el Docker del target, no hay acceso a la red, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.pull_failed` y no se crea ningún contenedor ni carpeta

### Requirement: Canal main
Con `experience = "main"` en `local.toml`, los comandos que usan la imagen SHALL usar la última imagen publicada en el canal `main`, descargándola en cada uso si cambió. El aviso de contenedor desactualizado SHALL compararla con la imagen del contenedor.

#### Scenario: Canal main actualizado
- **WHEN** `local.toml` declara `experience = "main"`, el contenedor de `api-fix` está en marcha, se publica una imagen nueva en `main` y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby descarga la imagen nueva, usa el mismo contenedor y avisa que está desactualizado, sugiriendo `--recreate`

### Requirement: Imagen local
Con `experience = "local"` en `local.toml`, los comandos que usan la imagen SHALL usar la imagen construida con `experience/build.sh` y MUST NOT descargar ninguna. Si no existe, MUST fallar con código 1 y `experience.image_missing`, antes de crear ningún contenedor, sugiriendo `experience/build.sh`.

#### Scenario: Imagen local ausente
- **WHEN** `local.toml` declara `experience = "local"`, la imagen local no existe y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_missing`, el mensaje sugiere `experience/build.sh`, y no se descarga ninguna imagen

### Requirement: Publicación de la experiencia
Cada cambio en `experience/` integrado en `main` SHALL publicar la imagen en el canal `main` y con la etiqueta de su commit; cada etiqueta `experience-vN` del repositorio SHALL publicar esa versión. Toda imagen publicada SHALL ser pública, cubrir `linux/amd64` y `linux/arm64`, y llevar la procedencia de su construcción.

#### Scenario: Versión publicada
- **WHEN** se crea la etiqueta `experience-v3` en el repositorio y termina su publicación
- **THEN** la imagen de esa versión se descarga sin credenciales, existe para `linux/amd64` y `linux/arm64`, y `gh attestation verify` acepta su procedencia

### Requirement: Herramientas de la experiencia
La imagen SHALL incluir las herramientas de la experiencia, cuyos comandos enumera el escenario, fijadas por versión y checksum para `linux/amd64` y `linux/arm64`. Harlequin MUST incluir sus adaptadores de PostgreSQL y MySQL.

#### Scenario: Herramientas en el PATH
- **WHEN** el usuario abre un panel nuevo en la sesión del workspace
- **THEN** `nvim`, `micro`, `fish`, `rg`, `fd`, `fzf`, `bat`, `eza`, `jq`, `yq`, `delta`, `difft`, `yazi`, `lazygit`, `starship`, `zoxide`, `atuin`, `direnv`, `just`, `shfmt`, `shellcheck`, `xh`, `gum`, `glow`, `gomplate`, `resvg`, `ast-grep`, `gitleaks`, `watchexec`, `btop`, `hyperfine`, `gh`, `glab`, `hurl`, `slumber`, `atac`, `lazysql`, `gh-dash`, `csvlens`, `jnv`, `fx`, `lnav`, `dua`, `posting` y `harlequin` están en su `PATH`

### Requirement: Básicos del sistema
La imagen SHALL incluir `python3` como lenguaje de script general, `curl`, `sqlite3`, `less`, las herramientas de procesos (`ps`), la descripción de terminal de kitty y de ghostty, y un locale UTF-8 activo.

#### Scenario: Básicos disponibles
- **WHEN** dentro del workspace se ejecutan `python3 -c 'print(1)'`, `curl --version`, `sqlite3 --version`, `ps -e`, `infocmp xterm-kitty` e `infocmp xterm-ghostty`
- **THEN** todos terminan con código 0, y `locale` informa un `LANG` con UTF-8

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

## MODIFIED Requirements

### Requirement: Imagen compatible con el motor
Después de tener la imagen de experiencia, y antes de modificar nada, los comandos que la usan MUST comprobar que declara la versión del contrato que espera su versión de yoby (ADR-0013) y las etiquetas de herramientas y de dotfiles. Si no, MUST fallar con código 1 y `experience.image_incompatible`, indicando la imagen y sugiriendo `experience/build.sh` con el canal `local`, o actualizar yoby o quitar el canal de `local.toml` con los demás.

#### Scenario: Imagen sin la versión del contrato
- **WHEN** `local.toml` declara `experience = "local"`, la imagen local no declara la versión del contrato, el contenedor de `api-fix` existe, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** el comando falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere `experience/build.sh`
- **AND** el contenedor sigue existiendo y no se modificó ninguna carpeta

#### Scenario: Canal main con otro contrato
- **WHEN** `local.toml` declara `experience = "main"` y la imagen de ese canal declara un contrato distinto del que espera yoby
- **THEN** `yoby open api-fix` falla con código 1, `error.code` vale `experience.image_incompatible` y el mensaje sugiere actualizar yoby o quitar `experience` de `local.toml`

### Requirement: Construcción local de la experiencia
`experience/build.sh` SHALL construir, en el Docker local, la imagen que usa el canal `local`, sin publicarla en ningún registro. Repetirlo con las mismas fuentes SHALL dar una imagen con el mismo contenido.

#### Scenario: Construir y abrir
- **WHEN** `local.toml` declara `experience = "local"`, el usuario ejecuta `experience/build.sh` y después `yoby open api-fix`
- **THEN** `yoby open` encuentra la imagen y no falla con `experience.image_missing`

### Requirement: Herramientas declaradas por la experiencia
La imagen de experiencia SHALL declarar qué herramientas fija, de forma que yoby lo lea sin arrancar un contenedor. La lista MUST incluir `git`, `zellij`, `mise` y todas las herramientas de la experiencia, también las de Python, con el nombre con que el perfil las declararía en mise.

#### Scenario: Lista de herramientas
- **WHEN** yoby lee la imagen de experiencia
- **THEN** la lista de herramientas de la experiencia incluye `git`, `zellij`, `mise`, `ripgrep`, `fish`, `lazygit` y `posting`

## REMOVED Requirements

### Requirement: Imagen de experiencia local
**Reason**: yoby pasa a usar la imagen publicada en GHCR que corresponde a su versión y la descarga si falta (ADR-0016). La imagen construida a mano queda como un canal explícito.
**Migration**: Sin cambios en `local.toml`, yoby descarga la imagen publicada. Para seguir usando la imagen de `experience/build.sh`, declarar `experience = "local"` en `local.toml`.
