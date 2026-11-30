# Spec Delta

## MODIFIED Requirements

### Requirement: Esquema de local.toml
`local.toml` SHALL aceptar `this_target`, el identificador del target que es la máquina actual; `terminal`, la terminal del host personal, que vale `"kitty"` o `"ghostty"`; y una tabla `[identities.<id>]` por identidad con `keys`, la lista de rutas de sus llaves privadas SSH en esta máquina. Una ruta MUST ser absoluta o empezar con `~/`. Los comandos que leen `local.toml` MUST rechazar los campos desconocidos y cualquier otro valor de `terminal`, indicando el archivo y el campo.

#### Scenario: Campo desconocido en local.toml
- **WHEN** `local.toml` declara `this_targt = "laptop"`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica `local.toml` y el campo `this_targt`

#### Scenario: Llaves de una identidad
- **WHEN** `local.toml` declara `[identities.cliente]` con `keys = ["~/.ssh/cliente"]`
- **THEN** yoby usa `~/.ssh/cliente` como llave de la identidad `cliente` en esta máquina

#### Scenario: Terminal válida
- **WHEN** `local.toml` declara `terminal = "ghostty"`
- **THEN** `yoby catalog validate` lo acepta

#### Scenario: Terminal desconocida
- **WHEN** `local.toml` declara `terminal = "alacritty"`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica `local.toml`, el campo `terminal` y los valores aceptados
