# catalogo Specification

## Purpose

Gestiona el catálogo del usuario: el repositorio git con sus definiciones (perfil, identidades, targets, proyectos y workspaces) en TOML, su validación, la configuración propia de cada máquina y el registro de los cambios que hace yoby.

## Requirements

### Requirement: Ubicación del catálogo
El catálogo SHALL vivir en `$XDG_CONFIG_HOME/yoby/catalog/`, o en `~/.config/yoby/catalog/` si `XDG_CONFIG_HOME` no está definida.

#### Scenario: Sin XDG_CONFIG_HOME
- **WHEN** `XDG_CONFIG_HOME` no está definida y el usuario ejecuta `yoby init`
- **THEN** el catálogo se crea en `~/.config/yoby/catalog/`

#### Scenario: Con XDG_CONFIG_HOME
- **WHEN** `XDG_CONFIG_HOME` vale `/tmp/cfg` y el usuario ejecuta `yoby init`
- **THEN** el catálogo se crea en `/tmp/cfg/yoby/catalog/`

### Requirement: Crear un catálogo nuevo
`yoby init` sin argumentos SHALL crear un catálogo vacío y válido: un repositorio git con `yoby.toml` (que declara la versión del formato) y los directorios `profile/`, `identities/`, `targets/`, `projects/` y `workspaces/`, cada uno con un archivo `.gitkeep` para que git los conserve, registrado en un primer commit local.

#### Scenario: Catálogo nuevo
- **WHEN** no existe un catálogo y el usuario ejecuta `yoby init`
- **THEN** existe un repositorio git en la ubicación del catálogo con `yoby.toml` y los cinco directorios, cada uno con su `.gitkeep`
- **AND** el repositorio tiene exactamente un commit
- **AND** `yoby catalog validate` lo considera válido

### Requirement: Clonar un catálogo existente
`yoby init <url>` SHALL clonar el catálogo desde la URL git indicada en la ubicación del catálogo, y validarlo después de clonarlo.

#### Scenario: Clonado de un catálogo válido
- **WHEN** el usuario ejecuta `yoby init <url>` con la URL de un catálogo válido
- **THEN** el catálogo queda clonado en su ubicación y el comando termina con código 0

#### Scenario: URL con credenciales
- **WHEN** el usuario ejecuta `yoby init <url>` con una URL que incluye credenciales, en la autoridad (por ejemplo, `https://usuario:token@host/repo.git`) o en la consulta (por ejemplo, `https://host/repo.git?access_token=token`), y el clonado falla
- **THEN** ningún mensaje, ni en texto ni en `--json`, contiene la contraseña o el token de la URL

#### Scenario: Clonado de un catálogo sin entidades
- **WHEN** el usuario clona con `yoby init <url>` un catálogo recién creado por `yoby init`, sin ninguna entidad
- **THEN** el clon tiene los cinco directorios y el comando termina con código 0

#### Scenario: Clonado de un catálogo inválido
- **WHEN** el repositorio clonado no es un catálogo válido
- **THEN** el comando termina con código 3 e informa los errores de validación
- **AND** el clon se elimina y la ubicación del catálogo queda como estaba antes del comando
- **AND** un nuevo `yoby init <url>` con la URL de un catálogo válido termina con código 0

### Requirement: Sin catálogos a medio crear
Si `yoby init` (nuevo o clonado) falla en cualquier paso, MUST dejar la ubicación del catálogo como estaba antes del comando: inexistente o vacía. Antes de modificar el disco SHALL verificar lo que ya puede saber que va a fallar, como la falta de identidad de git. Si un paso falla después, SHALL eliminar lo que creó en esa ejecución y MUST NOT eliminar nada que existiera antes.

#### Scenario: Falta la identidad de git
- **WHEN** git no tiene `user.name` ni `user.email` y el usuario ejecuta `yoby init`
- **THEN** el comando falla con código 1 y explica cómo configurar la identidad
- **AND** la ubicación del catálogo no existe, o sigue vacía si ya existía vacía

#### Scenario: Reintento después de corregir el problema
- **WHEN** el usuario configura la identidad de git después del fallo anterior y vuelve a ejecutar `yoby init`
- **THEN** el comando termina con código 0 y crea el catálogo completo, con su primer commit

#### Scenario: Fallo en un paso posterior
- **WHEN** falla un paso de `yoby init` después de haber creado archivos
- **THEN** yoby elimina lo que creó en esa ejecución y la ubicación queda como estaba antes del comando
- **AND** el mensaje explica la causa en términos del usuario (por ejemplo, que no se pudo crear el primer commit y por qué), sin detalles internos del plan, e indica que no quedó nada creado

#### Scenario: La limpieza también falla
- **WHEN** falla un paso de `yoby init` y después falla la eliminación de lo creado
- **THEN** el comando falla con código 1 e informa las dos cosas: la causa original y la ruta que quedó a medias, con la indicación de borrarla a mano
- **AND** esto vale también cuando el clon era inválido: el código es 1 y no 3, porque lo urgente es la ruta que quedó a medias

### Requirement: No sobrescribir un catálogo existente
`yoby init` MUST fallar sin modificar nada si la ubicación del catálogo ya existe y no está vacía.

#### Scenario: Catálogo ya existente
- **WHEN** ya existe un catálogo y el usuario ejecuta `yoby init`
- **THEN** el comando falla con código 1 e indica la ruta existente
- **AND** el contenido de esa ruta no cambia

### Requirement: Catálogo inexistente
Si la ubicación del catálogo no existe, `yoby catalog validate` MUST fallar con código 1 y el código de error `catalog.not_found`, indicar la ruta esperada y sugerir `yoby init`. Un directorio que existe pero no tiene `yoby.toml` es un catálogo inválido, no inexistente.

#### Scenario: Sin catálogo
- **WHEN** la ubicación del catálogo no existe y el usuario ejecuta `yoby catalog validate --json`
- **THEN** el comando termina con código 1 y `error.code` vale `catalog.not_found`
- **AND** el mensaje indica la ruta esperada y sugiere ejecutar `yoby init`

### Requirement: Validar el formato de los archivos
`yoby catalog validate` SHALL rechazar un catálogo cuyo `yoby.toml` falte, declare una versión de formato no soportada, o en el que algún archivo TOML tenga errores de sintaxis. Cada error SHALL indicar el archivo y, cuando aplique, la línea.

#### Scenario: Archivo TOML con error de sintaxis
- **WHEN** `targets/dev-01.toml` contiene TOML inválido
- **THEN** la validación falla con código 3
- **AND** el error indica `targets/dev-01.toml` y la línea del problema

#### Scenario: Versión de formato no soportada
- **WHEN** `yoby.toml` declara una versión de formato que yoby no soporta
- **THEN** la validación falla con código 3 e indica la versión encontrada y las soportadas

### Requirement: Campos desconocidos
`yoby catalog validate` MUST rechazar los campos que yoby no reconoce en cualquier archivo del catálogo, indicando el archivo y el campo, para que un error de tipeo no pase inadvertido. Los archivos en formato mise (`projects/<id>/mise.toml`, `profile/config.toml` y los `mise.lock`) son la excepción: sus campos son de mise, y yoby solo exige que sean TOML válido.

#### Scenario: Campo mal escrito
- **WHEN** un workspace declara `projet = "api"` en lugar de `project`
- **THEN** la validación falla con código 3 e indica el archivo y el campo `projet`

#### Scenario: Campo propio de mise
- **WHEN** `projects/api/mise.toml` declara `[settings]` con `experimental = true`
- **THEN** `yoby catalog validate` lo considera válido

### Requirement: Directorios de entidades ausentes
`yoby catalog validate` SHALL tratar un directorio de entidades ausente (`profile/`, `identities/`, `targets/`, `projects/`, `workspaces/` o `agents/`) como un directorio sin entidades, no como un error.

#### Scenario: Directorio ausente
- **WHEN** el catálogo no tiene el directorio `targets/`
- **THEN** la validación no informa error por ese motivo

#### Scenario: Catálogo sin agentes propios
- **WHEN** el catálogo no tiene el directorio `agents/`
- **THEN** la validación no informa error por ese motivo

### Requirement: Archivos que no son entidades
Dentro de `identities/`, `targets/`, `workspaces/` y `agents/`, cada archivo `.toml` es una entidad. Yoby SHALL ignorar los archivos ocultos (los que empiezan con `.`, como `.gitkeep`), y `yoby catalog validate` MUST rechazar cualquier otro archivo que no sea `.toml`, indicando su ruta.

#### Scenario: Archivo oculto
- **WHEN** `targets/` contiene `.gitkeep`
- **THEN** la validación lo ignora

#### Scenario: Archivo inesperado
- **WHEN** `targets/` contiene `README.md`
- **THEN** la validación falla con código 3 e indica `targets/README.md`

### Requirement: Identificadores de entidades
El identificador de cada entidad SHALL coincidir con el nombre de su archivo (o de su directorio, en el caso de los proyectos) y SHALL estar en kebab-case. `yoby catalog validate` MUST rechazar los que no cumplan.

#### Scenario: Identificador inválido
- **WHEN** existe `targets/Dev_01.toml`
- **THEN** la validación falla con código 3 e indica que el identificador no está en kebab-case

### Requirement: Validar referencias entre entidades
`yoby catalog validate` SHALL rechazar las referencias a entidades inexistentes: los campos `project`, `target` e `identity` de un workspace, y cada elemento de `identities` de un proyecto. SHALL informar todas las referencias rotas, no solo la primera.

#### Scenario: Workspace con proyecto inexistente
- **WHEN** `workspaces/api-fix.toml` referencia el proyecto `api` y no existe `projects/api/`
- **THEN** la validación falla con código 3 e indica la referencia rota

#### Scenario: Varias referencias rotas
- **WHEN** el catálogo tiene dos referencias rotas en archivos distintos
- **THEN** la validación informa las dos

### Requirement: Identidad del workspace permitida por su proyecto
`yoby catalog validate` MUST rechazar un workspace cuya identidad elegida no esté entre las identidades permitidas por su proyecto.

#### Scenario: Identidad no permitida
- **WHEN** el proyecto `sgaweb` permite solo la identidad `siriux` y un workspace de `sgaweb` elige `personal`
- **THEN** la validación falla con código 3 e indica la identidad no permitida

### Requirement: Configuración local de la máquina
Yoby SHALL leer la configuración propia de la máquina desde `$XDG_CONFIG_HOME/yoby/local.toml` (o `~/.config/yoby/local.toml`), fuera del repositorio del catálogo. El archivo es opcional; si existe y no es TOML válido, los comandos que lo usan MUST fallar indicando el archivo y la línea.

#### Scenario: Sin local.toml
- **WHEN** no existe `local.toml` y el usuario ejecuta `yoby catalog validate`
- **THEN** el comando funciona con valores por defecto

#### Scenario: local.toml inválido
- **WHEN** `local.toml` contiene TOML inválido
- **THEN** el comando falla e indica `local.toml` y la línea del problema

### Requirement: Commits locales de los cambios de yoby
Cada cambio que yoby haga en el catálogo SHALL quedar registrado en un commit local con un mensaje descriptivo que solo incluya los archivos modificados por yoby. Yoby MUST NOT ejecutar `push` ni `pull` sobre el catálogo.

#### Scenario: Cambios del usuario sin commitear
- **WHEN** el usuario tiene cambios sin commitear en un archivo del catálogo y yoby modifica otro archivo
- **THEN** el commit de yoby contiene solo el archivo que modificó yoby
- **AND** los cambios del usuario siguen sin commitear

#### Scenario: Sin acceso a remotos
- **WHEN** yoby registra un cambio en un catálogo que tiene un remoto configurado
- **THEN** no se ejecuta ningún `push` ni `pull`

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
`local.toml` SHALL aceptar `this_target`, el target que es la máquina actual; `terminal`, que vale `"kitty"` o `"ghostty"`; `experience` (ver «Canal de la experiencia en local.toml»); y una tabla `[identities.<id>]` por identidad con `keys`, la lista de rutas de sus llaves privadas SSH en esta máquina. Una ruta MUST ser absoluta o empezar con `~/`. Los comandos que leen `local.toml` MUST rechazar los campos desconocidos y cualquier otro valor de `terminal`, indicando el archivo y el campo.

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

### Requirement: Errores de local.toml
Todo problema de `local.toml` (sintaxis, esquema o referencias al catálogo) SHALL hacer fallar el comando con código 1 y el código de error `config.local_invalid`, no con el 3, que queda para el catálogo.

#### Scenario: Error de local.toml con el catálogo válido
- **WHEN** el catálogo es válido y `local.toml` declara un campo desconocido
- **THEN** `yoby catalog validate --json` termina con código 1 y `error.code` vale `config.local_invalid`

### Requirement: Referencias de local.toml
`yoby catalog validate` SHALL rechazar un `this_target` que no sea un target del catálogo y una tabla `[identities.<id>]` cuya identidad no exista, indicando `local.toml` y la referencia rota. Una tabla `[interaction.workspaces.<ws>]` cuyo workspace no exista MUST NOT ser un error en ningún comando: SHALL ignorarse, porque el workspace pudo borrarse, también desde otro host.

#### Scenario: Máquina actual inexistente
- **WHEN** `local.toml` declara `this_target = "laptop"` y no existe `targets/laptop.toml`
- **THEN** la validación falla con código 1 e indica `local.toml` y la referencia `laptop`

#### Scenario: Workspace inexistente
- **WHEN** `local.toml` declara `[interaction.workspaces.viejo]` y no existe `workspaces/viejo.toml`
- **THEN** `yoby catalog validate` lo considera válido, y `yoby open api-fix` no falla por esa tabla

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
`yoby project create <id>` SHALL crear `projects/<id>/project.toml` con las identidades de `--identity`, los repositorios de `--repo <url>` y las labels de `--label`, los tres repetibles y en el orden indicado, y el ícono de `--icon`, si se indica, y registrarlo en un commit local. MUST fallar sin modificar nada si el proyecto ya existe.

#### Scenario: Proyecto con dos repositorios
- **WHEN** el usuario ejecuta `yoby project create api --identity cliente --repo git@github.com:org/api.git --repo git@github.com:org/shared.git`
- **THEN** `projects/api/project.toml` permite la identidad `cliente` y declara los repositorios `api` y `shared`, con `api` como principal
- **AND** hay un commit nuevo que solo incluye ese archivo

#### Scenario: Proyecto con label e ícono
- **WHEN** el usuario ejecuta `yoby project create pagos --identity cliente --label acme --icon rings:pagos`
- **THEN** `projects/pagos/project.toml` declara `labels = ["acme"]` e `icon = "rings:pagos"`

#### Scenario: Label inválida
- **WHEN** el usuario ejecuta `yoby project create pagos --label "Acme SA"`
- **THEN** el comando falla con código 1, indica la label y no crea `projects/pagos/`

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

### Requirement: Definiciones de agentes
`agents/<id>.toml` SHALL definir un agente propio con `install`, el comando de su instalación oficial, y `bin`, la ruta relativa de su ejecutable dentro de la carpeta de instalación (ADR-0015). `yoby catalog validate` MUST rechazar, con código 3, una definición sin esos campos o con `install` vacío, un `bin` vacío, `.`, absoluto o con `..`. `bin` y cada elemento de `links` SHALL quedar normalizados, sin `/` final ni `./`.

#### Scenario: Agente propio válido
- **WHEN** existe `agents/mi-agente.toml` con `install = "curl -fsSL https://ejemplo.dev/install.sh | bash"` y `bin = ".local/bin/mi-agente"`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: Ejecutable fuera de la carpeta
- **WHEN** `agents/mi-agente.toml` declara `bin = "../bin/mi-agente"`
- **THEN** la validación falla con código 3 e indica `agents/mi-agente.toml` y el campo `bin`

### Requirement: Identificadores reservados de los agentes
`yoby catalog validate` MUST rechazar, con código 3, un agente propio cuyo identificador sea el de un agente incorporado o el de una carpeta que yoby usa o usó junto a las de los agentes: `bin` y `runtimes` (en `user/agents/`) y `agent` (la carpeta vieja del agente SSH en `user/identities/<perfil>/`).

#### Scenario: Identificador de un agente incorporado
- **WHEN** existe `agents/claude.toml`
- **THEN** la validación falla con código 3 e indica `agents/claude.toml` y que `claude` es un agente incorporado

#### Scenario: Identificador de una carpeta de yoby
- **WHEN** existe `agents/bin.toml`
- **THEN** la validación falla con código 3 e indica `agents/bin.toml` y que `bin` es una carpeta de yoby

### Requirement: Campos opcionales de los agentes
`agents/<id>.toml` SHALL aceptar además `id` (igual al nombre del archivo), `name`, `env`, `links`, `args` y `node` (ADR-0015). `yoby catalog validate` MUST rechazar, con código 3 e indicando el archivo y el campo: un nombre de variable de `env` que no sea `[A-Za-z_][A-Za-z0-9_]*`, un elemento de `links` vacío, `.`, absoluto o con `..`, y un `node` que no tenga la forma `>=X.Y` o `>=X.Y.Z`.

#### Scenario: Enlace fuera del home
- **WHEN** `agents/mi-agente.toml` declara `links = ["../../etc"]`
- **THEN** la validación falla con código 3 e indica `agents/mi-agente.toml` y el campo `links`

#### Scenario: Variable inválida
- **WHEN** `agents/mi-agente.toml` declara `env = { "MI-VAR" = "1" }`
- **THEN** la validación falla con código 3 e indica `agents/mi-agente.toml` y el campo `env`

### Requirement: Canal de la experiencia en local.toml
`local.toml` SHALL aceptar `experience`, el canal de la imagen de experiencia en esta máquina, que vale `"main"` o `"local"`. Sin el campo, yoby usa la imagen que trae fijada. Los comandos que leen `local.toml` MUST rechazar cualquier otro valor, indicando el archivo, el campo y los valores aceptados.

#### Scenario: Canal de la experiencia
- **WHEN** `local.toml` declara `experience = "main"`
- **THEN** `yoby catalog validate` lo acepta

#### Scenario: Canal desconocido
- **WHEN** `local.toml` declara `experience = "beta"`
- **THEN** `yoby catalog validate` falla con código 1, `error.code` vale `config.local_invalid`, y se indica `local.toml`, el campo `experience` y los valores aceptados

### Requirement: Importación de mise versionada por proyecto
El catálogo SHALL aceptar un registro opcional `projects/<proyecto>/mise-imports.toml` con las herramientas y tareas aprobadas, su procedencia y las huellas de los scripts que se referencian. La configuración manual sigue en `projects/<proyecto>/mise.toml`. El registro SHALL poder usarse sin conocer las rutas absolutas de un workspace del host ni abrir el checkout que sirvió de origen.

#### Scenario: Importación de otro workspace
- **WHEN** el catálogo contiene una importación aprobada desde un workspace que no existe en esta máquina
- **THEN** `yoby catalog validate` acepta el registro válido y sus entradas se pueden combinar con la configuración del proyecto

### Requirement: Validación de la importación de mise
`yoby catalog validate` MUST rechazar con código 3 y la ruta del registro las versiones de formato desconocidas, registros mal formados o sin entradas, rutas inválidas, herramientas o tareas fuera del subconjunto importable, huellas y metadatos de origen inválidos, ciclos y duplicados. MUST aceptar un registro bien formado aunque haya cambiado el repo principal configurado.

#### Scenario: Registro inválido
- **WHEN** el registro tiene una versión de formato desconocida, una tarea con `run` y `file`, una interpolación de mise, una huella ausente o inválida, un ciclo o una referencia absoluta a un script
- **THEN** `yoby catalog validate` falla con código 3 e indica `projects/<proyecto>/mise-imports.toml`

#### Scenario: El origen registrado ya no coincide con el proyecto
- **WHEN** el catálogo cambia la URL del repositorio principal y conserva una importación bien formada del anterior
- **THEN** `yoby catalog validate` acepta el catálogo y sigue siendo posible abrir un workspace o retirar el registro con `--clear`

### Requirement: Ajustes del perfil para yoby
`profile/yoby.toml` SHALL ser opcional y reservado para los ajustes del perfil que lee yoby. `yoby catalog validate` MUST rechazar con código 3 un `profile/yoby.toml` que no sea TOML válido, indicando su ruta y la línea, o que declare un campo desconocido, indicando el campo.

#### Scenario: Campo desconocido en yoby.toml
- **WHEN** `profile/yoby.toml` declara `[persists]` en lugar de `[persist]`
- **THEN** la validación falla con código 3 e indica `profile/yoby.toml` y el campo `persists`

#### Scenario: Perfil sin yoby.toml
- **WHEN** `profile/` tiene `config.toml` y no tiene `yoby.toml`
- **THEN** `yoby catalog validate` lo considera válido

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

### Requirement: Labels de un proyecto
Un proyecto SHALL poder declarar `labels`, una lista de nombres en kebab-case. `yoby catalog validate` MUST rechazar una label que no lo esté y una repetida en el mismo proyecto, indicando el archivo y la label. Un workspace no declara labels: SHALL tener las de su proyecto.

#### Scenario: Proyecto de un cliente
- **WHEN** `projects/pagos/project.toml` declara `labels = ["acme"]`
- **THEN** `yoby catalog validate` lo acepta, y los workspaces de `pagos` tienen la label `acme`

#### Scenario: Label inválida
- **WHEN** un proyecto declara `labels = ["Acme SA"]`
- **THEN** la validación falla con código 3 e indica el archivo, el campo `labels` y `Acme SA`

#### Scenario: Label repetida
- **WHEN** un proyecto declara `labels = ["acme", "acme"]`
- **THEN** la validación falla con código 3 e indica la label repetida

### Requirement: Ícono de un proyecto
Un proyecto SHALL poder declarar `icon = "<estilo>:<semilla>"`, donde el estilo es uno de los que yoby admite y la semilla está en kebab-case y tiene hasta 64 caracteres. Sin declararlo, su ícono SHALL ser `shapes:<id del proyecto>`. `yoby catalog validate` MUST rechazar otro estilo u otra forma, indicando el archivo y, si el estilo no se admite, los admitidos.

#### Scenario: Ícono declarado
- **WHEN** un proyecto declara `icon = "rings:pagos-2"`
- **THEN** `yoby catalog validate` lo acepta

#### Scenario: Proyecto anterior
- **WHEN** `projects/api/project.toml` no declara `icon`
- **THEN** el ícono del proyecto es `shapes:api`, y su archivo no cambia

#### Scenario: Estilo que yoby no admite
- **WHEN** un proyecto declara `icon = "acuarela:api"`
- **THEN** la validación falla con código 3, indica el archivo y el campo `icon`, y lista los estilos admitidos

### Requirement: Editar un proyecto
`yoby project edit <id>` SHALL cambiar en `projects/<id>/project.toml` las labels, con `--label` repetible, que reemplaza todas las que tenía, o `--no-labels`, que las quita; y el ícono, con `--icon`. SHALL conservar sin cambios el resto del archivo, incluidos los comentarios y el orden, y registrarlo en un commit local. Si nada cambia y el archivo ya está commiteado, SHALL terminar con código 0, sin commit, e informarlo.

#### Scenario: Cambiar de cliente
- **WHEN** `pagos` tiene `labels = ["acme"]` y un comentario junto a sus repositorios, y el usuario ejecuta `yoby project edit pagos --label globex --label urgente`
- **THEN** `pagos` declara `labels = ["globex", "urgente"]`, el comentario y el resto del archivo siguen iguales, y hay un commit nuevo que solo incluye ese archivo

#### Scenario: Primera label de un proyecto existente
- **WHEN** `api` no declara `labels`, tiene dos tablas `[[repositories]]`, y el usuario ejecuta `yoby project edit api --label acme`
- **THEN** `api` declara la label `acme` y conserva sus dos repositorios

#### Scenario: Quitar las labels
- **WHEN** el usuario ejecuta `yoby project edit pagos --no-labels`
- **THEN** `pagos` no declara `labels`, y el comentario que tenía esa línea sigue en el archivo

#### Scenario: Edición cortada antes del commit
- **WHEN** `yoby project edit pagos --label globex` se corta después de escribir el archivo y antes del commit, y el usuario lo repite
- **THEN** el comando registra el cambio en un commit local

#### Scenario: Sin cambios
- **WHEN** `pagos` tiene `labels = ["acme"]` y el usuario ejecuta `yoby project edit pagos --label acme`
- **THEN** el comando termina con código 0, informa que no había nada que cambiar y no hay commit nuevo

### Requirement: Edición de un proyecto rechazada
`yoby project edit` MUST fallar sin modificar nada: con código 2 si no se pide ningún cambio o se combinan `--label` y `--no-labels`; con código 1 y `project.not_found` si el proyecto no existe; con código 1 si una label o el ícono no son válidos; y con código 1 y `project.edit_unsupported` si el archivo declara el campo de una forma que yoby no sabe editar.

#### Scenario: Nada que editar
- **WHEN** el usuario ejecuta `yoby project edit pagos` sin opciones
- **THEN** el comando falla con código 2 y nombra `--label`, `--no-labels` e `--icon`

#### Scenario: Forma que yoby no sabe editar
- **WHEN** `pagos` declara `labels` en varias líneas y el usuario ejecuta `yoby project edit pagos --label globex`
- **THEN** el comando falla con código 1 y `project.edit_unsupported`, indica el archivo para editarlo a mano, y el archivo no cambia

### Requirement: Listar los proyectos
`yoby project list` SHALL mostrar todos los proyectos del catálogo, ordenados por identificador, con sus labels, sus identidades permitidas, sus repositorios y sus workspaces, también los que no tienen ninguno. Con `--json` SHALL incluir además el ícono y la URL de cada repositorio, con el principal primero. MUST NOT conectarse a ningún target ni modificar nada. Sin proyectos, SHALL terminar con código 0 e informarlo.

#### Scenario: Proyecto sin workspaces
- **WHEN** `facturas` no tiene workspaces, `pagos` tiene `api-pagos` y `pagos-local`, y el usuario ejecuta `yoby project list --json`
- **THEN** la salida trae `facturas` con una lista de workspaces vacía y `pagos` con los dos

#### Scenario: Servidor apagado
- **WHEN** el único workspace de `infra` está en un target que no responde y el usuario ejecuta `yoby project list`
- **THEN** el comando muestra `infra` sin intentar conectarse

### Requirement: Listar proyectos por label
Con `--label <label>`, repetible, `yoby project list` SHALL mostrar solo los proyectos que tienen al menos una de esas labels, y MUST NOT nombrar otros proyectos ni las demás labels de los que muestra. Sin resultados, SHALL terminar con código 0 e informarlo. Una label que no está en kebab-case MUST fallar con código 1. Si el catálogo no es válido, el error SHALL remitir a `yoby catalog validate`, sin el detalle.

#### Scenario: Por label
- **WHEN** `pagos` y `facturas` tienen la label `acme`, `infra` tiene `globex`, y el usuario ejecuta `yoby project list --label acme`
- **THEN** la salida muestra `pagos` y `facturas`, y no nombra `infra` ni `globex`

#### Scenario: Label sin proyectos
- **WHEN** ningún proyecto tiene la label `otra` y el usuario ejecuta `yoby project list --label otra`
- **THEN** el comando termina con código 0 e informa que ningún proyecto la tiene
