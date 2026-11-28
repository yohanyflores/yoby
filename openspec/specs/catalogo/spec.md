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
`yoby catalog validate` MUST rechazar los campos que yoby no reconoce en cualquier archivo del catálogo, indicando el archivo y el campo, para que un error de tipeo no pase inadvertido.

#### Scenario: Campo mal escrito
- **WHEN** un workspace declara `projet = "api"` en lugar de `project`
- **THEN** la validación falla con código 3 e indica el archivo y el campo `projet`

### Requirement: Directorios de entidades ausentes
`yoby catalog validate` SHALL tratar un directorio de entidades ausente (`profile/`, `identities/`, `targets/`, `projects/` o `workspaces/`) como un directorio sin entidades, no como un error.

#### Scenario: Directorio ausente
- **WHEN** el catálogo no tiene el directorio `targets/`
- **THEN** la validación no informa error por ese motivo

### Requirement: Archivos que no son entidades
Dentro de `identities/`, `targets/` y `workspaces/`, cada archivo `.toml` es una entidad. Yoby SHALL ignorar los archivos ocultos (los que empiezan con `.`, como `.gitkeep`), y `yoby catalog validate` MUST rechazar cualquier otro archivo que no sea `.toml`, indicando su ruta.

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
