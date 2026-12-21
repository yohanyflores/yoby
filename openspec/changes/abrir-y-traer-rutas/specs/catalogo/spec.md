## MODIFIED Requirements

### Requirement: Referencias de local.toml
`yoby catalog validate` SHALL rechazar un `this_target` que no sea un target del catálogo, una tabla `[identities.<id>]` cuya identidad no exista y una tabla `[interaction.workspaces.<ws>]` cuyo workspace no exista, indicando `local.toml` y la referencia rota.

#### Scenario: Máquina actual inexistente
- **WHEN** `local.toml` declara `this_target = "laptop"` y no existe `targets/laptop.toml`
- **THEN** la validación falla con código 1 e indica `local.toml` y la referencia `laptop`

#### Scenario: Workspace inexistente
- **WHEN** `local.toml` declara `[interaction.workspaces.viejo]` y no existe `workspaces/viejo.toml`
- **THEN** la validación falla con código 1 e indica `local.toml` y la referencia `viejo`

## ADDED Requirements

### Requirement: Interacción en local.toml
`local.toml` SHALL aceptar la tabla `[interaction]`, con `open_in`, el lugar donde abre `yoby view` (`"floating"`, `"right"`, `"down"` o `"tab"`), y `downloads_root`, la carpeta de las descargas de yoby: cada workspace descarga en `<downloads_root>/<ws>`. También SHALL aceptar una tabla `[interaction.workspaces.<ws>]` por workspace, con `open_in` y `downloads`, la carpeta exacta, que reemplazan a los generales. Una carpeta MUST ser absoluta o empezar con `~/`.

#### Scenario: Lugar desconocido
- **WHEN** `local.toml` declara `open_in = "izquierda"` en `[interaction]`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica `local.toml`, el campo `open_in` y los valores aceptados

#### Scenario: Carpeta de un workspace
- **WHEN** `local.toml` declara `downloads = "~/proyectos/api/descargas"` en `[interaction.workspaces.api-fix]`
- **THEN** las descargas de `api-fix` van a esa carpeta

#### Scenario: Campo desconocido en interaction
- **WHEN** `local.toml` declara `abrir_en = "tab"` en `[interaction]`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica el campo `abrir_en`

### Requirement: Atajos en local.toml
`local.toml` SHALL aceptar la tabla `[interaction.keys]`, con `view`, `view_floating`, `view_right`, `view_down`, `view_tab`, `download_open`, `download_copy`, `view_clipboard`, `download_open_clipboard` y `download_copy_clipboard`. Un valor vacío desactiva el atajo. Un atajo con caracteres fuera de letras minúsculas, dígitos, `+`, `_` y `-`, o que empieza con `-`, MUST rechazarse con `config.local_invalid`, indicando el campo.

#### Scenario: Atajo con un espacio
- **WHEN** `local.toml` declara `view = "ctrl+alt+o launch x"` en `[interaction.keys]`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica el campo `view`

