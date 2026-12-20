# Proposal: entorno-propio

## Why

El perfil real del usuario ya llega a sus workspaces, pero lo que sus herramientas guardan en el home se pierde al recrear el contenedor: los plugins de LazyVim (cientos de MB), zoxide, el historial de micro y la configuración de git-ai-commit. Además, los commits dentro del workspace no tienen identidad, y nvim-treesitter no compila sus parsers porque la imagen no trae compilador de C.

## What Changes

- **Carpetas del home persistentes**, declaradas por el perfil en `profile/yoby.toml` (`[persist]`). Cada una se guarda en uno de dos niveles: compartida entre los workspaces del usuario (`user`) o propia del workspace (`workspace`). Solo se admiten carpetas de un nivel bajo `~/.config`, `~/.local/share`, `~/.local/state` y `~/.cache`. El home sigue sin persistirse entero.
- **Identidad de git** de cada perfil de identidad (`[git]` en `identities/<id>.toml`). Si el perfil no la declara, se usa la identidad global de git del host que lanza yoby. Llega al contenedor en cada `open`, sin recrearlo.
- **Imagen de experiencia:** compilador de C, `~/.local/state` y `~/.cache` creados de antemano, `/etc/gitconfig` que incluye la identidad, y etiquetas que declaran esas capacidades.

## Capabilities

### New Capabilities

### Modified Capabilities
- `catalogo`: `profile/yoby.toml` reservado y validado, y `[git]` en los perfiles de identidad.
- `workspaces`: estructura con `user/home/`, `home/` y `git/`, montajes de las carpetas persistentes y de la identidad de git.
- `experiencia`: compilador de C, padres de los nuevos montajes, inclusión de la identidad, capacidades declaradas y choques con el perfil en la revisión de una actualización.

## Non-goals

- Persistir el home completo o carpetas fuera de esas cuatro bases.
- Identidad de git por workspace, y flags de `yoby identity add` para escribirla.
- La identidad del relevo de Git de las lanes, que están congeladas.
- Copiar al nivel compartido lo que ya guardó un contenedor anterior.

## Impact

`internal/catalog`, `internal/workspace` (estructura, compose), `internal/commands/open.go` y la revisión de `experience upgrade`, la lectura de la identidad global de git del host, `experience/Dockerfile`, y dos ADR nuevos. Un contenedor existente queda desactualizado una vez, por los montajes nuevos. La identidad y las carpetas que dependen de la imagen piden `experience-v3`.
