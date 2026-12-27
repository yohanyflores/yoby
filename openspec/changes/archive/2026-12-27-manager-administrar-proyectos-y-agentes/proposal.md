## Why

En administrar faltan proyectos y agentes. Cambiar las identidades que permite un proyecto o sus repositorios obliga a editar `project.toml` a mano y commitear, y si se olvida el commit, otros borrados quedan bloqueados. Este cambio completa la cuarta entrega del manager (ROADMAP, H8).

## What Changes

- **`yoby project edit`** también cambia las identidades permitidas (`--identity`) y los repositorios (`--repo`, `--no-repos`). Rechaza quitar una identidad que usa un workspace del proyecto. Los repositorios cambian solo en el catálogo: un repositorio agregado llega a cada workspace al abrirlo, como ya hace `yoby open`, y uno quitado se queda en los workspaces que lo tenían. El resultado avisa cuáles son esos workspaces.
- **`yoby project delete`** nuevo: borra `projects/<id>/` con un commit, solo si el proyecto no tiene workspaces.
- **Proyectos en administrar:** lista, ficha con las pestañas `repositorios`, `identidades` y `workspaces`. También crear con `n`, editar con `e` en el formulario de proyecto y borrar desde `espacio`.
- **Agentes en administrar:** lista de los agentes definidos y ficha con la versión instalada en cada servidor a la vista. Desde `espacio`, instalar o actualizar un agente en un servidor (`agent install`/`upgrade --target`). Las cuentas siguen en la ficha del workspace.
- Con un filtro de labels, rigen las mismas reglas que con servidores e identidades: lo oculto se cuenta y no se nombra.

## Non-goals

- Clonar al editar, o quitar de los workspaces, los repositorios que cambian.
- Herramientas del proyecto (mise) en la ficha, y definir agentes nuevos: quedan para la quinta entrega.
- Cuentas de los agentes en administrar.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `catalogo`: `project edit` con identidades y repositorios, y `project delete`.
- `manager`: proyectos y agentes en administrar.

## Impact

- `internal/catalog`: edición de `identities` y de las tablas `[[repositories]]` de `project.toml`.
- `internal/sys/git`: listar lo que hay bajo una ruta en el último commit, y los archivos sin seguimiento.
- `internal/commands`: `ProjectEdit` ampliado, `ProjectDelete` y la lista de agentes sin conectarse.
- `internal/cli`: flags nuevas de `project edit` y `project delete`.
- `internal/tui`: entidades proyectos y agentes, el formulario de proyecto en modo edición, y la consulta, instalación y actualización de agentes.
