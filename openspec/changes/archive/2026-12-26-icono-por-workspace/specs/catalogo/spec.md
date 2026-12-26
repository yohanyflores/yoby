## ADDED Requirements

### Requirement: Ícono de un workspace
Un workspace SHALL poder declarar `icon = "<estilo>:<semilla>"`, con las reglas del ícono de un proyecto, y la validación MUST rechazar otro estilo u otra forma como en el proyecto. Sin declararlo, su ícono SHALL ser el estilo del ícono de su proyecto con el identificador del workspace como semilla, y SHALL seguir al proyecto si este cambia de estilo. Al leer, una declaración que coincide con ese valor SHALL aceptarse y seguir siendo propia.

#### Scenario: Workspace anterior
- **WHEN** el proyecto `pr-32` tiene el ícono `dogs:pr-32` y `workspaces/pr-32-srv.toml` no declara `icon`
- **THEN** el ícono de `pr-32-srv` es `dogs:pr-32-srv`, y su archivo no cambia

#### Scenario: Se llama como su proyecto
- **WHEN** el workspace `pr-32`, del proyecto `pr-32` con el ícono `dogs:pr-32`, no declara `icon`
- **THEN** su ícono es `dogs:pr-32`, el mismo del proyecto

#### Scenario: El proyecto cambia de estilo
- **WHEN** el proyecto de `pr-32-srv` pasa de `dogs:pr-32` a `cats:pr-32` y `pr-32-srv` no declara `icon`
- **THEN** el ícono de `pr-32-srv` es `cats:pr-32-srv`

#### Scenario: Ícono declarado
- **WHEN** `workspaces/pr-32-srv.toml` declara `icon = "rings:remoto"`
- **THEN** `yoby catalog validate` lo acepta y el ícono de `pr-32-srv` es `rings:remoto`, aunque su proyecto cambie de estilo

#### Scenario: Declarado igual al de por defecto
- **WHEN** `pr-32-srv` declara `icon = "dogs:pr-32-srv"` y su proyecto pasa de `dogs:pr-32` a `cats:pr-32`
- **THEN** `yoby catalog validate` lo acepta, y el ícono de `pr-32-srv` sigue siendo `dogs:pr-32-srv`

#### Scenario: Estilo que yoby no admite
- **WHEN** un workspace declara `icon = "acuarela:api"`
- **THEN** la validación falla con código 3, indica el archivo y el campo `icon`, y lista los estilos admitidos

## MODIFIED Requirements

### Requirement: Ícono de un proyecto
Un proyecto SHALL poder declarar `icon = "<estilo>:<semilla>"`, donde el estilo es uno de los que yoby admite y la semilla está en kebab-case, de cualquier largo. Sin declararlo, su ícono SHALL ser `shapes:<id del proyecto>`. `yoby catalog validate` MUST rechazar otro estilo u otra forma, indicando el archivo y, si el estilo no se admite, los admitidos.

#### Scenario: Ícono declarado
- **WHEN** un proyecto declara `icon = "rings:pagos-2"`
- **THEN** `yoby catalog validate` lo acepta

#### Scenario: Semilla larga
- **WHEN** un proyecto declara un ícono `rings` con una semilla en kebab-case de 100 caracteres
- **THEN** `yoby catalog validate` lo acepta

#### Scenario: Proyecto anterior
- **WHEN** `projects/api/project.toml` no declara `icon`
- **THEN** el ícono del proyecto es `shapes:api`, y su archivo no cambia

#### Scenario: Estilo que yoby no admite
- **WHEN** un proyecto declara `icon = "acuarela:api"`
- **THEN** la validación falla con código 3, indica el archivo y el campo `icon`, y lista los estilos admitidos
