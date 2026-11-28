# Handoff: nucleo-cli-y-catalogo

## Estado
- **Tarea:** todas las tareas de `tasks.md` cerradas, incluida la revisión independiente.
- **Agente y fecha:** claude-code/opus (revisor, sesión principal), 2026-11-28.

## Roles
- **Implementador de la 7.9 y la 7.10:** claude-code/opus, **subagente** lanzado por la sesión principal.
- **Revisor:** claude-code/opus, **sesión principal** que trabaja con el usuario.
- **Archiva:** claude-code/opus, sesión principal, por pedido explícito del usuario el 2026-11-28 (antes del archivado, el usuario pidió recortar `docs/ARCHITECTURE.md` para que quede holgado en su límite).
- Los dos son el mismo modelo: el rol, no la etiqueta, dice a quién le toca cada paso. El ítem "Revisión independiente" de `tasks.md` es del revisor, no del implementador.

## Próximo paso
Nada pendiente de implementación ni de revisión. Esperar a que el usuario pida archivar (`/openspec-archive-change`); no archivar sin esa orden.

## Último punto verde
- **Tarea cerrada:** 7.10 (el commit es el último de `git log --oneline main..HEAD`); `gofmt -l .`, `go vet ./...`, build con `CGO_ENABLED=0` y `go test -count=1 ./...` pasan.
- **Dejo sin commitear (solo si el cambio de agente es voluntario):** nada.

## Hallazgos y trampas
- `openspec` se invoca como `mise exec -- openspec`, porque no está en el PATH de las shells no interactivas → promovido a `AGENTS.md` §4.
- Las trampas de los spikes ya están en `AGENTS.md` §4.
- `t.Setenv("GIT_AUTHOR_NAME", "")` pisa `user.name` de `gitconfig` en pruebas de git; usar `os.Unsetenv` con `t.Cleanup` → promovido a `internal/sys/git/git_test.go` (`unsetEnv`).
- `internal/commands` no importa `internal/sys/git` directamente; `internal/sys/local` re-exporta `ErrMissingGitIdentity`, `CheckGitIdentity` y `CleanupCatalogDir` para mantener las fronteras de `design.md` → verificado por `internal/archtest/archtest_test.go` y reflejado en `docs/ARCHITECTURE.md` §3.
- `git.CheckIdentity` corre `git config --get` desde `os.TempDir()` para que el `.git/config` del repositorio del directorio de trabajo actual no enmascare la falta de identidad global → documentado en `internal/sys/git/git.go` y cubierto por `internal/cli/testdata/script/init-sin-identidad.txtar`.

## Decisiones menores
- Revisión independiente de la 7.9 y la 7.10 (revisor, sesión principal): verificada con el binario real en 7 formas de consulta. Correcta en 6; el token en el **fragmento** (`#access_token=…`) se acepta como límite documentado, porque git no envía el fragmento al servidor. Se aceptan las decisiones del implementador: conservar las claves y vaciar los valores, y aplicar lo mismo a la URL del resultado de un `init` exitoso.
- Revisión independiente de la sección 7 (Claude Opus): verificada con el binario real en 10 casos, incluidos un fallo forzado en el commit (hook de git) y la seguridad de no borrar datos previos del usuario. Todo correcto. Observaciones menores: (1) `InitCatalogAt` ignora el error de `CleanupCatalogDir`: si la limpieza falla, el usuario no se entera de que quedó algo a medias; (2) el mensaje de un paso fallido expone detalles internos ("paso 14 (git_commit …)") y no dice que se limpió lo creado.
- Revisión de Claude: si `yoby init <url>` clona un catálogo inválido, el clon se **elimina** (decisión del usuario). Un `init` que falla no debe dejar nada a medias; la limpieza solo borra lo creado en esa ejecución.
- Revisión de Claude: un catálogo inexistente es un error propio (`catalog.not_found`, código 1), distinto de un catálogo inválido (código 3).
- Revisión de la sección 7 por Claude Sonnet: `gofmt -l .`, `go vet ./...`, build con `CGO_ENABLED=0` y `go test -count=1 ./...` pasan; el código de 7.1-7.3 cumple los escenarios de `specs/catalogo/spec.md` ("Falta la identidad de git", "Fallo en un paso posterior", "Clonado de un catálogo inválido", "Sin catálogo"). Observaciones menores, no bloqueantes: `cleanup` ignora el error de `CleanupCatalogDir`, y un fallo no borra directorios padre que el plan haya creado (p. ej. `~/.config/yoby`).
- El módulo Go se llama `github.com/yohanyflores/yoby`, derivado de la ruta del repositorio. Si el repositorio va a vivir en otro lugar, hay que cambiarlo **antes** de la tarea 1.1.
- `internal/tui` se crea vacío (solo `doc.go`) para que el test de fronteras aplique desde el primer día.
- En este cambio solo existe el ejecutor local. El ejecutor SSH llega con el hito de targets remotos.
- Solo `internal/commands` aplica planes ([ADR-0009](../../../docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)); `internal/catalog` arma el plan de `init` sin efectos.

- 7.5: `commands.initFailure` y `describeFailedStep` arman el mensaje de un `init` fallido a partir de `Step.Kind()` (sin exponer índice ni `Describe()` del plan) y ahora propagan el error de `CleanupCatalogDir` (causa original + ruta a medias + "bórrala a mano", código 1, `errors.Join` como causa). Si el clon es inválido **y** la limpieza falla, se informa como `catalog.init_failed` (código 1) y no como `catalog.invalid` (código 3), porque lo urgente es la ruta a medias; la spec no cubre ese cruce.
- 7.5: la prueba de "La limpieza también falla" usa `chmod 0500` sobre el directorio padre y se omite si corre como root; el script `init-falla-commit.txtar` fuerza el fallo con un hook `pre-commit` y `GIT_CONFIG_COUNT/KEY_0/VALUE_0` (`core.hooksPath`), sin tocar la configuración de git.
- 7.7 (trampa de módulo, protegida por tests `internal/sys/git/git_test.go` y `internal/cli/testdata/script/init-url-con-credenciales.txtar`; no va a AGENTS.md §4): `git.RedactCredentials` (regex sobre `esquema://...@`) quita `usuario:clave@` y `token@` de la URL en el error de `Clone` y de toda la salida de git capturada en `runGit`; `commands` lo usa vía `local.RedactCredentials` en el mensaje de clonado y en `InitResult.URL` (también en éxito). `plan.GitCloneStep.Describe()` conserva la URL completa porque el plan necesita la real y esa descripción solo llega a `StepError.Error()`, que ningún mensaje al usuario imprime (`describeFailedStep` usa `stepErr.Err`). Si eso cambia, redactar ahí. La prueba de 'clon inválido y limpieza falla → código 1' está en `internal/commands/catalog_test.go` (`TestInitCatalogInvalidCloneAndCleanupFailureIsGeneralError`).
- 7.9 (trampa de módulo, protegida por `TestRedactCredentials` y `TestCloneErrorDoesNotLeakQueryToken` en `internal/sys/git/git_test.go`, y por `init-url-con-credenciales.txtar`): git repite la URL con su consulta en `fatal: unable to access '<url>/'`, con una `/` agregada al final del valor. `RedactCredentials` hace una segunda pasada (`queryPattern`) que conserva las claves y vacía los valores (`?access_token=`); un parámetro sin `=` se quita entero y `;` se normaliza a `&`. La consulta termina en espacio, comilla o `#`; el fragmento (`#…`) **no** se redacta, porque la tarea y la spec solo piden autoridad y consulta. Como `commands` usa la misma función en `InitResult.URL`, un clonado exitoso también informa la URL sin valores de consulta.
- Pendiente menor sin corregir (de la revisión de Sonnet): un fallo no borra directorios padre creados por el plan (p. ej. `~/.config/yoby`).

## Descartado
- `golang.org/x/tools/go/packages` para el test de fronteras: `go list -deps -json` alcanza sin dependencias nuevas.
- Kong y urfave/cli v3 para el CLI: ver la justificación en el ADR-0009.

## Preguntas para el usuario
- Ninguna abierta.
