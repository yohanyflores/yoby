## MODIFIED Requirements

### Requirement: Carpetas persistentes del perfil
`[persist]` en `profile/yoby.toml` SHALL asociar cada carpeta del home que debe sobrevivir a recrear el contenedor con su nivel, `"user"`, `"identity"` o `"workspace"`. Cada carpeta MUST escribirse como `~/<base>/<nombre>`, con `<base>` entre `.config`, `.local/share`, `.local/state` y `.cache`, y `<nombre>` de un solo componente, distinto de `.` y `..`. Si no, la validación MUST fallar con código 3, indicando el archivo y la carpeta.

#### Scenario: Carpetas válidas
- **WHEN** `profile/yoby.toml` declara `"~/.local/share/nvim" = "user"` y `"~/.local/state/nvim" = "workspace"`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: Carpeta de nivel identity
- **WHEN** `profile/yoby.toml` declara `"~/.config/gh" = "identity"`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: Carpeta a dos niveles de la base
- **WHEN** `profile/yoby.toml` declara `"~/.local/share/nvim/lazy" = "user"`
- **THEN** la validación falla con código 3 e indica `profile/yoby.toml` y esa carpeta

#### Scenario: Nivel desconocido
- **WHEN** `profile/yoby.toml` declara `"~/.cache/nvim" = "global"`
- **THEN** la validación falla con código 3 e indica la carpeta y los niveles admitidos: `user`, `identity` y `workspace`
