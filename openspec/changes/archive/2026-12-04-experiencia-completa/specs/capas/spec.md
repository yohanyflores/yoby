## ADDED Requirements

### Requirement: Dotfiles del perfil sin choques entre sí
`yoby catalog validate` MUST rechazar, con código 3, un perfil que declara para el mismo archivo un reemplazo completo y una edición parcial (`block`, `line` o `merge`), indicando `profile/config.toml` y el archivo. Es reemplazo completo una entrada con `source` o `content` en cualquier modo que despliega el archivo, la forma abreviada con solo el origen y `mode = "absent"`; no lo son `mode = "track"` ni una entrada que solo fija `permissions`.

#### Scenario: Bloque sobre un archivo reemplazado
- **WHEN** el perfil declara `[dotfiles."~/.bashrc"]` con `source = "bashrc"` y también `"~/.bashrc/alias" = { block = "alias ll='ls -l'" }`
- **THEN** `yoby catalog validate` falla con código 3 e indica `profile/config.toml` y `~/.bashrc`

#### Scenario: Forma abreviada y bloque
- **WHEN** el perfil declara `"~/.bashrc" = "bashrc"` y también un bloque para `~/.bashrc`
- **THEN** `yoby catalog validate` falla con código 3 e indica `~/.bashrc`

#### Scenario: Ediciones parciales del mismo archivo
- **WHEN** el perfil declara dos bloques con distinto identificador para `~/.bashrc`
- **THEN** `yoby catalog validate` lo considera válido

### Requirement: Dotfiles del perfil sobre los defaults de la experiencia
Después de la comprobación de `profile.experience_tool`, antes de la de `mise.lock_missing` y antes de modificar nada, `yoby open` MUST fallar con código 1 y `profile.dotfile_conflict` si el perfil reemplaza por completo un archivo al que la experiencia aplica defaults, indicando el archivo y sugiriendo `merge = true`.

#### Scenario: Perfil que reemplaza la configuración de lazygit
- **WHEN** la experiencia aplica defaults a la configuración de lazygit, el perfil la declara con `source = "lazygit.yml"` en el modo por defecto, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `profile.dotfile_conflict`, el mensaje nombra ese archivo y sugiere `merge = true`, y no se crea ninguna carpeta

#### Scenario: Perfil que ajusta la configuración de lazygit
- **WHEN** la experiencia aplica defaults a la configuración de lazygit y el perfil la declara con `merge = true`
- **THEN** `yoby open api-fix` no falla por los dotfiles del perfil

## MODIFIED Requirements

### Requirement: Comprobaciones antes de fijar herramientas
`yoby project lock` y `yoby profile lock` MUST comprobar, antes de modificar nada y en este orden: catálogo válido (si no, código 3) y `local.toml` válido, que el proyecto existe (`project.not_found`, solo en `project lock`), que existe su configuración (`mise.no_config`) e identidad de git (`git.identity_missing`). Solo si la configuración declara herramientas, MUST comprobar además que Docker responde, que la imagen de experiencia está presente o se pudo descargar, y que es compatible.

#### Scenario: Sin identidad de git
- **WHEN** git no tiene `user.name` y el usuario ejecuta `yoby project lock api`
- **THEN** el comando falla con código 1, `error.code` vale `git.identity_missing`, no existe `projects/api/mise.lock` y no hay ningún commit nuevo

#### Scenario: Catálogo inválido
- **WHEN** el catálogo tiene una referencia rota y el usuario ejecuta `yoby profile lock`
- **THEN** el comando falla con código 3 y el catálogo no cambia

#### Scenario: Proyecto inexistente
- **WHEN** el catálogo no tiene el proyecto `apu` y el usuario ejecuta `yoby project lock apu`
- **THEN** el comando falla con código 1, `error.code` vale `project.not_found` y no se ejecuta Docker

#### Scenario: Canal inválido en local.toml
- **WHEN** `local.toml` declara `experience = "beta"` y el usuario ejecuta `yoby project lock api`
- **THEN** el comando falla con código 1, `error.code` vale `config.local_invalid` y no se ejecuta Docker
