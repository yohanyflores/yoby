## MODIFIED Requirements

### Requirement: Editar una identidad
`yoby identity edit <id>` SHALL cambiar en `identities/<id>.toml` la identidad de git, con `--git-name` y `--git-email`, que van juntos, o quitarla, con `--no-git`. SHALL conservar sin cambios el resto del archivo, incluidos los comentarios y el orden, y registrarlo en un commit local. Si nada cambia y el archivo ya está commiteado, SHALL terminar con código 0, sin commit, e informarlo. El resultado SHALL decir que el cambio se aplica desde el próximo `yoby open`, también en `--json`, como un aviso del resultado.

#### Scenario: Identidad de git
- **WHEN** `identities/cliente.toml` solo declara `id` y el usuario ejecuta `yoby identity edit cliente --git-name "Ana Pérez" --git-email ana@cliente.com`
- **THEN** `identities/cliente.toml` declara `[git]` con esos valores y hay un commit nuevo que solo incluye ese archivo

#### Scenario: Quitar la identidad de git
- **WHEN** `identities/cliente.toml` declara `[git]` y un comentario antes de `id`, y el usuario ejecuta `yoby identity edit cliente --no-git`
- **THEN** `identities/cliente.toml` no declara `[git]` y el comentario sigue

#### Scenario: Aviso de git en JSON
- **WHEN** el usuario ejecuta `yoby identity edit cliente --git-name "Ana Pérez" --git-email ana@cliente.com --json`
- **THEN** el resultado trae entre sus avisos que la identidad de git se aplica desde el próximo `yoby open` de cada workspace, con el mismo texto que la salida legible

#### Scenario: Sin cambios no avisa
- **WHEN** `cliente` ya declara esa identidad de git y el usuario repite el comando con `--json`
- **THEN** el resultado no trae avisos

### Requirement: Cambiar las llaves de una identidad
`yoby identity edit <id>` SHALL reemplazar las llaves de la identidad en `local.toml` con `--key <ruta>`, repetible, validadas como en `yoby identity add`, o quitar la tabla `[identities.<id>]` con `--no-keys`. SHALL conservar sin cambios el resto de `local.toml`. El resultado SHALL decir que las llaves nuevas se usan desde que el agente del perfil vuelve a arrancar, también en `--json`, como un aviso del resultado.

#### Scenario: Cambiar la llave
- **WHEN** `local.toml` declara `keys = ["~/.ssh/vieja"]` para `cliente`, existe `~/.ssh/nueva`, y el usuario ejecuta `yoby identity edit cliente --key ~/.ssh/nueva`
- **THEN** `local.toml` declara `keys = ["~/.ssh/nueva"]` para `cliente`, el resto de `local.toml` sigue igual y no hay commit nuevo

#### Scenario: Llave inexistente
- **WHEN** no existe `~/.ssh/nada` y el usuario ejecuta `yoby identity edit cliente --key ~/.ssh/nada`
- **THEN** el comando falla con código 1, indica la ruta, y `local.toml` no cambia

#### Scenario: Aviso de llaves en JSON
- **WHEN** el usuario ejecuta `yoby identity edit cliente --key ~/.ssh/nueva --json` y las llaves cambian
- **THEN** el resultado trae entre sus avisos que las llaves nuevas se usan desde que el agente del perfil vuelve a arrancar, al cerrar todas las ventanas que usan `cliente`

### Requirement: Lo que queda al borrar una identidad
El resultado de `yoby identity delete` SHALL indicar las rutas de las llaves que se quitaron de `local.toml` y, por cada target del catálogo, las carpetas de esa identidad que pueden quedar en su raíz: `user/identities/<id>/`, `user/identity-home/<id>/`, `user/agent-accounts/<id>/` y `user/ssh-agents/<id>/`. Si hay carpetas que indicar, SHALL avisar que una identidad nueva con el mismo identificador las volvería a usar, también en `--json`, como un aviso del resultado.

#### Scenario: Dos servidores
- **WHEN** el catálogo tiene los targets `laptop` y `vps-1`, y el usuario borra `cliente`, que tenía la llave `~/.ssh/cliente`
- **THEN** el resultado nombra `~/.ssh/cliente` y las cuatro carpetas de `cliente` en la raíz de `laptop` y en la de `vps-1`, con el aviso

#### Scenario: Aviso de reutilización en JSON
- **WHEN** el catálogo tiene el target `laptop` y el usuario ejecuta `yoby identity delete cliente --json`
- **THEN** el resultado trae entre sus avisos que una identidad nueva que se llame `cliente` volvería a usar esas carpetas

#### Scenario: Sin targets no avisa
- **WHEN** el catálogo no tiene targets y el usuario ejecuta `yoby identity delete cliente --json`
- **THEN** el resultado no trae avisos

## ADDED Requirements

### Requirement: Campo de un valor rechazado de un target o una identidad
Cuando `yoby target add`, `yoby target edit`, `yoby identity add` o `yoby identity edit` rechazan un valor con `target.invalid`, `target.exists`, `identity.invalid` o `identity.exists`, el error SHALL indicar en `error.details.field` cuál fue: `id`, `ssh` o `root` en un target, e `id` o `git` en una identidad. Los códigos de error MUST NOT cambiar.

#### Scenario: Alias inválido
- **WHEN** el usuario ejecuta `yoby target add vps-3 --ssh "-oProxyCommand=x" --json`
- **THEN** el comando falla con código 1, `error.code` vale `target.invalid` y `error.details.field` vale `ssh`

#### Scenario: Correo de git vacío
- **WHEN** el usuario ejecuta `yoby identity edit cliente --git-name Ana --git-email "" --json`
- **THEN** el comando falla con código 1, `error.code` vale `identity.invalid` y `error.details.field` vale `git`
