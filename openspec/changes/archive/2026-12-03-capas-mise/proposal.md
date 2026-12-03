# Proposal

## Why

Hoy un workspace solo trae las herramientas fijas de la imagen. El proyecto no puede declarar las suyas, y el usuario no puede llevar su configuración personal a sus workspaces. El ADR-0005 eligió mise como motor de capas, y el spike de H3 (mise 2026.12.1) confirmó el modelo, pero mostró que tres de sus mecanismos no funcionan como el ADR los describe. H3a pone las capas en marcha antes de la imagen completa (H3b), que se apoya en ellas.

## What Changes

- La imagen trae mise fijado y apaga su autoinstalación. Ignora la configuración y las tareas de mise de los repositorios y de las lanes.
- El catálogo acepta las herramientas, el entorno y las tareas del proyecto (`projects/<id>/mise.toml`) y el perfil del usuario (`profile/`), cada uno con su lockfile.
- `yoby open` sincroniza el perfil, genera las capas del proyecto y del workspace, las monta en solo lectura y las aplica en cada apertura: instala las herramientas del lockfile y aplica los dotfiles.
- `yoby project lock` y `yoby profile lock` generan el lockfile en un contenedor efímero de la experiencia.
- yoby rechaza un perfil que redeclare herramientas de la experiencia.
- **BREAKING:** la imagen sube su contrato a la versión `2`, y hay que reconstruirla con `experience/build.sh`.

## Capabilities

### New Capabilities
- `capas`: las capas de mise del workspace, su aplicación al abrir, los lockfiles y la validación del perfil.

### Modified Capabilities
- `experiencia`: mise en la imagen, las herramientas que declara la experiencia y la configuración de los repositorios ignorada.
- `catalogo`: los archivos de mise del proyecto y del perfil.
- `workspaces`: montajes y estructura de las capas, y su aplicación como parte de `yoby open`.

## Non-goals

- Importar herramientas o tareas desde los repositorios (cambio posterior).
- Imagen completa, publicación en GHCR (H3b) y `experience upgrade` (H3c).
- Validar el reemplazo completo de dotfiles y personalizar zellij por `vars`.
- Aplicar las capas en `yoby attach`, y targets remotos (H4).

## Impact

Cambian `experience/`, `internal/catalog`, `internal/workspace`, `internal/commands`, `internal/sys/docker` y el CLI. ADR nuevo: ADR-0014, que reemplaza en parte al ADR-0005 y al ADR-0007. Las lanes pasan al ADR-0015.
