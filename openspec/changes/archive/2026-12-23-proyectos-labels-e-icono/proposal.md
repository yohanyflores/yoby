# Labels e ícono de los proyectos

## Why

El manager de la TUI necesita agrupar los workspaces por cliente y reconocer cada proyecto de un vistazo, y el catálogo no guarda ninguna de las dos cosas. Tampoco hay forma de listar los proyectos: uno sin workspaces no aparece en ningún comando. Es el primero de los cuatro cambios que llevan al manager ([exploración](../../../../docs/exploraciones/tui/README.md)).

## What Changes

- Un proyecto declara `labels` e `icon` en `project.toml`. Sus workspaces los heredan. Un proyecto sin ícono tiene uno por defecto, que sale de su identificador.
- `yoby project create` acepta `--label` e `--icon`.
- `yoby project edit <id>` cambia las labels y el ícono sin tocar el resto del archivo.
- `yoby project list` muestra los proyectos con sus labels, identidades, repositorios y workspaces, sin conectarse a ningún target, y filtra con `--label`.
- `yoby workspace list` muestra las labels y filtra con `--label`, sin consultar los targets que quedan fuera.

## Non-goals

- Dibujar el ícono y calcular su color, y la dependencia de DiceBear: van con el manager.
- Editar identidades o repositorios, y borrar proyectos.
- Labels o ícono propios de un workspace.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `catalogo`: labels e ícono de un proyecto, y crear, editar y listar proyectos.
- `workspaces`: labels heredadas y filtro en el listado.

## Impact

- `internal/catalog`, `internal/commands` e `internal/cli`. No cambian los planes, el puerto ni el target. [ADR-0037](../../../../docs/adr/0037-labels-e-icono-de-los-proyectos.md).
- Un yoby anterior rechaza un catálogo con `labels` o `icon`: hay que actualizarlo en cada host que lo use.
