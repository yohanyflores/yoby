# Roadmap de `yoby`

> **Regla de mantenimiento:** este documento es el backlog vivo: qué hitos hay, en qué orden y en qué estado. No registra decisiones (eso es de los [ADRs](adr/)) ni el trabajo en curso (eso es de `openspec/changes/`). Se actualiza al archivar cada cambio.

## Hitos de la v0.1

Cada hito es una porción vertical que se puede usar, y se construye como un cambio de OpenSpec (`AGENTS.md` §3). Un solo cambio en curso a la vez.

```mermaid
flowchart LR
    H1["H1 · Núcleo CLI y catálogo"] --> H2a["H2a · Creación de workspaces"]
    H2a --> H2b["H2b · Open local"]
    H2b --> H3["H3 · Experiencia y capas"]
    H2b --> H4["H4 · Target remoto"]
    H4 --> H5["H5 · Identidades y agente"]
    H2b --> H5
    H5 --> H6["H6 · Interacción"]
    H5 --> H7["H7 · Servicios y túneles"]
    H4 --> H7
    H3 --> L1["L1 · Lanes"]
    L1 --> L2["L2 · Integración de lanes"]
    H3 --> L3["L3 · Estado de los agentes"]
    L1 --> L3
    H1 --> H8["H8 · TUI"]
    H6 --> H8
    L2 --> H8
    L3 --> H8
```

| Hito | Entrega | ADRs | Estado |
| :--- | :--- | :--- | :--- |
| **H1 · Núcleo CLI y catálogo** | Capa de comandos con `--json`, `yoby init`, validación del catálogo, `local.toml`, commits locales y test de fronteras | 0002, 0007, 0009 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-11-28-nucleo-cli-y-catalogo/)) |
| **H2a · Creación de workspaces** | Esquemas de targets/proyectos/`local.toml`, `target add`, `identity add`, `project create`, `workspace create` en la máquina actual, estructura de carpetas y clonado aislado por perfil | 0004, 0008, 0010, 0011 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-11-29-workspace-create/)) |
| **H2b · Open local** | Runtime fijado (Node y CLI de devcontainer), imagen de experiencia mínima construida localmente (`experience/build.sh`), `yoby open` (`--here`, `--recreate`) y `yoby attach` con kitty o ghostty y zellij | 0003, 0004, 0012 | ✅ Archivado ([cambio](../openspec/changes/archive/2026-11-29-open-local/)) |
| **H3 · Experiencia y capas** | Imagen completa, capas de mise, validación del perfil, lockfiles, publicación en GHCR y `experience upgrade` con diff | 0005 | Siguiente |
| **H4 · Target remoto** | Ejecutor SSH (`workspace create` y `open` sobre targets remotos), runtime en el espacio del usuario remoto y `user/bin/` por arquitectura | 0003, 0004, 0010 | Pendiente |
| **H5 · Identidades y agente** | Varios perfiles, `ssh-agent` por perfil, publicación por (target, perfil) y modo `memory` | 0006, 0008 | Pendiente |
| **H6 · Interacción** | `send`/`receive`, `forward` y atajos de kitty y Hyprland validados en vivo | 0006 | Pendiente |
| **H7 · Servicios y túneles** | Compose por workspace y túneles con presets, supervisor y protección de producción | 0001, 0006 | Pendiente |
| **L1 · Lanes** | `lane open`, `lane list` y `lane close` desde el CLI: un worktree de cada repo del workspace en `lanes/<nombre>/`, una sesión de zellij por lane y un layout generado con los agentes apagados hasta entrar | 0013 (por escribir) | Pendiente |
| **L2 · Integración de lanes** | `lane diff` y `lane apply`: resumen por lane, conflictos predichos sin tocar ningún checkout y squash por repo sobre la lane principal | 0013 (por escribir) | Pendiente |
| **L3 · Estado de los agentes** | Qué hace cada agente (trabajando, esperando, terminó) por hooks, y detección por procesos para los agentes sin hooks, sin importar quién los lanzó | 0013 (por escribir) | Pendiente |
| **H8 · TUI** | Bubble Tea sobre la capa de comandos, incluido el tablero de lanes sobre `lane list --json` | 0002 | Pendiente |

### Notas para hitos concretos

- **H3:** revisar si la sesión iniciada de los agentes dentro del contenedor (credenciales montadas desde `identities/<perfil>/`, ADR-0004) cae en H3 o en H5. Las lanes (L1) la necesitan para que un agente trabaje en una lane.
- **H3 / H4:** revisar el ajuste de UID con un host distinto de 1000 (`usermod` no corrige el dueño de `/workspace` ni `/persistent`) y la compatibilidad o detección de Docker rootless / Podman.
- **H4:** si el host y el target tienen la misma arquitectura, `user/bin/` puede recibir una copia del propio binario del launcher (`os.Executable()`), sin depender de una release publicada.
- **H6:** los atajos de kitty (`launch --type=background --copy-env`) y de Hyprland están verificados solo en la documentación.

### Pendiente sin hito asignado

- **Detener y borrar workspaces** (`workspace stop` / `workspace delete`), respetando la regla del ADR-0004 (por defecto solo el contenedor y su imagen derivada `vsc-…-uid`, que el CLI de devcontainer crea por workspace y hoy no se borra; borrar `repositories/`, `state/` o `services/` con acción explícita por separado).
- **Borrar versiones viejas del runtime** en `user/runtime/` (acción explícita del usuario; el runtime instalado es inmutable según el ADR-0012).

## Lanes: varios frentes de trabajo en un mismo workspace

Las lanes (L1–L3) son la forma que tomó la orquestación de agentes que el ADR-0001 dejaba como restricción de diseño (no impedir). Van después de H3, porque el layout de una lane abre herramientas (agentes, yazi, lazygit) que trae la imagen completa. El ADR-0013 las formaliza al planificar L1 y amplía el alcance del ADR-0001. Lo siguiente se acordó en la exploración del 2026-11-29, y es la base de ese ADR:

- **Una lane es un frente de trabajo paralelo dentro de un workspace**, con o sin agentes. No es un workspace por agente: el workspace es el ambiente de una rama, con la app, los servicios y los túneles, y levantarlo por cada agente es demasiado costoso.
- **La lane principal es `repositories/`.** Las demás viven en `workspaces/<id>/lanes/<nombre>/` y replican su forma: un worktree de cada repo del workspace, como hermanos, para que las rutas relativas entre repos (`../shared`) funcionen igual en todas.
- **Todo abre en el repo principal de la lane** (el primero del proyecto): zellij, yazi, lazygit y el agente. Los repos auxiliares quedan a mano como hermanos.
- **git es la fuente de verdad:** yoby descubre los worktrees con `git worktree list`, también los que crean el usuario o los agentes. Nada va al catálogo. `state/` solo guarda el estado volátil de los agentes.
- **Rutas relativas para cualquiera:** yoby configura los repos con `worktree.useRelativePaths` (git 2.48 o superior), porque el target y el contenedor ven los repos en rutas distintas. Los worktrees viven dentro de carpetas montadas, para sobrevivir a recrear el contenedor.
- **Una sesión de zellij por lane**, con un layout que yoby genera según lo que se elige al abrir (cuántos agentes y en qué tab). Los agentes quedan apagados (`start_suspended`) hasta que el usuario entra a su panel. zellij es el supervisor: no hay demonio.
- **Monitoreo a demanda**, por hooks del agente y por procesos.
- **Integración (modelo A):** las lanes son ramas hijas de la rama del workspace. Se revisan y se aplican desde la lane principal: lazygit compara las ramas, `git merge-tree` predice los conflictos y `merge --squash` integra cada repo con commits, con los mismos chequeos que `change.sh close`. Nunca se integra sin una acción del usuario. Una lane que se publica como PR propio (modelo B) queda como "no impedir": una tarea independiente va en otro workspace.
- **La TUI solo presenta:** administra la capa de comandos (`yoby lane …`), según la regla del ADR-0002.
- **Continuidad:** el skill `handoff` y el skill `worktree` de este repositorio son la versión chica de las lanes. El objetivo es que yoby se construya con yoby.

Preguntas abiertas, para resolver al planificar L1 y L2:

- Nombre de la rama de una lane.
- Repos auxiliares: en la lane principal quedan en la rama por defecto de su remoto, así que el squash de una lane que los toca caería en esa rama local.
- Cerrar una lane con trabajo sin commitear o sin integrar.
- Ambiente compartido: las lanes del mismo contenedor comparten puertos y servicios (por ejemplo, postgres), así que las migraciones de un agente afectan a todos. Al principio, el ambiente real es de la lane principal.
- Spike de zellij: si `zellij run --floating` funciona sobre una sesión detachada, y `start_suspended` en layouts generados.
- Qué agentes aceptan directorios extra (`--add-dir` o equivalente) y cuáles tienen hooks.
- Dueño de los layouts: la experiencia, el perfil del usuario o ambos.
- Cómo marca el ADR-0001 que el ADR-0013 amplía su alcance (por ejemplo, permitir en `AGENTS.md` un `Estado: Aceptado, ampliado por ADR-0013`).
