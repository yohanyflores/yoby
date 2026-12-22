# Apagar, listar y borrar workspaces

## Why

yoby crea y abre workspaces, pero no los lista, no los apaga y no los borra: hay que usar Docker y `rm` a mano, y así es fácil perder trabajo sin commitear. La regla escrita, borrar solo el contenedor, deja carpetas huérfanas.

## What Changes

- `yoby workspace stop <ws>` apaga el contenedor sin tocar datos.
- `yoby workspace list` muestra los workspaces del catálogo, su target y su estado.
- `yoby workspace delete <ws>` borra el contenedor, la carpeta entera y el registro del catálogo. Antes revisa los repositorios: si todo está a salvo pide un sí o no; si se perdería trabajo, exige escribir el nombre.
- **BREAKING:** borrar ya no conserva los datos por defecto.
- Una tabla `[interaction.workspaces.<ws>]` de un workspace que ya no existe deja de invalidar `local.toml`: hoy, tras borrarlo, fallarían todos los comandos.

Los tres comandos funcionan en local y en un target remoto.

## Non-goals

- Recuperar un workspace borrado, o borrar solo una parte.
- Borrar varios a la vez, o apagar por inactividad.
- Olvidar un workspace cuyo servidor ya no existe.
- Borrar imágenes de Docker, o lo que comparten los workspaces en `user/`.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `workspaces`: apagar, listar y borrar.
- `catalogo`: referencias de `local.toml` a workspaces inexistentes.
- `experiencia`: imagen con la que se revisan los repositorios.
- `targets`: `list` no falla por un target sin conexión.

## Impact

- `internal/cli`, `internal/commands`, `internal/workspace`, `internal/plan` y los adaptadores de Docker, Git y target remoto.
- ADR-0033, que reemplaza en parte a los ADR 0004 y 0021.
