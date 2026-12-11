# Propuesta

## Por qué

Dos personas o agentes que trabajan en el mismo workspace comparten el checkout y se pisan al cambiar de rama. L1 permite desarrollar yoby en varios frentes y conservar el trabajo de cada frente dentro del mismo ambiente.

## Qué cambia

- `lane open` crea o retoma un worktree por repositorio y abre una sesión de zellij en el repo principal de la lane. Arranca el workspace si hace falta. Zellij usa su layout normal.
- `lane list` descubre los worktrees con Git, incluso con el contenedor apagado.
- `lane close` protege el trabajo sin commit y conserva las ramas, estén integradas o pendientes.
- Los cambios de experiencia rechazan destinos incompatibles.

## Capacidades

### Nuevas

- `lanes` — creación, consulta, reapertura y cierre de frentes de trabajo dentro de un workspace local.

### Modificadas

- `workspaces` — estructura y montaje persistente de `lanes/`, compatibilidad de los checkouts con la experiencia y protección de las operaciones simultáneas.
- `experiencia` — Git compatible con worktrees relativos y protección al seleccionar otra imagen.

## Fuera de alcance

- Integración de ramas (L2), monitoreo de agentes (L3) y targets remotos (H4).
- Diseñar, generar o gestionar layouts, lanzar agentes, gestionar tabs del terminal o restaurar ventanas.
- Docker dentro del workspace, asignación de puertos y bases de datos por lane.

## Impacto

CLI, preparación y apertura del workspace, adaptadores de Git y zellij e imagen de experiencia con Git compatible. El [ADR-0017](../../../docs/adr/0017-lanes.md) define los límites de las lanes.
