# Cuentas de los agentes

## Why

Cada perfil de identidad guarda una sola sesión por agente. Cuando una cuenta se queda sin cuota, seguir con otra obliga a cerrar la sesión e iniciar la nueva, y volver a hacerlo al regresar. Usar otro perfil tampoco sirve: cambia también las llaves SSH y la identidad de git, y no ve las conversaciones.

## What Changes

- `yoby agent account save|use|list`: varias cuentas con nombre por agente dentro de un perfil, con una activa.
- `use` cambia solo la credencial de la cuenta. Las conversaciones, la configuración y los skills no se tocan, así que la misma conversación sigue con la otra cuenta.
- `use --new` agrega una cuenta: guarda la que está en uso, deja al agente sin sesión, espera a que el usuario inicie la otra y la guarda. No cierra la anterior en el proveedor.
- Las cuentas inactivas se guardan en el target, fuera de lo que monta el contenedor.
- Solo `claude` y `codex`.

## Non-goals

- Detectar que se acabó la cuota o cambiar de cuenta automáticamente.
- Cuentas distintas a la vez en el mismo perfil y target.
- `opencode` (trae su propio cambio de cuenta), `agy`, `pi` y los agentes del catálogo.
- Inicios de sesión con clave de API o con un proveedor de nube.
- Borrar una cuenta guardada (`remove`), que puede venir después.
- Copiar cuentas entre targets, y guardarlas en memoria o cifradas.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `agentes`: cuentas con nombre por agente y perfil, y su cambio.

## Impact

- `internal/agent`, `internal/plan`, `internal/sys/local`, `internal/commands` (puerto del target y su servidor) e `internal/cli`.
- Carpeta nueva `user/agent-accounts/` en la raíz del target. No cambia la imagen ni los montajes: ningún workspace se recrea.
- ADR-0036.
- El cambio `agente-ssh-en-el-workspace` toca los mismos archivos de `internal/commands` y se integra antes.
