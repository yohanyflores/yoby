# Proposal

## Why

H2a deja el workspace creado en el target, con sus carpetas y sus repositorios, pero todavía no se puede trabajar en él. H2b cierra el primer ciclo usable en la máquina actual: levantar el contenedor desechable con la experiencia y abrir la terminal en su sesión de zellij ([ADR-0003](../../../docs/adr/0003-arquitectura-base-y-motor-de-ejecucion.md), [ADR-0004](../../../docs/adr/0004-persistencia-y-montaje.md)).

## What Changes

- Runtime del target fijado por yoby: Node y el CLI de devcontainer, descargados, verificados por checksum e instalados en `user/runtime/` la primera vez que se necesitan ([ADR-0012](../../../docs/adr/0012-runtime-del-target.md), nuevo).
- Imagen mínima de experiencia construida localmente con `experience/build.sh`.
- `yoby open <ws>`: verifica y completa la estructura, clona los repositorios que falten, genera `.yoby/devcontainer.json`, levanta el contenedor y abre kitty o ghostty con la identidad del workspace. Con `--here` se conecta en la terminal actual, y con `--recreate` recrea el contenedor.
- `yoby attach <ws>`: se conecta a la sesión de zellij de un workspace en marcha.
- Campo `terminal` en `local.toml`.

## Capabilities

### New Capabilities
- `experiencia`: lo que yoby exige de la imagen de experiencia y cómo la obtiene.
- `terminal`: elegir la terminal del host y abrir ventanas con la identidad del workspace.

### Modified Capabilities
- `catalogo`: `local.toml` acepta `terminal`.
- `targets`: runtime fijado del target.
- `workspaces`: abrir un workspace, su contenedor, sus montajes y la conexión a su sesión.
- `interfaz-de-comandos`: comandos interactivos.

## Non-goals

- Imagen completa, capas de mise, perfil, lockfiles, publicación en GHCR y `experience upgrade` (H3).
- Targets remotos y `user/bin/` (H4).
- Mantener vivo el agente del perfil mientras el workspace está abierto (H5).
- `send`/`receive`, atajos de teclado, servicios y túneles (H6 y H7).
- Detener o borrar workspaces y limpiar versiones viejas del runtime.

## Impact

Slices y adaptadores nuevos para Docker, el CLI de devcontainer, descargas y la terminal; más pasos en el ejecutor local y en el test de fronteras. Requiere Docker en el host personal, además de `git`, `ssh-agent` y `tar`.
