# Tasks

## 1. Catálogo

- [x] 1.1 Tipos `Label` e `Icon` válidos por construcción, con el ícono por defecto y la lista de todos los estilos de DiceBear 11.2.1 (ADR-0037; los nombres, en el handoff), y su lectura en `project.toml`. Verificar con `yoby catalog validate`: label que no es kebab-case, label repetida, estilo no admitido, semilla vacía, inválida y de 65 caracteres, y un proyecto sin ninguno de los dos campos.
- [x] Tests: internal/catalog/validate_test.go
- [x] 1.2 Edición de `labels` e `icon` en el texto de `project.toml`, que conserva comentarios y orden y relee el resultado. Verificar: agregar antes de la primera tabla, reemplazar conservando el comentario de la línea, quitar, archivo sin salto de línea final, clave con el mismo nombre dentro de `[[repositories]]`, y una lista en varias líneas, que se rechaza.
- [x] Tests: internal/catalog/project_edit_test.go

## 2. Comandos de proyectos

- [x] 2.1 `yoby project create` con `--label` e `--icon`; sin ellos, el archivo que escribe es igual al de hoy. Verificar el archivo, el commit y que una label o un ícono inválidos no crean nada.
- [x] Tests: internal/commands/entities_test.go
- [x] Tests: internal/cli/testdata/script/project-create.txtar
- [x] 2.2 `yoby project edit`, con cada código de error de la spec catalogo («Editar un proyecto»). Verificar que sin cambios no hay commit, y que un fallo del commit deja el archivo como estaba.
- [x] Tests: internal/commands/project_test.go
- [x] Tests: internal/cli/testdata/script/project-edit.txtar
- [x] 2.3 `yoby project list`, con `--label` y `--json`. Verificar que no usa ningún target, que un proyecto sin workspaces aparece, y que con un filtro no se nombran otras labels, tampoco las del mismo proyecto.
- [x] Tests: internal/commands/project_test.go
- [x] Tests: internal/cli/testdata/script/project-list.txtar

## 3. Listado de workspaces

- [x] 3.1 `yoby workspace list` con las labels heredadas y `--label`. Verificar que no se conecta a un target sin workspaces a la vista y que los avisos no lo nombran.
- [x] Tests: internal/commands/workspace_list_test.go

## 4. Verificación

- [x] 4.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate proyectos-labels-e-icono --strict`. Anotar los resultados en el handoff.
- [x] 4.2 Validación en vivo con el usuario y su catálogo, un paso a la vez: `project list`, `project edit` de un proyecto suyo con una label, y `workspace list --label`. Anotar en el handoff solo lo confirmado.

## 5. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? No los altera; `docs/ARCHITECTURE.md` nombra los comandos y el ADR-0037
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
