# Proposal

## Why

Yoby todavía no materializa nada. Antes de levantar contenedores (H2b), un workspace tiene que existir en un target: en el catálogo, con sus carpetas ([ADR-0004](../../../docs/adr/0004-persistencia-y-montaje.md)) y con sus repositorios clonados con la identidad correcta ([ADR-0008](../../../docs/adr/0008-clonado-de-repositorios.md)). Todo esto se prueba sin Docker.

## What Changes

- Esquema del catálogo para targets (alias SSH y raíz), proyectos (repositorios) y `local.toml` (`this_target` y llaves por identidad).
- Un target es una máquina. `local.toml` declara cuál es la máquina actual; en cualquier otro target, yoby usa SSH.
- `yoby target add`, `yoby identity add` y `yoby project create`, que crean entidades en el catálogo con su commit local.
- `yoby workspace create`: el workspace en el catálogo, sus carpetas en el target y sus clonados, sin dejar nada a medias si algo falla.
- Clonado aislado: un agente SSH por perfil y una configuración SSH generada que no usa otras llaves del usuario.

## Capabilities

### New Capabilities
- `targets`: qué es un target y cómo yoby decide si es la máquina actual o una máquina remota.
- `identidades`: el agente SSH de cada perfil de identidad y el aislamiento de sus credenciales.
- `workspaces`: creación de un workspace en su target, con su estructura de carpetas y sus repositorios.

### Modified Capabilities
- `catalogo`: esquemas de targets, proyectos y `local.toml`, y comandos que crean entidades.

## Non-goals

- Contenedores, runtime, imagen de experiencia y `yoby open` (H2b).
- Operar sobre targets remotos (H4): se declaran, pero yoby los rechaza.
- Publicar el agente por SSH, mantenerlo vivo entre comandos y el modo `memory` (H5).
- Agentes SSH externos (1Password, gpg-agent) y credenciales para HTTPS privado.
- Borrar, listar o modificar workspaces.

## Impact

Slices nuevas para targets, identidades y workspaces, y un adaptador para `ssh-agent`. Requiere `ssh-agent`, `ssh-add` y `git` en el host personal.
