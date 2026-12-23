# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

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
