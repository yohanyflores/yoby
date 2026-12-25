# Tareas

## 1. Catálogo

- [ ] 1.1 `icon` opcional en `workspaces/<id>.toml` (`rawWorkspace`, `Workspace`), validado con `ParseIcon` y con los mismos mensajes que en el proyecto (archivo, campo y estilos admitidos). `Workspace.Icon(project)` da el declarado, o el estilo del ícono del proyecto con el id del workspace como semilla (design.md, decisión del cálculo). Probar: workspace anterior, un nombre de 100 caracteres, el que se llama como su proyecto, el proyecto que cambia de estilo, el ícono declarado, el declarado igual al de por defecto (sigue siendo propio) y el estilo no admitido.
- [ ] Tests: internal/catalog/validate_test.go
- [ ] 1.2 Editor de una línea para `icon` en `workspaces/<id>.toml`, como `EditTargetTOML`: poner, cambiar y quitar sin tocar comentarios ni orden, con relectura y `ErrEntityEditUnsupported` si el campo no está en una sola línea.
- [ ] Tests: internal/catalog/entity_edit_test.go
- [ ] 1.3 Quitar el límite de 64 caracteres de la semilla (`maxIconSeed` en `ParseIcon` y su mensaje): una semilla en kebab-case de 100 caracteres es válida en un proyecto y en un workspace, y la que no es kebab-case se sigue rechazando. Sus tests van en `internal/catalog/validate_test.go`.
- [ ] Tests: internal/catalog/validate_test.go

## 2. Comandos

- [ ] 2.1 `workspace create --icon` en `internal/cli/workspace.go`, con `SetIcon` como `project create` (un `--icon ""` falla con código 1), y en `WorkspaceCreate` (también con `Check`, que devuelve el ícono resuelto): código 1 y estilos admitidos si no es válido, antes de crear nada; no escribe `icon` si coincide con el valor por defecto (`catalog.FormatWorkspaceTOML` desde `internal/workspace/create.go`).
- [ ] Tests: internal/commands/workspace_test.go
- [ ] 2.2 `yoby workspace edit <id> --icon | --no-icon` en `internal/commands` y `internal/cli`, como `project edit`: commit local con solo ese archivo; `--icon` igual al de por defecto quita la declaración; código 0 sin commit si no cambia nada y está registrado, y commit si quedó escrito por un corte; código 2 sin opciones o con las dos flags; código 1 con `workspace.not_found`, con un ícono inválido y con `workspace.edit_unsupported`; candado local de la ficha (design.md), con `workspace.busy` si está tomado. `workspace delete` lo toma al empezar su parte exclusiva (antes de revisar, confirmar o tocar el target) y `workspace create`, antes de escribir la ficha; los dos lo sueltan al terminar. Probar los dos órdenes con `delete` (edición durante la confirmación; borrado con una edición en curso) y la edición con una creación a medio commit, comprobando que el segundo no cambia nada. Ayuda y `--json` como `project edit`.
- [ ] Tests: internal/commands/workspace_edit_test.go
- [ ] Tests: internal/cli/testdata/script/workspace-edit.txtar
- [ ] Tests: internal/commands/workspace_delete_test.go
- [ ] 2.3 `WorkspaceListItem.Icon` (`icon` en `--json`, no en el texto) con el ícono resuelto.
- [ ] Tests: internal/commands/workspace_list_test.go
- [ ] 2.4 `applyDesktopEntry` usa `Workspace.Icon(project)`: dos workspaces del mismo proyecto dejan entradas con íconos distintos, y la entrada sigue al cambio de estilo del proyecto y a `workspace edit`.
- [ ] Tests: internal/commands/open_test.go

## 3. Manager

- [ ] 3.1 Caché de íconos por clave `raw:<ícono>`, armada en una sola función (design.md; corrige el `raw:raw:` de `formIconColor`): la lista, la vista previa y la ficha piden el ícono del workspace desde `WorkspaceListItem.Icon`; el cuadro de color sale de ese ícono. Sin imágenes o sin `rsvg-convert`, los cuadros de color de cada workspace.
- [ ] 3.2 Cada fila de la lista lleva el ícono chico del workspace delante de su nombre y conserva el del proyecto junto al nombre del proyecto; las columnas se reparten el ancho que queda, también a 80×24. La vista previa muestra el ícono chico del proyecto delante de su nombre.
- [ ] Tests: internal/tui/icon_test.go
- [ ] Tests: internal/tui/view_test.go
- [ ] 3.3 Formulario de workspace: campos `ícono` (estilos con `←→`, empieza en el del proyecto y lo sigue hasta que el usuario lo cambia) y `semilla` (empieza en el nombre y lo sigue hasta que el usuario la escribe, validada como en el catálogo). La cabecera muestra el ícono resultante, al día. Al crear, manda el ícono elegido y `WorkspaceCreate` lo omite si coincide con el valor por defecto; la fila pendiente o fallida muestra ese ícono, y al reintentar se conservan la familia y la semilla elegidas. Semilla inválida o vacía: no acepta y deja el campo elegido con el error. La ayuda y la barra de teclas no cambian de forma.
- [ ] Tests: internal/tui/create_test.go
- [ ] Tests: internal/tui/form_test.go

## 4. Verificación y cierre

- [ ] 4.1 Build, `gofmt -l`, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/` en verde.
- [ ] 4.2 Validación en vivo con el usuario, un paso a la vez: `pr-32` y `pr-32-srv` con íconos distintos en la barra del escritorio y en el manager; `workspace edit --icon` y `--no-icon` sobre uno; crear uno desde el manager cambiando la familia.
- [ ] 4.3 ADR-0042 a `Aceptado`; en el ADR-0037, `Estado` → `Reemplazado en parte por ADR-0042`. El ADR-0041 no cambia.
- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Archivar con autorización del usuario y preguntar aparte por la sincronización de specs.
