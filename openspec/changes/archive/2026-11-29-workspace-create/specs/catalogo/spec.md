## ADDED Requirements

### Requirement: Esquema de los targets
Un archivo `targets/<id>.toml` SHALL aceptar, además de `id`, dos campos opcionales: `ssh`, el alias de `~/.ssh/config` con el que se llega a esa máquina, y `root`, la raíz de yoby en esa máquina. `root` MUST ser una ruta absoluta o empezar con `~/`; si falta, vale `~/.local/share/yoby`, donde `~` es el home del usuario en esa máquina.

#### Scenario: Target sin campos opcionales
- **WHEN** `targets/laptop.toml` solo declara `id = "laptop"`
- **THEN** la validación lo acepta y su raíz es `~/.local/share/yoby`

#### Scenario: Raíz relativa
- **WHEN** `targets/laptop.toml` declara `root = "yoby"`
- **THEN** la validación falla con código 3 e indica el archivo y el campo `root`

### Requirement: Repositorios de un proyecto
`project.toml` SHALL aceptar una lista `[[repositories]]`, donde cada elemento declara `url` (obligatorio) y `name` (opcional). Si falta `name`, vale el último segmento no vacío de la ruta de la URL, sin el sufijo `.git`. El primer repositorio de la lista es el **principal** del proyecto. Un proyecto sin repositorios es válido.

#### Scenario: Nombre derivado de la URL
- **WHEN** un proyecto declara un repositorio con `url = "git@github.com:org/api.git"` y sin `name`
- **THEN** el nombre del repositorio es `api`

#### Scenario: URL con barra final o sin ruta de organización
- **WHEN** el proyecto `a` declara un repositorio con `url = "https://host/org/api/"` y el proyecto `b` uno con `url = "git@host:web.git"`, los dos sin `name`
- **THEN** el repositorio de `a` se llama `api` y el de `b` se llama `web`

#### Scenario: Repositorio principal
- **WHEN** un proyecto declara los repositorios `api` y `shared`, en ese orden
- **THEN** `api` es el repositorio principal

### Requirement: Nombres de repositorio válidos y únicos
El nombre de cada repositorio, declarado o derivado, SHALL usar solo letras, dígitos, `.`, `_` y `-`, y MUST NOT empezar con `.`. `yoby catalog validate` MUST rechazar un nombre inválido y dos repositorios con el mismo nombre en un proyecto, indicando el archivo.

#### Scenario: Nombres repetidos
- **WHEN** un proyecto declara `git@github.com:org/api.git` y `git@gitlab.com:otro/api.git`, sin `name`
- **THEN** la validación falla con código 3 e indica el nombre repetido `api`

#### Scenario: Nombre que empieza con punto
- **WHEN** un repositorio declara `name = ".config"`
- **THEN** la validación falla con código 3 e indica el nombre inválido

### Requirement: URLs de repositorio utilizables
`yoby catalog validate` MUST rechazar la URL de un repositorio que esté vacía o que empiece con `-`, indicando el archivo, para que nunca llegue a `git` como una opción.

#### Scenario: URL que empieza con guion
- **WHEN** un repositorio declara `url = "--upload-pack=touch /tmp/x"`
- **THEN** la validación falla con código 3 e indica el archivo

### Requirement: URLs de repositorio sin secretos
`yoby catalog validate` MUST rechazar la URL de un repositorio que incluya una contraseña, en la autoridad o en el usuario de una URL con sintaxis SCP (`usuario:clave@host:ruta`), cualquier usuario en una URL `http` o `https`, o una consulta (`?…`). El usuario sin contraseña de una URL SSH, como `git@`, SHALL aceptarse. El error indica el archivo y MUST NOT mostrar el secreto.

#### Scenario: Token en una URL HTTPS
- **WHEN** un repositorio declara `url = "https://token@github.com/org/api.git"`
- **THEN** la validación falla con código 3 e indica el archivo
- **AND** ningún mensaje, ni en texto ni en `--json`, contiene `token`

#### Scenario: Contraseña en una URL SCP
- **WHEN** un repositorio declara `url = "yo:secreto@github.com:org/api.git"`
- **THEN** la validación falla con código 3 e indica el archivo
- **AND** ningún mensaje contiene `secreto`

#### Scenario: Usuario de una URL SSH
- **WHEN** un repositorio declara `url = "git@github.com:org/api.git"`
- **THEN** la validación lo acepta

### Requirement: Esquema de local.toml
`local.toml` SHALL aceptar `this_target`, el identificador del target que es la máquina actual, y una tabla `[identities.<id>]` por identidad con `keys`, la lista de rutas de sus llaves privadas SSH en esta máquina. Una ruta MUST ser absoluta o empezar con `~/`. Los comandos que leen `local.toml` MUST rechazar los campos desconocidos, indicando el archivo y el campo.

#### Scenario: Campo desconocido en local.toml
- **WHEN** `local.toml` declara `this_targt = "laptop"`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica `local.toml` y el campo `this_targt`

#### Scenario: Llaves de una identidad
- **WHEN** `local.toml` declara `[identities.cliente]` con `keys = ["~/.ssh/cliente"]`
- **THEN** yoby usa `~/.ssh/cliente` como llave de la identidad `cliente` en esta máquina

### Requirement: Errores de local.toml
Todo problema de `local.toml` (sintaxis, esquema o referencias al catálogo) SHALL hacer fallar el comando con código 1 y el código de error `config.local_invalid`, no con el 3, que queda para el catálogo.

#### Scenario: Error de local.toml con el catálogo válido
- **WHEN** el catálogo es válido y `local.toml` declara un campo desconocido
- **THEN** `yoby catalog validate --json` termina con código 1 y `error.code` vale `config.local_invalid`

### Requirement: Referencias de local.toml
`yoby catalog validate` SHALL rechazar un `this_target` que no sea un target del catálogo y una tabla `[identities.<id>]` cuya identidad no exista, indicando `local.toml` y la referencia rota.

#### Scenario: Máquina actual inexistente
- **WHEN** `local.toml` declara `this_target = "laptop"` y no existe `targets/laptop.toml`
- **THEN** la validación falla con código 1 e indica `local.toml` y la referencia `laptop`

### Requirement: Catálogo válido antes de modificarlo
Un comando que crea una entidad, incluido `yoby workspace create`, MUST fallar con código 3 sin modificar nada si el catálogo ya es inválido, y MUST fallar con código 1 sin modificar nada si la entidad nueva dejaría el catálogo inválido, indicando el problema.

#### Scenario: Catálogo previo inválido
- **WHEN** el catálogo tiene una referencia rota y el usuario ejecuta `yoby target add laptop`
- **THEN** el comando falla con código 3 e informa la referencia rota
- **AND** no se crea `targets/laptop.toml` ni ningún commit

#### Scenario: Entidad nueva inválida
- **WHEN** el usuario ejecuta `yoby project create api --identity inexistente`
- **THEN** el comando falla con código 1 e indica que la identidad `inexistente` no existe
- **AND** no se crea `projects/api/` ni ningún commit

### Requirement: Registrar un target
`yoby target add <id>` SHALL crear `targets/<id>.toml` con los valores de `--ssh` y `--root`, si se indican, y registrarlo en un commit local. MUST fallar sin modificar nada si el target ya existe.

#### Scenario: Target nuevo
- **WHEN** el usuario ejecuta `yoby target add server --ssh server`
- **THEN** existe `targets/server.toml` con `ssh = "server"` y hay un commit nuevo que solo incluye ese archivo

#### Scenario: Target repetido
- **WHEN** ya existe `targets/server.toml` y el usuario ejecuta `yoby target add server`
- **THEN** el comando falla con código 1 y el archivo no cambia

### Requirement: Declarar la máquina actual
Con `--this-machine`, `yoby target add <id>` SHALL además escribir `this_target = "<id>"` en `local.toml`. MUST fallar sin modificar nada, ni el catálogo ni `local.toml`, si `local.toml` ya declara otro `this_target`.

#### Scenario: Primera máquina
- **WHEN** `local.toml` no existe y el usuario ejecuta `yoby target add laptop --this-machine`
- **THEN** existe `targets/laptop.toml`, y `local.toml` declara `this_target = "laptop"`

#### Scenario: Otra máquina ya declarada
- **WHEN** `local.toml` declara `this_target = "laptop"` y el usuario ejecuta `yoby target add desktop --this-machine`
- **THEN** el comando falla con código 1 e indica que esta máquina ya es `laptop`
- **AND** no se crea `targets/desktop.toml` y `local.toml` no cambia

### Requirement: Registrar una identidad
`yoby identity add <id>` SHALL crear `identities/<id>.toml` y registrarlo en un commit local. Con `--key <ruta>`, repetible, SHALL escribir esas rutas en `[identities.<id>]` de `local.toml`, tal como se indicaron. MUST fallar sin modificar nada si la identidad ya existe, si `local.toml` ya tiene llaves para ella, si una ruta no es absoluta ni empieza con `~/`, o si alguna llave no existe.

#### Scenario: Identidad con llave
- **WHEN** existe `~/.ssh/cliente` y el usuario ejecuta `yoby identity add cliente --key ~/.ssh/cliente`
- **THEN** existe `identities/cliente.toml`, con su commit, y `local.toml` declara `[identities.cliente]` con `keys = ["~/.ssh/cliente"]`

#### Scenario: Ruta relativa
- **WHEN** el usuario ejecuta `yoby identity add cliente --key .ssh/cliente`
- **THEN** el comando falla con código 1 e indica que la ruta debe ser absoluta o empezar con `~/`
- **AND** no se crea `identities/cliente.toml` y `local.toml` no cambia

#### Scenario: Llave inexistente
- **WHEN** no existe `~/.ssh/nada` y el usuario ejecuta `yoby identity add cliente --key ~/.ssh/nada`
- **THEN** el comando falla con código 1 e indica la ruta
- **AND** no se crea `identities/cliente.toml` y `local.toml` no cambia

### Requirement: Crear un proyecto
`yoby project create <id>` SHALL crear `projects/<id>/project.toml` con las identidades de `--identity` y los repositorios de `--repo <url>`, ambos repetibles, en el orden indicado, y registrarlo en un commit local. MUST fallar sin modificar nada si el proyecto ya existe.

#### Scenario: Proyecto con dos repositorios
- **WHEN** el usuario ejecuta `yoby project create api --identity cliente --repo git@github.com:org/api.git --repo git@github.com:org/shared.git`
- **THEN** `projects/api/project.toml` permite la identidad `cliente` y declara los repositorios `api` y `shared`, con `api` como principal
- **AND** hay un commit nuevo que solo incluye ese archivo

### Requirement: Escribir local.toml sin perder contenido
Cuando yoby escribe en `local.toml`, SHALL crear el archivo si no existe y MUST conservar sin cambios el resto de su contenido, incluidos los comentarios y el orden.

#### Scenario: local.toml con comentarios
- **WHEN** `local.toml` tiene comentarios y una tabla `[identities.personal]`, y el usuario ejecuta `yoby target add laptop --this-machine`
- **THEN** `local.toml` declara `this_target = "laptop"` y los comentarios y la tabla `[identities.personal]` siguen iguales

### Requirement: Identidad de git comprobada antes de modificar
Un comando que crea una entidad, incluido `yoby workspace create`, MUST comprobar que git tiene `user.name` y `user.email` antes de modificar nada, y fallar con código 1 y el código de error `git.identity_missing` si faltan, igual que `yoby init`.

#### Scenario: Workspace sin identidad de git
- **WHEN** git no tiene `user.name` ni `user.email` y el usuario ejecuta `yoby workspace create api-fix --project api`
- **THEN** el comando falla con código 1 y `error.code` vale `git.identity_missing`
- **AND** no se clona ningún repositorio ni se crea ninguna carpeta

### Requirement: Catálogo y local.toml cambian juntos
Cuando un comando modifica el catálogo y `local.toml`, como `target add --this-machine` o `identity add --key`, SHALL dejar los dos modificados o ninguno: si falla un paso, MUST deshacer el otro.

#### Scenario: Falla el commit del catálogo
- **WHEN** el usuario ejecuta `yoby target add laptop --this-machine` y falla el commit del catálogo
- **THEN** no existe `targets/laptop.toml` y `local.toml` está igual que antes del comando
