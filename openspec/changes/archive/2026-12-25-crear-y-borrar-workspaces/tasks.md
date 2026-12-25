## 1. Lo que el manager toma de los comandos

- [x] 1.1 Exponer en `internal/commands` la lista de estilos del ícono que admite `catalog` (design.md, decisión 7), sin duplicarla. Probar que coincide con lo que acepta `ParseIcon` y que el estilo por defecto está.
- [x] Tests: internal/commands/icon_test.go
- [x] 1.2 `ProjectCreateOptions.Check` y una función exportada que valida la lista de repositorios, la misma que usa `ProjectCreate` (decisión 10): con `Check`, las mismas validaciones y códigos de error, sin escribir ni commitear. Probar nombre en uso, identidad que no existe, URL no válida, nombre de repositorio repetido, label e ícono no válidos, y que el catálogo no cambió.
- [x] Tests: internal/commands/entities_test.go
- [x] 1.3 `WorkspaceCreateOptions.Check` (decisión 10): las validaciones previas del comando (nombre, en uso, rama, proyecto, target, identidad permitida), sin conectarse al target ni escribir. Probar cada código y que no se lanzó ningún proceso del target.
- [x] Tests: internal/commands/workspace_test.go
- [x] 1.4 `tui.Commands` suma `ProjectCreate`, `WorkspaceCreate`, `WorkspaceDelete`, `TargetList`, `IdentityList`, `IconStyles` y la validación de repositorios, con sus fakes en el harness. Ningún otro paquete interno se llama desde la TUI.
- [x] Tests: internal/tui/harness_test.go

## 2. Formularios y proyecto nuevo

- [x] 2.1 Formulario genérico en `internal/tui/form.go` y `form_view.go` (decisión 5): campos de texto, opción, varias opciones y lista, y una fila final «crear»; `tab`/`↓` y `shift+tab`/`↑` recorren y saltan los fijos; `←→` cambian una opción; `espacio` marca una de varias; `⏎` agrega en labels y repositorios si hay texto, si no avanza, y en «crear» acepta; `esc` cierra sin crear; validación con `Check` y error en el campo de su código, que queda elegido; barra con las teclas del campo; clic en un campo lo elige; desplazamiento a 80×24 para mostrar el campo elegido.
- [x] 2.2 Opciones de los formularios (decisión 4): `ProjectList`, `TargetList` e `IdentityList` sin filtro, en segundo plano; con filtro, targets con un workspace a la vista o ninguno (también el de esta máquina) e identidades de un proyecto a la vista o de ninguno; un nombre en uso por algo oculto o por una fila que se crea se rechaza con «ese nombre no se puede usar». Errores por `m.private` con el filtro vigente (decisión 8).
- [x] Tests: internal/tui/form_test.go
- [x] 2.3 Formulario de proyecto: «nuevo proyecto» en `espacio`, también sin workspaces; nombre, labels (las del catálogo a la vista, o nuevas con `⏎`; con filtro empieza con las del filtro y exige al menos una), identidades (al menos una; sin ninguna que ofrecer, «no hay identidades que ofrecer» con `yoby identity add`, y no acepta), repositorios e ícono. Acepta con `ProjectCreate` y dice que se creó; un error del comando queda en el formulario.
- [x] 2.4 Repositorios (decisión 6): agregar con la URL y `⏎`, validada al agregar sin cambiar la lista si falla; quitar el último con `backspace` en vacío; `ctrl+f` abre el selector y agrega `Path` absoluto, sin `~`; una ruta escrita a mano no se cambia por la carpeta de arriba; el aviso de que un servidor remoto clona desde esa misma ruta. La carpeta de descargas de `ajustes` sigue igual.
- [x] 2.5 Ícono (decisión 7): estilo con `←→` entre `IconStyles`, semilla = nombre, vista previa con `Commands.Icon` al día y sin bloquear; `SetIcon` solo si el estilo no es el de por defecto.
- [x] Tests: internal/tui/form_project_test.go
- [x] Tests: internal/tui/picker_test.go
- [x] Tests: internal/commands/host_folder_test.go

## 3. Workspace nuevo y su creación

- [x] 3.1 Formulario de workspace: `n` en la lista y «nuevo workspace» en `espacio`; proyecto con «nuevo proyecto…» al final (solo `⏎` la abre, la barra lo dice, no se acepta con ella puesta, y vuelve con el proyecto nuevo sin perder lo demás); target, identidad (un proyecto que no permite ninguna lo dice y no acepta), rama opcional y nombre, con los valores sugeridos de la spec; sin proyectos, empieza por el de proyecto; sin targets que ofrecer, nombra `yoby target add` y no acepta.
- [x] 3.2 Crear (decisiones 2 y 3): quita la búsqueda; fila nueva elegida diciendo que se crea, con el tiempo que lleva y sin otras acciones; `WorkspaceCreate` en segundo plano con `WithoutPrompts`; `identity.passphrase_required` lo repite con la terminal cedida y `t` repite con la terminal un `target.ssh_failed`, los dos solo si sigue a la vista; al terminar, `startOpen` sobre la misma fila si sigue a la vista y no se está saliendo. Una recarga no quita la fila mientras crea o tiene un fallo de creación.
- [x] 3.3 Creación fallida: el manager relee el catálogo; si no quedó registrada, error completo en la vista previa, `⏎` vuelve al formulario con los mismos datos, «quitar de la lista» en `espacio`, y ninguna otra acción (`o`, ficha, `c`, apagar, borrar); si quedó registrada, la fila es la del catálogo con el error y cómo completarlo. Una fila sin registrar, en curso o fallida, se ve solo si su proyecto y su target se pueden mostrar con el filtro (design.md, decisión 3); oculta, no se nombra, no hace consultar su target ni ceder la terminal, y no ofrece `⏎`, `t` ni quitar. Probar los dos lados del registro, el cambio de filtro mientras se crea (proyecto oculto, y proyecto a la vista con un target que solo tiene workspaces de otro cliente) y después del fallo, la creación que termina mientras se sale esperando, y dos creaciones con el mismo nombre.
- [x] Tests: internal/tui/create_test.go

## 4. Borrar

- [x] 4.1 «borrar» (`d`) en `espacio`, salvo con una acción en curso sobre el workspace (decisión 11): la ventana se abre diciendo que revisa; `WorkspaceDelete` con `JSON: true`, sin `Yes`, en segundo plano y con `WithoutPrompts` (decisión 1); `esc` cancela la revisión; después, contenedor, repositorios, lanes, entradas ignoradas, carpetas con contenido, restos de un borrado cortado, y rama y cantidad de commits sin subir, desplazable a 80×24; un fallo de la revisión dice por qué sin borrar; si el workspace deja de verse, se cierra sin nombrarlo.
- [x] 4.2 Confirmar: sin riesgo, «cancelar» y «borrar» con «cancelar» elegida, `←→`/`hl` y `⏎`; con riesgo, el aviso de que el nombre descarta todo, y solo el nombre exacto y `⏎`; `esc` cancela. Al confirmar, `WorkspaceDelete` con `JSON: true`, `Yes`, y `Discard` y `DiscardWork` si hubo riesgo; la fila dice que se borra; al terminar sale de la lista, queda elegido otro a la vista y una consulta anterior no la devuelve (decisión 3); `workspace.unsaved_work` con el estado del contenedor, `workspace.busy` u otro error quedan en la vista previa con la fila en la lista. Probar el trabajo que aparece antes y después de apagar, y un `⏎` distraído.
- [x] Tests: internal/tui/delete_test.go

## 5. Pantallas, ayuda, salir y mouse

- [x] 5.1 Sin proyectos, la pantalla ofrece `n` para crear el primero; con proyectos y sin workspaces, `n` para el primer workspace con el proyecto puesto; en los dos, `espacio` ofrece «nuevo proyecto», y con un filtro puesto `f` sigue disponible (también al borrar el último workspace a la vista). Catálogo que falta o no es válido, como hoy.
- [x] Tests: internal/tui/view_test.go
- [x] 5.2 La ayuda suma `n` y las teclas de los formularios, sin nombrar nada del catálogo.
- [x] Tests: internal/tui/help_test.go
- [x] 5.3 `busy()` y la pregunta de `q` cuentan creaciones y borrados (decisión 9): «cancelar» corta y espera el resultado sin abrir ni ceder la terminal; `esc` sigue. Probar salir con una creación y con un borrado en curso.
- [x] Tests: internal/tui/create_test.go
- [x] Tests: internal/tui/delete_test.go
- [x] 5.4 Mouse: «borrar» desde el menú con un clic abre la revisión y no borra hasta confirmar con el teclado; clic en un campo del formulario lo elige.
- [x] Tests: internal/tui/mouse_test.go

## 6. Verificación

- [x] 6.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate crear-y-borrar-workspaces --strict`. Anotar los resultados en el handoff.
- [x] 6.2 Mirar los formularios y la revisión del borrado a 120×30 y a 80×24, con `screen()` del harness o en una terminal real, antes de pedir la validación en vivo.
- [x] 6.3 Validación en vivo con el usuario, un paso a la vez: crear un proyecto con una carpeta local y otro con una URL, cambiando el ícono; crear un workspace en local y otro en un servidor remoto, con una llave con passphrase; una creación que falla y reintentarla; borrar uno sin riesgo y uno con trabajo sin subir; los formularios con un filtro puesto; el catálogo vacío; el manager dentro de zellij (`ctrl+f`). Anotar en el handoff solo lo confirmado. *(Hecha el 2026-12-25, salvo la llave con passphrase: el usuario no usa passphrase y decidió que no es urgente; la cubren los tests.)*

## 7. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
