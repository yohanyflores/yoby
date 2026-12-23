## MODIFIED Requirements

### Requirement: Referencias de local.toml
`yoby catalog validate` SHALL rechazar un `this_target` o una tabla `[identities.<id>]` cuyo identificador no esté en kebab-case, indicando `local.toml` y la referencia. Uno con un identificador válido que no está en el catálogo SHALL tratarse como huérfano (ver «Referencias huérfanas de local.toml»). Una tabla `[interaction.workspaces.<ws>]` cuyo workspace no exista MUST NOT ser un error en ningún comando: SHALL ignorarse, porque el workspace pudo borrarse, también desde otro host.

#### Scenario: Máquina actual inexistente
- **WHEN** `local.toml` declara `this_target = "laptop"` y no existe `targets/laptop.toml`
- **THEN** `yoby catalog validate` termina con código 0 y avisa que `this_target` nombra `laptop`, que no está en el catálogo

#### Scenario: Referencia que no es un identificador
- **WHEN** `local.toml` declara `this_target = "Mi_Laptop"`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica `local.toml` y `Mi_Laptop`

#### Scenario: Workspace inexistente
- **WHEN** `local.toml` declara `[interaction.workspaces.viejo]` y no existe `workspaces/viejo.toml`
- **THEN** `yoby catalog validate` lo considera válido, y `yoby open api-fix` no falla por esa tabla

### Requirement: Catálogo válido antes de modificarlo
Un comando que crea, edita o borra una entidad, incluido `yoby workspace create`, MUST fallar con código 3 sin modificar nada si el catálogo ya es inválido, y MUST fallar con código 1 sin modificar nada si el resultado dejaría el catálogo inválido, indicando el problema.

#### Scenario: Catálogo previo inválido
- **WHEN** el catálogo tiene una referencia rota y el usuario ejecuta `yoby target add laptop`
- **THEN** el comando falla con código 3 e informa la referencia rota
- **AND** no se crea `targets/laptop.toml` ni ningún commit

#### Scenario: Entidad nueva inválida
- **WHEN** el usuario ejecuta `yoby project create api --identity inexistente`
- **THEN** el comando falla con código 1 e indica que la identidad `inexistente` no existe
- **AND** no se crea `projects/api/` ni ningún commit

#### Scenario: Borrar con el catálogo inválido
- **WHEN** el catálogo tiene una referencia rota y el usuario ejecuta `yoby identity delete viejo`
- **THEN** el comando falla con código 3 y `identities/viejo.toml` sigue en el catálogo

### Requirement: Identidad de git comprobada antes de modificar
Un comando que crea, edita o borra una entidad, incluido `yoby workspace create`, MUST comprobar que git tiene `user.name` y `user.email` antes de modificar nada, y fallar con código 1 y el código de error `git.identity_missing` si faltan, igual que `yoby init`.

#### Scenario: Workspace sin identidad de git
- **WHEN** git no tiene `user.name` ni `user.email` y el usuario ejecuta `yoby workspace create api-fix --project api`
- **THEN** el comando falla con código 1 y `error.code` vale `git.identity_missing`
- **AND** no se clona ningún repositorio ni se crea ninguna carpeta

#### Scenario: Borrar sin identidad de git
- **WHEN** git no tiene `user.name` ni `user.email` y el usuario ejecuta `yoby target delete viejo`
- **THEN** el comando falla con código 1, `error.code` vale `git.identity_missing`, y `targets/viejo.toml` sigue en el catálogo

### Requirement: Declarar la máquina actual
Con `--this-machine`, `yoby target add <id>` SHALL además escribir `this_target = "<id>"` en `local.toml`. MUST fallar sin modificar nada, ni el catálogo ni `local.toml`, si `local.toml` ya declara como máquina actual otro target del catálogo. Un `this_target` huérfano SHALL reemplazarse.

#### Scenario: Primera máquina
- **WHEN** `local.toml` no existe y el usuario ejecuta `yoby target add laptop --this-machine`
- **THEN** existe `targets/laptop.toml`, y `local.toml` declara `this_target = "laptop"`

#### Scenario: Otra máquina ya declarada
- **WHEN** `local.toml` declara `this_target = "laptop"` y el usuario ejecuta `yoby target add desktop --this-machine`
- **THEN** el comando falla con código 1 e indica que esta máquina ya es `laptop`
- **AND** no se crea `targets/desktop.toml` y `local.toml` no cambia

#### Scenario: Máquina anterior borrada
- **WHEN** `local.toml` declara `this_target = "vieja"`, que no está en el catálogo, y el usuario ejecuta `yoby target add laptop --this-machine`
- **THEN** `local.toml` declara `this_target = "laptop"` y ya no nombra `vieja`

### Requirement: Catálogo y local.toml cambian juntos
Cuando un comando modifica el catálogo y `local.toml`, como `target add --this-machine`, `identity add --key`, `identity edit` con cambios en los dos, `target delete` de la máquina actual o `identity delete` de una identidad con llaves, SHALL dejar los dos modificados o ninguno: si falla un paso, MUST deshacer el otro.

#### Scenario: Falla el commit del catálogo
- **WHEN** el usuario ejecuta `yoby target add laptop --this-machine` y falla el commit del catálogo
- **THEN** no existe `targets/laptop.toml` y `local.toml` está igual que antes del comando

#### Scenario: Falla el commit de un borrado
- **WHEN** `cliente` tiene llaves en `local.toml`, el usuario ejecuta `yoby identity delete cliente` y falla el commit del catálogo
- **THEN** `identities/cliente.toml` sigue en el catálogo y `local.toml` está igual que antes del comando

## ADDED Requirements

### Requirement: Referencias huérfanas de local.toml
Un `this_target` o una tabla `[identities.<id>]` huérfanos MUST NOT ser un error en ningún comando, porque pudieron borrarse desde otro host: SHALL ignorarse, y un `this_target` huérfano SHALL contar como no declarado. `yoby catalog validate` SHALL terminar con código 0 e incluir un aviso que nombre `local.toml` y cada referencia huérfana.

#### Scenario: Comando sin target con la máquina actual borrada
- **WHEN** `local.toml` declara `this_target = "laptop"`, no existe `targets/laptop.toml`, y el usuario ejecuta `yoby workspace create api-fix --project api` sin `--target`
- **THEN** el comando falla con código 1 y `target.not_declared`, como sin `this_target`

#### Scenario: Identidad borrada desde otro host
- **WHEN** `local.toml` declara `[identities.viejo]` y no existe `identities/viejo.toml`
- **THEN** `yoby catalog validate` termina con código 0 y avisa de `identities.viejo`, y `yoby open api-fix` no falla por esa tabla

### Requirement: Identidad de git al registrar una identidad
Con `--git-name` y `--git-email`, `yoby identity add <id>` SHALL escribir en `identities/<id>.toml` la tabla `[git]` con esos valores. MUST fallar sin modificar nada: con código 2 si se indica solo uno de los dos, y con código 1 si un valor es vacío o tiene caracteres de control.

#### Scenario: Identidad con identidad de git
- **WHEN** el usuario ejecuta `yoby identity add cliente --git-name "Ana Pérez" --git-email ana@cliente.com`
- **THEN** `identities/cliente.toml` declara `[git]` con `name = "Ana Pérez"` y `email = "ana@cliente.com"`, y `yoby catalog validate` lo considera válido

#### Scenario: Solo el nombre de git
- **WHEN** el usuario ejecuta `yoby identity add cliente --git-name "Ana Pérez"`
- **THEN** el comando falla con código 2, nombra `--git-email`, y no se crea `identities/cliente.toml`

### Requirement: Listar los targets
`yoby target list` SHALL mostrar todos los targets del catálogo, ordenados por identificador, con su alias SSH, su raíz, si es la máquina actual y sus workspaces, también los que no tienen ninguno. MUST NOT conectarse a ningún target ni modificar nada. Sin targets, SHALL terminar con código 0 e informarlo.

#### Scenario: Servidor sin workspaces
- **WHEN** `laptop` es la máquina actual y tiene `api-fix`, `vps-1` declara `ssh = "vps-1"` y no tiene workspaces, y el usuario ejecuta `yoby target list --json`
- **THEN** la salida trae `laptop` como máquina actual con `api-fix`, y `vps-1` con su alias, la raíz `~/.local/share/yoby` y una lista de workspaces vacía

#### Scenario: Servidor apagado
- **WHEN** `vps-1` no responde y el usuario ejecuta `yoby target list`
- **THEN** el comando muestra `vps-1` sin intentar conectarse

### Requirement: Listar targets por label
Con `--label <label>`, repetible, `yoby target list` SHALL mostrar solo los targets que tienen al menos un workspace cuyo proyecto tiene una de esas labels, y de cada uno, solo esos workspaces. MUST NOT nombrar otros targets, otros workspaces ni otras labels. Sin resultados, SHALL terminar con código 0 e informarlo.

#### Scenario: Un cliente
- **WHEN** `vps-1` tiene `api-pagos`, de un proyecto con la label `acme`, e `infra`, de uno con `globex`; `vps-2` solo tiene workspaces de `globex`; `acme-nuevo` no tiene workspaces; y el usuario ejecuta `yoby target list --label acme`
- **THEN** la salida muestra `vps-1` solo con `api-pagos`, y no nombra `infra`, `vps-2`, `acme-nuevo` ni `globex`

### Requirement: Listar identidades por label
Con `--label <label>`, repetible, `yoby identity list` SHALL mostrar solo las identidades que permite un proyecto con una de esas labels, y de cada una, solo esos proyectos y sus workspaces. MUST NOT nombrar otras identidades, otros proyectos, otros workspaces ni otras labels. Sin resultados, SHALL terminar con código 0 e informarlo.

#### Scenario: Identidad compartida entre clientes
- **WHEN** `personal` la permiten `pagos`, con la label `acme`, e `infra`, con `globex`; `globex-dev` solo la permite `infra`; y el usuario ejecuta `yoby identity list --label acme`
- **THEN** la salida muestra `personal` solo con `pagos`, y no nombra `infra`, `globex-dev` ni `globex`

### Requirement: Filtro por label de targets e identidades que no se puede aplicar
Con `--label`, `yoby target list` e `yoby identity list` MUST fallar con código 1 si la label no está en kebab-case, y si el catálogo o `local.toml` no son válidos, el error SHALL remitir a `yoby catalog validate` sin nombrar lo que está mal.

#### Scenario: Error en el proyecto de otro cliente
- **WHEN** `projects/infra/project.toml` repite la label `globex` y el usuario ejecuta `yoby target list --label acme`
- **THEN** el comando falla con código 3 y remite a `yoby catalog validate`, sin nombrar `infra` ni `globex`

### Requirement: Editar un target
`yoby target edit <id>` SHALL cambiar en `targets/<id>.toml` el alias SSH, con `--ssh <alias>`, o quitarlo, con `--no-ssh`; y la raíz, con `--root <ruta>`. SHALL conservar sin cambios el resto del archivo, incluidos los comentarios y el orden, y registrarlo en un commit local. Si nada cambia y el archivo ya está commiteado, SHALL terminar con código 0, sin commit, e informarlo.

#### Scenario: Nuevo alias
- **WHEN** `vps-1` declara `ssh = "vps-1"` y un comentario, y el usuario ejecuta `yoby target edit vps-1 --ssh vps-1-nuevo`
- **THEN** `targets/vps-1.toml` declara `ssh = "vps-1-nuevo"`, el comentario sigue, y hay un commit nuevo que solo incluye ese archivo

#### Scenario: Edición cortada antes del commit
- **WHEN** `yoby target edit vps-1 --no-ssh` se corta después de escribir el archivo y antes del commit, y el usuario lo repite
- **THEN** el comando registra el cambio en un commit local

#### Scenario: Sin cambios
- **WHEN** `vps-1` declara `ssh = "vps-1"` y el usuario ejecuta `yoby target edit vps-1 --ssh vps-1`
- **THEN** el comando termina con código 0, informa que no había nada que cambiar y no hay commit nuevo

### Requirement: Cambiar la raíz de un target
`yoby target edit <id> --root <ruta>` MUST fallar con código 1 y `target.in_use`, nombrando los workspaces y sin modificar nada, si el target tiene workspaces. Sin workspaces, MUST NOT tocar la raíz anterior, y el resultado SHALL decirlo.

#### Scenario: Raíz de un servidor sin workspaces
- **WHEN** `vps-1` no tiene workspaces y el usuario ejecuta `yoby target edit vps-1 --root /srv/yoby`
- **THEN** `targets/vps-1.toml` declara `root = "/srv/yoby"`, y el resultado avisa que la raíz anterior queda como estaba

#### Scenario: Raíz de un servidor con workspaces
- **WHEN** `vps-1` tiene `api-fix` y el usuario ejecuta `yoby target edit vps-1 --root /srv/yoby`
- **THEN** el comando falla con código 1, `error.code` vale `target.in_use`, nombra `api-fix`, y el archivo no cambia

### Requirement: Declarar como máquina actual un target existente
Con `--this-machine`, `yoby target edit <id>` SHALL escribir `this_target = "<id>"` en `local.toml`, con las mismas reglas que `yoby target add --this-machine`, y MUST fallar con código 1 y `target.this_machine_conflict`, sin modificar nada, si `local.toml` declara como máquina actual otro target del catálogo.

#### Scenario: PC nueva con el catálogo clonado
- **WHEN** el catálogo ya tiene `desktop`, `local.toml` no declara `this_target`, y el usuario ejecuta `yoby target edit desktop --this-machine`
- **THEN** `local.toml` declara `this_target = "desktop"`, `targets/desktop.toml` no cambia y no hay commit nuevo

#### Scenario: Otra máquina ya declarada
- **WHEN** `local.toml` declara `this_target = "laptop"` y el usuario ejecuta `yoby target edit desktop --this-machine`
- **THEN** el comando falla con código 1, `error.code` vale `target.this_machine_conflict`, y `local.toml` no cambia

### Requirement: Edición de un target rechazada
`yoby target edit` MUST fallar sin modificar nada: con código 2 si no se pide ningún cambio o se combinan `--ssh` y `--no-ssh`; con código 1 y `target.not_found` si el target no existe; con código 1 y `target.invalid` si el alias o la raíz no son válidos; y con código 1 y `target.edit_unsupported` si el archivo declara el campo de una forma que yoby no sabe editar.

#### Scenario: Nada que editar
- **WHEN** el usuario ejecuta `yoby target edit vps-1` sin opciones
- **THEN** el comando falla con código 2 y nombra `--ssh`, `--no-ssh`, `--root` y `--this-machine`

#### Scenario: Raíz relativa
- **WHEN** el usuario ejecuta `yoby target edit vps-1 --root yoby`
- **THEN** el comando falla con código 1, `error.code` vale `target.invalid`, y el archivo no cambia

### Requirement: Borrar un target
`yoby target delete <id>` SHALL quitar `targets/<id>.toml` con un commit local y, si `local.toml` lo declara como `this_target`, quitar esa línea, sin preguntar. MUST NOT conectarse a ningún target ni modificar nada fuera del catálogo y de `local.toml`. El resultado SHALL indicar lo que queda en esa máquina: su raíz de yoby y la copia del binario en `~/.cache/yoby/bin/`.

#### Scenario: Servidor retirado
- **WHEN** `vps-1` no tiene workspaces, no responde, y el usuario ejecuta `yoby target delete vps-1`
- **THEN** el comando termina con código 0, no existe `targets/vps-1.toml`, hay un commit que registra el borrado, y el resultado nombra la raíz de `vps-1`
- **AND** no hubo ninguna conexión a `vps-1`

#### Scenario: Borrado cortado antes del commit
- **WHEN** `yoby target delete vps-1` termina de golpe después de quitar `targets/vps-1.toml` del disco y antes de su commit, y el usuario lo repite
- **THEN** el comando termina con código 0 y hay un commit que registra el borrado

#### Scenario: Borrar la máquina actual
- **WHEN** `local.toml` declara `this_target = "vieja"` con un comentario en otra línea, `vieja` no tiene workspaces, y el usuario ejecuta `yoby target delete vieja`
- **THEN** `local.toml` ya no declara `this_target` y el comentario sigue

### Requirement: Borrar un target en uso
`yoby target delete` MUST fallar con código 1 sin modificar nada: con `target.in_use` si el target tiene workspaces, nombrándolos (en `--json`, en `error.details`), y con `target.not_found` si no existe.

#### Scenario: Servidor con workspaces
- **WHEN** `vps-1` tiene `api-fix` y `web` y el usuario ejecuta `yoby target delete vps-1 --json`
- **THEN** el comando falla con código 1, `error.code` vale `target.in_use`, `error.details` nombra `api-fix` y `web`, y `targets/vps-1.toml` sigue en el catálogo

### Requirement: Listar las identidades
`yoby identity list` SHALL mostrar todas las identidades del catálogo, ordenadas por identificador, con su identidad de git si la declaran, las llaves que `local.toml` declara para ella en esta máquina y si cada una existe, los proyectos que la permiten y los workspaces que la usan. MUST NOT conectarse a ningún target ni modificar nada. Sin identidades, SHALL terminar con código 0 e informarlo.

#### Scenario: Identidad sin llaves en esta máquina
- **WHEN** `cliente` declara `[git]`, la permite `pagos` y la usa `api-pagos`; `personal` no tiene llaves en `local.toml` ni proyectos; y el usuario ejecuta `yoby identity list --json`
- **THEN** la salida trae `cliente` con su nombre y correo de git, `pagos` y `api-pagos`, y `personal` con listas vacías de llaves, proyectos y workspaces

#### Scenario: Llave que falta
- **WHEN** `local.toml` declara `keys = ["~/.ssh/cliente"]` para `cliente` y ese archivo no existe
- **THEN** `yoby identity list` termina con código 0 y muestra que esa llave falta

### Requirement: Editar una identidad
`yoby identity edit <id>` SHALL cambiar en `identities/<id>.toml` la identidad de git, con `--git-name` y `--git-email`, que van juntos, o quitarla, con `--no-git`. SHALL conservar sin cambios el resto del archivo, incluidos los comentarios y el orden, y registrarlo en un commit local. Si nada cambia y el archivo ya está commiteado, SHALL terminar con código 0, sin commit, e informarlo. El resultado SHALL decir que el cambio se aplica desde el próximo `yoby open`.

#### Scenario: Identidad de git
- **WHEN** `identities/cliente.toml` solo declara `id` y el usuario ejecuta `yoby identity edit cliente --git-name "Ana Pérez" --git-email ana@cliente.com`
- **THEN** `identities/cliente.toml` declara `[git]` con esos valores y hay un commit nuevo que solo incluye ese archivo

#### Scenario: Quitar la identidad de git
- **WHEN** `identities/cliente.toml` declara `[git]` y un comentario antes de `id`, y el usuario ejecuta `yoby identity edit cliente --no-git`
- **THEN** `identities/cliente.toml` no declara `[git]` y el comentario sigue

### Requirement: Cambiar las llaves de una identidad
`yoby identity edit <id>` SHALL reemplazar las llaves de la identidad en `local.toml` con `--key <ruta>`, repetible, validadas como en `yoby identity add`, o quitar la tabla `[identities.<id>]` con `--no-keys`. SHALL conservar sin cambios el resto de `local.toml`. El resultado SHALL decir que las llaves nuevas se usan desde que el agente del perfil vuelve a arrancar.

#### Scenario: Cambiar la llave
- **WHEN** `local.toml` declara `keys = ["~/.ssh/vieja"]` para `cliente`, existe `~/.ssh/nueva`, y el usuario ejecuta `yoby identity edit cliente --key ~/.ssh/nueva`
- **THEN** `local.toml` declara `keys = ["~/.ssh/nueva"]` para `cliente`, el resto de `local.toml` sigue igual y no hay commit nuevo

#### Scenario: Llave inexistente
- **WHEN** no existe `~/.ssh/nada` y el usuario ejecuta `yoby identity edit cliente --key ~/.ssh/nada`
- **THEN** el comando falla con código 1, indica la ruta, y `local.toml` no cambia

### Requirement: Opciones de identity edit
`yoby identity edit` MUST fallar con código 2, sin modificar nada, si no se pide ningún cambio, si se indica solo uno de `--git-name` y `--git-email`, si se combinan `--git-name` o `--git-email` con `--no-git`, o `--key` con `--no-keys`.

#### Scenario: Nada que editar
- **WHEN** el usuario ejecuta `yoby identity edit cliente` sin opciones
- **THEN** el comando falla con código 2 y nombra `--git-name`, `--git-email`, `--no-git`, `--key` y `--no-keys`

### Requirement: Edición de una identidad rechazada
`yoby identity edit` MUST fallar con código 1 sin modificar nada: con `identity.not_found` si la identidad no existe; con `identity.invalid` si un valor de git es vacío o tiene caracteres de control; y con `identity.edit_unsupported` si el archivo declara `[git]` de una forma que yoby no sabe editar.

#### Scenario: Forma que yoby no sabe editar
- **WHEN** `identities/cliente.toml` declara `git = { name = "Ana", email = "ana@x.com" }` y el usuario ejecuta `yoby identity edit cliente --no-git`
- **THEN** el comando falla con código 1 y `identity.edit_unsupported`, indica el archivo para editarlo a mano, y el archivo no cambia

### Requirement: Borrar una identidad
`yoby identity delete <id>` SHALL quitar `identities/<id>.toml` con un commit local y la tabla `[identities.<id>]` de `local.toml`, sin preguntar. MUST NOT conectarse a ningún target ni modificar nada fuera del catálogo y de `local.toml`. Repetir un borrado cortado antes del commit SHALL completarlo.

#### Scenario: Cliente terminado
- **WHEN** ningún proyecto permite `cliente` ni ningún workspace la usa, `local.toml` declara sus llaves, y el usuario ejecuta `yoby identity delete cliente`
- **THEN** el comando termina con código 0, no existe `identities/cliente.toml`, hay un commit que registra el borrado, y `local.toml` ya no tiene `[identities.cliente]`

### Requirement: Lo que queda al borrar una identidad
El resultado de `yoby identity delete` SHALL indicar las rutas de las llaves que se quitaron de `local.toml` y, por cada target del catálogo, las carpetas de esa identidad que pueden quedar en su raíz: `user/identities/<id>/`, `user/identity-home/<id>/`, `user/agent-accounts/<id>/` y `user/ssh-agents/<id>/`. SHALL avisar que una identidad nueva con el mismo identificador las volvería a usar.

#### Scenario: Dos servidores
- **WHEN** el catálogo tiene los targets `laptop` y `vps-1`, y el usuario borra `cliente`, que tenía la llave `~/.ssh/cliente`
- **THEN** el resultado nombra `~/.ssh/cliente` y las cuatro carpetas de `cliente` en la raíz de `laptop` y en la de `vps-1`, con el aviso

### Requirement: Borrar una identidad en uso
`yoby identity delete` MUST fallar con código 1 sin modificar nada: con `identity.in_use` si un proyecto la permite o un workspace la usa, nombrándolos (en `--json`, en `error.details`), y con `identity.not_found` si no existe.

#### Scenario: Identidad permitida por un proyecto
- **WHEN** `pagos` permite `cliente`, ningún workspace la usa, y el usuario ejecuta `yoby identity delete cliente`
- **THEN** el comando falla con código 1, `error.code` vale `identity.in_use`, nombra `pagos`, y `identities/cliente.toml` y `local.toml` no cambian

### Requirement: Borrado con cambios sin registrar
`yoby target delete` e `yoby identity delete` MUST fallar con código 1 y `catalog.uncommitted`, sin modificar nada, si la ficha no está en el último commit del catálogo, o si lo que puede referenciarla (`workspaces/`, y `projects/` para una identidad) tiene cambios sin registrar: el commit del borrado solo incluye la ficha, y dejaría en el último commit referencias a lo borrado.

#### Scenario: Referencia quitada a mano sin commit
- **WHEN** el usuario quitó `cliente` de `projects/pagos/project.toml` sin hacer commit y ejecuta `yoby identity delete cliente`
- **THEN** el comando falla con código 1, `error.code` vale `catalog.uncommitted`, nombra `projects/`, y `identities/cliente.toml` y `local.toml` no cambian
