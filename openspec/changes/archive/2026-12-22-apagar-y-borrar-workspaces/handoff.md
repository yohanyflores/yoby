# Handoff: apagar-y-borrar-workspaces

## Estado
- **Tarea:** cambio terminado, validado en vivo, aprobado en la ronda 2 y archivado el 2026-12-22 con la autorización del usuario.
- **Agente y fecha:** Claude Code/Opus 5.6:implementador, 2026-12-22
- **Verificado:** `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt`, `openspec validate --strict` y `go test ./...` en verde (fuera del sandbox: adentro fallan los tests con sockets Unix). Con Docker real, `TestIntegrationOpen/scripts/(workspace-delete|lanes|open-recreate)`; con el servidor de pruebas, `TestRemoteSSH` completa. El resto de `TestIntegrationOpen` no se corrió.

- **Validación en vivo (5.2):** `list` confirmado por el usuario con su catálogo (dos en marcha, uno de ellos en el target remoto, y uno sin contenedor). En local, con el workspace `prueba-borrar`, `~/nota` seguía después de `stop` y `open` (confirmado; la salida de `stop` y `list` no la pegó). `delete` con un archivo sin commitear, respondiendo `s`: se canceló y el archivo sigue ahí (confirmado; la salida de la revisión no la pegó). `delete` escribiendo el nombre: se borró y no quedó nada (confirmado por el usuario, sin pegar las salidas). Recreado con el mismo nombre y borrado limpio con un sí (confirmado). **Local completo.** En `srv`, con `prueba-srv`, `~/nota` seguía después de `stop` y `open` (confirmado; los estados de `list` no los mencionó). `delete` en `srv` con un repositorio sin declarar y un archivo sin commitear: con `s` se canceló y con el nombre se borró (confirmado por el usuario; comprobado después: sin contenedor ni red en `srv`, baja en el commit `e4c2a79` del catálogo, y `mig-remoto` en marcha). `delete` limpio en `srv` con un sí: se borró (confirmado; baja en `75911e8`). **5.2 completa.**

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** Claude Code/Opus 5.6, en `main` (asignado por el usuario el 2026-12-22)
- **Revisor:** Codex (revisó el plan)

## Próximo paso
Ninguno en este cambio. El commit lo decide el usuario.

## Hallazgos
- `[interaction.workspaces.<ws>]` de un workspace inexistente hacía fallar casi todos los comandos con `config.local_invalid`. → ADR-0033 y `internal/catalog/validate_test.go`
- `docker rm` conserva la red del proyecto de compose, y Docker tiene una cantidad limitada de redes: `delete` la elimina. → `NetworkRemoveStep` y la integración local
- El relevo de Git solo se abría en el target local. En el servidor de pruebas, la copia de yoby lo abre en 0,3 s, y con los montajes en solo lectura un filtro `clean` no escribe (sin ellos sí: la prueba falla si se quita `ReadOnly`). → las integraciones 4.1 y 4.2
- `docs/ARCHITECTURE.md` ya superaba por mucho su tope de 1–2 páginas antes de este cambio; aquí suma un párrafo y pocas frases. → sin promover: recortarlo es decisión del usuario
- Git sale 0 y no avisa cuando omite ramas o worktrees de una carpeta ilegible (`.git/refs/heads/x/`, `.git/worktrees/`). → AGENTS.md §4, `checkRefsReadable` y `TestWorkspaceDeleteEachRisk`

## Decisiones menores
- Decidido por el usuario (2026-12-22): borrar elimina todo; con trabajo en riesgo hay que escribir el nombre del workspace; se trabaja en `main`.
- `stop` no pide confirmación: no pierde datos y se deshace con `open`. `list` se suma al pedido original, propuesto al usuario.
- La revisión también recorre los worktrees que un repositorio registra en otras carpetas de `repositories/` o `lanes/`: los agentes los crean dentro del propio repositorio, en una carpeta ignorada, y ahí un cambio solo se vería como una entrada ignorada. Los de `sandbox/` no: el relevo no la monta, y la revisión ya informa que tiene contenido.
- Un archivo marcado con `skip-worktree` o `assume-unchanged` cuenta como en riesgo sin mirar si cambió: Git no lo dice.
- Un registro de experiencia dañado equivale a no tenerlo: se usa la imagen del contenedor o, sin él, todo queda como no revisado. Así un workspace roto se puede borrar.
- Un workspace creado y nunca abierto no tiene experiencia ni contenedor: si tiene repositorios, quedan como no revisados y `delete` pide el nombre; sin repositorios no hay nada en riesgo.
- Un repositorio con archivos que llevan el atributo `filter` (Git LFS, por ejemplo) siempre pide el nombre, aunque el filtro no esté configurado: Git pudo dejar anotado en el índice, dentro del workspace, un cambio como limpio.
- `status` anula `core.ignorecase`, `core.checkStat`, `core.trustctime` y `core.untrackedCache` en `InspectWorktreeStatus`, que también usan las lanes: `lane close` gana la misma protección.
- Si falla el commit de la baja, el código es `catalog.write_failed`, el de los demás comandos del catálogo. `list` cortado con Ctrl+C falla con `workspace.list_cancelled`.
- Un fallo de Docker al detener, dentro de `stop`, es siempre `workspace.stop_failed`; si Docker no responde ya en las comprobaciones, `docker.unavailable`.
- Ficha del catálogo nunca commiteada (bajo de la ronda 2 del plan): sin comprobación propia. Cuando `delete` la quita, el target ya está limpio.

## Descartado
- Pedir siempre el nombre: se vuelve un reflejo y deja de proteger.
- Contar los archivos ignorados como trabajo en riesgo: `node_modules` obligaría a escribir el nombre en casi todos los borrados.
- Limpiar `local.toml` al borrar: no alcanza a los demás hosts, así que igual hay que tolerar la referencia.
- Probar «algo que no se puede borrar» con una carpeta real de otro dueño: se simula con `discardUnlink` dentro de una carpeta temporal. Ningún test apunta el borrado fuera de su `t.TempDir()`.

## Revisión
- **Plan:** ronda 1, cambios requeridos (tres altos, seis medios y uno bajo, todos aplicados); ronda 2, **APROBADO**. El detalle está en este archivo, en el commit `7b7121d`.
- **Implementación, ronda 1: CAMBIOS REQUERIDOS.**
  1. **Alta — `internal/sys/git/review.go:113-117,230`.** Con dos commits ya subidos y un archivo modificado, iniciar `git rebase -i --autostash HEAD~1` y parar en `edit`. Reproduje `stashes:0, at_risk:false` aunque `rebase-merge/autostash` guarda el cambio y `git rebase --abort` lo recupera. Se descarta `st.InProgressOps` y solo se consulta `refs/stash`. Se espera detectar el autostash o marcar la revisión incompleta y rechazar `--yes` solo.
  2. **Alta — `internal/sys/git/review.go:221-225`.** Crear un commit sin subir en `feat/test`, volver a `main` ya subida y hacer `chmod 000 .git/refs/heads/feat`. Reproduje que `for-each-ref` omite la rama sin avisar y `delete --json` pasa de un commit en riesgo a `at_risk:false`. Se espera comprobar por el relevo que las referencias se pudieron recorrer, informar la causa y exigir el nombre.
  3. **Alta — `internal/sys/git/review.go:113`, `internal/sys/git/worktree.go:228-236`.** En Linux, con `readme` rastreado y subido, crear `README` sin rastrear y ejecutar `git config core.ignorecase true`. Reproduje que `workspace delete <ws> --yes --json` devuelve `at_risk:false, deleted:true` y elimina `README`. Se espera detectar el archivo pese a la configuración o exigir el nombre por revisión incompleta.
  4. **Alta — `internal/sys/git/review.go:113-117`, `internal/sys/git/worktree.go:228-236`.** Un filtro `clean` puede ocultar un cambio incluso con el montaje de solo lectura. Con `more` subido con la línea `second`, cambiarla a `secret`, poner `more filter=normalize` en `.git/info/attributes` y configurar `git config filter.normalize.clean 'sed s/secret/second/'`. Reproduje que `delete --json` pasa de un cambio a `at_risk:false`. Se espera detectar el cambio oculto o informar que no se pudo revisar y exigir el nombre.
  5. **Media — `internal/sys/clipboard/clipboard.go:306-314`, `internal/commands/workspace_delete.go:195-196`.** En una pseudoterminal, con trabajo en riesgo, tanto el nombre rodeado de espacios y Enter como el nombre sin Enter seguido de Ctrl+D dos veces borraron el workspace (código 0). Se espera comparar el nombre exacto, quitando solo el fin de línea, y cancelar ante EOF incluso con texto parcial (`workspace.delete_cancelled`, código 1, sin cambios).
  6. **Media — `internal/workspace/delete_test.go:19-21`, `internal/commands/target_review.go:249`.** El escenario «Stash olvidado» no queda protegido: la única prueba de riesgo con stash incluye también commits sin subir; la de Git comprueba el conteo antes de pasarlo al comando. Quitar `c.Stashes = refs.Stashes` dejaría ambas verdes. Se espera una prueba con un stash como único riesgo que exija `stashes:1`, `workspace.unsaved_work` con `--yes --json` y datos intactos.
  7. **Baja — `internal/commands/target_review.go:33,131-136,157-169`.** Con un archivo, una carpeta y un enlace en `inbox/`, reproduje `inbox_files:3` frente a un archivo en `inbox list`. Una lane vacía tampoco aparece porque solo se enumeran sus checkouts. Se espera contar los archivos regulares de primer nivel e informar también las lanes sin checkouts.
  8. **Baja — `handoff.md:30`, `internal/commands/target_review.go:51-53`.** Crear un workspace de un proyecto sin repositorios y no abrirlo: comprobé `at_risk:false`. La decisión menor dice que siempre pide el nombre. Se espera precisar que la falta de imagen exige el nombre si hay repositorios que revisar.
  - **Verificación:** pasaron `go test ./...` y `YOBY_INTEGRATION=1 TMPDIR=/var/tmp go test ./internal/cli -run 'TestIntegrationOpen/scripts/workspace-delete$'`. Reproducciones con el binario nuevo, Docker y catálogos y workspaces temporales propios. Paridad local/remota y corte SSH revisados con las pruebas del puerto y del servidor; no repetí `TestRemoteSSH` en vivo.
  - **Respuesta del implementador (2026-12-22):** los ocho corregidos.
    - 1: una operación a medias, o un `MERGE_AUTOSTASH`, deja el checkout como no revisado.
    - 2: el relevo recorre `refs/`, `packed-refs`, `reftable/` y `worktrees/`; este último tenía el mismo problema.
    - 3: `status` anula `core.ignorecase`, y también `core.checkStat`, `core.trustctime` y `core.untrackedCache`.
    - 4: cualquier archivo rastreado con el atributo `filter` deja el checkout como no revisado, esté o no configurado el filtro.
    - 5: la línea se compara tal cual, sin el fin de línea; el fin de la entrada cancela, también en el sí o no de `delete`. `inbox clean` y `send` no cambian.
    - 6: `TestWorkspaceDeleteEachRisk` prueba cada riesgo solo; quitar cada corrección hace fallar su caso.
    - 7: `inbox_files` usa la misma lista que `inbox list`, y la revisión trae `lanes` con las vacías.
    - 8: precisado en **Decisiones menores**.
    - Además: una ruta que no es UTF-8 deja el checkout como no revisado, porque llegaría cambiada al relevo. La spec, el diseño y el ADR-0033 recogen las causas nuevas.
- **Implementación, ronda 2: APROBADO.** Sin hallazgos altos ni medios en el alcance del ADR-0024. Contrasté el código con las cuatro specs, el diseño y el ADR-0033. Quedan dos casos bajos, no bloqueantes.
  1. **Resuelto.** Con `rebase -i --autostash` detenido en `edit`, `--yes --json` se negó y `rebase --abort` recuperó el cambio. También comprobé que `MERGE_AUTOSTASH` por sí solo deja el checkout sin revisar.
  2. **Resuelto.** Con `chmod 000` en `refs/heads/feat`, Git omitió `feat/test`, pero yoby informó la ruta ilegible y rechazó `--yes`. También detectó `worktrees/` ilegible.
  3. **Resuelto.** Con `core.ignorecase=true`, `readme` subido y `README` nuevo, yoby detectó un cambio y conservó el archivo aunque `git status` salía limpio.
  4. **Resuelto para el caso original.** Con `more filter=normalize` y `secret` convertido en `second`, yoby exigió el nombre tanto con el filtro configurado como después de quitar su configuración. Véase la excepción de nombres literales abajo.
  5. **Resuelto.** En pseudoterminal, el nombre con espacios, el nombre seguido de dos Ctrl+D y un `s` sin terminar en un workspace limpio cancelaron con código 1 y sin borrar.
  6. **Resuelto.** Con un stash como único riesgo obtuve `stashes:1`, `workspace.unsaved_work` y datos intactos. `TestWorkspaceDeleteEachRisk` cubre el caso aislado.
  7. **Resuelto.** Con un archivo, una carpeta y un enlace, `inbox_files:1` coincidió con `inbox list`; la lane vacía apareció en `lanes` y en texto.
  8. **Resuelto.** La decisión menor coincide con lo observado al crear sin abrir: sin repositorios, `at_risk:false`; con un repositorio y sin imagen, revisión incompleta.
  - **Nueva, baja — `internal/sys/git/review.go:185-188`.** Repetí el caso 4 cambiando `normalize` por `unset` o `unspecified` tanto en `.git/info/attributes` como en `filter.<nombre>.clean`. `git check-attr` devuelve el mismo texto que para un atributo desactivado o ausente y `delete --json` da `at_risk:false`. Se espera informar el filtro y exigir el nombre. Requiere elegir deliberadamente uno de esos dos nombres de filtro.
  - **Nueva, baja — `internal/commands/workspace_delete.go:63-67,80-85`.** Clonar un repositorio limpio y subido solo en `lanes/aux/solo-aux`. `delete --json` lo incluye, pero la revisión en texto muestra la lane `aux` sin nombrar `solo-aux`. Se espera que también figure ese repositorio antes de confirmar. La evaluación del riesgo sí lo incluye.
  - **Verificación:** pasaron `go test ./...` (incluidas las confirmaciones de `send` e `inbox clean`) y `YOBY_INTEGRATION=1 TMPDIR=/var/tmp go test ./internal/cli -run 'TestIntegrationOpen/scripts/(workspace-delete|lanes)$' -count=1`. Reproducciones locales con el binario recién compilado, Docker y datos temporales propios. Comprobé también la ruta de checkout no UTF-8 y que `inbox clean --all` sigue aceptando ` S ` seguido de EOF en pseudoterminal. Cobertura remota mediante las pruebas del puerto y del servidor; no repetí `TestRemoteSSH` en vivo.
  - **Respuesta del implementador (2026-12-22):** corregido el de las lanes: la revisión dice `Lanes: aux (solo-aux), vacia` (`TestWorkspaceDeleteShowsLaneRepositories`). El filtro llamado `unset` o `unspecified` se deja: exige elegir ese nombre a propósito.

## Preguntas para el usuario
- Ninguna por ahora.
