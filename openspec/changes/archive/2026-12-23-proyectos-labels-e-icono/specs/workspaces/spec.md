# Spec Delta

## ADDED Requirements

### Requirement: Listar workspaces por label
Con `--label <label>`, repetible, `yoby workspace list` SHALL mostrar solo los workspaces cuyo proyecto tiene al menos una de esas labels. MUST NOT consultar los targets donde no queda ninguno, ni nombrar en la salida o en los avisos otros workspaces, otros targets ni las demás labels de los que muestra. Sin resultados, SHALL terminar con código 0 e informarlo.

#### Scenario: Un cliente
- **WHEN** `api-pagos` es de un proyecto con la label `acme`, `infra` es de uno con `globex` y está en el target `vps-1`, que no responde, y el usuario ejecuta `yoby workspace list --label acme`
- **THEN** la salida muestra `api-pagos`, no nombra `infra`, `globex` ni `vps-1`, y no espera a `vps-1`

#### Scenario: Proyecto con otra label
- **WHEN** el proyecto de `api-pagos` tiene las labels `acme` e `interno`, y el usuario ejecuta `yoby workspace list --label acme --json`
- **THEN** `api-pagos` trae solo la label `acme`

#### Scenario: Dos labels
- **WHEN** el usuario ejecuta `yoby workspace list --label acme --label globex`
- **THEN** la salida muestra los workspaces que tienen cualquiera de las dos

#### Scenario: Label sin workspaces
- **WHEN** ningún workspace tiene la label `otra` y el usuario ejecuta `yoby workspace list --label otra`
- **THEN** el comando termina con código 0 e informa que ninguno la tiene

### Requirement: Filtro por label que no se puede aplicar
Con `--label`, `yoby workspace list` MUST fallar con código 1 si la label no está en kebab-case, y si el catálogo o `local.toml` no son válidos, el error SHALL remitir a `yoby catalog validate` sin nombrar lo que está mal, porque puede ser algo que el filtro deja fuera.

#### Scenario: Error en el proyecto de otro cliente
- **WHEN** `projects/infra/project.toml` repite la label `globex` y el usuario ejecuta `yoby workspace list --label acme`
- **THEN** el comando falla con código 3 y remite a `yoby catalog validate`, sin nombrar `infra` ni `globex`

## MODIFIED Requirements

### Requirement: Listar los workspaces
`yoby workspace list` SHALL mostrar todos los workspaces del catálogo, ordenados por identificador, con su proyecto, las labels de su proyecto, su target, su perfil de identidad y su estado: `running`, `stopped`, `not_created` si no tiene contenedor, `foreign` si el que hay es de otra raíz, o `unknown`. MUST NOT modificar nada, salvo la copia del binario en un target remoto, ni esperar la exclusión de un workspace.

#### Scenario: Estados distintos
- **WHEN** `api-fix` está en marcha, `web` está detenido, `docs` nunca se abrió, y el usuario ejecuta `yoby workspace list --json`
- **THEN** la salida trae los tres con estado `running`, `stopped` y `not_created`

#### Scenario: Labels heredadas
- **WHEN** el proyecto `pagos` tiene la label `acme`, `infra` no tiene ninguna, y el usuario ejecuta `yoby workspace list --json`
- **THEN** los workspaces de `pagos` traen `acme` y los de `infra`, una lista vacía

#### Scenario: Catálogo sin workspaces
- **WHEN** el catálogo no tiene workspaces y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0 e informa que no hay ninguno
