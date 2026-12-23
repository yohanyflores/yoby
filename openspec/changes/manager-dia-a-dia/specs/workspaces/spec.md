# Spec Delta

## ADDED Requirements

### Requirement: Última apertura
`yoby open` SHALL registrar en este host cuándo abrió bien un workspace, en una ventana o con `--here`, desde el CLI o desde el manager. El registro MUST NOT ir al catálogo. Si no se puede escribir, `yoby open` SHALL terminar igual, con un aviso. `yoby workspace delete` SHALL quitarlo.

#### Scenario: Apertura correcta
- **WHEN** el usuario ejecuta `yoby open api-fix`, que abre su ventana, y después `yoby workspace list --json`
- **THEN** `api-fix` trae en `last_opened` la hora de esa apertura, y el catálogo no tiene cambios

#### Scenario: Apertura fallida
- **WHEN** `yoby open api-fix` falla al clonar
- **THEN** la última apertura de `api-fix` no cambia

#### Scenario: Otro host
- **WHEN** `api-fix` se abrió desde otro host y nunca desde este
- **THEN** en este host `last_opened` es nulo

### Requirement: Listado parcial de workspaces
Con `--target <t>`, `yoby workspace list` SHALL mostrar solo los workspaces de ese target y consultar solo ese; MUST fallar con código 1 y `target.not_found` si no existe. Con `--no-state`, SHALL mostrar los workspaces sin conectarse a ningún target, con estado `unchecked`. Las dos SHALL poder combinarse con `--label`.

#### Scenario: Un solo target
- **WHEN** `web` está en el target `server`, que no responde, y el usuario ejecuta `yoby workspace list --target laptop`
- **THEN** la salida trae los de `laptop` con su estado, sin esperar a `server`

#### Scenario: Sin consultar
- **WHEN** el usuario ejecuta `yoby workspace list --no-state --json`
- **THEN** la salida trae todos los workspaces con estado `unchecked`, sin ninguna conexión

## MODIFIED Requirements

### Requirement: Listar los workspaces
`yoby workspace list` SHALL mostrar todos los workspaces del catálogo, ordenados por identificador, con su proyecto, las labels de su proyecto, su target, su perfil de identidad, su última apertura en este host y su estado: `running`, `stopped`, `not_created` si no tiene contenedor, `foreign` si el que hay es de otra raíz, o `unknown`. MUST NOT modificar nada, salvo la copia del binario en un target remoto, ni esperar la exclusión de un workspace.

#### Scenario: Estados distintos
- **WHEN** `api-fix` está en marcha, `web` está detenido, `docs` nunca se abrió, y el usuario ejecuta `yoby workspace list --json`
- **THEN** la salida trae los tres con estado `running`, `stopped` y `not_created`

#### Scenario: Labels heredadas
- **WHEN** el proyecto `pagos` tiene la label `acme`, `infra` no tiene ninguna, y el usuario ejecuta `yoby workspace list --json`
- **THEN** los workspaces de `pagos` traen `acme` y los de `infra`, una lista vacía

#### Scenario: Catálogo sin workspaces
- **WHEN** el catálogo no tiene workspaces y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0 e informa que no hay ninguno
