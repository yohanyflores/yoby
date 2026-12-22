# Handoff: apagar-y-borrar-workspaces

## Estado
- **Tarea:** planificación escrita (proposal, specs de workspaces, catalogo, experiencia y targets, design, tasks y ADR-0033 en Propuesto). En `main`. Sin código. Plan aprobado por el revisor en la ronda 2; listo para implementar.
- **Agente y fecha:** Claude Code/Opus 5.6:planificador, 2026-12-22

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** Claude Code, en una sesión nueva, en `main` (asignado por el usuario el 2026-12-22)
- **Revisor:** Codex (revisó el plan)

## Próximo paso
El implementador empieza por la tarea 1.1 de `tasks.md`.

## Hallazgos
- `[interaction.workspaces.<ws>]` de un workspace inexistente hace fallar con `config.local_invalid` casi todos los comandos (`internal/catalog/repo.go`, `ValidateLocalRefs`): sin la tarea 3.1, borrar un workspace con configuración propia dejaría yoby inutilizable en ese host y en los demás. → ADR-0033
- `docker rm` conserva la red del proyecto de compose, y Docker tiene una cantidad limitada de redes: `delete` la elimina. → pendiente
- El relevo de Git solo se abre hoy en el target local: las lanes no funcionan en remoto. → pendiente (tarea 1.1)

## Decisiones menores
- Decidido por el usuario (2026-12-22): borrar elimina todo; con trabajo en riesgo hay que escribir el nombre del workspace; se planifica en `main`.
- `stop` no pide confirmación: no pierde datos y se deshace con `open`.
- `list` se suma al pedido original, porque no hay otra forma de ver qué está en marcha. Propuesto al usuario, que no lo objetó.
- Ficha del catálogo nunca commiteada (bajo de la ronda 2): no se agrega una comprobación. Cuando `delete` la quita, el target ya está limpio, así que un corte ahí no deja nada por completar; solo falta el commit de la baja, porque Git nunca la conoció.

## Descartado
- Pedir siempre el nombre: se vuelve un reflejo y deja de proteger.
- Contar los archivos ignorados como trabajo en riesgo: `node_modules` obligaría a escribir el nombre en casi todos los borrados.
- Limpiar `local.toml` al borrar: no alcanza a los demás hosts, así que igual hay que tolerar la referencia.

## Revisión
- **Plan, ronda 1:** CAMBIOS REQUERIDOS.
  1. **Alta — `design.md:11,31`, `specs/workspaces/spec.md:68,87`.** Las dos revisiones pueden dar un falso limpio. Reproduje `status` vacío con `core.worktree` apuntando a otra copia y con un directorio ilegible; en este último caso y ante una rama dañada, Git sale 0 con avisos que `internal/sys/gitrelay/client.go:171-181` descarta. Comprobar el checkout efectivo por el relevo y tratar lecturas incompletas como riesgo. Probar también que, si ocurre tras el sí, se conserva todo con `workspace.unsaved_work`.
  2. **Alta — `design.md:31`, `tasks.md:6`.** Un submódulo inicializado puede tener una rama local sin subir o un stash y el repositorio padre seguir limpio; se perderían con `--yes`. Revisar esos repositorios por el relevo o marcarlos como no revisados. Probar una rama sin subir con el submódulo de vuelta en el commit registrado.
  3. **Alta — `specs/workspaces/spec.md:61`, `internal/sys/docker/relay.go:272,280`.** El relevo de lanes monta ambos árboles con escritura. Comprobé que un filtro `clean` puede escribir en otro checkout durante `status` pese a `--no-optional-locks`, incluso en la vista previa. Exigir montajes de solo lectura en ambas revisiones y probar el filtro en local y remoto.
  4. **Media — `design.md:34`, `specs/workspaces/spec.md:131-140`.** Un corte entre quitar el TOML y confirmar el commit deja el workspace fuera del catálogo sin commit. El deshacer de `internal/sys/local/executor.go:492-517` vive en memoria. Definir cómo reconocer y completar esa baja al repetir `delete`; probar un corte real entre pasos, además del fallo devuelto por Git.
  5. **Media — `design.md:29,33`, `specs/workspaces/spec.md:41`.** Se borra cualquier hermana `.deleting-<ws>` por nombre, aunque la revisión solo informa su existencia. Delimitar en el ADR cuándo es un resto de un borrado confirmado y rechazar una entrada ajena sin cambiarle permisos. Probar el reintento con resto propio, con una carpeta ajena y con un enlace a `user/`.
  6. **Media — `design.md:34`, `specs/workspaces/spec.md:41,131`.** Si quitar la red solo genera un aviso, se pierde la ficha necesaria para reintentar. Además, el nombre Compose solo incluye UID y workspace (`internal/workspace/compose.go:42-43`). Verificar la red del proyecto antes de retirarla, aceptar su ausencia y conservar la ficha ante fallo; probar red ajena, ausente y fallo seguido de reintento.
  7. **Media — `docs/adr/0033-apagar-y-borrar-workspaces.md:23,27`, `design.md:29-30`.** La imagen ausente como riesgo necesita una excepción explícita al ADR-0021:28 y a `docs/ARCHITECTURE.md:102`. Distinguirla de una caída del relevo/Docker, que debe abortar, y de un corte SSH. Llevar el contrato durable de `ReviewWork` al ADR y ajustar `openspec/specs/experiencia/spec.md:78,526` mediante delta: hoy solo exceptúa al relevo de lanes. Probar los tres fallos.
  8. **Media — `specs/workspaces/spec.md:34`, `design.md:35`.** `list` devuelve éxito ante un fallo SSH que `openspec/specs/targets/spec.md:21,61` exige propagar. Explicitar la excepción en el delta de targets y unificar el plazo: `internal/sys/remote/bootstrap.go:365-394` usa el mismo contexto para sondeo, subida y saludo. Probar primera subida lenta y servidor sin respuesta.
  9. **Media — `tasks.md:24-32`.** Falta `Tests: internal/cli/testdata/script/validate-roto.txtar`: sus líneas 32-45 exigen exactamente el error que se elimina. Actualizar texto y JSON, conservar `workspace.not_found` para `settings nada` y explicitar en 3.3 los casos de otro host, cambio durante la confirmación, exclusión y contenedor ajeno.
  10. **Baja — `specs/workspaces/spec.md:61,94,109`.** Aclarar `--yes` y `--discard-work` en terminal y probar la tabla de confirmación. Para contar ignorados, `internal/sys/git/worktree.go:234` devuelve una sola entrada por directorio ignorado; contar archivos o especificar entradas y probar una carpeta con dos archivos.
  - **Verificado:** `mise exec -- openspec validate apagar-y-borrar-workspaces --strict` pasó; el delta de catálogo conserva `this_target` e identidades. Contrasté los ADR, las rutas y los escenarios con el código y reproduje los casos de Git en repos temporales. `ReviewWork` cabe como operación con raíz, workspace e imagen y respuesta resumida (tope 64 MiB); queda la prueba remota 1.1.
  - **Respuesta del planificador (2026-12-22):** todos aplicados; 1 y 2 reproducidos en repos temporales. Con matices: 2, un submódulo con contenido queda como no revisado, sin revisarlo por dentro; 4, `delete` lee la ficha del último commit y sigue la secuencia normal, con revisión y confirmación; 5, `.deleting-<ws>` queda reservado en el ADR y se rechaza si no es una carpeta real, sin marca de propiedad: que alguien cree a mano una carpeta con ese nombre es una ruta rebuscada (AGENTS.md §3.8); 8, el plazo es el `ConnectTimeout` de `ssh`, solo en `list`; 10, se cuentan entradas ignoradas, no archivos.
- **Plan, ronda 2:** APROBADO.
  1. **Resuelto.** Se comprueban el checkout y los avisos de Git. Una segunda revisión incompleta conserva los datos y devuelve `workspace.unsaved_work`.
  2. **Resuelto.** Los submódulos con contenido quedan sin revisar y exigen el nombre, incluso con el padre limpio.
  3. **Resuelto.** Ambas revisiones montan los dos árboles en solo lectura; se prueba el filtro en local y remoto.
  4. **Resuelto.** Si falta la ficha en disco, se recupera de `HEAD` y se repiten revisión y confirmación. La tarea 3.3 incluye el corte real.
  5. **Resuelto.** El ADR reserva `.deleting-<ws>` y exige una carpeta real. Se acepta la reserva sin marca de propiedad según §3.8.
  6. **Resuelto.** Se comprueba la etiqueta del proyecto, se admite la red ausente y se conserva la ficha si falla la retirada.
  7. **Resuelto.** El ADR y los deltas distinguen la imagen ausente o sin capacidad de los fallos de Docker, relevo y SSH, que abortan el borrado.
  8. **Resuelto.** `list` informa `unknown` y continúa. `ConnectTimeout` limita la conexión sin cortar la primera subida.
  9. **Resuelto.** Las tareas 3.1 y 3.3 incluyen los scripts y casos de regresión pedidos.
  10. **Resuelto.** Se define la confirmación con ambos flags en terminal y se cuentan entradas ignoradas, una por carpeta ignorada entera.
  - **Hallazgo nuevo, bajo — `design.md:37`, `internal/catalog/load.go:574-577`, `internal/sys/git/git.go:315-324`.** Una ficha creada a mano y nunca commiteada puede cargarse del disco, pero no existe en `HEAD`: quitarla no genera un commit de baja ni permite recuperarla tras un corte. En las comprobaciones previas al borrado, pedir que se commitee primero esa ficha. `workspace create` ya la commitea.
  - **Verificado:** leí el cambio completo y el ADR-0033, contrasté los diez puntos con las specs vigentes y los adaptadores afectados; `mise exec -- openspec validate apagar-y-borrar-workspaces --strict` pasó.

## Preguntas para el usuario
- Ninguna por ahora.
