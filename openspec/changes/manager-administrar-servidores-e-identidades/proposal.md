## Why

El manager cubre los workspaces, pero los servidores y las identidades se siguen administrando con el CLI, y no hay forma de saber si un servidor está listo antes de crear un workspace en él. Es el primer cambio de la cuarta entrega del manager (ROADMAP, H8): administrar, empezando por las entidades cuyos comandos ya existen.

## What Changes

- **Modo administrar:** `tab` pasa del día a día a administrar y vuelve. Un panel de entidades (workspaces, servidores e identidades; las demás llegan con sus cambios), la lista de la elegida y su ficha con pestañas.
- **Servidores:** lista con su estado; ficha con las pestañas `conexión` (alias, raíz y el resultado de la última prueba) y `workspaces`; crear (`n`), editar (`e`) y borrar (en `espacio`), con los comandos de hoy. El alias SSH se escribe, con sugerencias de los `Host` de `~/.ssh/config`.
- **Probar la conexión:** comando nuevo `yoby target check <id>`, que comprueba la conexión SSH (con la copia de yoby y la raíz), Docker con su plugin de compose y git, y dice el resultado de cada comprobación; en la ficha, la tecla `r`.
- **Identidades:** lista; ficha con las pestañas `llaves` y `proyectos`; crear, editar y borrar.
- **Avisos en `--json`:** `identity edit` e `identity delete` exponen en el resultado los avisos que hoy solo dicen en texto (cuándo se aplican git y las llaves, y la reutilización de carpetas), para que el manager los muestre.
- Con un filtro de labels, administrar sigue la regla de `--label` del CLI y no nombra lo oculto.

## Non-goals

- Proyectos y agentes en administrar (los cambios siguientes de esta entrega), y el perfil.
- El origen de las referencias huérfanas en `catalog validate --json`: no lo muestra ninguna pantalla de este cambio.
- Reparar un servidor desde el manager (instalar Docker o git).

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `manager`: el modo administrar, servidores e identidades, y la prueba de conexión.
- `catalogo`: los avisos de `identity edit` e `identity delete` en `--json`.
- `targets`: `yoby target check`.

## Impact

- `internal/commands`: `TargetCheck` (con una comprobación de git en el puerto del target, local y remoto), lectura de los `Host` de `~/.ssh/config`, avisos en `IdentityEditResult` e `IdentityDeleteResult`.
- `internal/cli`: `target check`.
- `internal/tui`: el modo administrar, sus listas, fichas, formularios y borrados.
