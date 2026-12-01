# Proposal

## Why

El CLI de devcontainer obliga a instalar Node y el CLI en cada target y deja una imagen `vsc-…-uid` por workspace. Con una imagen de experiencia propia y fija, ya no aporta nada que no haga Docker. Conviene sacarlo antes de H3, que construye la imagen encima del motor, y de H4, que tendría que llevar ese runtime a cada servidor.

## What Changes

- Cada workspace es un proyecto de `docker compose`, aunque tenga un solo servicio, generado por yoby en `.yoby/`.
- El ajuste de UID y GID lo hace el *entrypoint* de la imagen al arrancar, sin imágenes derivadas.
- `yoby attach` se conecta con `docker exec`.
- **BREAKING:** se elimina el runtime fijado (Node y el CLI de devcontainer) y sus errores `runtime.*`. Un target solo necesita SSH, Docker con el plugin de compose y git.
- **BREAKING:** la imagen declara la versión de su contrato con yoby; la de H2b hay que reconstruirla con `experience/build.sh`. Un contenedor de H2b no se reutiliza: `yoby open --recreate` lo reemplaza y quita la referencia `vsc-…` de su imagen derivada.

## Capabilities

### New Capabilities
Ninguna.

### Modified Capabilities
- `targets`: se eliminan los requisitos del runtime fijado y se agrega qué necesita un target.
- `workspaces`: proyecto de compose por workspace, comprobación del plugin de compose, contenedores del motor anterior y resultado sin runtime.
- `experiencia`: el usuario del contenedor se ajusta al UID del target al arrancar, sin imágenes derivadas, y la imagen declara la versión de su contrato.

## Non-goals

- Servicios del proyecto en el compose (H7) y targets remotos (H4).
- Borrar workspaces (`workspace stop`/`delete`).
- Borrar `user/runtime/` o imágenes `vsc-…-uid` sin contenedor: se documenta cómo hacerlo a mano.

## Impact

Se eliminan `internal/sys/devcontainer`, `internal/sys/download` y el runtime de `internal/target`; cambian el adaptador de Docker, el plan, el ejecutor, `workspace`, `commands`, `experience/` y la integración. ADR nuevo: [ADR-0013](../../../docs/adr/0013-motor-con-docker-compose.md).
