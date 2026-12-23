# Aviso de workspaces afectados

## Why

Las cuentas de los agentes son del perfil de identidad, así que `yoby agent account use` cambia la sesión de todos los workspaces de ese perfil en el target. Hoy la salida nombra el perfil, pero no los workspaces, y quien trabaja para varios clientes puede dejar a otro contenedor usando una cuenta que no quería.

## What Changes

- `use` dice qué otros workspaces cambian: los del catálogo con el mismo perfil y el mismo target.
- `use --new` lo dice al dejarlos sin sesión, antes de esperar el inicio de la otra, y al guardar la cuenta nueva.
- `--json` los lleva en `also_affected`.
- Solo avisa: no pide confirmación ni cambia el alcance.

## Non-goals

- Una cuenta por workspace: para separar clientes está el perfil de identidad.
- Preguntarle al target qué contenedores están en marcha.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `agentes`: el alcance del cambio de cuenta se informa.

## Impact

- `internal/commands`: el resultado de `yoby agent account use`. No cambian los planes, el puerto ni el target.
