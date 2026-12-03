## ADDED Requirements

### Requirement: Herramientas del proyecto
El directorio de un proyecto SHALL aceptar, además de `project.toml`, un `mise.toml` opcional con sus herramientas, su entorno y sus tareas en formato mise, y su `mise.lock`. En `[tools]`, cada herramienta SHALL aceptar cualquier valor que acepte mise. `yoby catalog validate` MUST rechazar un `mise.toml` o un `mise.lock` que no sea TOML válido, con código 3 e indicando su ruta y la línea.

#### Scenario: Proyecto con herramientas
- **WHEN** `projects/api/` tiene `project.toml`, un `mise.toml` válido y su `mise.lock`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: mise.toml inválido
- **WHEN** `projects/api/mise.toml` no es TOML válido
- **THEN** la validación falla con código 3 e indica `projects/api/mise.toml`

#### Scenario: Lockfile con un conflicto de merge
- **WHEN** `projects/api/mise.lock` tiene marcas de conflicto de git
- **THEN** la validación falla con código 3 e indica `projects/api/mise.lock` y la línea

#### Scenario: Herramientas con valores de distinta forma
- **WHEN** `projects/api/mise.toml` declara `jq = "1.7.1"`, `node = ["22", "24"]` y `yq = { version = "4.44.3" }`
- **THEN** `yoby catalog validate` lo considera válido

### Requirement: Perfil del usuario
`profile/` SHALL aceptar un `config.toml` opcional en formato mise, su `mise.lock` y cualquier archivo fuente de los dotfiles del perfil, también ocultos y en subcarpetas. `yoby catalog validate` MUST rechazar, con código 3, un `profile/config.toml` o un `profile/mise.lock` que no sea TOML válido, indicando su ruta y la línea, y cualquier enlace simbólico dentro de `profile/`, indicando su ruta.

#### Scenario: Perfil con dotfiles
- **WHEN** `profile/` tiene `config.toml`, `mise.lock`, `nvim/init.lua` y `.bashrc`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: config.toml inválido
- **WHEN** `profile/config.toml` no es TOML válido
- **THEN** la validación falla con código 3 e indica `profile/config.toml`

#### Scenario: Enlace simbólico en el perfil
- **WHEN** `profile/nvim` es un enlace simbólico
- **THEN** la validación falla con código 3 e indica `profile/nvim`

## MODIFIED Requirements

### Requirement: Campos desconocidos
`yoby catalog validate` MUST rechazar los campos que yoby no reconoce en cualquier archivo del catálogo, indicando el archivo y el campo, para que un error de tipeo no pase inadvertido. Los archivos en formato mise (`projects/<id>/mise.toml`, `profile/config.toml` y los `mise.lock`) son la excepción: sus campos son de mise, y yoby solo exige que sean TOML válido.

#### Scenario: Campo mal escrito
- **WHEN** un workspace declara `projet = "api"` en lugar de `project`
- **THEN** la validación falla con código 3 e indica el archivo y el campo `projet`

#### Scenario: Campo propio de mise
- **WHEN** `projects/api/mise.toml` declara `[settings]` con `experimental = true`
- **THEN** `yoby catalog validate` lo considera válido

