# ADR-0003: Arquitectura base y motor de ejecución

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0012](./0012-runtime-del-target.md) y [ADR-0013](./0013-motor-con-docker-compose.md)
- **Fecha:** 2026-11-27

## Contexto

El [ADR-0001](./0001-proposito-y-alcance.md) define workspaces aislados en targets locales o remotos, y el [ADR-0002](./0002-lenguaje-y-runtime-del-launcher.md) un launcher en Go que usa los binarios del sistema. Falta decidir cómo llega el launcher al target, quién crea los contenedores y cómo se distribuye la experiencia. Un spike con un target simulado (Docker-in-Docker + sshd) comparó tres motores: el CLI de devcontainer local con `DOCKER_HOST=ssh://`, el CLI de devcontainer ejecutado en el target y Docker directo. El CLI local fijó en el contenedor el UID de la máquina del usuario y no pudo escribir en las carpetas de un usuario remoto con otro UID. El CLI en el target usó el UID correcto. Distribuir la imagen con `docker save | docker load` tardó 1 min 42 s por 666 MB.

## Opciones Consideradas

1. **CLI de devcontainer local con `DOCKER_HOST=ssh://`** — El target solo necesita SSH y Docker / toma el UID de la máquina local y rompe los permisos cuando no coincide con el del target.
2. **CLI de devcontainer en el target, ejecutado por SSH** — UID correcto, ajuste de UID, etiquetas, montajes y hooks ya resueltos / el target necesita Node y el CLI.
3. **Docker directo** — El target solo necesita SSH y Docker / hay que reimplementar el ajuste de UID, los hooks y la gestión del ciclo de vida.

## Decisión

Elegimos la **opción 2**:

- **Transporte:** SSH del sistema, respetando `~/.ssh/config` (alias, `ProxyJump`, agente). ControlMaster para reutilizar conexiones, con sockets en rutas cortas (por ejemplo, `$XDG_RUNTIME_DIR`).
- **Motor:** el CLI de devcontainer se ejecuta **donde está Docker**: en el host personal para el target local y en el servidor para los remotos. Yoby genera su propio `devcontainer.json` (y compose, si hay servicios) en la carpeta administrativa del workspace, y lo pasa con `--override-config`. Nunca lee el de los repositorios.
- **Identidad del workspace:** etiquetas (`--id-label`) con workspace, proyecto y dueño. El estado se consulta en Docker y no se guarda en el catálogo.
- **Sin política de reinicio:** los contenedores de workspace nunca llevan `--restart`; solo yoby los arranca, después de verificar sus carpetas ([ADR-0004](./0004-persistencia-y-montaje.md)).
- **Contenedor desechable:** el contenedor del workspace se puede recrear en cualquier momento. Todo lo que debe sobrevivir vive en carpetas del target montadas como bind mounts ([ADR-0004](./0004-persistencia-y-montaje.md)).
- **Sesión:** zellij corre dentro del contenedor y mantiene la sesión aunque se cierre la terminal o se corte la red. La experiencia incluye un `config.kdl` completo.
- **Distribución de la experiencia:** la imagen se publica en un registro OCI configurable, con GHCR como primera opción. Los targets la descargan con `docker pull`, versionada por tag y verificada por digest.
- **Dependencias del target bajo control de yoby:** un target necesita SSH, Docker y git. Al registrarlo, yoby instala en el espacio del usuario, sin root, una versión fijada de Node y del CLI de devcontainer, y solo los actualiza cuando el usuario lo pide.
- **Multiusuario (no impedir):** la raíz de yoby de cada usuario en el target se crea con permisos `700`. Con Docker rootful, los usuarios de un mismo servidor pueden ver los contenedores de los demás. Ese riesgo se acepta en la v0.1 y el aislamiento fuerte (rootless) se evaluará después.

## Consecuencias

- **Positivas:** UID y permisos correctos en cualquier target. Se reutilizan capacidades maduras (ajuste de UID, hooks, compose) sin reimplementarlas. El mismo flujo sirve en local y en remoto. Las versiones de Node y del CLI quedan fijadas por yoby.
- **Negativas / Trade-offs:** cada target tiene una dependencia más (Node y el CLI), que yoby debe instalar y verificar. Hace falta un registro OCI para la experiencia. Con Docker rootful no hay aislamiento entre usuarios del mismo servidor.
