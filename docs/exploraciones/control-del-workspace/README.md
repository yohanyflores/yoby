# Spike: zellij y kitty para el control del workspace

Fecha: 2026-12-28. Responde las preguntas del paso 1 de `openspec/changes/control-del-workspace/design.md`.

- **zellij:** 0.46.1, en un contenedor desechable con `localhost/yoby/experience:dev`, como el usuario `yoby`.
- **kitty:** 0.51.1, leído en su código fuente instalado (`/usr/lib/kitty/kitty/*.py`). No se abrió ninguna ventana en el escritorio, así que lo de kitty y Hyprland se confirma en vivo en la validación 9.2.

El cliente de zellij se simuló sin pantalla con `script`:

```sh
docker run -d --name yoby-spike-ctl --user yoby -w /home/yoby --entrypoint sleep localhost/yoby/experience:dev infinity
docker exec yoby-spike-ctl zellij attach --create-background S
docker exec -d -e TERM=xterm-256color yoby-spike-ctl script -qfc "stty cols 120 rows 40; zellij attach S" /dev/null
```

## zellij

### Abrir desde afuera un tab con un panel de comando en una carpeta

```sh
zellij --session S action new-tab -n "tarea test" -c /tmp/repo -- sh -c "pwd; echo hola; exit 3"
```

- Imprime el id estable del tab (`1`) y termina con 0.
- El tab se llama `tarea test` y tiene un solo panel de comando. `dump-screen --pane-id terminal_2` muestra `/tmp/repo` y `hola`: respeta `--cwd`.
- `list-panes --json -a` muestra ese panel con `exited: true`, `exit_status: 3`, `is_held: true` y `terminal_command: "sh -c pwd; echo hola; exit 3"`. Los argumentos se unen con espacios, sin comillas.

### ⏎ para repetir y Ctrl+C para cerrar

- Con el panel terminado y enfocado, `zellij action send-keys Enter` vuelve a correr el mismo comando en el mismo panel (mismo id): un contador en un archivo pasó de una a dos líneas.
- `zellij action send-keys -p terminal_3 "Ctrl c"` sobre un panel terminado lo cierra, y como era el único del tab, el tab también desaparece de `list-tabs`.

### Tabs y paneles: listar, enfocar y cerrar por id

- `list-tabs --json` da `tab_id` (estable), `position`, `name`, `active`, `selectable_tiled_panes_count` y `selectable_floating_panes_count`.
- `list-panes --json -a` da por panel `id`, `tab_id`, `tab_name`, `exited`, `exit_status`, `is_held`, `is_suppressed`, `is_floating` y `terminal_command`.
- `go-to-tab-by-id <id>` enfoca el tab; `close-tab-by-id <id>` lo cierra.
- Al agregar un panel tiled al tab de la tarea, el conteo tiled pasa de 1 a 2; con uno flotante, el conteo flotante pasa de 0 a 1.

### Reconocer el panel de la tarea si se renombró el tab o se agregó un panel

- El panel se reconoce por su id (`ZELLIJ_PANE_ID`), no por el nombre del tab: si el usuario renombra el tab, `list-panes` sigue dando el `tab_id` del panel.
- Que el tab tenga solo ese panel se comprueba con `list-panes`, contando los paneles que no son plugins con ese `tab_id` (incluidos los flotantes y los suspendidos).

### Relanzar después de una interrupción

- `close-tab-by-id` con la tarea en marcha le manda **SIGHUP** al proceso (un `trap HUP` lo anotó) y el proceso termina. El tab ya no existe, así que el siguiente `task run` abre uno nuevo.
- Para mostrar la ejecución como interrumpida no alcanza el `trap`: detener el contenedor no avisa. El envoltorio anota su PID y el inicio del proceso (`/proc/<pid>/stat`, campo 22), y `task list` da por interrumpida una ejecución sin final cuyo PID ya no existe o tiene otro inicio.

### Identificar la instancia de la sesión

- Dentro de cada panel, zellij 0.46.1 define `ZELLIJ_SESSION_NAME`, `ZELLIJ_SESSION_ID` y `ZELLIJ_PANE_ID`.
- `ZELLIJ_SESSION_ID` cambia con cada instancia: era `5e30e7736c9e`, y tras `kill-session`, `delete-session` y `attach --create-background` pasó a `005499169922`. Los id de los paneles vuelven a empezar en cada instancia, así que el id del panel solo no alcanza.
- Desde afuera, el id de la instancia es el nombre del socket del servidor: el proceso `zellij --server /tmp/zellij-1000/contract_version_1/<id>` tiene `ZELLIJ_SESSION_NAME=S` en `/proc/<pid>/environ`. `list-sessions` no lo muestra y no tiene `--json`.
- Por lo tanto, el envoltorio anota `ZELLIJ_SESSION_ID` y `ZELLIJ_PANE_ID` en el registro, y `task run` compara el id del registro con el del servidor vivo de la sesión del workspace antes de cerrar nada.

### Sin un cliente conectado

- Con la sesión creada en segundo plano y sin clientes, `new-tab … -- cmd` **imprime un id y termina con 0, pero no crea nada**: `list-tabs` sigue con un solo tab. La acción se pierde en silencio.
- `list-tabs`, `list-panes` y `list-clients` sí responden sin cliente. `list-clients` muestra solo el encabezado `CLIENT_ID ZELLIJ_PANE_ID RUNNING_COMMAND`.
- Por eso `task run` consulta `list-clients` antes, y sin cliente falla con `task.no_session` (lo que ya fija el ADR-0047).

### El `environment` de compose frente al `ENV` de la imagen

- La imagen trae `MISE_IGNORED_CONFIG_PATHS=/workspace/repositories:/workspace/lanes` y lo mismo en `MISE_TASK_DISABLE_PATHS`.
- Con el contenedor creado con `-e` (lo mismo que hace el `environment` de compose) con las tres carpetas, `docker exec` ve los valores nuevos.
- En `/workspace/worktrees/fix/api`, con un `mise.toml` confiable que declara la tarea `deploy` y `DEL_REPO=1`, y un `mise-tasks/build` ejecutable:
  - con las tres carpetas, `mise tasks ls` sale vacío, `mise env` no trae `DEL_REPO` y `mise run build` falla;
  - con el valor de la imagen, `mise tasks ls` lista `build` y `deploy`, y `mise env` exporta `DEL_REPO=1`.
- `mise tasks ls --json` da por tarea `name`, `description`, `source` y `hide`, también con nombres como `a:b/c`.

## kitty (por su código fuente)

### ¿Un `launch --type=background` de un `map` hereda `KITTY_PID` y `KITTY_LISTEN_ON`?

**No.**
- `launch.py` manda los de tipo `background` a `Boss.run_background_process`, que usa `default_env()`: el entorno del proceso de kitty más el `--env` del launch.
- `KITTY_PID` solo lo agrega `child.py` a las ventanas (línea 547).
- `KITTY_LISTEN_ON` solo llega con `--allow-remote-control`, y como `fd:<n>`: un descriptor que un `kitty @` hijo de yoby no hereda.

Lo que sí sirve:
- El proceso en segundo plano es hijo directo del kitty de la ventana (`subprocess.Popen` en `boss.py`), así que su `PPID` es el PID que kitty puso en `{kitty_pid}`, y el socket de su ventana es `<KittySocketDir>/<ws>-<ppid>.sock`.
- `YOBY_WORKSPACE` llega porque está en el entorno del proceso de kitty (lo pone `TerminalLaunchStep`).

### ¿La sesión de kitty con `new_tab` deja el foco en el tab pedido?

**Sí, con `focus`.**
- En `session.py`, `new_tab <nombre>` agrega un tab con ese nombre, y si el anterior quedó vacío lo reemplaza. Por eso la sesión puede empezar con `new_tab control` sin dejar un tab vacío.
- `focus`, después del `launch` del segundo tab, fija `active_tab_idx` en el último tab, y `tabs.py` lo activa al crear la ventana.
- Los `launch` de la sesión aceptan las opciones de `launch`, como `--var`.

```text
os_window_class dev.yoby.ws-api-fix
os_window_title yoby · api-fix
new_tab control
launch --var yoby_tab=control '/ruta/yoby' 'control' 'api-fix'
new_tab api-fix
launch --var yoby_tab=workspace '/ruta/yoby' 'attach' 'api-fix'
focus
```

### ¿El título sigue siendo `yoby · <ws>` al cambiar de tab?

**Sí.** Con `os_window_title` en la sesión, `main.py` y `boss.py` crean la ventana con `disallow_override_title=bool(wintitle)`: ni los tabs ni los programas cambian el título de la ventana del SO. Es lo mismo en que ya se apoya el ADR-0041. En Hyprland se confirma en vivo (9.2).

### Saber por el socket si una ventana tiene el tab del workspace, y cuál es el tab enfocado

- `kitty @ --to unix:<socket> ls` da, por tab, `id`, `title` (el nombre del tab si lo tiene), `is_active` y `is_focused`, y por ventana, `user_vars`.
- Cada tab de yoby se marca con `--var` en su ventana: `yoby_tab=control`, `yoby_tab=workspace` y `yoby_worktree=<nombre>`. La ventana tiene el tab del workspace si alguna de sus ventanas trae `yoby_tab=workspace`.
- El tab enfocado de esa ventana del SO es el que tiene `is_active`. Cada ventana de yoby es un proceso de kitty propio con una sola ventana del SO, así que no hay ambigüedad.
- Para volver al tab anterior: `focus-tab --match recent:1` (`boss.py` y `tabs.py` admiten `recent:N`; `recent:0` es el activo).

## Conclusiones para el diseño

Nada de lo observado contradice los ADRs 0045, 0046 y 0047 ni las specs del cambio. Lo que el spike fija para implementar:

1. **Tarea:** `new-tab -n "tarea <nombre>" -c <carpeta> -- sh -c '<envoltorio>' yoby-task <nombre>`, que imprime el id del tab. Antes, `list-clients` debe mostrar al menos un cliente.
2. **Registro:** el envoltorio anota `ZELLIJ_SESSION_ID`, `ZELLIJ_PANE_ID`, su PID, el inicio de su proceso y un id de ejecución. `task run` compara la sesión con la del servidor vivo y cuenta los paneles del tab con `list-panes`.
3. **Interrumpida:** una ejecución sin final cuyo PID no existe o tiene otro inicio.
4. **Toggle:** el socket de la ventana sale del `PPID` del proceso en segundo plano, y el tab anterior, de `recent:1`.
5. **Tabs:** se marcan con `--var yoby_tab=…` y `--var yoby_worktree=…`, y se leen con `kitty @ ls`.
6. **mise:** el `environment` del compose basta para la imagen actual.
