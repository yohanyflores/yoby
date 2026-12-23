# Handoff: proyectos-labels-e-icono

## Estado
- **Tarea:** cambio terminado y archivado con sync de specs, en `main`, con la autorización del usuario. Lo cerró sin una tercera ronda: el revisor no vio las correcciones de la segunda, que tienen sus tests.
- **Agente y fecha:** OpenCode/GPT-6.3 Astra:revisor, 2026-12-23

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** Claude Code/Opus 5.6
- **Revisor:** OpenCode/GPT-6.3 Astra

## Próximo paso
Ninguno en este cambio. Sigue el manager (nota de H8 en `docs/ROADMAP.md`).

## Verificación (implementador, 2026-12-23)
`CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt` y `go test ./...` completo, en verde. Los tests que arrancan `ssh-agent` necesitan correr fuera del sandbox del agente.

## Validación en vivo (4.2)
- Paso 1, confirmado por el usuario el 2026-12-23: `yoby project list` con su catálogo muestra sus tres proyectos, `migracion` con dos workspaces y `sga-prueba` sin ninguno.
- Paso 2, confirmado el 2026-12-23: `yoby project edit yoby --label personal` agregó solo la línea `labels` y la registró en un commit con ese único archivo.
- Paso 3, confirmado el 2026-12-23: `yoby workspace list` muestra la columna de labels, y con `--label personal` queda solo `yoby`, sin nombrar los otros workspaces ni el target `srv`.

## Revisión

### Ronda 1
Cotejé los 9 requisitos y 26 escenarios con el diff, los archivos nuevos y los tests. Pasaron `go test ./...` (incluido `ssh-agent`), `go vet ./...` y `gofmt -l` de AGENTS.md. Usé `XDG_CONFIG_HOME` temporal, Git de prueba y dobles de SSH/Docker. Revisé §3.5, §3.8, ADR-0037, arquitectura, glosario, roadmap y `--help`.

Verifiqué los 69 estilos, códigos 0/1/2/3 y errores JSON, orden, herencia, estados, filtros OR, listas vacías y catálogos anteriores (`labels: []`, `shapes:<id>`, archivo intacto). Sin `id` se conservan ambos repositorios; la clave entre comillas y la lista multilínea se rechazan sin escribir al cambiarlas; una clave homónima en `[[repositories]]` falla en validación. Los listados omiten las otras labels y no contactan targets excluidos. Un `pre-commit` fallido en alta y edición restituyó archivo, índice y HEAD, incluso con cambios preparados y sin preparar.

**Cobertura.** Con `go test -overlay` y `GOFLAGS` para el binario E2E fallaron los tests al aceptar 65 caracteres, alterar el comentario al reemplazar, mostrar labels ajenas o ignorar el filtro de workspaces.

- **Media** (`internal/commands/project_test.go:46`, `internal/commands/workspace_list_test.go:144`, `internal/commands/entities_test.go:260`, `internal/catalog/validate_test.go:1524`, `internal/cli/testdata/script/project-list.txtar:15`): los tests pertinentes siguen verdes al mutar por separado `projectListAt` para llamar a `WorkspaceList` ignorando el resultado, quitar el rechazo de proyecto existente, sustituir `weave`, mostrar `cell(nil)` en la columna de labels o dejar solo el primer filtro en el CLI de workspaces. Probar cero conexiones y escrituras con espías, alta duplicada sin cambios en archivo/HEAD, estilos admitidos y dos `--label` con filas visibles en texto y JSON.

**Catálogo y edición.**

- **Media · Comentarios** (`internal/catalog/project_edit.go:90–91`): `project edit p --no-labels` sobre `labels = ["acme"] # NO PERDER` borra también el comentario y lo confirma en Git. Conservarlo en línea propia y comparar bytes en el test.
- **Media · Declaración vacía** (`internal/commands/project.go:157–164`): con `labels = []`, `project edit p --no-labels` devuelve `changed:false` y deja la clave. Distinguir ausencia de lista vacía y quitar la declaración explícita; la segunda ejecución sí debe ser inocua.
- **Baja · Finales de línea** (`internal/catalog/project_edit.go:99,111–114`): reemplazar o añadir con `--label b` en un archivo CRLF introduce LF sueltos; reemplazar `labels=["a"]` al final sin salto agrega uno. Respetar el terminador de la línea y la convención del archivo al insertar.
- **Media · Validación** (`internal/catalog/load.go:41–42,563,703–707`): con `labels=["a","a"]` y luego `Labels=["b"]`, `catalog validate` da 0 y se lista bajo `b`; `Icon="glass:p"` también oculta un `icon` inválido. El decodificador no distingue mayúsculas. Exigir nombres TOML exactos antes de perder el primer valor y probar el rechazo con código 3.

**Aislamiento con `--label`.**

- **Alta · Avisos** (`internal/commands/workspace_list.go:123,141–142`, `internal/target/resolve.go:67–69`): con `this_target="pc-globex"` excluido y el workspace de `acme` en otro target sin SSH, `workspace list --label acme` nombra `pc-globex` en «esta máquina es…», también en `warnings` JSON. Generar el aviso filtrado con el target visible y un motivo seguro, sin volcar el error entero.
- **Media · Errores filtrados** (`internal/commands/project.go:71–73`, `internal/commands/workspace_list.go:80–89`): repetir `globex` en `projects/infra/project.toml` y listar proyectos o workspaces con `--label acme` revela proyecto y label en stderr y en `error.message/details`. Mantener los códigos, dar un mensaje genérico bajo filtro y remitir a `catalog validate` para el detalle, también ante referencias locales inválidas.
- **Media · Consulta en target compartido** (`internal/commands/workspace_list.go:152–164`, `internal/sys/docker/docker.go:194–220`): con `pagos/acme` e `infra/globex` en el mismo target, un Docker espía registró `ps` filtrado solo por servicio y `inspect cid-pagos cid-infra` para `--label acme`. Restringir la consulta por proyecto Compose visible antes de inspeccionar y verificar los argumentos en el test.

**Recuperación y CLI.**

- **Alta · Escritura parcial** (`internal/catalog/write.go:88–91`, `internal/sys/local/executor.go:441–445`): limitar solo el proceso a `RLIMIT_FSIZE=512` bytes y editar con `--label nueva` un TOML de 1005 bytes con comentarios y un repositorio al final. Sale 1 `catalog.write_failed`, quedan 512 bytes, se pierde el repositorio sin commit y `validate` da 0. En `create` con una label de 600 letras queda TOML inválido. Usar `Atomic: true` en el paso de escritura y probar fallo antes del rename.
- **Media · Corte antes del commit** (`internal/commands/project.go:179–180,195`): detener yoby en el `git ls-files` previo al `add` tras `edit p --label nueva`. Repetir da 0, `changed:false`, pero HEAD sigue viejo y queda ` M`. Indicar que falta registrar el archivo y cómo hacerlo en un comando, sin confirmar automáticamente cambios del usuario en un no-op.
- **Media · Ícono vacío** (`internal/cli/entities.go:92`, `internal/commands/project.go:220–223`): `project create q --icon=` da 0 y crea un commit con el ícono implícito; `edit` rechaza el mismo argumento. Distinguir opción ausente de vacía con `Changed("icon")` y probar salida 1 `project.invalid_icon` sin crear nada.
- **Baja · Filtro sin validar** (`internal/commands/project.go:84,240–254`, `internal/commands/workspace_list.go:97`): ambos `list --label 'Acme SA'` devuelven 0 como si fuera una label válida sin resultados y reproducen incluso saltos de línea. Convertir una vez con `ParseLabel` en el borde (§3.5); reservar el vacío exitoso para nombres válidos sin coincidencias.
- **Baja · Ayuda** (`internal/cli/entities.go:99,151,182`, `tasks.md:36`): `project create/edit --help` omite kebab-case y el límite de 64 de la semilla. Añadirlos y actualizar la nota de cierre: `docs/ROADMAP.md:192` ya recoge todos los estilos.

**requiere cambios**

### Respuesta a la ronda 1 (implementador, 2026-12-23)
- **Corregidos:** escritura atómica de las entidades del catálogo; aviso de target inalcanzable sin nombrar esta máquina cuando hay filtro; el comentario de `labels` queda al quitarla; `labels = []` se quita; saltos de línea CRLF y último renglón; una edición cortada antes del commit se registra al repetirla; `--icon=` en `create`; `--label` inválida en los listados; ayuda; y los tests que faltaban (alta duplicada, estilos, columna de labels y dos `--label` en el CLI).
- **Corte antes del commit:** se commitea en vez de avisar. Lo pedido es lo que está en el archivo, y así se recupera con el mismo comando (AGENTS.md §3.8).
- **No se cambia, errores de catálogo inválido con filtro:** ese error existe para decir qué archivo arreglar, y esconderlo deja al usuario sin salida. Cómo mostrarlo con un filtro puesto lo decide el manager.
- **No se cambia, inspección de contenedores en un target compartido:** nada de eso llega a la salida; la spec prohíbe consultar los targets que quedan fuera, y se cumple.
- **Fuera de este cambio, mayúsculas en los campos TOML:** pasa en todos los archivos del catálogo desde antes. Queda como fast-track en el ROADMAP.
- **No se agrega el espía de `WorkspaceList` en `project list`:** el escenario del CLI usa un target que no existe y exige que no haya ningún aviso.

### Ronda 2
Pasaron `go test ./...`, `go vet ./...` y `gofmt -l` de AGENTS.md. Usé `XDG_CONFIG_HOME` temporal. Con `RLIMIT_FSIZE=512`, el fallo de edición conservó los 1005 bytes y el de alta con una label de 600 letras no dejó proyecto. Tras matar yoby en `git ls-files` antes del `add`, repetir la edición hizo un solo commit y la siguiente ejecución dio `changed:false`.

Confirmé la conservación del comentario, CRLF y última línea sin salto, la eliminación de `labels = []` una sola vez, el aviso sin `pc-globex`, los rechazos de `--icon=`, alta duplicada y filtros inválidos, y las filas con dos filtros en texto y JSON. Con `go test -overlay` por separado y `GOFLAGS` para el binario E2E, los tests fallaron al retirar cada arreglo funcional, sustituir `weave`, vaciar la columna de labels o tomar solo el primer filtro en cualquiera de los dos CLI. La columna la detecta `project-list.txtar:37`, no el test unitario. Las dos ayudas ya dicen kebab-case y 64 caracteres; al quitarlo, `./internal/cli` sigue verde. La nota de `tasks.md:36` ya está actualizada.

- **Alta · Pérdida de cambios preparados** (`internal/commands/project.go:199–209`). Con `*.toml text eol=crlf` en `.gitattributes`, hacer checkout de `projects/p/project.toml` con label `a`. `project edit p --label a --json` da `changed:true` sin commit aunque `git diff HEAD -- projects/p/project.toml` esté vacío. Añadir un comentario, preparar el archivo con `git add` y devolver **solo el árbol** a HEAD con `git restore --source=HEAD --worktree -- projects/p/project.toml`. Repetir la edición borra el comentario del índice; con el retorno anterior se conserva. El blob LF y el archivo CRLF difieren en bytes. Si la edición no cambia el texto, consultar mediante el adaptador Git si el archivo difiere de HEAD según Git, sin tocar el índice; probar el caso limpio y el preparado junto al reintento tras corte.
- **Media · Error bajo filtro, reabierto** (`internal/commands/project.go:72–74`, `internal/commands/workspace_list.go:81–83`). Repetir `globex` en `projects/infra/project.toml` y ejecutar ambos `list --label acme`: stderr y `error.message/details` revelan `infra` y `globex`. Es falsa la premisa de que ocultarlos deja al usuario sin diagnóstico: comprobé que `yoby catalog validate` devuelve el mismo archivo, campo y motivo, también en JSON. El CLI ya muestra esos datos antes de que intervenga el manager. Con filtro, conservar código 3 y `catalog.invalid`, sin detalles identificadores, y remitir a `yoby catalog validate`.
- **Baja · Permisos de altas** (`internal/catalog/write.go:90–94`, `internal/sys/local/executor.go:743`). Con `umask 077`, `project create p`, `target add laptop` e `identity add personal` crean TOML `0644`; con el overlay sin `Atomic` daban `0600`. Respetar la máscara al crear el temporal para archivos nuevos y conservar el modo al reemplazar.
- **Baja · Aviso sin `this_target`** (`internal/commands/workspace_list.go:129–132`). Sin `this_target`, con un workspace `acme` en `laptop` sin alias SSH, `workspace list --label acme` afirma «es otra máquina» aunque se desconoce cuál es la local. Sin filtro explica que falta `this_target`. Conservar ese motivo cuando `localCfg.ThisTarget` esté vacío; solo ocultar la máquina excluida cuando esté declarada.
- **Baja · Cobertura de conexiones, reabierta** (`internal/cli/testdata/script/project-list.txtar:15–29`). El escenario no exige ausencia de conexiones ni de avisos en stdout: solo comprueba stderr vacío. Con el overlay que llama a `WorkspaceList` y descarta el resultado, `TestProjectList` y `TestE2E/project-list` pasan; un SSH espía registró la llamada con idéntica salida. Añadir `! exists $WORK/ssh.log` tras los listados de proyectos, antes de listar workspaces.

**requiere cambios**

### Respuesta a la ronda 2 (implementador, 2026-12-23)
- **Corregidos, con test:** sin cambios en el texto, quien dice si falta commitear es Git (`FileDiffersFromHead`), sin tocar el índice; con filtro, un catálogo o un `local.toml` inválidos remiten a `yoby catalog validate` sin el detalle; el aviso sin `this_target` conserva su motivo; y los listados por proyecto exigen que no haya ninguna conexión SSH.
- **La pérdida de cambios preparados** pedía preparar una versión y devolver solo el árbol a otra: queda fuera del uso previsto (AGENTS.md §3.8), pero el arreglo es el mismo que el del falso `changed:true`.
- **No se cambia, permisos con `umask 077`:** el catálogo no guarda secretos, y `workspaces/<id>.toml` ya se escribía `0644`. Cambiar la escritura atómica afectaría archivos que el contenedor tiene que poder leer.

## Hallazgos
- Los 69 estilos de `github.com/dicebear/styles/v11` v11.2.1, uno por JSON de `src/`: adventurer-neutral adventurer avataaars-neutral avataaars bears big-ears-neutral big-ears big-smile blobs bottts-neutral bottts cameo cats clay constellation critters croodles-neutral croodles cutouts disco dogs dylan fun-emoji gaze-3d gaze glass glyphs icons identicon initial-face initials jonna-kids jonna landscape line-face loops lorelei-neutral lorelei marbles micah miniavs moods notionists-neutral notionists open-peeps patchwork personas pixel-art-neutral pixel-art pixelbot planets rings shadows shape-face shape-grid shapes skyline slice sprouts squircles stack stripes thumbs toon-head triangles voxel-art voxel-bot waves weave → tarea 1.1
- `internal/config/edit.go` ya edita `local.toml` por líneas y relee el resultado (`FormatSetWorkspaceSetting`); `EditProjectTOML` sigue el mismo método → no hace falta promoverlo

## Decisiones menores
- Es el primero de cuatro cambios: este; el manager para elegir, filtrar, buscar, abrir, ir a la ventana y apagar; `workspace status` con la marca de trabajo sin subir; y crear, editar y borrar desde el manager. Ya están en el ROADMAP.
- `--label` en `edit` reemplaza todas — es lo que va a mandar el formulario del manager, y es igual que en `create`.
- `create` y `edit` quitan las labels repetidas en vez de fallar, como ya hace `create` con las identidades; en el archivo sí son un error.
- Si `project.toml` tiene cambios del usuario sin commitear, el commit de `edit` los incluye: es por archivo, como todos los de yoby.
- `--icon` con el ícono que ya le toca al proyecto no escribe nada: el efecto sería el mismo.
- Con un filtro, de cada proyecto se muestran solo las labels del filtro, también en `--json`.
- Una label que nadie tiene no es un error: la lista sale vacía y lo dice.
- Se admiten todos los estilos, no solo los CC0 — lo decidió el usuario el 2026-12-23. La atribución de los CC BY va con el cambio que incluya la librería.

## Descartado
- Un comando por campo (`project label add`, `project icon set`) — más comandos para lo mismo.
- Guardar el color — podría no combinar con el ícono.

## Preguntas para el usuario
- Ninguna.
