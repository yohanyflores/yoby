## MODIFIED Requirements

### Requirement: Editar un proyecto
`yoby project edit <id>` SHALL cambiar en `projects/<id>/project.toml`:
- las labels, con `--label` repetible, que reemplaza todas las que tenía, o con `--no-labels`, que las quita;
- el ícono, con `--icon`;
- las identidades permitidas, con `--identity` repetible, que reemplaza todas las que tenía;
- los repositorios, con `--repo <url>` repetible, que reemplaza todos en el orden indicado, el primero como principal, o con `--no-repos`, que los quita. Un repositorio cuya URL ya estaba conserva su nombre; uno nuevo toma el nombre que se deduce de la URL. Los nombres MUST ser únicos después de aplicar esa regla. Si el proyecto declara la misma URL más de una vez, cambiar sus repositorios MUST fallar con `project.edit_unsupported`.

SHALL conservar sin cambios el resto del archivo, incluidos los comentarios y el orden, y registrarlo en un commit local. La única excepción son los comentarios dentro de las tablas de repositorios cuando estos se reemplazan: se pierden, y el resultado lo avisa. Si nada cambia y el archivo ya está commiteado, SHALL terminar con código 0, sin commit, e informarlo.

#### Scenario: Cambiar de cliente
- **WHEN** `pagos` tiene `labels = ["acme"]` y un comentario junto a sus repositorios, y el usuario ejecuta `yoby project edit pagos --label globex --label urgente`
- **THEN** `pagos` declara `labels = ["globex", "urgente"]`, el comentario y el resto del archivo siguen iguales, y hay un commit nuevo que solo incluye ese archivo

#### Scenario: Primera label de un proyecto existente
- **WHEN** `api` no declara `labels`, tiene dos tablas `[[repositories]]`, y el usuario ejecuta `yoby project edit api --label acme`
- **THEN** `api` declara la label `acme` y conserva sus dos repositorios

#### Scenario: Quitar las labels
- **WHEN** el usuario ejecuta `yoby project edit pagos --no-labels`
- **THEN** `pagos` no declara `labels`, y el comentario que tenía esa línea sigue en el archivo

#### Scenario: Permitir otra identidad
- **WHEN** `pagos` permite `prueba`, ningún workspace de `pagos` usa `prueba`, y el usuario ejecuta `yoby project edit pagos --identity personal`
- **THEN** `pagos` declara `identities = ["personal"]` y hay un commit nuevo que solo incluye ese archivo

#### Scenario: Edición cortada antes del commit
- **WHEN** `yoby project edit pagos --label globex` se corta después de escribir el archivo y antes del commit, y el usuario lo repite
- **THEN** el comando registra el cambio en un commit local

#### Scenario: Sin cambios
- **WHEN** `pagos` tiene `labels = ["acme"]` y el usuario ejecuta `yoby project edit pagos --label acme`
- **THEN** el comando termina con código 0, informa que no había nada que cambiar y no hay commit nuevo

### Requirement: Edición de un proyecto rechazada
`yoby project edit` MUST fallar sin modificar nada en estos casos:
- con código 2 si no se pide ningún cambio, o si se combinan `--label` con `--no-labels` o `--repo` con `--no-repos`;
- con código 1 y `project.not_found` si el proyecto no existe;
- con código 1 si una label, el ícono, una identidad o un repositorio no son válidos, con el mismo código de error que `project create`;
- con código 1 y `project.edit_unsupported` si el archivo declara el campo de una forma que yoby no sabe editar.

En los errores de una label, el ícono, una identidad o un repositorio, `error.details.field` SHALL indicar el campo: `labels`, `icon`, `identities` o `repositories`.

#### Scenario: Nada que editar
- **WHEN** el usuario ejecuta `yoby project edit pagos` sin opciones
- **THEN** el comando falla con código 2 y nombra `--label`, `--no-labels`, `--icon`, `--identity`, `--repo` y `--no-repos`

#### Scenario: Forma que yoby no sabe editar
- **WHEN** `pagos` declara `labels` en varias líneas y el usuario ejecuta `yoby project edit pagos --label globex`
- **THEN** el comando falla con código 1 y `project.edit_unsupported`, indica el archivo para editarlo a mano, y el archivo no cambia

#### Scenario: Identidad que no existe
- **WHEN** no existe `identities/nadie.toml` y el usuario ejecuta `yoby project edit pagos --identity nadie`
- **THEN** el comando falla con código 1, `error.code` vale `project.invalid_identity`, y el archivo no cambia

### Requirement: Borrado con cambios sin registrar
`yoby target delete`, `yoby identity delete` y `yoby project delete` MUST fallar con código 1 y `catalog.uncommitted`, sin modificar nada, si lo que se borra no está en el último commit del catálogo, o si lo que puede referenciarlo (`workspaces/`, y además `projects/` para una identidad) tiene cambios sin registrar: el commit del borrado solo incluye lo borrado, y dejaría en el último commit referencias a lo borrado. En `yoby project delete`, además, MUST fallar así en dos casos más: si `projects/<id>/` tiene cambios respecto del último commit o archivos sin seguimiento, también los ignorados por git; o si `workspaces/` tiene archivos sin seguimiento. Lo mismo vale al terminar un borrado cortado.

#### Scenario: Referencia quitada a mano sin commit
- **WHEN** el usuario quitó `cliente` de `projects/pagos/project.toml` sin hacer commit y ejecuta `yoby identity delete cliente`
- **THEN** el comando falla con código 1, `error.code` vale `catalog.uncommitted`, nombra `projects/`, y `identities/cliente.toml` y `local.toml` no cambian

#### Scenario: Proyecto con un archivo sin registrar
- **WHEN** `projects/viejo/notas.md` existe sin seguimiento de git y el usuario ejecuta `yoby project delete viejo`
- **THEN** el comando falla con código 1, `error.code` vale `catalog.uncommitted`, y `projects/viejo/` no cambia

## ADDED Requirements

### Requirement: Quitar una identidad que usa un workspace
`yoby project edit --identity` MUST fallar con código 1 y `project.identity_in_use`, sin modificar nada, si deja fuera una identidad que usa algún workspace del proyecto. El error SHALL nombrar esos workspaces, en `--json` en `error.details`.

#### Scenario: Identidad en uso
- **WHEN** `pagos` permite `prueba` y `personal`, el workspace `api` de `pagos` usa `prueba`, y el usuario ejecuta `yoby project edit pagos --identity personal --json`
- **THEN** el comando falla con código 1, `error.code` vale `project.identity_in_use`, `error.details` nombra `api`, y el archivo no cambia

### Requirement: Repositorios de un proyecto con workspaces
`yoby project edit` MUST NOT conectarse a ningún target ni tocar los repositorios de los workspaces. Un repositorio cuya carpeta falta en un workspace existente se clona la próxima vez que se abre, como dice «Repositorios faltantes al abrir» (capacidad `workspaces`). Una carpeta que ya existe no se reemplaza, aunque cambie la URL de ese nombre. Un repositorio quitado sigue en `repositories/` de cada workspace que lo tenía. Si el proyecto tiene workspaces, el resultado SHALL avisarlo y nombrarlos: en texto, y en `--json`, en `notices` y en `workspaces`.

#### Scenario: Repositorio agregado
- **WHEN** `pagos` tiene el repositorio `api` y los workspaces `pagos-a` y `pagos-b`, y el usuario ejecuta `yoby project edit pagos --repo git@github.com:org/api.git --repo git@github.com:org/shared.git --json`
- **THEN** `pagos` declara `api` y `shared`, con `api` como principal, `notices` dice que `shared` se clona al abrir `pagos-a` y `pagos-b`, y ningún target cambió

#### Scenario: Nombre propio de un repositorio
- **WHEN** `pagos` declara el repositorio `git@github.com:org/api.git` con `name = "backend"`, y el usuario ejecuta `yoby project edit pagos --repo git@github.com:org/api.git --repo git@github.com:otro/api.git`
- **THEN** `pagos` declara `backend` y `api`

#### Scenario: URL cambiada con el mismo nombre
- **WHEN** `pagos` tiene el repositorio `api` y el workspace `pagos-a`, y el usuario ejecuta `yoby project edit pagos --repo git@github.com:nueva/api.git`
- **THEN** el aviso dice que `pagos-a` conserva su carpeta `api` con el clon anterior

### Requirement: Borrar un proyecto
`yoby project delete <id>` SHALL quitar `projects/<id>/` entero (`project.toml`, sus capas de mise, su lockfile y lo aprobado de la importación) con un commit local. MUST NOT conectarse a ningún target ni modificar nada fuera del catálogo. En ningún momento el catálogo SHALL quedar con una carpeta de proyecto sin `project.toml`. Si un borrado anterior se cortó y `projects/<id>/` ya no está en disco pero sí en el último commit, el comando SHALL terminarlo. Lo que quede del borrado cortado MUST NOT impedir cargar el catálogo. Si el borrado ya está en el último commit y solo falta limpiar el disco, el comando SHALL terminar con código 0 y decir lo que quedó.

#### Scenario: Proyecto retirado
- **WHEN** `viejo` no tiene workspaces y el usuario ejecuta `yoby project delete viejo`
- **THEN** el comando termina con código 0, no existe `projects/viejo/`, y hay un commit que registra el borrado

#### Scenario: Borrado cortado antes del commit
- **WHEN** `yoby project delete viejo` termina de golpe después de quitar `projects/viejo/` del disco y antes de su commit, y el usuario lo repite
- **THEN** el comando termina con código 0 y hay un commit que registra el borrado

#### Scenario: Corte después del commit
- **WHEN** `yoby project delete viejo` termina de golpe después del commit del borrado y antes de terminar de limpiar el disco
- **THEN** `yoby catalog validate` termina con código 0, y repetir `yoby project delete viejo` falla con `project.not_found` y borra lo que había quedado del borrado

#### Scenario: Archivo ignorado en el proyecto
- **WHEN** `projects/viejo/privado.env` existe y git lo ignora, y el usuario ejecuta `yoby project delete viejo`
- **THEN** el comando falla con código 1, `error.code` vale `catalog.uncommitted`, y `projects/viejo/privado.env` sigue en disco

#### Scenario: Workspace quitado a mano durante un borrado cortado
- **WHEN** `yoby project delete viejo` se cortó antes del commit, el usuario borró a mano un workspace de `viejo` sin commit, y repite el comando
- **THEN** el comando falla con código 1, `error.code` vale `catalog.uncommitted`, y no hay commit nuevo

### Requirement: Borrar un proyecto en uso
`yoby project delete` MUST fallar con código 1, sin modificar nada salvo lo que haya quedado en disco de un borrado anterior ya registrado:
- con `project.in_use` si el proyecto tiene workspaces, nombrándolos (en `--json`, en `error.details`);
- con `project.not_found` si el proyecto no está ni en disco ni en el último commit.

#### Scenario: Proyecto con workspaces
- **WHEN** `pagos` tiene `api-fix` y el usuario ejecuta `yoby project delete pagos --json`
- **THEN** el comando falla con código 1, `error.code` vale `project.in_use`, `error.details` nombra `api-fix`, y `projects/pagos/` sigue en el catálogo
