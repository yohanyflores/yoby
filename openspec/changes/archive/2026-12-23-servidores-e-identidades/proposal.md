# Servidores e identidades

## Why

Hoy solo existen `yoby target add` e `yoby identity add`: para ver, cambiar o quitar un servidor o una identidad hay que editar el TOML a mano. Los necesita el manager de la TUI (la ficha y crear, y administrar), pero tienen que servir solos desde el CLI y con `--json`. Además, en una PC con el catálogo clonado no hay comando para declarar que un target que ya existe es esa máquina.

## What Changes

- `yoby target list` e `yoby identity list`, sin conectarse a ningún target, con `--label`: lo que el filtro deja fuera no se nombra.
- `yoby target edit`: alias SSH, raíz (solo sin workspaces) y `--this-machine`.
- `yoby identity edit`: `[git]` del perfil y las llaves de esta máquina. `identity add` acepta también `--git-name` y `--git-email`.
- `yoby target delete` e `yoby identity delete`: rechazan lo que está en uso y quitan solo el archivo del catálogo y su entrada de `local.toml` en este host. Informan qué queda en las máquinas.
- Una referencia de `local.toml` a un target o una identidad que ya no existen deja de ser un error: se ignora, y `catalog validate` la avisa.

## Non-goals

- Cambiar el id de un servidor o una identidad.
- Borrar en cascada, o limpiar los archivos que quedan en las máquinas.
- Probar la conexión a un servidor y ofrecer los alias de `~/.ssh/config`.
- Editar las identidades o los repositorios de un proyecto, y borrar proyectos.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `catalogo`: listar, editar y borrar targets e identidades; `[git]` al registrar una identidad; referencias huérfanas de `local.toml`.

## Impact

- `internal/catalog`, `internal/config`, `internal/commands` e `internal/cli`. Sin conexiones a targets, sin cambios en el contenedor ni en la TUI. [ADR-0040](../../../docs/adr/0040-editar-y-borrar-servidores-e-identidades.md).
