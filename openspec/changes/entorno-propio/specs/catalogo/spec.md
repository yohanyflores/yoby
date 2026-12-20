## MODIFIED Requirements

### Requirement: Perfil del usuario
`profile/` SHALL aceptar un `config.toml` opcional en formato mise, su `mise.lock` y cualquier archivo fuente de los dotfiles del perfil, también ocultos y en subcarpetas, salvo `yoby.toml`, reservado para yoby. `yoby catalog validate` MUST rechazar, con código 3, un `profile/config.toml` o un `profile/mise.lock` que no sea TOML válido, indicando su ruta y la línea, y cualquier enlace simbólico dentro de `profile/`, indicando su ruta.

#### Scenario: Perfil con dotfiles
- **WHEN** `profile/` tiene `config.toml`, `mise.lock`, `nvim/init.lua` y `.bashrc`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: config.toml inválido
- **WHEN** `profile/config.toml` no es TOML válido
- **THEN** la validación falla con código 3 e indica `profile/config.toml`

#### Scenario: Enlace simbólico en el perfil
- **WHEN** `profile/nvim` es un enlace simbólico
- **THEN** la validación falla con código 3 e indica `profile/nvim`

## ADDED Requirements

### Requirement: Ajustes del perfil para yoby
`profile/yoby.toml` SHALL ser opcional y reservado para los ajustes del perfil que lee yoby. `yoby catalog validate` MUST rechazar con código 3 un `profile/yoby.toml` que no sea TOML válido, indicando su ruta y la línea, o que declare un campo desconocido, indicando el campo.

#### Scenario: Campo desconocido en yoby.toml
- **WHEN** `profile/yoby.toml` declara `[persists]` en lugar de `[persist]`
- **THEN** la validación falla con código 3 e indica `profile/yoby.toml` y el campo `persists`

#### Scenario: Perfil sin yoby.toml
- **WHEN** `profile/` tiene `config.toml` y no tiene `yoby.toml`
- **THEN** `yoby catalog validate` lo considera válido

### Requirement: Carpetas persistentes del perfil
`[persist]` en `profile/yoby.toml` SHALL asociar cada carpeta del home que debe sobrevivir a recrear el contenedor con su nivel, `"user"` o `"workspace"`. Cada carpeta MUST escribirse como `~/<base>/<nombre>`, con `<base>` entre `.config`, `.local/share`, `.local/state` y `.cache`, y `<nombre>` de un solo componente, distinto de `.` y `..`. Si no, la validación MUST fallar con código 3, indicando el archivo y la carpeta.

#### Scenario: Carpetas válidas
- **WHEN** `profile/yoby.toml` declara `"~/.local/share/nvim" = "user"` y `"~/.local/state/nvim" = "workspace"`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: Carpeta a dos niveles de la base
- **WHEN** `profile/yoby.toml` declara `"~/.local/share/nvim/lazy" = "user"`
- **THEN** la validación falla con código 3 e indica `profile/yoby.toml` y esa carpeta

#### Scenario: Nivel desconocido
- **WHEN** `profile/yoby.toml` declara `"~/.cache/nvim" = "global"`
- **THEN** la validación falla con código 3 e indica la carpeta y los niveles admitidos

### Requirement: Carpetas del home que usa yoby
`yoby catalog validate` MUST rechazar con código 3 una carpeta persistente que yoby ya monta o usa en el contenedor: `~/.config/mise`, `~/.local/share/mise`, `~/.local/share/yoby` y `~/.local/state/yoby`, indicando el archivo y la carpeta.

#### Scenario: Carpeta del perfil de mise
- **WHEN** `profile/yoby.toml` declara `"~/.config/mise" = "user"`
- **THEN** la validación falla con código 3 e indica que esa carpeta la usa yoby

### Requirement: Identidad de git de un perfil de identidad
`identities/<id>.toml` SHALL aceptar una tabla `[git]` opcional con `name` y `email`, la identidad con la que se hacen los commits en los workspaces que usan ese perfil. Si la tabla está, `yoby catalog validate` MUST exigir los dos campos, no vacíos y sin caracteres de control, y MUST fallar con código 3 indicando el archivo y el campo.

#### Scenario: Perfil con identidad de git
- **WHEN** `identities/cliente.toml` declara `[git]` con `name = "Ana Pérez"` y `email = "ana@cliente.com"`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: Falta el correo
- **WHEN** `identities/cliente.toml` declara `[git]` solo con `name`
- **THEN** la validación falla con código 3 e indica `identities/cliente.toml` y el campo `git.email`

#### Scenario: Perfil sin identidad de git
- **WHEN** `identities/cliente.toml` declara solo `id = "cliente"`
- **THEN** `yoby catalog validate` lo considera válido
