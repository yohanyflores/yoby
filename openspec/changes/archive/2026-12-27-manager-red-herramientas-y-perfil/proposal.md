## Why

Hoy, para ver los puertos de un workspace y reenviarlos, las herramientas de un proyecto o el perfil, y para fijar sus lockfiles, hay que salir del manager y usar el CLI. Este cambio es la quinta y última entrega del manager (ROADMAP, H8).

## What Changes

- **`yoby project list --json`** suma, por proyecto, sus herramientas (manuales e importadas, y si están en el lockfile), sus tareas importadas y si todas sus herramientas figuran en el lockfile.
- **`yoby profile show`** es nuevo: muestra las herramientas del perfil y si están en el lockfile, sus dotfiles y sus carpetas persistentes, sin conectarse. Tiene salida en texto y con `--json`.
- **`yoby forward --window`** abre el reenvío en una pestaña de la ventana del workspace, con kitty, y termina; si esa pestaña ya existe, la enfoca. Si el reenvío se cae, se vuelve a levantar solo. Con ghostty, que no tiene control remoto, es una ventana aparte. Es un paso hasta el panel del workspace, que es quien debe administrar los reenvíos ([ADR-0043](../../../docs/adr/0043-reenvios-en-la-ventana-del-workspace.md)).
- **Red en la ficha del workspace:** es la tercera pestaña, al estilo de la vista de puertos de VS Code. Muestra los puertos que escuchan, los reenviados y los configurados, con un color por estado (verde, amarillo o rojo) y el detalle del elegido. Vuelve a consultar cada 5 s mientras está a la vista. Desde ahí se reenvía (también en otro puerto local), se detiene, se abre en el navegador y se configura cada puerto.
- **Configuración de los puertos** ([ADR-0044](../../../docs/adr/0044-puertos-del-workspace.md)): nombre, puerto local fijo y qué hacer al aparecer, en `projects/<id>/ports.toml` (la receta) y en la ficha del workspace, que gana campo por campo. Comandos nuevos: `yoby workspace port` y `yoby project edit-ports`.
- **Reenvíos vivos:** cada `forward` se registra mientras vive; `forward --list` los muestra, y `forward --stop` y `forward --open` los cortan o los abren en el navegador.
- **Herramientas en la ficha del proyecto:** herramientas y tareas, con el estado del lockfile. Desde `espacio` se puede fijar el lockfile, importar desde un workspace (revisar, elegir y confirmar) o retirar la importación.
- **Perfil en administrar:** una entidad nueva en «tuyo», con su ficha de herramientas, dotfiles y carpetas. Desde `espacio` se puede fijar su lockfile.
- **Editar la configuración de mise:** `yoby project edit-mise <proyecto>` y `yoby profile edit-mise` abren `projects/<id>/mise.toml` o `profile/config.toml` con `$VISUAL`/`$EDITOR`, sobre una copia. Al cerrar el editor validan, guardan en el catálogo y hacen un commit. Desde la pestaña herramientas del proyecto o del perfil, `espacio` → editar hace lo mismo cediendo la terminal.

## Non-goals

- Editar `profile/yoby.toml` desde el manager.
- Elegir herramientas de una lista: el catálogo no tiene hoy una lista de herramientas disponibles, y crearla cambia su formato (un cambio aparte, con su ADR).
- Los servicios y los túneles.
- Vigilar los puertos con la ficha cerrada: es del panel del workspace.
- Listar las tareas escritas a mano en `mise.toml`, porque yoby no las interpreta.
- El panel del workspace.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `catalogo`: herramientas y tareas en `project list --json`, el comando `profile show`, y editar `mise.toml` y `profile/config.toml`.
- `catalogo`: además, la configuración de los puertos.
- `interaccion`: `forward --window`, los reenvíos vivos, `--stop` y `--open`.
- `manager`: la pestaña red en la ficha del workspace (con estado, detalle, configuración y puertos que aparecen), la pestaña herramientas en la del proyecto y la entidad perfil.

## Impact

- `internal/commands`: más datos en `ProjectList`, `ProfileShow` nuevo, `forward --window`, y `ProjectEditMise` y `ProfileEditMise` nuevos.
- `internal/sys/local`: lanzar el editor en la terminal.
- `internal/terminal` e `internal/sys/terminal`: el socket de control remoto de la ventana de kitty, la pestaña del reenvío y la ventana aparte de ghostty.
- `internal/cli`: los comandos `profile show`, `project edit-mise` y `profile edit-mise`, y la flag `--window`.
- `internal/tui`: las pestañas red y herramientas, la entidad perfil, y las acciones de fijar, importar, retirar, editar y reenviar.
