## 1. Catálogo y comandos de proyectos

- [x] 1.1 Editor de `project.toml`: `identities` con `setRootKey`, y el bloque de `[[repositories]]` reemplazado o quitado (design.md, decisión 1). Conserva comentarios y orden fuera del bloque, y avisa si se pierden comentarios dentro. Conserva el `name` de las URLs que ya estaban. Con otra forma de repositorios, `ErrProjectEditUnsupported`. Se verifica con los tests del editor, incluido un nombre propio.
- [x] 1.2 `project edit --repo` con `parseProjectRepos`, que recibe el mapa `url → name` de los repositorios que ya estaban y comprueba la unicidad después de resolver los nombres, y `details.field = repositories` (design.md, decisión 2). Verificación: los tests de `project create` siguen en verde, y hay tests de `edit` con una URL inválida, una colisión aparente y una real.
- [x] 1.3 `ProjectEdit` con `Identities`, `Repos` y `NoRepos`, con estas reglas:
  - errores de uso (código 2) que nombran las seis opciones;
  - `project.invalid_identity`, `project.invalid_repo` y `project.identity_in_use` con `details.workspaces`;
  - `details.field` en los errores de valor;
  - `notices` y `workspaces` cuando cambian los repositorios de un proyecto con workspaces (design.md, decisión 3).

  Verificación: un test por escenario de la spec.
- [x] 1.4 Observaciones en `internal/sys/git` con su adaptador local, con `-z`: los archivos bajo una ruta en el último commit (lista vacía sin commits), y los archivos sin seguimiento bajo una ruta, incluidos los ignorados (design.md, decisión 4). Verificación: tests contra un repo temporal, con un catálogo sin commits, un archivo ignorado y un nombre con tilde.
- [x] 1.5 `RenameStep` en el plan y en el ejecutor local, con deshacer que devuelve la carpeta (design.md, decisión 4). Verificación: un test que hace fallar el commit.
- [x] 1.6 `ProjectDelete`: `preflightCatalogMutation` primero; después `catalog.uncommitted` (sin commit, cambios, archivos sin seguimiento o ignorados en el proyecto, `workspaces/` con cambios o sin seguimiento, también al recuperar), `project.in_use` con `details.workspaces` y `project.not_found`. Dos planes: uno mueve la carpeta a `projects/.borrado-<id>/` y hace el commit, y el otro la borra; si el segundo falla, código 0 con aviso. Repetido después de un corte, termina el borrado o limpia (design.md, decisión 4). Verificación: tests de los escenarios de la spec, con cortes entre cada paso, un fallo de la limpieza, una cancelación durante el commit y un nombre con tilde.
- [x] 1.7 `AgentListOptions.NoState`: definiciones del catálogo y de yoby sin conectarse (design.md, decisión 6). Más un test de la cancelación de `agent upgrade` antes y después de que termine el plan de activación, que deja el agente usable, y otro de una primera instalación cancelada que se puede repetir. Verificación: tests del comando.
- [x] 1.8 CLI: `project edit --identity/--repo/--no-repos` y `project delete <id>`, con texto y `--json`. Verificación: los tests de la CLI.
- [x] Tests: internal/catalog/project_edit_test.go
- [x] Tests: internal/commands/project_test.go
- [x] Tests: internal/commands/entities_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/sys/git/git_test.go
- [x] Tests: internal/commands/agent_test.go
- [x] Tests: internal/cli/cli_test.go

## 2. Proyectos en administrar

- [x] 2.1 `Commands` de la TUI con `ProjectEdit`, `ProjectDelete`, `AgentList` (con y sin `NoState`), `AgentInstall` y `AgentUpgrade`, en `DefaultCommands` y en el fake de los tests. Verificación: `TestCommandsWiring` en verde.
- [x] 2.2 Panel con `trabajo` (workspaces, proyectos), `máquinas` (servidores, agentes) y `tuyo` (identidades). Lista de proyectos con ícono, labels a la vista y cuántos workspaces tiene a la vista, y `n` sin proyectos (design.md, decisión 5). `J K` en el orden nuevo. Verificación: tests del orden del panel, de `J` desde servidores (actualizar el de hoy) y de la lista con y sin filtro.
- [x] 2.3 Ficha de proyecto con `repositorios` (principal marcado), `identidades` y `workspaces`, y `⏎` a la ficha del workspace y `esc` de vuelta. Sin conexiones. Verificación: tests de las pestañas y del salto.
- [x] 2.4 `e` abre el formulario de proyecto en modo edición, con nombre fijo, labels ocultas conservadas y solo lo que cambió. Valida los repositorios con el mapa de los que ya estaban. Exige una label del filtro y al menos una identidad (salvo un proyecto sin identidades que no se tocan). Cada error va a su campo, `identity_in_use` filtrado por visibilidad, y avisos de repositorios desde los datos estructurados. Sin cambios, dice que no había nada que cambiar. Los resultados tardíos usan el filtro del momento (design.md, decisión 5). Verificación: tests de los escenarios de la spec, con un cambio de filtro antes del resultado.
- [x] 2.5 Borrar desde `espacio` solo sin workspaces, contando los ocultos. La confirmación empieza en «cancelar», y la ficha dice por qué no se ofrece. Después, se relee y se muestra el resultado. Verificación: tests de los escenarios de la spec.
- [x] Tests: internal/tui/admin_projects_test.go
- [x] Tests: internal/tui/admin_test.go

## 3. Agentes en administrar

- [x] 3.1 Lista de agentes con nombre y origen, desde `AgentList{NoState}`, más una consulta `AgentList{Target}` por servidor a la vista, en paralelo, con plazo, y `r` para volver a consultar (design.md, decisión 6). Verificación: tests con servidores que responden, uno que no responde, uno oculto, y sin servidores a la vista con un agente del catálogo.
- [x] 3.2 Ficha de un agente con la pestaña `servidores`: versión, no instalado, no responde o consultando, y los servidores ocultos contados. Verificación: tests de la ficha con filtro.
- [x] 3.3 `espacio` sobre un servidor ofrece instalar o actualizar en segundo plano, una sola operación por par, con el estado en la fila. El resultado dice la versión, «ya estaba en la última» o el error, y `t` repite con la terminal. Al terminar, con el filtro del momento: se vuelve a consultar el servidor si sigue a la vista, y uno oculto no se nombra ni ofrece `t`. Verificación: tests de los escenarios de la spec, con un cambio de filtro antes del resultado.
- [x] 3.4 Salir con consultas, instalaciones, actualizaciones o guardados y borrados de proyecto en curso: preguntar, y cancelar corta el contexto. Verificación: tests de salir.
- [x] Tests: internal/tui/admin_agents_test.go
- [x] Tests: internal/tui/quit_test.go
- [x] 3.5 Un clic en `día a día` o `administrar` de la barra de arriba pasa a ese modo, y en `tab`, al otro, donde `tab` cambia de modo (pedido del usuario durante la validación en vivo). Verificación: `TestAdminModeClick` en internal/tui/admin_test.go.

## 4. Verificación y cierre

- [x] 4.1 Build, `gofmt -l`, `go vet ./...`, `go test ./...` y `go test -race ./internal/tui/` en verde.
- [x] 4.2 Validación en vivo con el usuario, un paso a la vez:
  - el panel nuevo;
  - la ficha de un proyecto real;
  - cambiar la identidad permitida de un proyecto de prueba, e intentar quitar una en uso;
  - agregar un repositorio a un proyecto con workspaces y ver el aviso;
  - borrar un proyecto de prueba;
  - ver las versiones de los agentes en esta máquina y en el servidor;
  - actualizar un agente en un servidor;
  - administrar con un filtro.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
