# Spec Delta

## MODIFIED Requirements

### Requirement: Alcance del cambio de cuenta
El cambio SHALL valer para todos los workspaces del mismo perfil en ese target, y MUST NOT afectar a otros perfiles ni targets. `use` SHALL avisar si un agente abierto toma la cuenta nueva solo o hay que salir y retomar la conversación. Cuando cambia o quita la sesión, `use` SHALL nombrar los otros workspaces del catálogo con el mismo perfil y target, sin pedir confirmación.

#### Scenario: Claude abierto
- **WHEN** `claude` está abierto con `personal` y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el siguiente mensaje de esa sesión usa `trabajo` o pide confirmación para hacerlo, sin reiniciar `claude`

#### Scenario: Aviso con Codex
- **WHEN** el usuario ejecuta `yoby agent account use codex trabajo --workspace api-fix`
- **THEN** la salida dice que un `codex` abierto sigue con la cuenta anterior y sugiere retomar la conversación por su ID, con `codex resume <ID>`

#### Scenario: Otro perfil
- **WHEN** `api-fix` usa el perfil `cliente`, `web-fix` usa `personal` en el mismo target y el usuario cambia la cuenta de `claude` con `--workspace api-fix`
- **THEN** la sesión de `claude` en `web-fix` no cambia

#### Scenario: Mismo perfil
- **WHEN** `api-fix` y `otra-api` usan el perfil `cliente` en el mismo target y el usuario cambia la cuenta de `codex` con `--workspace api-fix`
- **THEN** `codex` usa la cuenta nueva también en `otra-api`

#### Scenario: Otros workspaces que cambian
- **WHEN** `api-fix`, `docs` y `web` usan el perfil `cliente` en el mismo target y el usuario cambia de cuenta con `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** la salida nombra `docs` y `web` como workspaces que también cambiaron, y con `--json` están en `also_affected`

#### Scenario: Otros workspaces sin sesión
- **WHEN** `api-fix` y `web` usan el perfil `cliente` en el mismo target y el usuario ejecuta `yoby agent account use claude nueva --new --workspace api-fix` con una sesión iniciada
- **THEN** antes de esperar el inicio de sesión, la salida dice que `web` también quedó sin sesión, y al guardar la cuenta nueva dice que también cambió

#### Scenario: Nada que avisar
- **WHEN** ningún otro workspace usa el mismo perfil en ese target, o el comando no cambia la sesión en uso
- **THEN** la salida no nombra otros workspaces, y con `--json` no hay `also_affected`
