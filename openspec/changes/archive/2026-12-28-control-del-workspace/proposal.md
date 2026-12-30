## Why

El manager se usa para elegir y abrir un workspace, y después se cierra. Lo que pasa dentro de un workspace abierto no tiene un lugar fijo en el host. Cada reenvío abre su pestaña suelta, «al aparecer» solo funciona con la ficha abierta en red, y no hay dónde correr una tarea ni abrir otra copia de los repos. El control es ese lugar, y los hitos que vienen (servicios y túneles) se montan sobre él.

## What Changes

- **Tab de control** ([ADR-0045](../../../docs/adr/0045-control-del-workspace.md)): en kitty, la ventana del workspace nace con un tab de control (`yoby control <ws>`) y el tab del workspace. Un atajo va al control y vuelve, y lo reabre si se cerró. Hay un control por workspace: una segunda ventana se abre sin él.
- **Qué muestra el control:**
  - el encabezado del workspace;
  - los puertos y los reenvíos, que siguen como pestañas de kitty, con «al aparecer» vigilado mientras la ventana está abierta;
  - los repos, con su rama, sus cambios sin commitear y sus commits sin subir;
  - el inbox, y los ajustes en una vista aparte;
  - las tareas y los worktrees.
- **Tareas** ([ADR-0047](../../../docs/adr/0047-tareas-en-tabs-de-zellij.md)): `yoby task list|run`. Cada tarea de mise corre en un tab de zellij como panel de comando, con su último resultado.
- **Worktrees** ([ADR-0046](../../../docs/adr/0046-worktrees-del-workspace.md)): `yoby worktree create|list|open|delete` y `yoby attach --worktree`, en local y en remoto. Un worktree es una rama nueva con su nombre en cada repo, con su propia sesión de zellij, que se abre en un tab de kitty. Al borrarlo, si hay trabajo en riesgo, hay que escribir su nombre.
- **Base de los worktrees:**
  - la carpeta `worktrees/`, montada en el contenedor y en el relevo de Git (los contenedores existentes se recrean una vez);
  - mise la ignora como a `repositories/`;
  - el primer worktree sube el formato de la raíz a 2.
- **`yoby workspace repos`**: el estado de los repos y de los worktrees.
- `workspace delete` revisa y borra también los worktrees.

## Non-goals

- Servicios y túneles (tienen su propio hito).
- Llevar los reenvíos dentro del proceso del control (el ADR-0045 deja el análisis).
- El control en ghostty.
- Integrar un worktree en la copia principal: se hace con git, a mano.
- Las señales de los agentes, el historial de actividad y las tareas del host.
- Correr una tarea dentro de un worktree.
- Cambiar las lanes, que siguen congeladas.

## Capabilities

### New Capabilities

- `control`: el tab de control, el atajo y lo que muestra y lanza.
- `tareas`: listar y correr las tareas de mise de un workspace en tabs de zellij.
- `worktrees`: crear, listar, abrir y borrar los worktrees de un workspace.

### Modified Capabilities

- `terminal`: la ventana de kitty nace con el tab de control, y `open` le abre el tab del workspace a una ventana que quedó con solo el control.
- `manager`: con un control vivo, la ficha no aplica «al aparecer».
- `workspaces`: `workspace repos`; `attach --worktree`; el error de Git incompatible con worktrees; la estructura, los montajes, el relevo de Git, la revisión y el borrado incluyen `worktrees/`.
- `capas`: mise ignora también `/workspace/worktrees`.
- `catalogo`: la clave `control` en `[interaction.keys]`.
- `interaccion`: `receive` rechaza las rutas relativas desde el tab de un worktree.

## Impact

- `internal/commands`: `Control`, `TaskList`/`TaskRun`, `Worktree*`, `WorkspaceRepos` y `attach --worktree`.
- `internal/workspace`: la carpeta `worktrees/`, su montaje y las variables de mise en el compose, la sesión de zellij de cada worktree y la revisión de borrado.
- `internal/sys/git`, `internal/sys/gitrelay`, `internal/sys/local` e `internal/sys/docker` (relevo): montar `worktrees/`, crear, listar y quitar worktrees, y leer la rama actual. En remoto, `target_server.go`.
- `internal/target`: el formato 2 de la raíz.
- `experience/`: `/workspace/worktrees` en las variables de mise de la próxima imagen.
- `internal/terminal` e `internal/sys/terminal`: la sesión de kitty con dos tabs, el atajo y los tabs de los worktrees.
- `internal/tui`: el programa del control, que reutiliza las vistas de la ficha.
- `internal/cli`: `control`, `task`, `worktree`, `workspace repos` y `attach --worktree`.
