# workspaces Specification

## Purpose

Materializa un proyecto en un target: define el workspace en el catálogo, crea su estructura de carpetas en el target y clona sus repositorios con la identidad elegida, sin dejar nada a medias si algo falla.

## Requirements

### Requirement: Crear un workspace
`yoby workspace create <id> --project <p>` SHALL crear `workspaces/<id>.toml` con el proyecto, el target, la identidad y la rama inicial (`--branch`, opcional), crear la estructura del workspace en el target y clonar los repositorios del proyecto. El commit local SHALL hacerse al final e incluir solo `workspaces/<id>.toml`.

#### Scenario: Workspace en la máquina actual
- **WHEN** `laptop` es la máquina actual, el proyecto `api` permite solo `cliente`, y el usuario ejecuta `yoby workspace create api-fix --project api`
- **THEN** existe `workspaces/api-fix.toml` con `project = "api"`, `target = "laptop"` e `identity = "cliente"`
- **AND** los repositorios del proyecto están clonados en el workspace
- **AND** hay un commit nuevo que solo incluye `workspaces/api-fix.toml`

### Requirement: Target por defecto
Sin `--target`, `yoby workspace create` SHALL usar el target que `local.toml` declara como `this_target`. Si no hay ninguno, MUST fallar con código 1 sin modificar nada y sugerir `yoby target add <id> --this-machine`.

#### Scenario: Sin máquina actual declarada
- **WHEN** `local.toml` no declara `this_target` y el usuario ejecuta `yoby workspace create api-fix --project api`
- **THEN** el comando falla con código 1 y sugiere `yoby target add <id> --this-machine`

### Requirement: Identidad por defecto
Sin `--identity`, `yoby workspace create` SHALL usar la única identidad que permite el proyecto. Si el proyecto permite más de una, MUST fallar con código 2 sin modificar nada, listando las identidades permitidas. Si no permite ninguna, MUST fallar con código 1 sin modificar nada, indicándolo.

#### Scenario: Proyecto sin identidades
- **WHEN** el proyecto `api` no permite ninguna identidad y el usuario no indica `--identity`
- **THEN** el comando falla con código 1 e indica que el proyecto no permite ninguna identidad

#### Scenario: Proyecto con dos identidades
- **WHEN** el proyecto `api` permite `cliente` y `personal`, y el usuario no indica `--identity`
- **THEN** el comando falla con código 2 y lista `cliente` y `personal`

### Requirement: No sobrescribir un workspace
`yoby workspace create` MUST fallar con código 1 sin modificar nada si el workspace ya existe en el catálogo, o si su carpeta ya existe en el target, indicando cuál de los dos.

#### Scenario: Carpeta existente en el target
- **WHEN** no existe `workspaces/api-fix.toml` pero existe `<raíz>/workspaces/api-fix/` en el target
- **THEN** el comando falla con código 1, indica la ruta, y su contenido no cambia

### Requirement: Estructura del workspace
`yoby workspace create` SHALL crear, con el usuario del target, la raíz de yoby y `user/identities/<perfil>/agent/` con permisos `700` si no existen, y `workspaces/<id>/` con `.yoby/`, `repositories/`, `inbox/`, `sandbox/`, `state/`, `mise/` y `services/`. Si la raíz ya existe y otros usuarios pueden acceder a ella (siguiendo un enlace simbólico, si lo es), MUST fallar sin modificar nada.

#### Scenario: Primera vez en la máquina
- **WHEN** la raíz de yoby no existe y el usuario crea un workspace
- **THEN** la raíz existe con permisos `700` y el workspace tiene sus siete carpetas

#### Scenario: Raíz accesible por otros
- **WHEN** la raíz de yoby existe con permisos `755`
- **THEN** el comando falla con código 1, indica la raíz y sus permisos, y no crea nada

### Requirement: Clonado de los repositorios
Cada repositorio del proyecto SHALL clonarse en `workspaces/<id>/repositories/<nombre>/` del target, con la identidad del workspace (ver capacidad `identidades`). Los repositorios auxiliares SHALL quedar en la rama por defecto de su remoto.

#### Scenario: Proyecto con dos repositorios
- **WHEN** el proyecto declara `api` y `shared` y el usuario crea un workspace
- **THEN** existen `repositories/api/` y `repositories/shared/`, cada uno con su remoto `origin`

### Requirement: Rama inicial
Con `--branch <rama>`, el repositorio principal SHALL quedar en esa rama: si es la rama por defecto del remoto, se queda en ella; si existe en el remoto, la sigue; si no, la crea localmente desde la rama por defecto del remoto, sin hacer push. Sin `--branch`, queda en la rama por defecto del remoto.

#### Scenario: Rama que ya existe en el remoto
- **WHEN** el remoto del repositorio principal tiene la rama `fix-login` y el usuario indica `--branch fix-login`
- **THEN** el repositorio principal está en `fix-login`, siguiendo a `origin/fix-login`

#### Scenario: Rama por defecto
- **WHEN** la rama por defecto del remoto es `main` y el usuario indica `--branch main`
- **THEN** el repositorio principal está en `main` y el comando termina bien

#### Scenario: Rama nueva
- **WHEN** el remoto no tiene la rama `fix-login` y el usuario indica `--branch fix-login`
- **THEN** el repositorio principal está en una rama local `fix-login` creada desde la rama por defecto del remoto
- **AND** no se hizo push

### Requirement: Sin workspaces a medio crear
Si `yoby workspace create` falla en cualquier paso, SHALL eliminar lo que creó en esa ejecución (carpetas, clones parciales y `workspaces/<id>.toml`), sin hacer commit, y MUST NOT eliminar nada que existiera antes. Si la limpieza falla, SHALL fallar con código 1 e informar la causa original y la ruta que quedó a medias.

#### Scenario: Falla el segundo clonado
- **WHEN** el primer repositorio se clona bien y el segundo falla
- **THEN** no existe `<raíz>/workspaces/<id>/` ni `workspaces/<id>.toml`, y no hay commit nuevo
- **AND** la raíz de yoby y `user/` siguen existiendo si ya existían antes del comando

### Requirement: Resultado de la creación
Al terminar bien, `yoby workspace create` SHALL informar el workspace, el target, la ruta del workspace en el target y, por cada repositorio, su nombre, su ruta y su rama. Con `--json`, esos datos SHALL ir en el documento JSON del resultado.

#### Scenario: Resultado en JSON
- **WHEN** el usuario ejecuta `yoby workspace create api-fix --project api --json`
- **THEN** el JSON incluye el workspace, el target, la ruta del workspace y la lista de repositorios con nombre, ruta y rama
