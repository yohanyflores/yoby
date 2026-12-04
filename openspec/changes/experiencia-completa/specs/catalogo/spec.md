## ADDED Requirements

### Requirement: Definiciones de agentes
`agents/<id>.toml` SHALL definir un agente propio con `install`, el comando de su instalación oficial, y `bin`, la ruta relativa de su ejecutable dentro de la carpeta de instalación (ADR-0015). `yoby catalog validate` MUST rechazar, con código 3, una definición sin esos campos o con `install` vacío, un `bin` vacío, `.`, absoluto o con `..`. `bin` y cada elemento de `links` SHALL quedar normalizados, sin `/` final ni `./`.

#### Scenario: Agente propio válido
- **WHEN** existe `agents/mi-agente.toml` con `install = "curl -fsSL https://ejemplo.dev/install.sh | bash"` y `bin = ".local/bin/mi-agente"`
- **THEN** `yoby catalog validate` lo considera válido

#### Scenario: Ejecutable fuera de la carpeta
- **WHEN** `agents/mi-agente.toml` declara `bin = "../bin/mi-agente"`
- **THEN** la validación falla con código 3 e indica `agents/mi-agente.toml` y el campo `bin`

### Requirement: Identificadores reservados de los agentes
`yoby catalog validate` MUST rechazar, con código 3, un agente propio cuyo identificador sea el de un agente incorporado o el de una carpeta que yoby usa junto a las de los agentes: `bin` y `runtimes` (en `user/agents/`) y `agent` (en `user/identities/<perfil>/`).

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

## MODIFIED Requirements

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
