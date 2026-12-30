## MODIFIED Requirements

### Requirement: Configuración de los repositorios ignorada
Mise MUST ignorar la configuración y el descubrimiento de tareas bajo `/workspace/repositories`, `/workspace/lanes` y `/workspace/worktrees`, aunque el usuario las marque como confiables. Las herramientas, el entorno, los hooks y las tareas de esos orígenes MUST NOT aplicarse ni ofrecerse directamente. Se pueden ejecutar copias verificadas de scripts del checkout que el usuario haya aprobado como tareas de la capa del proyecto.

#### Scenario: Repositorio con su propio mise.toml
- **WHEN** el repositorio principal trae un `mise.toml` con la variable `DEL_REPO=1` y la tarea `deploy`, y el usuario ejecuta `mise trust` sobre ese archivo y después `mise env` y `mise tasks ls` en el repositorio
- **THEN** la salida de `mise env` no incluye `DEL_REPO` y la de `mise tasks ls` no incluye `deploy`

#### Scenario: Tarea de archivo del repositorio
- **WHEN** el repositorio principal trae un `mise-tasks/build` ejecutable, sin ningún `mise.toml`, y el usuario ejecuta `mise tasks ls` y `mise run build` en el repositorio
- **THEN** `mise tasks ls` no incluye `build`, y `mise run build` falla sin ejecutar el script

#### Scenario: Tarea del repositorio con el nombre de una del proyecto
- **WHEN** el proyecto declara la tarea `saludo`, que imprime `hola`, el repositorio principal trae un `mise-tasks/saludo` ejecutable que imprime `repo`, y el usuario ejecuta `mise run saludo` en el repositorio
- **THEN** la salida incluye `hola` y no incluye `repo`

#### Scenario: Repositorio dentro de un worktree
- **WHEN** el repositorio principal trae un `mise.toml` con la tarea `deploy`, el usuario crea el worktree `fix-login`, recrea el contenedor si hacía falta y ejecuta `mise tasks ls` en `/workspace/worktrees/fix-login/api`
- **THEN** la salida no incluye `deploy`, también con una imagen de experiencia anterior a los worktrees
