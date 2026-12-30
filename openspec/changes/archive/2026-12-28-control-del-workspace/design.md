# Design

Las decisiones que siguen vigentes después de archivar están en los ADRs, y este documento no las repite:
- [ADR-0045](../../../docs/adr/0045-control-del-workspace.md): el control.
- [ADR-0046](../../../docs/adr/0046-worktrees-del-workspace.md): los worktrees.
- [ADR-0047](../../../docs/adr/0047-tareas-en-tabs-de-zellij.md): las tareas.

Acá va solo cómo se construye el cambio.

## Context

Lo que ya existe y se reutiliza:
- **La ventana de kitty:** `KittySession`, el socket por proceso, `PlanForwardTab` y `FindKittySocket` (`internal/terminal`, `internal/sys/terminal`).
- **Los reenvíos:** `forward --window`, el registro y `--list`, `--stop` y `--open` (`internal/commands/forward.go`).
- **La ficha:** las pestañas red, inbox y ajustes (`internal/tui/ficha*.go`), por la interfaz `Commands` de la TUI.
- **El relevo y la revisión de borrado:** `internal/sys/gitrelay`, `internal/sys/git/review.go`, `internal/commands/target_review.go`, `internal/sys/local/relay.go` e `internal/sys/docker/relay.go`. Hoy montan solo `repositories/` y `lanes/`.
- **Las lanes:**
  - los pasos de worktrees que exigen el relevo (`internal/sys/local/worktree_steps.go`);
  - las sesiones con socket privado (`internal/workspace/lane_session.go`);
  - el rechazo de los remotos (`internal/commands/lane.go`).
- **Las acciones de zellij desde el host:** `workspace.SessionAction` por el puerto del target (`send.go`).

## Goals / Non-Goals

**Goals:**
- Construir el control con lo que ya existe y sin lógica propia en la TUI.
- Comandos nuevos con `--json` (salvo los interactivos) que sirvan al CLI, al control y más adelante al manager.
- Las lanes no cambian de comportamiento: sus tests siguen en verde.

**Non-Goals:** los de la propuesta.

## Decisions

### Orden de implementación

```mermaid
flowchart LR
    S["1. Spike: zellij<br/>y kitty"] --> B["2. Base de los worktrees<br/>carpeta, montaje, mise,<br/>relevo y formato"]
    B --> R["3. workspace repos"]
    B --> W["4. Comandos de<br/>worktrees"]
    S --> T["5. Tareas"]
    R --> V["6. Ventana y atajo"]
    W --> V
    T --> V
    V --> C["7. Programa del control"]
    C --> M["8. Ficha y borrado"]
```

1. **Spike** (en `docs/exploraciones/control-del-workspace/`), con zellij 0.46.1 en la imagen y kitty en el host. Hay que responder:
   - cómo abrir desde afuera un tab con un panel de comando en una carpeta dada;
   - si ese panel queda con ⏎ para repetir y Ctrl+C para cerrar;
   - cómo saber qué tabs hay y qué paneles tiene cada uno, enfocar uno por su nombre y cerrarlo;
   - cómo reconocer el panel de una tarea si el usuario renombró el tab o le agregó un panel, y qué pasa al relanzar después de una interrupción;
   - cómo saber por el socket de kitty si una ventana tiene el tab del workspace, y cuál es el tab enfocado desde un `launch --type=background`;
   - cómo identificar la instancia de una sesión de zellij, para que un panel de otra instancia no se confunda con el de la tarea;
   - qué pasa sin un cliente conectado;
   - si un `launch --type=background` de un `map` hereda `KITTY_PID` y `KITTY_LISTEN_ON`;
   - si una sesión de kitty con `new_tab` deja el foco en el tab pedido;
   - si el título de la ventana de kitty en Hyprland sigue siendo `yoby · <ws>` al cambiar de tab;
   - si el `environment` de compose pisa el `ENV` de mise de la imagen en los procesos de `docker exec`.

   Lo que el spike descarte se corrige en los ADRs y en las specs antes de seguir.
2. **Base de los worktrees:**
   - `worktrees/` en la estructura y en compose, junto con las variables de mise;
   - el relevo, que monta `worktrees/` en local y en remoto: `relay.go` en `internal/sys/local` y en `internal/sys/docker`, y la apertura del relevo en el puerto remoto (`target_server.go`);
   - subir el formato de la raíz (`internal/target/format.go`).
3. **`workspace repos`**: extiende la revisión de borrado. La rama actual se lee por checkout, y las referencias compartidas (las otras ramas y los stashes) quedan en el repositorio, con la atribución del ADR-0046.
4. **Comandos de worktrees:** las piezas de las lanes que no dependen del concepto de lane (los pasos de worktrees relativos y la sesión con socket privado) se extraen como funciones comunes, sin cambiar las lanes. La marca de las ramas, la verificación antes de borrar y la segunda revisión siguen el ADR-0046.
5. **Tareas:** `task list` y `task run` con `SessionAction` y el envoltorio fijo, en un `sh -c` que recibe el nombre como argumento.
6. **Ventana y atajo:** el candado del control, la sesión de kitty con dos tabs y `control --toggle`.
7. **Programa del control:** un modelo nuevo en `internal/tui`, con su propia entrada (`RunControl`). Las vistas de red, inbox y ajustes de la ficha se pasan a componentes que usan la ficha y el control, sin cambiar lo que hace la ficha.
8. **Ficha y borrado:** la ficha cede «al aparecer» con un control vivo, y `workspace delete` cubre `worktrees/`.

### Detalles locales

- **El candado del control** es un `flock` en `internal/sys/local`. El comando `control` lo toma y lo sostiene, y los demás solo lo consultan.
- **Dos vigilantes de los puertos:** si el control y la ficha coinciden un instante, `forward --window` ya enfoca la pestaña viva en vez de duplicarla.
- **Remoto:** el control consulta los puertos con una conexión por consulta, como la ficha.
- **Migración:** no hay datos del catálogo que migrar. Los contenedores existentes se recrean una vez para tener `/workspace/worktrees` y las variables de mise. Las ventanas abiertas antes se reabren para tener el tab de control y el atajo. El formato de la raíz sube recién con el primer worktree.

## Risks / Trade-offs

- **Una sola entrega grande**, como eligió el usuario → bloques que quedan en verde de a uno, con el spike primero, que puede cambiar el diseño antes de escribir código.
- **zellij desde afuera:** algunas acciones necesitan un cliente (AGENTS.md §4) → `task run` exige uno, y el spike fija las acciones que funcionan.
- **Worktrees relativos:** la extensión queda en el repo, y `git worktree remove` borra los ignorados → la revisión los muestra contados, como `workspace delete`, y las comprobaciones de imagen incluyen `worktrees/`.
- **Regresión de las lanes** al extraer piezas comunes y al montar `worktrees/` en su relevo → sus tests de integración corren en cada bloque que las toca.
- **El atajo desde un proceso en segundo plano** puede no saber cuál es su ventana → lo comprueba el spike. Si no hereda `KITTY_PID`, se elige el socket de la ventana enfocada que da Hyprland, con el criterio de `open`.
- **Subir el formato de la raíz** deja sin servicio a un yoby viejo en otro host → solo pasa con el primer worktree, y el error dice qué hacer.
