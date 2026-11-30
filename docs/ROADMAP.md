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
    H1 --> H8["H8 · TUI"]
    H6 --> H8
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
| **H8 · TUI** | Bubble Tea sobre la capa de comandos | 0002 | Pendiente |

### Notas para hitos concretos

- **H3 / H4:** revisar el ajuste de UID con un host distinto de 1000 (`usermod` no corrige el dueño de `/workspace` ni `/persistent`) y la compatibilidad o detección de Docker rootless / Podman.
- **H4:** si el host y el target tienen la misma arquitectura, `user/bin/` puede recibir una copia del propio binario del launcher (`os.Executable()`), sin depender de una release publicada.
- **H6:** los atajos de kitty (`launch --type=background --copy-env`) y de Hyprland están verificados solo en la documentación.

### Pendiente sin hito asignado

- **Detener y borrar workspaces** (`workspace stop` / `workspace delete`), respetando la regla del ADR-0004 (por defecto solo el contenedor y su imagen derivada `vsc-…-uid`, que el CLI de devcontainer crea por workspace y hoy no se borra; borrar `repositories/`, `state/` o `services/` con acción explícita por separado).
- **Borrar versiones viejas del runtime** en `user/runtime/` (acción explícita del usuario; el runtime instalado es inmutable según el ADR-0012).

## Fase posterior: orquestación de agentes

Después de la v0.1, yoby podría ejecutar y supervisar **varios agentes de código dentro de un mismo workspace**, cada uno en su propio git worktree de los repositorios del workspace. No es un workspace por agente: levantar toda la infraestructura por cada agente es demasiado costoso. El ADR-0001 fija esto como restricción de diseño (no impedir). Lo siguiente son ideas exploradas, no decisiones:

- **El workspace es el ambiente de una rama**: la app, los servicios y los túneles corriendo para probar sin desplegar. Los agentes trabajan dentro de él.
- **Worktrees con rutas relativas** (`git worktree add --relative-paths`, git 2.48 o superior), porque los repositorios se clonan en el target y el contenedor los ve en otra ruta. Los worktrees viven dentro de carpetas montadas, para sobrevivir a recrear el contenedor.
- **Ver las diferencias:** lazygit (ya está en la experiencia), diffview.nvim o delta. Un posible `yoby agent diff <n>`.
- **Probar:** los worktrees aíslan el código, no el ambiente. El agente prueba en su worktree lo que no necesita la app real, y el usuario prueba en el checkout principal después de aplicar. Los servicios (por ejemplo, postgres) son compartidos, así que las migraciones de un agente afectan a todos.
- **Aplicar:** `merge --squash` de la rama del agente sobre la rama del workspace, el mismo patrón que `change.sh close` del skill `worktree` de este repositorio. Un posible `yoby agent apply` avisaría antes si va a haber conflictos.
- **Continuidad:** el skill `handoff` (memoria del cambio) y el skill `worktree` (dónde se trabaja) son la versión chica de lo que yoby tendría que ofrecer en esta fase.
