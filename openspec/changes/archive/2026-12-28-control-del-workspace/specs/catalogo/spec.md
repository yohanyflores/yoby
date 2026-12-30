## MODIFIED Requirements

### Requirement: Atajos en local.toml
`local.toml` SHALL aceptar la tabla `[interaction.keys]`, con `view`, `view_floating`, `view_right`, `view_down`, `view_tab`, `download_open`, `download_copy`, `view_clipboard`, `download_open_clipboard`, `download_copy_clipboard` y `control`. Un valor vacío desactiva el atajo. Un atajo con caracteres fuera de letras minúsculas, dígitos, `+`, `_` y `-`, o que empieza con `-`, MUST rechazarse con `config.local_invalid`, indicando el campo.

#### Scenario: Atajo con un espacio
- **WHEN** `local.toml` declara `view = "ctrl+alt+o launch x"` en `[interaction.keys]`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica el campo `view`

#### Scenario: Atajo del control
- **WHEN** `local.toml` declara `control = "ctrl+alt+k"` en `[interaction.keys]`
- **THEN** `yoby catalog validate` termina con código 0
