## Context

El cambio cruza el catálogo, los comandos, la terminal del host y la TUI. Las reglas del manager están en el [ADR-0038](../../../docs/adr/0038-manager-de-la-tui.md), el reenvío en el [ADR-0030](../../../docs/adr/0030-reenvio-de-puertos.md), las ventanas en el [ADR-0041](../../../docs/adr/0041-ir-a-la-ventana-y-su-icono.md) y las capas de mise en el [ADR-0014](../../../docs/adr/0014-aplicacion-de-las-capas-de-mise.md) y el [ADR-0019](../../../docs/adr/0019-importacion-mise-al-catalogo.md). No hace falta un ADR nuevo: `forward --window` sigue durando lo que dura la terminal donde corre, como pide el ADR-0030, y la TUI solo llama a la capa de comandos.

## Goals / Non-Goals

**Goals:**
- Que la TUI no tenga lógica propia sobre mise ni sobre el reenvío: todo sale de `project list`, `profile show`, `forward --list`, `forward --window`, `project lock`, `profile lock`, `import-mise`, `project edit-mise` y `profile edit-mise`.

**Non-Goals:**
- Un proceso del manager que sostenga reenvíos, o un registro de los reenvíos activos.

## Decisions

### 1. Dónde corre el reenvío

Lo decide el [ADR-0043](../../../docs/adr/0043-reenvios-en-la-ventana-del-workspace.md): una pestaña de la ventana del workspace con kitty, por su control remoto, y una ventana aparte con ghostty. Lo táctico:

- `internal/terminal` arma los planes: `PlanLaunch` suma el socket (`--listen-on` y `allow_remote_control=socket-only`) cuando hay carpeta de sockets, y `PlanForwardTab` da un paso `KittyTabStep` (binario, socket, título, comando y entorno). `PlanForwardLaunch` queda para ghostty.
- `internal/sys/terminal` ejecuta el paso: `kitty @ --to <socket> focus-tab --match title:^…$` y, si no hay tal pestaña, `kitty @ … launch --type=tab --tab-title … --env YOBY_WORKSPACE=<ws>`. También busca el socket vivo de un workspace y borra los muertos. Los tests usan un kitty falso en un `PATH` aislado (AGENTS.md §4).
- `commands.ForwardWindow` resuelve todo antes de abrir y devuelve `place` (`tab` o `window`). La TUI usa ese resultado.
- `yoby forward --keep` (oculto) corre el reenvío en un bucle: con un error lo escribe, espera cinco segundos cancelables y repite, con los puertos locales de la primera vez que quedó listo. Lo sostiene `commands.ForwardKeep`, con SIGHUP como cancelación, para limpiar los puentes al cerrar la pestaña. Reemplaza a `--hold-on-error`.

Alternativa descartada: una ventana por reenvío (la primera versión de este cambio). Se probó en vivo y llenaba el escritorio.

### 2. Herramientas fijadas, con la misma regla que `open`

«Fijada» y «lockfile completo» se calculan como la comprobación `mise.lock_missing` de `open` (`checkMiseLayers`): `workspace.MissingFromLock` sobre la capa efectiva de `effectiveProjectMise` (manual más importada) y sobre la del perfil. Es una comprobación por nombre: si se pide otra versión con la misma clave, el lockfile figura completo y `open` puede fallar al instalar (spec de capas). Por eso el JSON dice `in_lock` y `complete`, no «al día», y la pestaña lo aclara. Lo que se gana es que, si el manager dice que falta una herramienta, `open` también lo dice. Las versiones solo se muestran para las herramientas importadas, porque de `mise.toml` yoby lee solo las claves.

`ComposeProjectMise` mezcla dos cosas: resolver qué entradas importadas tienen efecto (desplazadas, excluidas en cascada) y sintetizar el TOML fusionado, que puede fallar con `mise.config_invalid` en un catálogo válido. Se separa la resolución en una función pura de `internal/catalog`, que `ComposeProjectMise` sigue usando, y `project list` usa solo esa: las herramientas efectivas son las claves del TOML manual más las importadas con efecto, y `in_lock` se calcula por nombre con la regla de `workspace.MissingFromLock`. Así el listado no falla nunca sobre un catálogo válido. Un test compara el resultado con `checkMiseLayers` en los casos que sí se combinan. La importación aprobada sale aparte de las herramientas efectivas, con sus entradas desplazadas y excluidas (`Displaced`, `Excluded`), para que la TUI ofrezca retirarla aunque no tenga ninguna entrada con efecto.

### 3. Qué consulta la TUI y cuándo

- La pestaña `herramientas` del proyecto usa el `project list --json` que el manager ya carga, sin otra consulta, y se relee después de cada acción.
- La ficha del perfil llama a `ProfileShow` al elegir la entidad, y otra vez después de fijar. Fijar el perfil se ofrece solo si existe `profile/config.toml`, porque `profile lock` falla con `mise.no_config` sin él, aunque haya un lockfile huérfano (solo `project lock` retira huérfanos). `ProfileShow` deduplica los dotfiles por `Target()`: varias ediciones del mismo archivo salen una vez.
- La pestaña `red` sigue el patrón de `inbox`. Si `ForwardList` responde `workspace.not_running`, la pestaña dice «no está en marcha y listo», no «apagado», porque un contenedor `running` con el healthcheck en `starting` también da ese error. Por lo demás: consulta en cada visita, con `r` y `t`. Si el último estado que conoce el manager es `stopped` o `not_created`, no consulta sola (con `unknown` o sin estado, sí), y `r` consulta igual por si ese estado quedó viejo.
- El perfil es una entidad con una lista de una sola fila. Así `⏎`, `J K`, `esc`, `/` y el mouse funcionan como en las demás entidades, sin excepciones en la navegación.

### 4. Importar en el manager

Es una pantalla con la revisión y una casilla por entrada compatible, con las teclas de los formularios (`↑↓`, `espacio` para marcar, `⏎` para aceptar y `esc` para cancelar). Aceptar llama a `ProjectImportMise` **sin** `Yes` y con los nombres marcados en `Tools` y `Tasks`, y muestra esa segunda revisión: las bajas (también las entradas aprobadas antes que se desmarcaron) y las tareas que quedan fuera por sus dependencias. Confirmarla llama con `Yes` y la misma selección. Las casillas incluyen las entradas `Unchanged` del resultado (ya importadas sin cambios), marcadas. Hoy `Unchanged` son cadenas `tipo:nombre`, y un nombre de tarea puede tener `:`: el resultado suma `unchanged_entries`, con `kind` y `name` separados, y la TUI usa ese campo sin interpretar el formato. Se incluyen porque una selección explícita que las omitiera las daría de baja. Con nada marcado, la TUI rechaza en pantalla sin llamar al comando: para `ProjectImportMise`, una selección vacía es la implícita, que importa todo lo compatible. Si están todas marcadas, se pasa la lista completa igual, para que una entrada nueva en el origen entre la revisión y la aplicación no se importe sin haberla visto. Si la segunda revisión trae un conflicto o una tarea marcada cuya dependencia se desmarcó y que `mise.toml` no declara (`Skipped.Selected`, que `--yes` rechaza con `mise.import_incompatible`; la TUI usa ese dato y no resuelve dependencias por su cuenta), no se ofrece confirmar y `esc` vuelve a las casillas. Si la revisión o la aplicación fallan porque la conexión necesita la terminal, `t` repite ese paso con `tea.Exec`, conservando la selección, como en las cuentas. Retirar usa `Clear` primero sin `Yes`, para mostrar lo que sale, y después con `Yes`.

### 5. Operaciones de a una

Hay una sola operación de mise por proyecto a la vez, y una para el perfil, guardadas en el modelo como las de los agentes. Las tres (fijar, importar y retirar) entran en la pregunta de `q`, y cancelar corta el contexto. Fijar escribe el lockfile y hace un commit. Si se corta, el catálogo tiene que quedar como antes o con el commit completo, y eso se verifica con un test del comando.

### 6. Editar la configuración de mise

`commands.ProjectEditMise` y `commands.ProfileEditMise` comparten el núcleo. Comprueban que el archivo no tenga cambios sin commitear (`catalog.uncommitted`, como `project delete`), lo copian a una carpeta temporal fuera del catálogo y lanzan el editor con un adaptador de `internal/sys/local`, porque `os/exec` solo va ahí. El editor es `$VISUAL`, o `$EDITOR`, o `nvim`, y lo interpreta `sh`, como en `yoby view`, así que admite argumentos y comillas (`EDITOR="code --wait"`). Un archivo que es un enlace no se edita, porque guardar escribiría en otro archivo. Cerrar la terminal (SIGHUP) cancela, y lo escrito se revierte.

Al cerrarse, comparan la copia con el original. Si cambió, validan el catálogo con la copia en su lugar, con la misma validación que `catalog validate`, sin tocar el catálogo real. Si es válido, aplican un plan con la escritura y el commit, como `project edit`. El resultado dice `status` (`saved`, `unchanged` o `discarded`) y `tools_changed`, que compara las claves de herramientas declaradas antes y después, la misma lectura de claves que usa `project list`.

Si no es válido, preguntan en la terminal si volver al editor o descartar, con un `Prompter` del borde, como las demás preguntas de la CLI. En la TUI, el manager cede la terminal con `tea.Exec` y llama al caso de uso dentro de ese paso, así que el editor y la pregunta usan la terminal real. Al volver, relee `project list` o `profile show` y muestra el resultado. No entra en la pregunta de `q`: mientras dura, el manager no recibe teclas.

Alternativa descartada: que la TUI lance el editor por su cuenta y después llame a un comando que guarde. Pondría lógica en la TUI y dejaría el archivo editado dentro del catálogo sin validar si algo se corta.

### 7. Puertos: configuración, reenvíos vivos y la ficha

Las decisiones duraderas están en [ADR-0044](../../../docs/adr/0044-puertos-del-workspace.md). Lo táctico:
- **Catálogo:** `ports.toml` se carga junto a `mise.toml` del proyecto; las tablas `[ports.N]` del workspace, en su ficha. `catalog.EffectivePorts(project, ws)` combina campo por campo y dice el origen de cada campo. Escribir en el workspace usa un editor de líneas como el del ícono: reemplaza o agrega la tabla del puerto y deja el resto intacto. `edit-ports` reutiliza la máquina de `edit-mise`, con otra validación (cargar el catálogo de la copia).
- **Registro:** en `internal/sys/local` (`forwards.go`): escribir, borrar, listar con la comprobación del PID (`/proc/<pid>/cmdline` con `forward`) y mandar SIGTERM. `Forward` escribe al quedar listo y borra al terminar; `ForwardKeep` escribe `retrying` antes de esperar. `hangupContext` también corta con SIGTERM.
- **`--open-browser`** (oculta) en `--keep`: el propio reenvío abre el navegador la primera vez que queda listo, porque solo él sabe cuándo. `ForwardWindow` la agrega cuando la ficha reenvía por `on_appear = "open"`.
- **TUI:** la consulta cada 5 s es un `tea.Tick` que solo pide `ForwardList` si la pestaña red está a la vista, el workspace no figura apagado y no hay otra consulta en curso. La primera respuesta de cada visita a la pestaña es la base de «al aparecer». Las entradas de texto (nombre, puerto local) usan la entrada estándar de la TUI.

## Risks / Trade-offs

- [Una ventana de reenvío por cada `⏎`, también repetida] → El segundo `forward` del mismo puerto elige otro puerto local, como en el CLI. Pero dos reenvíos del mismo puerto de un servicio en `localhost` pueden quitarse el puente `socat` y cortar conexiones, una limitación que ya tiene el ADR-0030. No se impide, porque yoby no sabe qué reenvíos están vivos (fuera de alcance).
- [Fijar descarga la imagen de experiencia si falta] → Corre en segundo plano y se puede cancelar con `q`. El error de Docker se muestra tal cual.
- [La revisión de la importación nombra entradas del repositorio] → Son datos del proyecto a la vista, así que se muestran escapados, como los nombres del inbox.
- [Un editor gráfico que vuelve en el acto (`code` sin `--wait`)] → La copia no cambió y el comando dice que no hubo cambios. Se documenta en la ayuda del comando que el editor tiene que esperar a que se cierre el archivo.
