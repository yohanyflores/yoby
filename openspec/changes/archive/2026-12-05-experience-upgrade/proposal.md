# Proposal

## Why

Al actualizar yoby cambia la experiencia fijada, y cada workspace queda sin capas de mise hasta que se recrea a ciegas: sin ver qué cambia ni qué choca con el perfil, sin poder volver atrás y dejando la imagen vieja en disco. Con un perfil pesado (nvim con plugins, yazi), alguna versión nueva romperá algo que ningún diff predice. El mecanismo del ADR-0005 no sirve desde el ADR-0016.

## What Changes

- Cada workspace recuerda con qué experiencia está; actualizar yoby no lo cambia, y `open` y `--recreate` la conservan.
- `yoby experience upgrade [ws…]` muestra, antes de aplicar, los choques con el perfil que harían fallar `open` y las herramientas que entran, salen o cambian de versión; con `--yes`, elimina el contenedor de los workspaces elegidos y les registra la experiencia que trae yoby; el siguiente `open` lo crea con ella.
- `yoby experience rollback <ws>` devuelve un workspace a la experiencia anterior, si cumple el contrato de esta versión de yoby.
- Un workspace con una experiencia compatible que no es la actual sigue recibiendo las capas de mise.
- Al actualizar, yoby borra la imagen publicada que deja de ser la anterior si nada más en esta raíz la usa, como con los agentes.

## Capabilities

### New Capabilities

### Modified Capabilities
- `experiencia`: la imagen de cada workspace, `experience upgrade` y `experience rollback`, y la limpieza de imágenes.
- `workspaces`: `open` y `--recreate` usan la experiencia del workspace; cambia el aviso de desactualizado; `open` y `attach` buscan el contenedor por su proyecto de compose y rechazan el de otra raíz.
- `capas`: se aplican con cualquier experiencia compatible del workspace.

## Non-goals

- Fijar la versión de la experiencia aparte de yoby, en el catálogo o en `local.toml` (con H4).
- Sabores de experiencia a elegir, o más de una experiencia dentro de un workspace (durante una transición, distintos workspaces sí conviven con experiencias distintas).
- Diff del contenido de los dotfiles.
- Recrear el contenedor desde `experience upgrade`.
- Llevar el perfil real de yobydev a yoby (con `experience-v2`).
- Targets remotos (H4).

## Impact

`internal/{experience,workspace,commands,catalog,plan,sys}` y el CLI. El ADR-0018 reemplaza en parte al ADR-0005 (actualizar), al ADR-0016 (qué imagen usa yoby) y, en lo que llaman imagen actual, a los ADR-0013 y ADR-0014. Los workspaces existentes, sin experiencia registrada, adoptan la de su contenedor.
