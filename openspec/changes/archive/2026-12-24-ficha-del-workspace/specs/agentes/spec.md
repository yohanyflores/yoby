## MODIFIED Requirements

### Requirement: Listar cuentas
`yoby agent account list --workspace <ws>` SHALL mostrar, por agente, las cuentas guardadas, cuál está activa, cuáles están dañadas y si la sesión abierta no está guardada, sin modificar nada. SHALL nombrar también los otros workspaces del catálogo con el mismo perfil y target, a los que un cambio de cuenta también llega; con `--json`, en `shared_with`.

#### Scenario: Listado
- **WHEN** `personal` está activa, `trabajo` está guardada y el usuario ejecuta `yoby agent account list --workspace api-fix --json`
- **THEN** el resultado incluye las dos cuentas de `claude` y solo `personal` figura como activa

#### Scenario: Sesión sin guardar
- **WHEN** el usuario inició sesión en `claude` con una cuenta que no guardó y ejecuta `yoby agent account list --workspace api-fix`
- **THEN** la salida dice que la sesión de `claude` no está guardada, y ninguna cuenta figura como activa

#### Scenario: Workspaces que comparten las cuentas
- **WHEN** `api-fix`, `docs` y `web` usan el perfil `cliente` en el mismo target, y el usuario ejecuta `yoby agent account list --workspace api-fix`
- **THEN** la salida dice que un cambio de cuenta vale también en `docs` y `web`, y con `--json` están en `shared_with`

#### Scenario: Nadie más
- **WHEN** ningún otro workspace usa el mismo perfil en ese target
- **THEN** la salida no nombra otros workspaces, y con `--json` `shared_with` es una lista vacía
