# Handoff: agente-ssh-fuera-del-perfil

## Estado
- **Tarea:** 0.1 cerrada. Codex aprobó la planificación en la ronda 2, y el planificador corrigió sus tres hallazgos bajos (ver «Respuesta del planificador · ronda 2»). `openspec validate --strict` en verde. Lista para implementar.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-17
- **Rama:** `main`. El agente no commitea: el usuario revisa el diff.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** pendiente de asignar
- **Revisor:** Codex (planificación, 0.1: aprobada en la ronda 2)

## Próximo paso
El usuario asigna el implementador, que empieza por la 1.1 según el skill handoff.

## Hallazgos
- Docker sigue un enlace simbólico en la fuente de un montaje. Se comprobó el 2026-12-17 con `docker run -v <montado>/agent:/x`, donde `agent` era un enlace relativo a otra carpeta: el contenedor leyó un archivo del destino y creó uno nuevo. No se probó con Compose ni con un workspace real (lo hace la 2.1). → ADR-0022 (Contexto)
- Un socket Unix se puede usar desde un montaje de solo lectura. Se comprobó el 2026-12-17 con un `ssh-agent` del host y la carpeta montada con `:ro`: `ssh-add -l` respondió, y `touch` y `ln -sf` fallaron con «Read-only file system», también como root. → ADR-0022 (Opciones)
- Con `/run/yoby/agent` montado con escritura, el contenedor puede cambiar `agent.sock` entre `SymlinkStep` y `AgentAddKeyStep`, y `ssh-add` mandaría las llaves a un agente suyo. Sale del análisis y no se probó. → ADR-0022 (Contexto)
- El contenedor no alcanza `.yoby/`, `workspaces/<ws>/` ni `user/`: no están montados, y las carpetas del workspace son puntos de montaje cuya madre no se monta. Por eso queda fuera lo demás del hito de escrituras ancladas. → ADR-0022 (Alcance); ROADMAP en la 3.1

- `docker compose up --force-recreate` no arranca el contenedor viejo detenido: se comprobó el 2026-12-17 con un proyecto de prueba, y `docker events` del contenedor viejo no tuvo ningún `start`. → ADR-0022 (Contenedores con montajes anidados)

## Decisiones menores
- Mover la carpeta y montarla en solo lectura son dos defensas distintas: la primera impide reemplazar la carpeta y la segunda, lo que tiene adentro. Hacen falta las dos.
- La carpeta vieja `user/identities/<perfil>/agent/` no se borra, porque borrarla por ruta sería la escritura que se evita. Por eso `agent` sigue reservado como identificador de agente, con otro motivo.
- Trabajo en `main`, por decisión del usuario del 2026-12-17.

## Descartado
- Anclar las escrituras del agente sin moverlo: Docker sigue el enlace al montar.
- Anclar `.yoby/`, `experience upgrade`/`rollback` y la preparación de `open`, como preveía el roadmap: el contenedor no llega ahí, así que no le da ningún poder.

## Preguntas para el usuario
(ninguna)

## Revisión 0.1 · ronda 1 (Codex)

**Estado (2026-12-17):** pasaron `go test ./...` y `mise exec -- openspec validate agente-ssh-fuera-del-perfil --strict`. Los tres `MODIFIED` conservan los bloques y escenarios vigentes salvo los cambios declarados. Rutas Go relativas a `internal/`; deltas relativas al cambio.

**Comprobaciones sin objeción:**

- **Montajes.** Solo el agente está anidado (`workspace/compose.go:146-149,168-184`). Separados perfil y agente, quedan fuera la raíz, `user/`, `user/ssh-agents/`, `workspaces/<ws>/` y `.yoby/`: el contenedor no controla los padres. El relevo monta `repositories/` y `lanes/` como hermanas y el ejecutable resuelto en solo lectura (`sys/local/relay.go:209-237`, `sys/docker/relay.go:270-292`).
- **Planes.** Ninguna otra escritura por ruta bajo montajes escribibles: creación de los puntos (`workspace/create.go:139-187`, `workspace/open.go:179-208`), clon privado y publicación sin reemplazo (`workspace/clones.go:117-133`, `sys/local/clones.go:257`), `.yoby/` y mise anclado (`workspace/compose.go:392-429`, `workspace/mise_import.go:155-183`), lanes ancladas y Git por relevo (`workspace/lane.go:332-346,408-424`, `commands/lane.go:988,1175`). El socket y su enlace derivan de `AgentDir`; `agent_add_key` usa el enlace, sin escribir archivos (`identity/identity.go:115-149`, `sys/sshagent/sshagent.go:100-110`). Correcto conservar la carpeta vieja y reservar `agent`.

**Hallazgos:**

- **R1-A1 · Alto — migración.** `design.md:40`, `commands/open.go:447-452,489-503`, `commands/lane.go:1066-1104`, `sys/docker/compose.go:55-58`. El hash cambia y `open` avisa, pero `--no-recreate` arranca el detenido con sus montajes anteriores. **En el modelo:** al remontar la fuente reemplazable desde el perfil, Docker puede conceder escritura fuera del workspace. Ni el ensayo `docker run -v` ni 2.1 prueban ese rearranque. **Corrección:** en `open` y `lane open`, detectar el montaje heredado antes de arrancar y exigir `open --recreate` sin tocar la ruta vieja. Probar la transición y reflejar la excepción en ADR-0022:38 y `openspec/specs/workspaces/spec.md:202-207,220-225`. Reutilizar uno en marcha no remonta la fuente.

- **R1-M1 · Medio — clasificación.** `design.md:21-26`, `plan/plan.go:11-78`, `sys/local/docker.go:200`, `sys/local/executor.go:533-542`. `agent_version` escribe y deshace `Output`. **Fuera del modelo hoy:** `user/agents/` es de solo lectura (`agent/plans.go:72-77`). **Corrección del control:** incluir `Output`; contrastar las tres listas explícitas y disjuntas con las constantes `StepKind` declaradas (AST): los fixtures no detectan tipos nuevos no emitidos. Recorrer `Steps` y `AlwaysSteps`, `SymlinkStep.Link` y ambos campos de `AgentStopStep`.

- **R1-M2 · Medio — falsos negativos.** `design.md:18-23`, `sys/local/anchored.go:63-69`, `sys/local/clones.go:72-77`, `sys/local/target_catalog.go:14-22`. Solo `Rel` se recorre sin seguir enlaces; `Root` se abre por ruta. Git con `Dir` igual al montaje escribe **dentro**. **En el modelo como regresión:** podría redirigir escrituras fuera del montaje. **Corrección:** comprobar también `Root`, distinguir Git de crear el punto y comparar planes del mismo workspace y perfil desescapando `$$` en las fuentes (`workspace/compose.go:115-117,136`).

- **R1-M3 · Medio — agente publicado.** `specs/workspaces/spec.md:24-29`, `design.md:30-36`, `cli/testdata/integration-open/open.txtar:16,31,63-64`. **Fuera del modelo:** cobertura funcional. El script solo comprueba la variable; sin clones no se inicia agente y el temporal se detiene antes de Compose (`workspace/open.go:238-240,291-299`). **Corrección:** repetir el ensayo `:ro` en 2.1 con agente de prueba publicado en la ruta nueva, verificar su identidad desde el contenedor con `ssh-add -l` y limpiarlo.

- **R1-B1 · Bajo — inventario y trazabilidad.** `tasks.md:10-19,26-27`, `commands/catalog_test.go:916-931`. **Fuera del modelo:** el `grep` de `identities` omite la aserción que deriva `agent` del basename; tras renombrar obtendría `cliente`. **Corrección:** probar la reserva histórica literal (`agent/layout.go:41-45`, `agent/builtin.go:15`), aclarar el motivo en `openspec/specs/catalogo/spec.md:404` y actualizar `docs/ARCHITECTURE.md:53`. Incluir en 1.1 los consumidores `commands/{workspace.go:163,open.go:281,lane.go:797}`, `workspace/{create.go:114,compose.go:320,420}` y los `Tests:` omitidos: `commands/{catalog_test.go:928,workspace_test.go:138,477,open_test.go:440}`, `cli/{signal_test.go:104-105,open_integration_test.go:702}`, `plan/plan_test.go:14-37`, `sys/local/executor_test.go:183`. Los tres *goldens* `workspace/testdata/compose_*.golden.json:59` cambian junto al hash. `checkmounts` exige hoy escritura; la ruta interna del testscript se conserva.

- **R1-B2 · Bajo — destino ambiguo.** `specs/identidades/spec.md:11-13`, `specs/workspaces/spec.md:34-36`, `design.md:36`. **Fuera del modelo:** «otra carpeta» podría recibir escrituras legítimas; «sin archivos nuevos» no descarta borrados. **Corrección:** usar una carpeta testigo ajena a la operación y verificar nombres, contenido y enlace intactos.

**Próximo paso:** el planificador corrige y solicita nueva revisión de 0.1 antes de implementar.

**CAMBIOS PEDIDOS**

## Respuesta del planificador · ronda 1

- **R1-A1 · aceptado.** Función pura que detecta montajes anidados (diseño, «Detectar montajes anidados»). `open` y `lane open` rechazan el contenedor existente con `workspace.unsafe_mounts`, **en marcha o detenido**, antes de aplicar pasos. También el que está en marcha, porque puede terminar por su cuenta entre la observación y `compose up`. `--recreate` lo reemplaza sin arrancarlo (comprobado). Delta de `workspaces`: «Contenedor con montajes anidados» (ADDED), y «Contenedor existente» y «Aviso de contenedor desactualizado» (MODIFIED) remiten a él. ADR-0022 y propuesta actualizados. Tareas 1.3 y 2.1 (contenedor de la versión anterior con Docker real).
- **R1-M1 · aceptado.** `AgentVersionStep.Output`, `SymlinkStep.Link` y los dos campos de `AgentStopStep`. Se recorren `Steps` y `AlwaysSteps`. La clasificación se contrasta con las constantes leídas con `go/parser`, en listas disjuntas (diseño, punto 5).
- **R1-M2 · aceptado.** Se comprueba `Root` de los pasos anclados. La igualdad con la fuente solo se permite en `MkdirStep`, y un `Dir` de Git igual a la fuente falla. Se compara el mismo workspace y perfil y se deshace `$$`, con un fixture con `$` en la raíz.
- **R1-M3 · aceptado.** La 2.1 publica un agente de prueba con una llave conocida en la ruta nueva, comprueba su huella con `ssh-add -l` desde el contenedor y lo limpia. Ajustado el escenario de «Agente del perfil en solo lectura».
- **R1-B1 · aceptado.** La 1.1 nombra los consumidores, los *goldens*, `checkmounts` y las líneas `Tests:` que faltaban. El test de la reserva comprueba el literal `agent`. Delta de `catalogo` con el motivo histórico. La 3.1 incluye la fila «Agentes SSH por perfil» de `docs/ARCHITECTURE.md`.
- **R1-B2 · aceptado.** Carpeta testigo ajena a yoby, con nombres, contenido y enlace verificados, en las deltas de `identidades` y `workspaces` y en la 2.1.

## Revisión 0.1 · ronda 2 (Codex)

**Estado de la ronda 1** (rutas de artefactos relativas al cambio y de Go a `internal/`):

- **R1-A1 · cerrado en la planificación.** `design.md:15-18,44,48`, `specs/workspaces/spec.md:22-30,69-78`, `tasks.md:30-38`, ADR-0022:28. Ambas aperturas rechazan el contenedor propio con fuentes anidadas, detenido o en marcha, antes de aplicar planes. Solo `open --recreate` permite sustituirlo. Así se evita remontar una fuente que el contenedor pudo redirigir fuera del perfil.
- **R1-M1 · cerrado.** `design.md:24,27-33`, `tasks.md:27-29`. Incluye `Output`, `Link`, ambas rutas de parada y `AlwaysSteps`. Cruza las tres listas disjuntas con las constantes declaradas, incluso las que no emiten los casos de prueba.
- **R1-M2 · cerrado.** `design.md:24-25,28-32`. Mismo workspace y perfil, raíz con `$` y reversión de `$$`. Se controla `Root` y se rechaza `Dir` de Git igual a la fuente. Solo se permite la igualdad al crear el punto con `MkdirStep`.
- **R1-M3 · cerrado.** `design.md:41`, `specs/workspaces/spec.md:50-55`, `tasks.md:37-38`. El agente de prueba se publica antes de abrir, se comprueba la huella desde dentro y se limpia al terminar.
- **R1-B1 · cerrado.** `design.md:7-11`, `tasks.md:9-26,43`, `specs/catalogo/spec.md:3-12`. Figuran los consumidores, los tres *goldens*, `checkmounts`, las rutas de pruebas omitidas, la reserva literal histórica de `agent` y la actualización del mapa.
- **R1-B2 · cerrado.** `specs/identidades/spec.md:11-13`, `specs/workspaces/spec.md:60-63`, `design.md:43-44`. El testigo queda fuera de las operaciones de yoby y se comparan nombres, contenido y enlaces.

**Comprobaciones de la ronda 2 (2026-12-17):**

- **Orden y alcance.** El punto es al volver sin error de `observeWorkspaceContainers`, sobre los binds de cada elemento de `beforeContainers`, antes de `pickCurrentContainer` y `workspaceExperienceForOpen` (`commands/open.go:349-362`, `commands/lane.go:855-867`). Ya se comprobó la propiedad de todos; `pickCurrentContainer` solo elige uno (`commands/workspace_experience.go:96-112`, `commands/open.go:906-918`). Antes hay observaciones y candado, ningún paso aplicado. Después pueden venir una descarga, la sincronización, los clones, el relevo y Compose (`commands/workspace_experience.go:314-321`, `commands/open.go:409,465-503`, `commands/lane.go:946-978,1026-1104`).
- **Arranque.** Solo esas dos aperturas aplican `ComposeUpStep`. `open` corta la preparación antes de la publicación y pasa `opts.Recreate` a `PlanOpenPublish`; el único `up` lleva `--force-recreate` en vez de `--no-recreate` (`workspace/compose.go:364-365,396-405,428-430`, `sys/local/docker.go:82-89`, `sys/docker/compose.go:46-59`). Los dos `attach` exigen un contenedor listo; `lane close` solo detiene la sesión si ya corre; el relevo es otro contenedor. `upgrade`/`rollback` eliminan por ID y `create` solo prepara, clona y registra (`commands/open.go:654-675`, `commands/lane.go:1298-1318,1667,1701-1704`, `commands/experience_apply.go:119-132`, `workspace/create.go:139-215`).
- **Docker real.** `ps -a` incluye detenidos y el adaptador copia `Mounts` de `inspect` sin resolver `Source` (`sys/docker/docker.go:43-50,176-182,207-208,235-238,270-279`). Con Engine 29.10.0 y Compose 5.8.1, en un proyecto desechable, `exited` conservó la fuente configurada `/usr/share/licenses/lib32-libpciaccess`, no su destino `libpciaccess`. Con `--force-recreate`, el ID viejo tuvo un único `start` inicial, `die` y `destroy`; arrancó el nuevo. El enlace ya existía al crear el bind de solo lectura; el reemplazo tras detener un workspace real corresponde a 2.1.
- **Montajes y pasos.** Comparé por componentes las fuentes de los tres *goldens* desescapando `$$`: solo se anida el agente bajo la identidad. Simulando en memoria la nueva fuente de solo lectura, ningún par coincide ni se contiene, incluidas ambas capas de mise, perfil, agentes e identidad (`workspace/compose.go:133-149,168-184`). No hace falta resolver enlaces. Los 32 `StepKind` se reparten en 12 con escritura directa, 6 anclados o sin reemplazo y 14 sin escritura directa por ruta (`plan/plan.go:13-62`). `agent_add_key` usa el enlace ya controlado; `mise_lock` y `agent_install` escriben mediante binds de efímeros, no por ruta desde el ejecutor (`identity/identity.go:127-138`, `sys/local/docker.go:121-138,164-179`). Crear el punto es seguro porque su madre no se monta. `Root` se abre por ruta y `Rel` por descriptor sin seguir enlaces; excluir también la igualdad de `Root` es conservador, sin falsos positivos en estos planes (`sys/local/anchored.go:63-69`, `sys/local/clones.go:70-82`).
- **Deltas y tareas.** Comparé los seis `MODIFIED` completos: solo cambian los puntos declarados. Los cuatro escenarios de «Aviso de contenedor desactualizado» son idénticos (`openspec/specs/workspaces/spec.md:220-237` y delta `:29-46`). Las tareas 1.1–2.2 y sus `Tests:` abarcan los cuatro planes, las dos mutaciones, ambos comandos y estados, los cuatro casos de Docker y los controles finales. Solo falta crear el test nuevo de 1.2. Pasaron `go test ./...` y `mise exec -- openspec validate agente-ssh-fuera-del-perfil --strict`.

**Hallazgos nuevos:**

- **R2-B1 · Bajo — prueba de recreación.** `design.md:44`, `tasks.md:37-38`, `specs/workspaces/spec.md:76-78`. **En el modelo si hubiera rearranque:** volvería a montar una fuente redirigible fuera del perfil. Lo observado es una laguna de prueba: que `--recreate` termine bien no demuestra que el anterior nunca arrancó. **Corrección:** guardar el ID viejo, verificar que no hay `start` entre su `die` y su `destroy` y comprobar el ID nuevo con `checkmounts`. En el ensayo, filtrar solo con `--since FinishedAt` incluyó el arranque inicial del mismo segundo; distinguir el orden por ID y `TimeNano`.
- **R2-B2 · Bajo — alcance del rechazo.** `docs/adr/0022-carpetas-que-el-contenedor-puede-escribir.md:28-30`, `design.md:18`, `specs/workspaces/spec.md:70`. **Fuera del modelo:** conectar a uno listo no remonta nada. «yoby no usa» es más amplio que las dos aperturas; poner el rechazo directamente en la función compartida que emite `workspace.foreign_container` afectaría también a `attach` y a la retirada por cambio de experiencia. **Corrección:** nombrar `open` y `lane open` en el ADR y precisar en el diseño que el control va en los dos llamadores tras la primera observación satisfactoria.
- **R2-B3 · Bajo — permisos de las dos carpetas.** `tasks.md:12-17,21`, `workspace/mise_test.go:387-418`, `commands/workspace_test.go:133-142`. **Fuera del modelo:** cobertura funcional del `0700`. Actualizar solo la ruta de la aserción del agente deja sin comprobar el modo de la identidad; los *goldens* solo prueban montajes. **Corrección:** comprobar ambas carpetas en `applyUserDirs`, compartido por `create` y `open`, y añadir `Tests: internal/workspace/mise_test.go` a 1.1 si se usa ese helper.

**APROBADO**

## Respuesta del planificador · ronda 2

- **R2-B1 · aceptado.** La 2.1 guarda el ID viejo, comprueba por ID y `timeNano` que no hubo `start` entre su `die` y su `destroy`, y revisa con `checkmounts` el contenedor nuevo (diseño, «Test con Docker real»).
- **R2-B2 · aceptado.** El ADR-0022 nombra `open` y `lane open`. El diseño pone el control en los dos llamadores, después de `observeWorkspaceContainers` y no dentro de ella.
- **R2-B3 · aceptado.** La 1.1 comprueba con `applyUserDirs` las dos carpetas con `0700`, y agrega `Tests: internal/workspace/mise_test.go`.
