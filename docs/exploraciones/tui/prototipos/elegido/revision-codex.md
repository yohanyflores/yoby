# Revisión de Codex: manager de yoby

**Hay dos bloqueos para el día a día:** al terminar una apertura, el menú puede cambiar la acción elegida por «limpiar su inbox»; al volver de administrar, una búsqueda puede abrir otro workspace.

Probé `go run .` en una instancia aislada de kitty, fuera de zellij, con `kitten @ send-key` y `get-text`. También ejecuté los dos `dump` pedidos a 120×30 y 80×24. `go test .` pasó. Cada recorrido empieza de cero; `+texto` significa escribir el texto. Las esperas son importantes: `dump` no ejecuta los temporizadores. Los efectos son simulados; contrasté los contratos con `internal/commands` y las specs vigentes.

## Hallazgos

### 1. Alta · El menú cambia una actualización por un borrado

**Teclas:** `j enter space`, enseguida `down` seis veces. Queda marcada «actualizar la experiencia de todos (1)». Sin tocar nada, al terminar de abrir `api-pagos` queda marcada «limpiar su inbox». `enter` vacía el inbox. Desaparecen `captura.png` (2 h) y `query.sql` (ayer).

**Propuesta:** conservar la acción y su destinatario por ID, no la posición de la fila. Si cambia el alcance, volver a mostrarlo antes de ejecutar. «Limpiar» debe presentar los candidatos y el tamaño total: por defecto [InboxClean](../../../../../openspec/specs/interaccion/spec.md#L212) solo limpia archivos de más de siete días. En este ejemplo son **cero**. Distinguir «todos» y mostrar borrados, omitidos y fallidos.

### 2. Alta · La fila visible y el workspace que recibe `enter` pueden diferir

- `tab left j tab / +api enter`: la lista solo muestra `api-pagos`, la vista previa sigue en `yoby-main` y `enter` lleva a la ventana de `yoby-main`. La búsqueda sigue ajustando la selección de proyectos ([`settled`](modelo.go#L166)).
- `j p enter j enter`, esperar a que abra `pagos-local`, `esc enter`: vuelve a la segunda fila, ahora `api-pagos`, y abre el remoto. El último uso reordenó la lista.

**Propuesta:** en el día a día, resolver siempre selección, vista previa y acción contra los mismos workspaces visibles. Guardar en el historial el ID del enlace elegido. Si desaparece, exigir otra elección. Probar ambos recorridos dejando terminar la apertura antes de volver.

### 3. Alta · El borrado omite parte de lo que se pierde

**Teclas:** `j space +inbox enter` muestra dos archivos. `esc space d enter` enumera cambios, commits y stash, pero omite los dos archivos que también desaparecerán.

**Propuesta:** al entrar en «borrar», pedir [WorkspaceDelete](../../../../../internal/commands/workspace_delete.go#L21) con `JSON: true` y sin `Yes`. Mostrar su revisión completa: incluye inbox, sandbox, servicios, ignorados y todos los checkouts. Un repositorio no revisado cuenta como riesgo. Si `AtRisk` es cierto, exigir el nombre exacto; solo entonces usar `--yes --discard-work <nombre>`. Si aparece `workspace.unsaved_work` tras confirmar en limpio, mostrar la revisión nueva y que quedó apagado. La ausencia de `!` en la lista no garantiza que sea seguro borrar.

### 4. Alta · Se puede anunciar una cuenta que el agente no está usando

**Teclas:** `c enter` anuncia que Codex usa `personal-team`; un Codex ya abierto sigue con la anterior. `j c s +prueba ctrl+s c` deja `acme-pro` y `prueba` como cuentas distintas; guardar la misma sesión con otro nombre la renombra. `j c s up right down +otro ctrl+s` incluso anuncia éxito «en ningún workspace todavía».

**Propuesta:** fijar el workspace desde `c`; desde Agentes, elegir uno existente del par servidor/identidad. Puede estar apagado. Ampliar [AgentAccountList](../../../../../internal/commands/agent_account.go#L112) con los demás afectados visibles y el número fuera del filtro: `AlsoAffected` llega **después** de cambiar. Avisar antes, sin confirmar. Mostrar sesión sin guardar, incompleta o cuenta dañada y conservar el `Notice` de `use` (para Codex, salir y `codex resume <ID>`).

[`use --new`](../../../../../internal/commands/agent_account.go#L434) puede dejar a todo el perfil de ese servidor sin sesión. En modo JSON vuelve sin esperar: indicar cómo iniciar sesión y ejecutar `save`, o recuperar la anterior con `use`. Refrescar tras éxito, error o corte. `j c n esc` debería volver a las cuentas, no saltar a la lista.

### 5. Alta · Los formularios y los avisos tardíos saltan el filtro

**Teclas:**

- `f j enter space +infra` no encuentra nada, pero `f j enter space +nuevo space +serv enter tab right right` ofrece `vps-1` bajo `acme`.
- `space +infra enter r f j enter` antes de que responda: bajo `acme` aparece «vps-1 sigue sin responder».
- `j c n +acme2 ctrl+s f j j enter`, esperar tres segundos: bajo `globex` aparece «claude usa acme2 en 2 fuera del filtro». Se ocultaron los workspaces, pero quedó el nombre de la cuenta.

**Propuesta:** aplicar el mismo alcance a opciones, resultados y errores. Asociar cada consulta con su filtro y descartar respuestas viejas; para operaciones ya iniciadas, refrescar el resultado bajo el filtro vigente. Probar con respuestas diferidas: [el test actual](elegido_test.go#L91) completa las operaciones entre teclas y no recorre los alias SSH.

### 6. Alta · «Todos» no informa qué quedó pendiente

**Teclas:** `space +encendidos enter enter` anuncia tres apagados. `space +todos enter enter` anuncia dos actualizados. `infra-prod` muestra `↑`, pero `vps-1` no responde y queda fuera del balance. El prototipo solo simula éxito; tampoco permite saber qué hacer si falla el segundo.

**Propuesta:** confirmar una lista fija por servidor y señalar los que no se pudieron consultar. En `internal/commands`, ejecutar `WorkspaceStop` por ID y `ExperienceUpgrade` por target con **nombres explícitos**: sin nombres abarca el target entero, incluso lo filtrado. Nunca enviar un grupo vacío.

Si un apagado falla, seguir con los demás. En [experiencia](../../../../../internal/commands/experience_apply.go#L38), `workspace.busy` al tomar los candados o un choque de perfil bloquea el lote de ese target; un fallo individual puede dejar éxitos parciales. Un corte SSH detiene ese target. Conservar el detalle incluso con error, continuar en los demás servidores y distinguir éxitos, fallos, pendientes y estado incierto. Volver a consultar antes de reintentar solo lo pendiente.

### 7. Media · La revisión de experiencia muestra cambios en el sentido equivocado

**Teclas:** `j u enter space +volver enter` anuncia `v6 → v5` pero mantiene `micro 2.0.14 → 2.0.15`. Al aplicar, `space +volver` ya no ofrece el intercambio inverso. Con `j n ctrl+s`, esperar a que termine y pulsar `u`: ofrece pasar de una versión vacía a v6.

**Propuesta:** usar la [revisión sin `Yes`](../../../../../openspec/specs/experiencia/spec.md#L269) de cada operación y workspace: origen, destino, diferencias, choques y contenedor que se eliminará, incluso detenido. El target guarda actual y anterior; rollback las intercambia y repetirlo deshace el cambio. Un workspace nuevo sin contenedor ni registro está al día. Para `↑` hace falta una consulta ligera: la revisión completa puede descargar imágenes y crear contenedores temporales.

### 8. Media · «→ aquí» sobrevive al apagado

**Teclas:** `j space x enter enter space +puertos enter` muestra `5173 vite → aquí` con `api-pagos` apagado. `j enter` en esa ficha anuncia que `localhost:9229` llega al contenedor.

**Propuesta:** [ForwardList](../../../../../internal/commands/forward.go#L102) solo da puerto, alcance y accesibilidad; no conoce el proceso ni los reenvíos activos. Ejecutar `Forward` con un contexto cancelable por reenvío propio. Mostrar el puerto local real de `onReady` (puede cambiar) y los cortes y reconexiones de `onEvent`. Al apagar, distinguir «reconectando» de «listo». Al soltar o salir del manager, cancelar y esperar el cierre. Para sobrevivir al manager se necesita otro proceso que lo sostenga.

## Qué existe hoy y qué entregaría primero

La tabla del README acierta en los comandos básicos, pero «existe» no cubre toda la pantalla. Este sería el orden de entrega:

1. **Solo día a día.** Corregir selección, menú y filtro. Con [ProjectList](../../../../../internal/commands/project.go#L71) se pueden pintar de inmediato los nombres, proyecto, repositorios declarados e ícono (`estilo:semilla`). Consultar [WorkspaceList](../../../../../internal/commands/workspace_list.go#L74) en segundo plano con las mismas labels: consulta en paralelo, pero espera a todos; los 10 s son para conectar, no un límite total. Distinguir `running`, `stopped`, `not_created`, `foreign` y `unknown`. Incluir `/`, `f`, `→`, `espacio`, `enter` con `Open`, apagar uno con confirmación y reconsultar. Mostrar carga, vacío, error y reintento. Todo en proceso, con resultados de comandos.

   **Antes de llamar «últimos» al segundo grupo**, registrar en comandos la última apertura correcta por host y catálogo, también desde CLI, y exponerla en la lista. Sin ese dato puede salir ya como «otros», por ID, sin comandos nuevos. `Open` lanza una [ventana independiente](../../../../../openspec/specs/terminal/spec.md#L39); contar y enfocar ventanas locales requiere consulta y acción nuevas. Hasta entonces decir «abrir ventana». Reservar `!` y ramas para una consulta Git bajo demanda: la revisión de borrado toma candado y puede levantar un contenedor.
2. **Crear y completar la ficha.** Primero `target list` para elegir también servidores sin workspaces. `WorkspaceCreate` devuelve ramas reales al final, sin canal de progreso; `Open` sí emite texto. Para pasos hacen falta eventos estructurados. Tras un corte remoto, comprobar si [ya quedó registrado](../../../../../openspec/specs/workspaces/spec.md#L544) antes de reintentar. Añadir `workspace settings` con origen y `inherit`, cuentas, inbox y borrado revisado.
3. **Experiencia y lotes**, después puertos, con los contratos anteriores.
4. **Administrar.** `project list/create/edit` admiten múltiples labels. `f j enter p e` ofrece un solo campo. Enviar solo la label visible a `project edit` eliminaría las demás: `--label` reemplaza el conjunto completo. Preservar las ocultas desde comandos. Faltan edición de repositorios e identidades y borrado del proyecto. Existen `target add` e `identity add` (llaves, sin nombre ni correo Git); faltan sus listas, edición, borrado, enumerar alias SSH y probar la conexión. `agent list/install/upgrade` operan por target e incluyen agentes propios en la lista; listar cuentas requiere workspace.
5. **Herramientas y perfil.** Existen `project lock`, `profile lock` y `catalog validate`. Faltan consultas de herramientas y estado del lock, dotfiles y persistencia. `space +fact enter space +import enter` anuncia éxito sin workspace: [`project import-mise`](../../../../../openspec/specs/capas/spec.md#L259) necesita elegir `--from`, revisar altas, cambios, bajas y conflictos, y luego aplicar.

## Lo que se perdió

- **Prueba 4:** separar «contenedor» de «ventanas aquí». Un remoto puede estar encendido sin que este host tenga una ventana.
- **Prueba 5:** probar el filtro sobre la lista y recuperar la selección inicial con `esc`. Permite comprobar el alcance antes de operar sobre varios.

## Veredicto

**Requiere cambios antes.** Para proponer la primera entrega bastan los arreglos de selección, menú y filtro y definir qué significa «últimos». Los demás hallazgos pueden resolverse al incorporar cada acción.
