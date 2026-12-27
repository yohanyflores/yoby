## Context

Motivación en proposal.md. El cambio cruza `internal/commands` (un comando nuevo y una operación nueva del puerto del target), `internal/cli` e `internal/tui`, que suma su segundo modo. Las reglas del manager siguen en [ADR-0038](../../../docs/adr/0038-manager-de-la-tui.md): la TUI solo llama a la capa de comandos, todo corre sin preguntas, y una passphrase se resuelve cediendo la terminal. El diseño visual de administrar es el del prototipo elegido (`docs/exploraciones/tui/prototipos/elegido/`, `viewAdmin`).

Hoy:
- `Commands` de la TUI ya tiene `TargetList` e `IdentityList`, sin labels: el manager filtra solo.
- `TargetAdd/Edit/Delete` e `IdentityAdd/Edit/Delete` existen en `internal/commands` y fallan sin escribir nada, así que validan solos.
- El puerto del target (`targetPort`) tiene `DockerCheck` y `DockerCheckCompose`, pero no comprueba git.
- La ficha (`ficha.go`) es solo de un workspace, y el formulario (`form.go`) solo arma los de proyecto y workspace.

## Goals / Non-Goals

**Goals:** que administrar quede armado para sumar proyectos y agentes en los cambios siguientes sin rehacerlo: un panel de entidades, una lista y una ficha genéricas por entidad.

**Non-Goals:** reescribir la ficha del workspace. En administrar se reutiliza tal cual.

## Decisions

1. **Administrar es un modo aparte, `modeAdmin`, con su propio estado:** `admin{kind, col, sel por entidad, top, query}`. `tab` alterna entre el día a día y `modeAdmin`, y cada uno conserva lo suyo, también la búsqueda. El modelo recuerda cuál es el modo base, y `home()`, adonde vuelven las ventanas al cerrarse (`?`, `f`, `espacio`, `q`, los formularios), devuelve `modeAdmin` si se estaba administrando. Descartado: meter las entidades en la lista del día a día, que tiene sus grupos (`encendidos`, `últimos`) y sus reglas de orden.

2. **Entidad como interfaz chica.** Cada entidad da sus filas, sus pestañas, sus acciones para `espacio` y su formulario, y el menú de administrar ofrece solo las de la entidad elegida. Apagar todos y actualizar la experiencia de todos siguen en el día a día.
   - **Workspaces** parte de `m.shown()`, no de `m.rows()`, que aplica la búsqueda del día a día. Deja fuera las filas sin registrar (creaciones en curso o fallidas), que son del día a día y que `targetShown` deja ver con un servidor vacío; le aplica la búsqueda propia de administrar y ordena por nombre.
   - **Lo elegido según el modo:** la ficha y las acciones de un workspace toman la fila según el modo activo, con un `selectedEntry()` que mira el modo. Las confirmaciones (apagar, hoy en `keyConfirm` con `e.id == m.selected`) comparan con lo elegido en el modo de origen, no con la selección del día a día. En administrar, la ficha recuerda de dónde se vino para que `esc` vuelva.
   - Proyectos y agentes se suman después implementando lo mismo.

   Descartado: un `switch` por entidad repartido en la vista, las teclas y el menú.

3. **La ficha de servidor e identidad no consulta al abrirse.** Todo lo que muestra está en `TargetList` e `IdentityList`, salvo la prueba de conexión, que corre solo con `r` o al crear un servidor a la vista con alias.
   - El estado de la lista sale de la última prueba (`listo`, `incompleto`, `no responde`) o, sin prueba, de la última consulta de `workspace list` de ese target, que el manager ya guarda.
   - Guardar un cambio de alias, raíz o máquina actual borra la prueba de ese servidor.

4. **`yoby target check`:**
   - **Resultado y error a la vez.** `TargetCheck` devuelve `TargetCheckResult{id, checks[{name, status: ok|failed|skipped, code, message}]}` y, si algo falla, también el error que fija la spec, con las comprobaciones en `details`. En texto, el CLI imprime solo el mensaje del error, así que ese mensaje lleva el resumen de las cuatro comprobaciones, armado por la capa de comandos. La TUI usa el resultado en los dos casos.
   - **Reutiliza lo de `open`:** `connectAnyTarget`, con la copia del binario, el formato de la raíz y `withConnectTimeout(listConnectTimeout)`; `DockerCheck`, con el motor soportado; y `DockerCheckCompose`.
   - **Corte de la conexión:** un error que el puerto remoto marca como corte (`target.ssh_failed`) detiene las comprobaciones que faltan.
   - **Git:** suma una operación al puerto, `GitCheck` (`git --version` en el target), con el código `git.unavailable`. En local va por un ayudante de `internal/sys/local` que envuelve `internal/sys/git`, como el resto del puerto local. En remoto es una operación nueva del servidor del target. Como la copia del binario se identifica por su contenido, host y target siempre hablan la misma versión del protocolo.

   Descartado: probar con un `open` en seco, que exige un workspace.

5. **Los `Host` de `~/.ssh/config` los lee la capa de comandos** con `SSHHosts()`.
   - Lee el archivo y sus `Include` (rutas relativas a `~/.ssh` y comodines de archivo) y se queda con los nombres sin `*`, `?` ni `!`. Si no puede leer, no sugiere nada y no da error.
   - El home es el mismo que usa la configuración SSH generada ([ADR-0011](../../../docs/adr/0011-configuracion-ssh-generada-por-perfil.md)).
   - Con un filtro, la TUI no lo llama: un `Host` puede nombrar un servidor de otro cliente aunque no esté en el catálogo.

   Descartado: `ssh -G`, que resuelve un host dado pero no los lista.

6. **Avisos en `--json` como `notices []string`** en `IdentityEditResult` e `IdentityDeleteResult`, con el mismo texto que hoy arma `Text()`, que pasa a leerlos de ahí. Es un campo nuevo y opcional.

7. **Formularios de servidor e identidad en `form.go`**, con dos `kind` nuevos.
   - **Campos:** el alias es un `fieldText` con sugerencias, una extensión chica del campo de texto. Las llaves son un `fieldList`, como los repositorios del proyecto.
   - **Aceptar:** se llama al comando que escribe (`add` o `edit`), que falla sin escribir nada. Para ubicar el error, `fieldOf` usa `details.field` (`id`, `ssh`, `root`, `git`), que estos comandos agregan con `WithDetails`, y los códigos de llaves (`identity.invalid_key`, `identity.key_not_found`, `identity.keys_exist`) van a `llaves`.
   - **Editar:** el formulario arma los `Set*` del comando solo con lo que cambió. Si no cambió nada, no llama al comando y cierra avisándolo. La raíz se envía tal cual, y vacía falla en su campo con `target.invalid`. Un `this_target` ya declarado se muestra fijo.

8. **Visibilidad propia de administrar.** El manager tiene las listas completas de targets, identidades y proyectos, así que sabe quién usa qué aunque el filtro lo oculte.
   - Administrar calcula lo oculto con la regla de `--label`, sin la excepción de `m.private` para los formularios, que da por visibles los targets sin workspaces y las identidades sin proyectos.
   - Esa visibilidad se aplica a listas, usos, errores (`target.in_use` con `details.workspaces`, `identity.in_use` con `projects` y `workspaces`), avisos y resultados.
   - En `IdentityDeleteResult.Remains`, los targets ocultos se cuentan sin nombrarlos.
   - Un resultado que llega después de cambiar el filtro se presenta con el filtro de ese momento, y si la entidad quedó oculta no se la nombra. El aviso «quedó fuera del filtro» nombra lo guardado solo si el filtro es el mismo con el que se aceptó el formulario.

9. **Borrar sin una revisión remota.** `target delete` e `identity delete` no se conectan a nada, así que la confirmación es un diálogo simple (`dlgConfirm`, que empieza en «cancelar») y corre en segundo plano como el resto, contado en `busy()`. Como algo sin uso nunca está a la vista con un filtro, borrar en la práctica solo se ofrece sin filtro.

## Risks / Trade-offs

- [Tres columnas a 80×24 dejan la ficha angosta] → el panel va sin cantidades y con nombres cortos, como en el prototipo, y los tests de tamaño cubren 80×24 y 120×36.
- [`target check` puede tardar con un servidor apagado] → corre en segundo plano con el plazo de conexión de `workspace list`, y una segunda `r` no lanza otra.
- [La lista de servidores puede mostrar un estado viejo] → dice de dónde viene (prueba o consulta), editar los datos de conexión olvida la prueba, y `r` lo actualiza.
- [`target edit --this-machine` no se puede deshacer desde el formulario] → «esta máquina» solo se ofrece cuando `local.toml` no declara otra. Quitarla sigue en manos del CLI.

## Migration Plan

No hay datos que migrar. `notices` es un campo nuevo del JSON.
