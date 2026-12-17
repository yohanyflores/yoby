# Handoff: git-en-contenedor

## Estado
- **Tarea:** 6.1 y el checklist de archivo hechos por el planificador, a pedido del usuario; la revisión de los tres documentos la hace el usuario sobre el diff. Falta: commit de la sección 5 y 6.1, `Roadmap` (H9 a archivado) y archivar, con autorización del usuario.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-17
- **Rama:** `main`; bloque 1 en `3a91af9`; bloques 2 y 3 en `2df98f4`; sección 5 y 6.1 sin commitear.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code/Opus 5.5 en una sesión propia, desde las correcciones del bloque 2 (2026-12-16). Hasta ahí, Antigravity/Gemini 4 Neon.
- **Revisor:** de la planificación (0.1) y de la re-revisión del bloque 2, Antigravity/Gemini 4 Neon (en 0.1 reemplazó a OpenCode/GPT-6.3 Astra). Re-revisión del bloque 3: OpenCode/GPT-6.3 Astra. De las tareas de implementación, otro agente distinto del implementador según el usuario elija en cada tarea.

## Próximo paso
usuario: revisar el diff de 6.1 y autorizar commit y archivo. Al archivar: H9 a `✅ Archivado` en `docs/ROADMAP.md` (con ADR-0021) y marcar la casilla `Roadmap` de `tasks.md`.

## Sección 6 · 6.1 y checklist (Claude Code/Opus 5.5:planificador, 2026-12-17)
- **ADR-0021** pasa a `Aceptado`. El ADR-0017 ya figuraba `Reemplazado en parte`. El ADR-0020 no cambia: su riesgo «hasta H9» queda como contexto histórico.
- **`AGENTS.md` §1:** se agregó el enlace al ADR-0021. En §4 entra una sola trampa transversal: las rutas de `go test -overlay` salen de `go list -f '{{.Dir}}'`, porque este repo se abre por más de una ruta y con otra la mutación no se aplica.
- **`docs/ARCHITECTURE.md`:**
  - el estado (ADR-0001 a 0021, y las lanes congeladas);
  - el relevo en el diagrama y en los componentes;
  - `internal/sys/gitrelay` y las responsabilidades nuevas de `sys/local`, `sys/docker`, `sys/git` y `archtest`;
  - los invariantes: clonado privado, «Git sobre repos expuestos», Git >= 2.48 solo en la imagen y lanes con Docker;
  - el flujo de `open` (clonado privado y publicación sin reemplazo) y el de lanes (sesión del relevo);
  - la fila del ADR-0021.
- **Hallazgos durables:** las decisiones están en el ADR-0021, y las trampas de módulo, en tests (`B3*`, `S5-B1`). No hay más trampas transversales que la del overlay.

## Hallazgos
### Sección 5 · Revisión (OpenCode/GPT-6.3 Astra, 2026-12-17): APROBADO
- **Verificación** en `main` contra `2df98f4`, en serie, `TMPDIR=/tmp`: pasaron `go test -count=1 -timeout=30m -run 'TestLaneRelayFaultMechanicalControl|TestRelayFaultRepresentativeKs' ./internal/commands/` (102,3 s), `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (sin salida). Con Docker 29.10.0 pasó `TMPDIR=/var/tmp YOBY_INTEGRATION=1 go test -count=1 -timeout=40m -run 'TestIntegrationOpen/scripts/open-clonado$' ./internal/cli/` (72,7 s).
- **5.1** · `internal/commands/lane_relayfault_test.go:193–224,250–255,327–429,938–984,1001–1017,1268–1350`. Una base; k=1, primero de cada tipo y último elegible, sin `proc.read` repetidos. `TestS5CutIdentity` por overlay comprobó que, con 0, 2 o 9 lecturas extra, `killWhen` elige exactamente el mensaje de la base (operación, directorio y argumentos), incluido el segundo `git status`. Por comparación con `2df98f4`, el exhaustivo conserva el máximo de tres bases, k absolutos de 1 a N y cinco intentos. Ambos conservan los dos cortes, `wantPartial` por modo, recuperación del *lock* con CAS, fallo si nunca se corta, limpieza y cero relevos vivos (`:470–473,494–503,797–859,944,973,986–1012,1043–1118`).
- **Mutación de producción** · `internal/commands/lane_integration.go:395`, `isUnverified := errors.As(applyErr, &unvErr) && false` con `go test -overlay` (usar la ruta de `go list -f '{{.Dir}}'`, aquí distinta de la ruta física). En `lane apply` con un repo, después de reenviar, el modo por defecto cortó 28/28 y falló por aserción ya en k=72, primer `git merge`: «api figura pendiente pero avanzó» y «no figura integrado ni sin verificar» (`lane_relayfault_test.go:587,595,1017`).
- **5.2** · `internal/cli/testdata/integration-open/open-clonado.txtar:6–12,36–55,67–75,83–104`: modo `0700`, ausencia de entradas, UID de todo lo publicado en `api` y `docs`, reapertura de `api` en `feat-tmp` con raíz independiente bajo `/tmp`. `internal/cli/open_integration_test.go:89–105,178–184,201–210,235–244,299–301`: ambos workspaces registrados y limpieza diferida. `inotify` confirmó creación y eliminación de `/tmp/yb-ct-1662254257`; ningún `/tmp/yb-ct-*` antes ni después.
- **5.3** · `tasks.md:191` cubierto por `handoff.md:40–69,116`: build, suite Go, vet, formato, integración (incluido `lanes`; `mise-import` pasó al repetirlo tras el fallo DNS), validación estricta y exhaustivo de 349,9 s en 5.1. No repetí el exhaustivo.
- **`S5-B1` · Bajo, no bloqueante** · `internal/cli/testdata/integration-open/open-clonado.txtar:48–51,70–73,97–100`. Los controles de modo y contenido no exigen que `clones` sea un directorio. **Reproducción:** en un temporal, con un archivo regular no vacío llamado `clones` en `0700`, `stat -c '%a' clones` imprimió `700` y `find clones -mindepth 1` terminó con 0 sin salida. Los controles sí rechazan un directorio en `0755` o con una entrada oculta. **Propuesta:** usar `find …/.yoby/clones/. -mindepth 1` en los tres puntos; comprobé que falla con el archivo regular.
- **Decisión del planificador (Claude Code/Opus 5.5, 2026-12-17):** `S5-B1` corregido por el planificador en `open-clonado.txtar:50,72,99` (`find …/.yoby/clones/. -mindepth 1`), como propuso el revisor. Comprobado a mano: con un archivo, `find` falla con «Not a directory»; con una carpeta vacía, sale 0. `TMPDIR=/var/tmp YOBY_INTEGRATION=1 go test -count=1 -run 'TestIntegrationOpen/scripts/open-clonado$' ./internal/cli/` pasa. La sección 5 queda cerrada.

### Sección 5 · 5.2 y 5.3 (Claude Code/Opus 5.5:implementador, 2026-12-17): DETENIDO en 5.3 por `mise-import`
- **5.2, `open-clonado` con Docker real:** hecha y en verde.
  - **Cambios en el script** (`internal/cli/testdata/integration-open/open-clonado.txtar`):
    - Después de cada `open` que clona (`:48–55` para `api`, `:70–75` para `docs`), comprueba que:
      - `.yoby/clones` está en `0700` (`stat -c '%a'`) y vacía (`find … -mindepth 1` sin salida);
      - todo lo publicado en `repositories/<nombre>` es de `$YOBY_HOST_UID` (`find … ! -uid` sin salida, y `stat -c '%u'` del `README.md`).
      - Los pasos y las comprobaciones que ya tenía el script no cambian.
    - **Raíz bajo `/tmp`** (`:78–103`): un catálogo aparte en `$WORK/xdg-tmp`, porque una máquina tiene un solo `this_target`. Su `local.toml` se copia del original antes del primer `yoby init` (`:9–12`). Luego un target con `--root $YOBY_TEST_TMP_ROOT` (`:89`) y el workspace `$IT_WS_CLON_TMP`, que se borra y se reabre con `open`. Comprueba lo mismo, más la rama `feat-tmp`.
  - **Cambios en el arnés** (`internal/cli/open_integration_test.go`):
    - `wsClonTmp` y su entrada en `allTestWS` (`:89`, `:101`); `IT_WS_CLON_TMP` (`:244`).
    - `YOBY_TEST_TMP_ROOT` (`:235`) en `os.MkdirTemp("/tmp", "yb-ct-*")` (`:180`), que se borra al terminar el script. Así la raíz bajo `/tmp` no depende de `TMPDIR`.
    - `find` en el `PATH` aislado (`:195`).
  - **Resultado:**
    - Solo (`YOBY_INTEGRATION=1 go test -count=1 -run 'TestIntegrationOpen/scripts/open-clonado$' ./internal/cli/`, `TMPDIR=/tmp`): pasa (21.9 s el script, 45 s en total).
    - En la suite completa también pasa.
- **5.3, verificación final** (fuera del sandbox, en serie):
  - `CGO_ENABLED=0 go build ./...` (1 s), `go vet ./...` (1 s) y `gofmt -l` (sin salida): correcto.
  - `go test -count=1 -timeout=30m ./...` con `TMPDIR=/tmp`: pasa en 123 s (`commands` 117.1 s, `sys/local` 45.7 s, `identity` 39.6 s, `cli` 37.1 s).
  - **Suite de integración** (`YOBY_INTEGRATION=1 go test -count=1 -timeout=60m ./internal/cli/...`): **FALLA**, 991 s.
    - **`TMPDIR=/var/tmp`, y no `/tmp`:** es lo que pide `requireIntegrationTempSpace` (`open_integration_test.go`). Los agentes llenan un `/tmp` en tmpfs de unos 8 GB, y aquí `/tmp` es un tmpfs de 7.7 GB con 5.8 GB libres. La raíz bajo `/tmp` de `open-clonado` la sigue cubriendo `YOBY_TEST_TMP_ROOT`.
    - **Pasan:**
      - `TestIntegrationExperienceUID` y `TestIntegrationSSHIsolation`;
      - de `TestIntegrationOpen`: `open`, `experience-upgrade`, `agentes`, `open-recreate`, `capas`, `experiencia`, `lanes`, `open-clonado`, `open-devcontainer-ajeno`, `pty_here_and_attach_detach` y `pty_lane_session_and_attach`;
      - `TestIntegrationGuards`.
      - Sin el bug de Docker 29 (`experience.image_missing`) en `open-recreate` ni en `experiencia`.
    - **Falla `TestIntegrationOpen/scripts/mise-import`** en `mise-import.txtar:49`, `exec yoby project lock $IT_PROJ --json`. No es un script de lanes ni el bug conocido de Docker 29, así que me detuve como pide el prompt. Salida:
      ```
      {"error":{"code":"mise.lock_failed","message":"mise no pudo resolver las herramientas de projects/itb2bfb0d3-api/mise.toml:
      mise WARN  mise-versions endpoint=version_list tool=actionlint outcome=failed status=0 fallback=true error=\"error sending request\"
      mise WARN  Remote versions cannot be fetched for rhysd/actionlint: failed to read GitHub releases of rhysd/actionlint from mise-versions.jdx.dev (error sending request: client error (Connect): dns error: error resolving DNS: failed to lookup address information: Try again), and from api.github.com after it: error sending request: client error (Connect): dns error: error resolving DNS: failed to lookup address information: Try again
      mise ERROR cannot lock actionlint@1.7.4: unable to fetch versions for aqua:rhysd/actionlint: … dns error: error resolving DNS: failed to lookup address information: Try again
      mise ERROR Version: 2026.12.1 linux-x64 (2026-12-02)
      …
      Sin GITHUB_TOKEN, GitHub limita las consultas sin autenticar; si el diagnóstico lo menciona, defínelo y vuelve a intentarlo."}}
      ```
    - **Diagnóstico, sin cambiar nada:**
      - La causa es DNS: dentro del contenedor del lock, mise no resolvió `mise-versions.jdx.dev` ni `api.github.com` (`Try again`, `EAI_AGAIN`). No es un rechazo de GitHub ni un fallo de yoby.
      - Al terminar, el host resolvía ambos nombres (`getent hosts`, 15:17).
      - Los pasos anteriores del script pasaron, entre ellos `import-mise` y el `mise.lock_missing` esperado.
      - Parece transitorio, y ningún archivo de este cambio toca `project lock` ni la red del contenedor. No lo repetí, porque el prompt pide detenerse.
  - **`YOBY_EXHAUSTIVE=1`** no se repitió. Pasó en la 5.1 (349.9 s), y desde esa corrida no cambió ningún `.go` en `internal/commands` ni en `internal/sys` (`find -newer` sobre su log, sin resultados).
  - **`mise exec -- openspec validate git-en-contenedor --strict`:** no se corrió, porque me detuve tras la falla de la integración.
- **Tareas:** 5.2 y su línea de tests `[x]`. 5.3 queda `[ ]`.
- **Para decidir (planificador):** si se repite solo `mise-import` (`YOBY_INTEGRATION=1 go test -count=1 -run 'TestIntegrationOpen/scripts/mise-import$' ./internal/cli/`, con `TMPDIR=/var/tmp`) y, si pasa, se completa la 5.3 con `openspec validate`.
- **Decisión del planificador (Claude Code/Opus 5.5, 2026-12-17):** la falla de `mise-import` fue transitoria. El planificador repitió solo ese script, fuera del sandbox (`TMPDIR=/var/tmp YOBY_INTEGRATION=1 go test -count=1 -run 'TestIntegrationOpen/scripts/mise-import$' ./internal/cli/`): pasa (`ok … 80.2 s`). `mise exec -- openspec validate git-en-contenedor --strict`: válido. Con eso, toda la suite de integración pasó, y la 5.3 queda `[x]`.

### Sección 5 · 5.1 (Claude Code/Opus 5.5:implementador, 2026-12-17)
- **Qué cambió** (todo en `internal/commands/lane_relayfault_test.go`; ningún archivo de producción):
  - **Secuencia de la ejecución base:**
    - `relaySeq` (`:354`) registra el tipo de cada mensaje contado. `faultRun.config` (`:327`) lo conecta con `relayFaultConfig.trace`, que se llama antes de decidir el corte (`:212`).
    - `relayMsgKind` (`:374`) da el tipo: la operación y, en `git`, el subcomando, que es el primer argumento que no es una opción ni el valor de un `-c`.
  - **Elección de los k:** `representativeKs` (`:412`) elige, desde la secuencia, el primero de cada tipo (con él, k = 1) y el último. Un `proc.read` repetido nunca se elige.
  - **Modos** (`:932`):
    - **Por defecto:** una ejecución base y los k de `representativeKs` (`:983`).
    - **Exhaustivo, con `YOBY_EXHAUSTIVE=1`:** las 3 ejecuciones sin corte para fijar N (`:969`) y k de 1 a N. Es el comportamiento anterior, sin cambios.
  - **Se mantiene en los dos modos:**
    - los dos cortes por k, con los reintentos cuando la ejecución termina antes de llegar (`maxAttemptsPerK`);
    - `wantPartial` y la recuperación del *lock* (`checkBase` exige `UpdateRefCASIfHead` en k = 0);
    - el caso aparte de corte durante la limpieza;
    - `assertNoActiveServers`;
    - el fallo si un modo no corta nunca.
    - En el modo por defecto, `t.Logf` (`:1040`) registra por escenario N, cuántos k cortó y cuáles, con su tipo y aparición.
- **Dos puntos que el diseño no fija, a revisar:**
  - **El modo por defecto corta el mensaje elegido por su tipo y su número de aparición en la base, no por su posición absoluta** (`faultRun.kind`/`occurrence`, `:310`; `relayOccurrence`, `:393`; `relayFaultConfig.killWhen`, `:111`, `:214`; `:1008`).
    - La primera versión cortaba en la posición k absoluta. En `lane apply`, la cantidad de `proc.read` varía entre ejecuciones y corre las posiciones siguientes. El 1.º `repo.read_index_hash` (k = 92 en la base), por ejemplo, cayó en `repo.verify_checkout_identity`.
    - Repetir hasta acertar el tipo no alcanzó: en `lane apply con 2 repos` quedaban hasta 5 de 29 k sin cortar en su tipo tras 5 intentos, y el test pasó de 81 a 99 s.
    - Con tipo y aparición, cada k elegido cortó al primer intento, en los dos modos de corte (tabla de abajo). En la base es el mismo mensaje que el k absoluto. Los reintentos se conservan para una ejecución que termina antes de llegar.
    - El modo exhaustivo sigue con la posición absoluta.
  - **Si el último mensaje es un `proc.read` repetido**, el "último" es el anterior que no lo sea. En los escenarios actuales no ocurre: el último siempre es otro tipo.
- **Tests del mecanismo:** `TestRelayFaultRepresentativeKs` (`:1268`).
  - Tipo de un mensaje `git`: con `-c`, con una opción antes del subcomando y sin subcomando. Un `proc.start` no lleva subcomando.
  - Tres secuencias sintéticas. Exige k = 1, cada tipo presente, el último, un orden creciente sin repetidos y a lo sumo un `proc.read` (el primero). Una de las secuencias termina en `proc.read` repetidos.
  - `relayOccurrence` para varios k.
- **k por escenario, modo por defecto:** los dos modos de corte cortaron todos los k representativos, sin ninguno sin alcanzar.

  | Escenario | N base | k cortados |
  | :--- | ---: | ---: |
  | `lane list` | 21 | 9 |
  | `lane diff` | 43 | 12 |
  | `lane apply` con 1 repo | 105 | 28 |
  | `lane apply` con 2 repos | 161 | 29 |
  | `lane apply` con recuperación del *lock* | 157 | 29 |
  | `lane close` | 38 | 7 |
  | `lane open` nuevo | 38 | 8 |
  | `lane open --resume` | 26 | 7 |
  | `attach --lane` | 10 | 5 |

  Por ejemplo, en `lane apply` con 2 repos: el 1.º de cada uno de 28 tipos, entre ellos `git merge` (k = 81), `proc.start`, `proc.write` y `proc.read` del `update-ref --stdin`, `repo.read_index_hash` y `repo.stat_checkout_pair`, más el último (k = 161, 2.º `proc.wait`).
- **Mutación** (`go test -overlay`, árbol intacto): `internal/commands/lane_integration.go:395`, `isUnverified := errors.As(applyErr, &unvErr) && false`. Con eso, `lane apply` no reconoce un repo cuya rama pudo avanzar tras el corte, y lo da como pendiente.
  - En el modo por defecto fallaron por aserción los tres escenarios de `lane apply`, en los dos modos de corte: 34 errores en `lane_relayfault_test.go:587` («figura pendiente pero avanzó») y `:595` («avanzó … pero no figura integrado ni sin verificar»), llamados desde `:1017`.
  - Entre ellos, el corte después de reenviar el 1.º `git merge` (k = 72 con un repo, k = 81 con dos), que es el `merge` que avanzó la rama.
- **Modo exhaustivo,** una vez (`YOBY_EXHAUSTIVE=1 go test -count=1 -run TestLaneRelayFaultMechanicalControl ./internal/commands/`): pasa en 349.9 s. Todos los k de 1 a N cortaron en los nueve escenarios y los dos modos.
- **Medición** (fuera del sandbox, `TMPDIR=/tmp`, `go test -count=1 -json ./...`; `TLRFMC` = `TestLaneRelayFaultMechanicalControl`). Los subtests de cada escenario corren en paralelo, así que sus tiempos se solapan; el tiempo real lo da el del paquete. Corrido solo, el test tarda 81 s en el modo por defecto (no se midió solo antes del cambio).
  - **15 tests más lentos, antes** (s):

    | s | Paquete | Test |
    | ---: | :--- | :--- |
    | 375.1 | `internal/commands` | `TLRFMC`/lane apply con 2 repos |
    | 358.8 | `internal/commands` | `TLRFMC`/lane apply con recuperación del lock |
    | 271.1 | `internal/commands` | `TLRFMC`/lane apply con recuperación del lock/cortes/después de reenviar |
    | 258.3 | `internal/commands` | `TLRFMC`/lane apply con recuperación del lock/cortes/antes de reenviar |
    | 255.5 | `internal/commands` | `TLRFMC`/lane apply con 1 repo |
    | 228.8 | `internal/commands` | `TLRFMC`/lane apply con 1 repo/cortes/antes de reenviar |
    | 228.2 | `internal/commands` | `TLRFMC`/lane apply con 1 repo/cortes/después de reenviar |
    | 205.0 | `internal/commands` | `TLRFMC`/lane apply con 2 repos/cortes/antes de reenviar |
    | 203.7 | `internal/commands` | `TLRFMC`/lane apply con 2 repos/cortes/después de reenviar |
    | 198.9 | `internal/commands` | `TLRFMC`/lane list con lanes abiertas y cerradas |
    | 198.8 | `internal/commands` | `TLRFMC`/lane open --resume |
    | 198.8 | `internal/commands` | `TLRFMC`/lane close con sesión activa y 2 repos |
    | 198.7 | `internal/commands` | `TLRFMC`/attach --lane |
    | 197.7 | `internal/commands` | `TLRFMC`/lane diff |
    | 196.7 | `internal/commands` | `TLRFMC`/lane open nuevo |

  - **15 tests más lentos, después** (s):

    | s | Paquete | Test |
    | ---: | :--- | :--- |
    | 126.7 | `internal/commands` | `TLRFMC`/lane apply con 2 repos |
    | 121.7 | `internal/commands` | `TLRFMC`/lane apply con recuperación del lock |
    | 104.5 | `internal/commands` | `TLRFMC`/lane apply con recuperación del lock/cortes/después de reenviar |
    | 104.1 | `internal/commands` | `TLRFMC`/lane apply con recuperación del lock/cortes/antes de reenviar |
    | 101.9 | `internal/commands` | `TLRFMC`/lane apply con 1 repo |
    | 95.7 | `internal/commands` | `TLRFMC`/lane apply con 1 repo/cortes/después de reenviar |
    | 95.0 | `internal/commands` | `TLRFMC`/lane apply con 1 repo/cortes/antes de reenviar |
    | 84.6 | `internal/commands` | `TLRFMC`/lane apply con 2 repos/cortes/antes de reenviar |
    | 84.2 | `internal/commands` | `TLRFMC`/lane apply con 2 repos/cortes/después de reenviar |
    | 64.0 | `internal/commands` | `TLRFMC`/lane list con lanes abiertas y cerradas |
    | 63.6 | `internal/commands` | `TLRFMC`/lane open --resume |
    | 63.5 | `internal/commands` | `TLRFMC`/lane close con sesión activa y 2 repos |
    | 63.5 | `internal/commands` | `TLRFMC`/attach --lane |
    | 63.1 | `internal/commands` | `TLRFMC`/lane open nuevo |
    | 63.1 | `internal/commands` | `TLRFMC`/lane diff |

  - **Paquetes** (s; los demás, menos de 5 s en las dos mediciones):

    | Paquete | Antes | Después |
    | :--- | ---: | ---: |
    | `internal/commands` | 463.8 | 226.3 |
    | `internal/sys/local` | 51.1 | 39.7 |
    | `internal/cli` | 49.5 | 28.0 |
    | `internal/identity` | 37.2 | 30.3 |
    | `internal/sys/git` | 32.7 | 26.2 |
    | `internal/workspace` | 29.9 | 21.4 |
    | `internal/sys/gitrelay` | 12.6 | 6.4 |
    | `internal/sys/docker` | 7.4 | 5.3 |
    | `internal/archtest` | 5.4 | 7.7 |
    | `internal/catalog` | 4.3 | 6.6 |
    | **suma** | 699.6 | 403.0 |
  - **Tests lentos fuera del relevo** (no se tocaron; los decide el planificador), antes → después: `TestIdentityAgentScenarios` (`internal/identity`) 37.1 → 30.3 s; `TestLaneDiffAndApplyCommands` (`internal/commands`) 28.5 → 26.9 s; `TestLaneHistoryScenariosWithRealGit` (`internal/workspace`) 28.2 → 20.2 s; `TestGitLaneIntegrateStep` (`internal/sys/local`) 27.3 → 22.9 s; `TestExecutorGitWorktreeAddUndoAndRemove` (`internal/sys/local`) 16.3 → 11.9 s.
- **Verificación** (fuera del sandbox, `TMPDIR=/tmp`, en serie):
  - `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `gofmt -l` (sin salida): correcto.
  - `go test -count=1 -timeout=30m ./...`: pasa (`commands` 117.0 s, `cli` 30.9 s, `sys/local` 35.1 s).
  - `go test -race -timeout=30m ./internal/commands/...`: pasa (156.4 s).
- **Tareas:** 5.1 y su línea de tests `[x]`.
- **Decisiones del planificador (Claude Code/Opus 5.5, 2026-12-17):**
  - **Se acepta cortar por tipo y aparición** en el modo por defecto. Es el mismo mensaje que el k absoluto de la base, pero no se corre cuando cambia la cantidad de `proc.read`, y cada k cortó al primer intento. El modo exhaustivo sigue con la posición absoluta. `design.md` lo recoge en "Dos modos".
  - **Se acepta la regla del último mensaje cuando es un `proc.read` repetido.**
  - **Los tests lentos fuera del relevo** (entre 12 y 30 s cada uno) no se tocan: ninguno domina un paquete, y `go test ./...` ya queda limitado por `commands`. Si `commands` sigue molestando, el próximo paso es armar el workspace de cada ejecución copiando una plantilla, como propuso el planificador. No entra en H9.
  - **Sin revisión propia para 5.1:** cambia solo un test y la mutación ya muestra que el modo por defecto detecta la recuperación rota. Se revisa junto con 5.2 y 5.3.

### Bloque 3 · Re-revisión 6 (OpenCode/GPT-6.3 Astra, 2026-12-17): APROBADO
- **Verificación acotada:** shell local de `main` (`3a91af9`), Linux amd64, Go 1.27.5, Git 2.56.1, `TMPDIR=/tmp`, en serie. Pasaron `go test -count=1 -timeout=30m ./internal/workspace/... ./internal/cli/...`, `go test -count=1 -timeout=30m -run 'Origin|Create|Open|Init' ./internal/commands/...`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (sin salida). Pruebas extra y mutaciones solo por overlay en `/tmp`. SHA-256 del diff salvo este handoff y de los archivos sin rastrear idénticos a los iniciales; índice sin cambios.
- **Cerrados y verificados:**
  - `B3R5-M1` · `internal/workspace/clones.go:55–74`, `internal/commands/origin.go:24–28,61–65`. Los cinco errores usan mensajes fijos y envuelven `ErrInvalidFileOrigin`; no interpolan el origen, host, usuario ni el error de `url.Parse`. `resolveCloneOrigins` solo agrega el nombre validado del repositorio. `TestR6Reject` comprobó mensaje, JSON, causa y ausencia de planes aplicados: `catalog.clone_failed` en `init` (`internal/commands/catalog.go:106–109`), `workspace.plan_failed` en `create`, `open` y `lane open` (`internal/commands/workspace.go:195–198`, `open.go:402–405`, `lane.go:919–922`) para lo que admite el catálogo; `catalog.invalid` prevalece para consultas, contraseñas y URL malformadas (`internal/catalog/repo.go:28–60`, `design.md:186`). Pasaron `TestLocalOriginPath` (`internal/workspace/create_test.go:333–365`) y el testscript (`internal/cli/testdata/script/init-url-con-credenciales.txtar:30–69`): salida 1, sin marcas en texto ni JSON y sin catálogo creado. Cumple «URL con credenciales» (`openspec/specs/catalogo/spec.md:36–38`).
  - `B3R5-B1` · `internal/workspace/clones.go:59–62,74`, `internal/commands/origin.go:32–35`, `internal/workspace/create_test.go:312–315,338–343`. `TestR6Delimiters` insertó `?` y `#` literales en cada posición tras `file://`, incluido el final: siempre rechazados. `TestR6Escaped` verificó con `create`, Git real y `GIT_TRACE2_EVENT` la URL reconstruida con `%3F` y `%23` y el contenido clonado desde rutas con ambos caracteres en medio y terminadas en `#`, `?` o `?#`.
- **Mutaciones:** las cuatro compilaron y fallaron por aserción. Para M1, reintroducir por separado la URL en los errores de usuario y consulta, o el texto de `url.Parse`, falló en `internal/workspace/create_test.go:363` y, con `GOFLAGS=-overlay=…` para el binario de `TestE2E`, en `init-url-con-credenciales.txtar:35,49,62` respectivamente (`R5_MARCA` en stderr). Para B1, volver a `RawQuery`/`ForceQuery`/`Fragment` aceptó `api.git#` con y sin `localhost` (`create_test.go:359`).
- **`B3R6-B1` · Bajo, comentario no bloqueante** · `internal/workspace/clones.go:56–58`. El comentario afirma que `net/url` no distingue ninguno de los dos delimitadores finales. **Reproducción:** `TestR6Delimiters` con `url.Parse("file://localhost/srv/api.git?")` da `ForceQuery=true` y `String()` conserva `?`; con `#` se pierde el delimitador. **Propuesta:** atribuir la pérdida solo al `#` final y explicar que se rechazan ambos literales por diseño. El comportamiento es correcto.
- **Decisión del planificador (Claude Code/Opus 5.5, 2026-12-17):** `B3R6-B1` corregido por el planificador en `internal/workspace/clones.go:56–59`, solo el comentario. Atribuye la pérdida al `#` final y deja claro que ambos literales se rechazan por diseño. El bloque 3 queda cerrado.

### Bloque 3 · Re-revisión 5 (OpenCode/GPT-6.3 Astra, 2026-12-17): RECHAZADO
- **Verificación acotada:** shell local de `main` (`3a91af9`), Linux amd64, Go 1.27.5, Git 2.56.1, `TMPDIR=/tmp`, en serie. Pasaron `go test -count=1 -timeout=30m ./internal/workspace/... ./internal/sys/local/... ./internal/commands/... ./internal/cli/...`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (sin salida). Pruebas extra y mutaciones solo en `/tmp` con `go test -count=1 -overlay`. SHA-256 del diff salvo este handoff y de los archivos sin rastrear idénticos a los iniciales; índice sin cambios.
- **Cerrados y verificados:**
  - `B3R4-M1` (origen interno y ruta efectiva) · `internal/workspace/clones.go:31–82`, `internal/commands/origin.go:24–34,54–83`, `internal/commands/workspace.go:195–198`, `open.go:402–405`, `lane.go:919–922`. La ruta decodificada se compara y de ella se reconstruye la URL. `internal/workspace/create_test.go:298–345,389–395`, `internal/commands/workspace_test.go:757–863`, `open_test.go:2974–3042`, `lane_test.go:823–831` y overlays `TestR5Reject`/`TestR5Clone`: `create`, `open` y `lane open` rechazan rutas internas con `%20`, `localhost`, espacios literales y `%2F` antes de aplicar planes. Git real y `GIT_TRACE2_EVENT` confirmaron el clon permitido y su argumento en los tres comandos, también `%252F` y `%2520` literales en `create`. Otra autoridad, usuario sin contraseña, `file://rel/api` y `#rama` dan `workspace.plan_failed`; `init` da `catalog.clone_failed` también para consultas. En `create` solo se ejecutó `git config --get` para la identidad del catálogo (`workspace.go:92`), nunca Git sobre el origen rechazado.
  - `B3R4-M2` · `internal/sys/local/clones.go:81–89,159–181`: solo registra el deshacer tras abrir con `O_DIRECTORY|O_NOFOLLOW`. `internal/sys/local/clones_test.go:241–280`, `internal/commands/open_test.go:2852–2890` y `TestR5OpenLink` por overlay: con el paso solo y al abrir sin `lanes/` con repos pendientes, sobreviven el archivo, el enlace y el contenido de destino. El overlay comprobó también el mismo inodo del enlace.
  - `B3R4-B1` · `internal/commands/lane_relayfault_test.go:973–983`: copia de `probeDaemon` y restauración con `t.Cleanup`, comprobada al salir de un subtest (`TestR5Probe`).
  - `B3R4-B3` · `internal/cli/testdata/script/lanes.txtar:5,38,43`: ambos comentarios identifican `fakedocker relevo`.
- **Mutaciones:** todas compilaron y fallaron por aserción. M1: comprobar sin decodificar y pasar la URL original permitió el clon interno (`internal/commands/workspace_test.go:801`, error `nil`; también `internal/workspace/create_test.go:324`); omitir solo la reconstrucción falló en `workspace_test.go:858` para `localhost` y espacio literal. M2: adelantar el deshacer eliminó archivo y enlace (`internal/sys/local/clones_test.go:268`, `internal/commands/open_test.go:2885`, `TestR5OpenLink`). B1: quitar la restauración falló en `TestR5Probe`. B3: reponer los comentarios anteriores falló en ambas líneas de `TestR5Script` (script leído con `go:embed` por overlay).
- **Hallazgos nuevos de la corrección de `file://`**, reproducidos sin carreras ni contenedor real:
  - **`B3R5-M1` · Medio, bloqueante.** `internal/workspace/clones.go:53–63`, `internal/commands/catalog.go:106–109`, `internal/cli/cli.go:181–192`. `TestR5InitMessages`: en un XDG vacío, `yoby init 'file://ana:R5_MARCA@localhost/catalog'` y `yoby init 'file:///srv/catalog?access_token=R5_MARCA'` devuelven código 1 y muestran `R5_MARCA` en texto y en el mensaje JSON de `catalog.clone_failed`. Con `%zz` en la ruta, el error de `url.Parse` repite la URL. Incumple «URL con credenciales» (`openspec/specs/catalogo/spec.md:36–38`). **Propuesta:** conservar el código y la causa tipada, omitir la URL cruda y el texto de `url.Parse` en el diagnóstico público; probar ambas salidas con contraseña, consulta y URL malformada.
  - **`B3R5-B1` · Bajo.** `internal/workspace/clones.go:53–65`, `internal/commands/origin.go:32–34`. `TestR5Reject` y `TestR5Clone`: `file:///…/api.git#` pasa al plan en los cuatro comandos; `create` publicó el repo `api.git` y la traza confirma que Git recibió la URL sin `#`. `u.Fragment` vacío no distingue el delimitador final de su ausencia (`design.md:183`). **Propuesta:** rechazar `#` literal también al final, conservando `%23`; cubrir ambos casos.
  - **`B3R5-B2` · Bajo, precedencia del diagnóstico.** `internal/catalog/repo.go:28–30`, `internal/commands/entities.go:97–100`, `workspace.go:79`, `open.go:186`, `lane.go:251`. `TestR5Reject`: con `url = "file:///srv/a.git?x=1"` o `?` final, los tres comandos devuelven `catalog.invalid` antes de Git, no el `workspace.plan_failed` pedido. Es el rechazo previo del catálogo (`openspec/specs/catalogo/spec.md:225–226`), no un origen aceptado. **Propuesta:** precisar esa precedencia en el diseño y probar el código observable en los comandos, manteniendo el rechazo de consultas.

- **Decisiones del planificador (Claude Code/Opus 5.5, 2026-12-17):**
  - **`B3R5-M1`:** se acepta. Lo introdujo la corrección de `B3R4-M1`: `fileOriginPath` pone la URL con `%q` y el texto de `url.Parse` en su error, y `yoby init` lo muestra tal cual. Incumple «URL con credenciales» (`catalogo`).
    - Ningún error de `fileOriginPath` incluye la URL ni el texto de `url.Parse`: se dice qué falla (autoridad, usuario, consulta o fragmento, URL no interpretable, ruta no absoluta) sin repetir el origen. Es el criterio de `catalog.ValidateRepoURL`. Se conservan `ErrInvalidFileOrigin` y el código `catalog.clone_failed` / `workspace.plan_failed`.
    - Tests: `yoby init` con `file://ana:MARCA@localhost/…`, `file:///…?access_token=MARCA` y una URL con `%zz` junto a `MARCA`. Ni el texto ni el `--json` contienen `MARCA`, y el código sigue siendo `catalog.clone_failed`.
  - **`B3R5-B1`:** se corrige, porque cuesta una línea y el diseño ya dice «sin fragmento». Una `#` o una `?` literales en un `file://` se rechazan en cualquier posición, también al final (`file:///…/api.git#`, `file:///…/api.git?`). `%23` y `%3F` siguen aceptándose. Se agregan los casos a `TestLocalOriginPath`.
  - **`B3R5-B2`:** no es un defecto. Una URL del catálogo con `?` la rechaza antes la validación del catálogo, con `catalog.invalid`, que es lo que pide «URLs de repositorio sin secretos». El planificador precisó esa precedencia en `design.md` ("Origen local › `file://`"). No hace falta código ni test nuevo.
  - **Tareas:** se reabre la 3.2. La 3.1 sigue `[x]`.
  - **Correcciones (Claude Code/Opus 5.5:implementador, 2026-12-17):**
    - **`B3R5-M1`** · `internal/workspace/clones.go:49–75` (`fileOriginPath`). Ningún error repite el origen ni el texto de `url.Parse`. Cada mensaje dice qué falla: «tiene consulta o fragmento; escribe `?` y `#` de la ruta como %3F y %23», «no se puede interpretar como URL», «no admite un usuario en la autoridad», «la autoridad debe ser vacía o localhost» y «no tiene una ruta absoluta». Ninguno muestra el host ni el usuario. Se conservan `ErrInvalidFileOrigin` (`clones.go:22`), envuelto con `%w`, y los códigos: `catalog.clone_failed` en `init` (`internal/commands/catalog.go:106–109`) y `workspace.plan_failed` en `create`, `open` y `lane open`.
      - **Agregado, a revisar:** `internal/commands/origin.go:62–65` (`resolveCloneOrigins`) envuelve el error con `repositorio <nombre>: %w`. Sin la URL, el mensaje de `create`, `open` y `lane open` no diría qué repo falla; en los planes, `cloneOrigin` ya lo hacía (`clones.go:86`).
      - **Resto del camino de `init`, revisado:** `absoluteLocalOrigin` (`origin.go:24–48`) solo repite el origen en el error de `os.Getwd`, al que solo llega una ruta relativa sin esquema. El fallo de Git (`catalog.go:113`) ya pasa por `local.RedactCredentials`. El `file://` reconstruido que recibe el plan no puede llevar usuario ni consulta, porque se rechazan antes.
    - **`B3R5-B1`** · `clones.go:56–61`: una `?` o una `#` literales se rechazan antes de `url.Parse`, en cualquier posición. `%23` y `%3F` siguen aceptándose. El rechazo cubre lo que antes miraban `RawQuery`, `ForceQuery` y `Fragment`, y por eso esas comprobaciones salen.
    - **Tests:**
      - `internal/workspace/create_test.go:298–366` (`TestLocalOriginPath`):
        - se aceptan `…api.git%23` → `…api.git#` y `…api.git%3F` → `…api.git?`;
        - se rechazan `…api.git#`, `…api.git?` y `file://localhost/…api.git#`;
        - en ocho rechazos con `R5_MARCA` (contraseña, usuario, otro host, host con puerto, token en la consulta, fragmento, y `%zz` con y sin credenciales), y en todos los demás rechazos, el mensaje no contiene `R5_MARCA`, `ana` ni `/srv/`.
      - `internal/cli/testdata/script/init-url-con-credenciales.txtar:30–69`, junto a «URL con credenciales» y con un XDG vacío: `yoby init` con `file://ana:R5_MARCA@localhost/catalog`, `file:///srv/catalog?access_token=R5_MARCA` y `file:///srv/R5_MARCA/%zz`. En texto y en `--json`: código 1 y ningún catálogo creado. En texto, el mensaje `origen file:// no admitido`; en JSON, `"code":"catalog.clone_failed"`. Ninguna salida contiene `R5_MARCA` (ni `ana`, en el caso con usuario).
    - **Mutaciones** (`go test -overlay` de `clones.go`, en `/tmp`). `TestE2E` compila el binario con `go build`, así que recibe el overlay por `GOFLAGS=-overlay=…`. Todas fallaron por aserción:
      - URL con `%q` en los errores de usuario y de autoridad: `create_test.go:363` en siete casos, y `init-url-con-credenciales.txtar:35`.
      - URL con `%q` en el error de consulta o fragmento: `create_test.go:363` en siete casos, y `.txtar:49`.
      - Texto de `url.Parse` en el error: `create_test.go:363` en los tres casos con `%zz`, y `.txtar:62`.
      - Rechazo de `?` y `#` vuelto a `RawQuery`/`ForceQuery`/`Fragment`, sin el `#` final: `create_test.go:359` para `…api.git#` y `file://localhost/…api.git#`. El testscript de `init` pasa con esta mutación, como se espera: una `#` final no filtra nada.
    - **Verificación** (fuera del sandbox, `TMPDIR=/tmp`, en serie):
      - `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `gofmt -l` (sin salida): correcto.
      - `go test -count=1 -timeout=30m ./...`: pasa (cli 48.5 s, commands 358.3 s, workspace 24.6 s).
      - `go test -race -timeout=30m ./internal/workspace/... ./internal/commands/...`: pasa (workspace 13.2 s, commands 403.8 s).
    - **Tareas:** 3.2 `[x]`.
  - **Decisión del planificador sobre las correcciones (Claude Code/Opus 5.5, 2026-12-17):** se acepta el agregado de `resolveCloneOrigins` (`repositorio <nombre>: %w`). Sin la URL en el error, el nombre del repo es lo que dice al usuario cuál corregir, y no expone nada.
  - **Ronda siguiente:** la re-revisión 6 se limita a `B3R5-M1` y `B3R5-B1`, incluido ese agregado.

### Bloque 3 · Re-revisión 4 (OpenCode/GPT-6.3 Astra, 2026-12-17): RECHAZADO
- **Verificación:** en la shell local de `main` (`3a91af9`), Linux amd64, Go 1.27.5 y Git 2.56.1, con `TMPDIR=/tmp`, en serie. Pasaron `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (sin salida), `go test -count=1 -timeout=30m ./...` y `go test -race -timeout=30m ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/... ./internal/cli/...` (`commands`: 82,831 s y 176,450 s, sin carreras).
  - Ambas mutaciones con `go test -count=1 -overlay` compilaron y fallaron **por aserción** en `TestLaneOpenSecondWorktreeCutReportsLeftovers`, en texto y JSON. Sin el envoltorio de la rama fallaron ambas variantes en `internal/commands/lane_relayfault_test.go:1086`; sin la combinación en `mapLaneRelayError` pasó la primera y falló la segunda en `:1074` (cero listas). Las pruebas adicionales indicadas abajo usaron solo overlays de test. Diff binario idéntico al inicial salvo este handoff, SHA-256 idénticos de los archivos sin rastrear e índice sin cambios.
- **Cerrados y verificados:**
  - `B3R3-M1` · `internal/commands/workspace.go:318–339`, `internal/commands/lane.go:333–367`: mismo formato con y sin reversión. Ambas ramas conservan el código clasificado y añaden los fallos solo si el original contiene `RollbackError` y la clasificación lo pierde. `TestReviewFormatting` comprobó también `docker.unavailable` con y sin conservación de la causa, fallos con y sin ruta y ausencia de duplicados.
  - `B3R3-M1-I1` · `internal/sys/local/worktree_steps.go:70–91`, `internal/commands/lane_relayfault_test.go:986–1106`: `%w` conserva `ErrRelay` y la cadena de `errors.Is`. En las dos variantes quedan `lanes/review/api/.git` y `refs/heads/lane/review` de `api`; su propia entrada en la única lista nombra `(rama lane/review)` en texto y JSON, independientemente de `shared`. Cumple «Fallo en el segundo worktree» para `api` (`openspec/specs/lanes/spec.md:240–242`).
- **Barrido final:** contrasté el diff y los archivos nuevos con el ADR-0021, el diseño, las tres deltas y los `[x]` de 3.1–3.4 y 4.1. Existen las pruebas y pasaron. Revisé serialización y reserva exclusiva, anclaje, publicación sin reemplazo, retiro, reintento y puntos de control, ramas y orígenes de `create`/`open`/`lane open` e `init`, topes de 1 y 4 MiB, reglas AST, ayuda, manejadores, scripts, Docker simulado y SIGTERM. `archtest` pasó en ambas suites; `os/exec` solo en `internal/sys/*`, `Apply` solo en `internal/commands`, ganchos de prueba `nil` en producción. No encontré `ErrRelay` degradado a estado de repo.
- **Altos nuevos:** ninguno.
- **Medios nuevos (funcionales, reproducidos sin carreras del contenedor):**
  - `B3R4-M1` · `internal/workspace/clones.go:21–24`, `internal/commands/origin.go:22–41,63–74`. **`create` acepta un origen interno si la raíz tiene un espacio codificado en la URL.** `TestReviewFileURL` con `WorkspaceCreateAt` y Git reales: la ruta directa bajo `r local/workspaces/anterior/repositories/api.git` dio `workspace.plan_failed`; la URL `file://` del mismo repo con `r%20local` creó el workspace y publicó `api` en `main`. Se compara la ruta sin decodificar y Git sí la decodifica. Con `file://localhost/…`, Git reconoce el origen, pero yoby antepone el directorio actual a `localhost/…` y da `workspace.create_failed`. Incumple «Origen local dentro de un workspace» (`openspec/changes/git-en-contenedor/specs/workspaces/spec.md:22–24`). **Propuesta:** separar autoridad y ruta de `file://`, decodificar la ruta una sola vez para comprobar el destino efectivo antes de planificar y conservar la URL equivalente para Git. Probar las dos formas y un origen permitido con espacios.
  - `B3R4-M2` · `internal/sys/local/clones.go:95–104,159–178`. **La preparación fallida borra un archivo anterior en `.yoby/clones`.** `TestReviewOpenWithoutLanes` con `openAt`, estructura y ejecutor reales y Docker simulado: al abrir un workspace sin `lanes/` y con repos pendientes, se creó `lanes/`, se rechazó `clones` por no ser carpeta y desapareció el archivo. `TestReviewClonesExistingFile` lo reprodujo con solo `PrepareClonesStep`: tras `EEXIST` registra el borrado antes de abrir la carpeta; al fallar la apertura, el deshacer hace `Unlinkat`. Incumple «Workspace creado antes de las lanes» (`openspec/specs/workspaces/spec.md:131–133`, conservar el contenido existente de las demás carpetas). **Propuesta:** si ya existía la entrada, comprobar primero que es una carpeta real antes de registrar su limpieza. Probar que sobreviven tanto el archivo como el propio enlace, además de su destino.
- **Bajos nuevos (guía):**
  - `B3R4-B1` · `internal/commands/lane_relayfault_test.go:972–978,1025–1031`: `setRelayProbe` usa reflexión y `unsafe` solo en test. La segunda variante cierra su sesión privada, pero no restablece `probeDaemon`. **Propuesta:** guardar el valor original por copia y restaurarlo con `t.Cleanup`.
  - `B3R4-B2` · `internal/sys/local/worktree_steps.go:60–63,70`, `internal/commands/lane.go:342–347`. **En la variante cancelada se omite `shared`.** Amplié el test por overlay: también quedan `lanes/review/shared/.git` y su rama. `worktree.pin` falla después del alta y antes de registrar el deshacer; al perderse la causa, solo aparecen `api` y el directorio padre. El escenario concreto exige informar `api`, que sí se cumple. **Propuesta:** registrar el diagnóstico de la ruta y la rama del alta ya confirmada cuando falla el pin, sin intentar un borrado sin identidad, y comprobarlo en ambos formatos.
  - `B3R4-B3` · `openspec/changes/git-en-contenedor/tasks.md:157,160`, `internal/cli/testdata/script/lanes.txtar:38,43`: 4.1 aún llama pendiente a `workspace-create.txtar` y el script describe las consultas como «sin Docker» pese a usar `fakedocker relevo`. **Propuesta:** actualizar esas notas para reflejar lo verificado.

- **Decisiones del planificador (Claude Code/Opus 5.5, 2026-12-17):**
  - **`B3R4-M1`:** se acepta. Incumple el escenario de la delta y deja a Git correr sobre un repo expuesto, que es justo lo que el ADR-0021 prohíbe al clonar.
    - `workspace.LocalOriginPath` (puro) interpreta un `file://` con `net/url`: la autoridad debe ser vacía o `localhost`, y devuelve la ruta **decodificada** (`u.Path`). Con otra autoridad, o una URL que no se pueda interpretar, es un error de plan (`workspace.plan_failed`), no un origen remoto.
    - `absoluteLocalOrigin` resuelve y comprueba esa ruta decodificada. A Git le pasa un `file://` reconstruido desde **la misma** ruta comprobada: `(&url.URL{Scheme: "file", Path: abs}).String()`. Se conserva la semántica de `file://`, y Git decodifica exactamente lo que se comprobó.
    - Tests: con una raíz con espacio, rechazar `file:///…r%20local/workspaces/…` y `file://localhost/…`; aceptar un origen permitido con espacios, en forma de ruta y de `file://`, y comprobar el argumento que recibe `git clone`; rechazar `file://otrohost/…`.
  - **`B3R4-M2`:** se acepta. Borra algo que existía antes del comando, el punto 2 del criterio de alcance. En `runPrepareClonesStep`, el deshacer se registra **después** de que `openSubdirAt(yobyFD, clonesDirName, …)` confirme una carpeta real. Si `clones` es un archivo o un enlace, el paso falla sin registrar nada. Tests: sobreviven tanto el archivo como el enlace (y el destino del enlace), con `PrepareClonesStep` solo y con `open` sobre un workspace sin `lanes/`.
  - **`B3R4-B1`:** se corrige: `setRelayProbe` guarda el valor original y lo restaura con `t.Cleanup`.
  - **`B3R4-B2`:** no se corrige en el bloque 3. Con cancelación durante la consulta al daemon, el worktree de `shared`, cuyo pin falló antes de registrar el deshacer, solo aparece en la causa clasificada, que se pierde. El escenario de la spec (informar `api`) se cumple. Queda como límite conocido en "Decisiones menores".
  - **`B3R4-B3`:** la nota de 4.1 de `tasks.md` la corrigió el planificador. El implementador corrige los comentarios de `lanes.txtar` (líneas 38 y 43): las consultas usan `fakedocker relevo`, no "sin Docker".
  - **Correcciones (Claude Code/Opus 5.5:implementador, 2026-12-17).**
    - **`B3R4-M1`:**
      - `internal/workspace/clones.go:31`: `LocalOriginPath` sigue siendo pura y ahora devuelve `(ruta, local, error)`. Un `file://` lo interpreta `fileOriginPath` (`:52`) con `net/url` y devuelve `u.Path`, la ruta decodificada.
        - **Rechazos:** una autoridad que no sea vacía ni `localhost` (también `localhost:22`), una URL que no se pueda interpretar y una ruta vacía. Todos dan un error que envuelve `ErrInvalidFileOrigin` (`:22`).
        - **Además (decisión de implementación, a revisar):** rechaza un usuario (`ana@localhost`) y una consulta o un fragmento. Como Git recibe la URL reconstruida, una `?` o una `#` sin codificar haría que se clonara otra ruta que la escrita, en silencio. El mensaje pide escribirlas como `%3F` y `%23`.
        - **Consecuencia:** un `file://` relativo (`file://rel/api`) ahora es la autoridad `rel` y se rechaza. Antes se resolvía contra la carpeta actual. Las rutas relativas sin `file://` siguen funcionando.
        - `cloneOrigin` (`:70`) propaga el error y `PlanCreate`/`PlanOpen` lo devuelven.
      - `internal/commands/origin.go:24`: `absoluteLocalOrigin` usa esa ruta. Para un `file://`, a Git le pasa `(&url.URL{Scheme: "file", Path: p}).String()` (`:34`), construido desde la misma `p` que comprueba `resolveCloneOrigins`. Un origen que no es `file://` no cambia.
      - Los tres llamadores (`workspace.go:195`, `open.go:402`, `lane.go:919`) ya mapeaban cualquier error a `workspace.plan_failed`. `yoby init` (`catalog.go:106`) sigue con `catalog.clone_failed`.
    - **`B3R4-M2`:** `internal/sys/local/clones.go:165–181`. En `runPrepareClonesStep`, el deshacer se registra después de que `openSubdirAt(yobyFD, clonesDirName, …)` confirme una carpeta real. Con un archivo o un enlace, el paso falla sin registrar nada.
    - **`B3R4-B1`:** `internal/commands/lane_relayfault_test.go:973`. `setRelayProbe` guarda una copia del valor original de `probeDaemon` y la restaura con `t.Cleanup`.
    - **`B3R4-B3`:** `internal/cli/testdata/script/lanes.txtar:38,43`. Los comentarios dicen que las consultas usan el relevo de `fakedocker relevo`.
    - **Tests:**
      - `TestLocalOriginPath` (`internal/workspace/create_test.go:298`), casos de tabla:
        - aceptados: `%20`, `localhost`, espacio sin codificar y `%3F%23%25` decodificados, y una ruta con `%20` literal, que no se toca;
        - rechazados con `ErrInvalidFileOrigin`: otro host, `localhost:22`, usuario, `file://rel/api`, consulta, fragmento, `file://`, `file://localhost` y `%zz`.
      - `TestPlanCreateOrigins` (`:389`): `file://rel/api` pasa del grupo de relativos a "rechaza un file:// con otra autoridad", con `ErrInvalidFileOrigin`.
      - `TestWorkspaceCreateFileOriginDecoded` (`internal/commands/workspace_test.go:757`), con `WorkspaceCreateAt`, Git real y raíz `…/r local` en `0700`:
        - Rechaza con `workspace.plan_failed`, sin aplicar ningún plan ni crear el workspace, y exige la causa exacta: `file:///…r%20local/workspaces/anterior/…` y `file://localhost/…` con `errOriginInWorkspaces`; `file://otrohost/…` con `ErrInvalidFileOrigin`. El repo de `anterior` es válido: sin la comprobación, Git lo clonaría.
        - Acepta un origen fuera de `workspaces/` con espacios en cuatro formas: ruta, `file://` con `%20`, `file://localhost` y `file://` sin codificar. Exige el clon y, con `GIT_TRACE2_EVENT` (`traceCloneURLs`, `:866`), el argumento literal de `git clone`: la ruta tal cual, o `file://` + la ruta con `%20`.
        - Nuevo auxiliar `createOriginEnvAt` (`:566`).
      - `internal/sys/local/clones_test.go:244`: "un clones que es un archivo/enlace sobrevive a la reversión", con `PrepareClonesStep` solo. Exige un `*StepError` directo del paso 0 y que se conserven el archivo con su contenido, el enlace con su destino y el archivo de detrás del enlace.
      - `TestOpenWithoutLanesKeepsClonesFile` (`internal/commands/open_test.go:2852`) es el escenario del revisor. `openAt`, la estructura y el clonado son reales (`cloneOnlyApplier`); el workspace no tiene `lanes/`, tiene los repos pendientes y `.yoby/clones` es un archivo. `open` falla por "no es una carpeta real", hubo `PrepareClonesStep` y el archivo sobrevive igual.
    - **Mutaciones** (`go test -count=1 -overlay` fuera del sandbox, con las dos rutas del repo; compilan y fallan por aserción, y sin overlay pasan):
      - **Ruta sin decodificar** (código anterior de `LocalOriginPath`):
        - `create_test.go:324,343`: los casos decodificados y los rechazos;
        - `workspace_test.go:801`: `%20` da `create_failed`, porque Git recibe `r%2520local`;
        - `workspace_test.go:803`: `localhost` y `otrohost` con otra causa;
        - `workspace_test.go:845`: no se clona `file://` ni `file://localhost`.
        - Con esta y la siguiente juntas (todo el código anterior) se reproduce el hallazgo: `:801` "error = <nil>", es decir, `create` clonó desde dentro de `workspaces/`.
      - **URL original a Git:** `workspace_test.go:858`. Git recibe `file://localhost/…` y la ruta sin codificar en lugar de la reconstruida.
      - **Deshacer registrado antes de `openSubdirAt`:**
        - `clones_test.go:268`: desaparecen el archivo y el enlace;
        - `open_test.go:2885`: desaparece `.yoby/clones`.
      - **Corrección del propio test:** en la primera pasada, la mutación de la ruta hacía fallar el rechazo de `%20` por `workspace.insecure_root`, no por el origen, porque el test dejaba la raíz en `0755`. Ahora el test la deja en `0700` y exige la causa exacta de cada rechazo.
    - **Verificación** (fuera del sandbox, `TMPDIR=/tmp`, en serie):
      - `CGO_ENABLED=0 go build ./...` y `go vet ./...` pasan.
      - `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sale vacío.
      - `go test -count=1 -timeout=30m ./...` pasa (`commands`: 280,181 s; `cli`: 36,548 s).
      - `go test -race -timeout=30m ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/...` pasa (`commands`: 339,904 s).
    - **`tasks.md`:** 3.1 y 3.2 marcadas `[x]`.
  - **Decisión del planificador sobre las correcciones (Claude Code/Opus 5.5, 2026-12-17):** se acepta la decisión de implementación de `B3R4-M1`. Rechazar usuario, consulta y fragmento evita que Git clone una ruta distinta de la comprobada, y un `file://rel/api` es ambiguo: nadie lo usaba, porque el origen relativo entró en este mismo cambio, y la ruta relativa sin `file://` sigue funcionando. `design.md` lo recoge en "Origen local › `file://`".
  - **Ronda siguiente:** la re-revisión 5 se limita a estos cambios, incluida esa decisión. No hay barrido nuevo; la re-revisión 4 ya lo hizo.

### Bloque 3 · Re-revisión 3 (OpenCode/GPT-6.3 Astra, 2026-12-16): RECHAZADO
- **Verificación:** en `main` (`3a91af9`), fuera del sandbox, Linux amd64, Go 1.27.5, Git 2.56.1, con `TMPDIR=/tmp`, en serie. Pasaron `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (sin salida), `go test -count=1 -timeout=30m ./...` y `go test -race -timeout=30m ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/... ./internal/cli/...` (`commands`: 347,424 s y 584,812 s, sin carreras).
  - Las seis mutaciones con `go test -count=1 -overlay` compilaron y fallaron **por aserción**: `formatWorkspaceStepError` en identidad perdió la ruta conservada y el fallo de limpieza en texto y JSON (`workspace_test.go:719`); en el segundo `Apply`, fallar antes de preparar, cambiar solo el tipo de paso conservando `EEXIST` o quitar solo el envoltorio de `EEXIST` fallaron en `clones_test.go:596`. Adelantar el mismo paso forzado falló en `:618` (índice 1 en vez de 5) y `:635` (0 en vez de 3).
  - Revisé el diff y los archivos sin rastrear. En producción, `os/exec` solo en `internal/sys/*`, aplicación de planes solo en `internal/commands` y ganchos `nil`; `//go:linkname` solo en el test, que restablece ambos ganchos con `t.Cleanup`. No encontré `ErrRelay` convertido en estado. SHA-256 idénticos al inicio para el diff binario salvo este handoff y para los archivos sin rastrear.
- **Cerrados y verificados:**
  - `B3R2-M1` · `internal/commands/workspace.go:241–258,318–341`, `workspace_test.go:657–725`: `git.identity_missing` conserva el código, usa `formatWorkspaceApplyError` con `RollbackError` y el texto anterior sin él. El test real exige causa, ruta de `retirados/` con la entrada preservada y `ENOTEMPTY` de `.yoby` en texto y JSON. `TestReviewCreateCodes` por overlay comprobó los cuatro códigos y mensajes con y sin reversión fallida. Ambos clonados pasan por `mapTargetApplyError` (`open.go:477,863–884`, `lane.go:929`); `LayersPlan` solo emite dos `ExecStep` sin deshacer ni `AlwaysSteps` (`internal/workspace/mise.go:279–298`). La excepción del relevo ocurre después del clonado.
  - `B3R2-B1` · `internal/sys/local/clones_test.go:62–72,593–598,618,635`: el reintento exige `KindPublishRepo` y `fs.ErrExist`; los otros dos casos exigen `*StepError` directo con `Index` y `Step` del último paso.
  - `B3R2-A1` · `internal/sys/local/clones.go:246–255,273–289`, `anchored.go:120–130`: fuera del modelo según `design.md:201`. `identityAt` cierra su descriptor temporal; `want` guarda `dev:ino` y solo se retienen los padres. No quedó retención parcial del clon.
- **Altos nuevos:** ninguno.
- **Medios nuevos:**
  - `B3R3-M1` · `internal/commands/lane.go:1157–1160,337–346`, `internal/sys/local/relay.go:152–155`, `internal/sys/docker/relay.go:448–455`, `docker.go:87–89`. **Cancelar la consulta al daemon oculta qué worktrees quedaron sin limpiar.** `TestReviewLaneClassification` por overlay, con `laneOpenAt`, Git y ejecutor reales y Docker simulado: tras crear `api`, corté el relevo en `worktree.pin` de `shared`. Falló el deshacer de `api` y comprobé que `lanes/review/api/.git` seguía en disco. El `RollbackError` de `Apply` contenía la causa y las rutas. Sin cancelar, llegaron al mensaje; al cancelar durante `docker info`, `ClassifyFailure` devolvió solo `context canceled` y `mapLaneRelayError` usó ese error como mensaje y causa. Se mantuvo `lane.git_container_failed`, pero desaparecieron las rutas y la rama en ambos formatos. Incumple `openspec/specs/lanes/spec.md:238–242`. **Propuesta:** si la clasificación no conserva el `RollbackError`, combinar el diagnóstico clasificado con el error original sin duplicarlo, manteniendo el código. Probar el corte del segundo repo con y sin cancelación durante la consulta y exigir causa, ruta y rama en texto y JSON.
- **Bajos nuevos:** ninguno.
- **Decisión del planificador (Claude Code/Opus 5.5, 2026-12-16):**
  - **`B3R3-M1`:** se acepta. No es de seguridad: es un diagnóstico perdido que incumple "Si falla la limpieza, SHALL informar lo que quedó" (`lanes`). La corrección va en un solo punto, para que cubra todos los comandos de lanes:
    - Extraer de `formatWorkspaceApplyError` un auxiliar que formatee solo los fallos de un `*local.RollbackError` (ruta y error de cada uno).
    - En `mapLaneRelayError`, en las dos ramas (`docker.unavailable` y `lane.git_container_failed`): si `err` contiene un `RollbackError` y `classified` ya no lo contiene, agregar al mensaje `; además falló la limpieza de: …` con ese auxiliar. El código sigue siendo el clasificado. Si `classified` todavía lo contiene, no se agrega nada, para no duplicar.
    - No se cambia `ClassifyError` ni `ClassifyFailure`.
  - **Incidencia `B3R3-M1-I1` (Claude Code/Opus 5.5:implementador, 2026-12-16).** Lo que pide el prompt contradice lo que puede dar la decisión: la variante 2 del test debe traer "la causa, la ruta y la rama de `api`", y la combinación decidida no puede traer la rama.
    - **Hecho, según la decisión:**
      - `internal/commands/workspace.go:329`: nuevo `formatRollbackFailures`, que formatea solo los fallos (ruta y error). `formatWorkspaceApplyError` (`:318`) lo usa y su salida no cambia.
      - `internal/commands/lane.go:342–350`: en las dos ramas que usan `classified`, `mapLaneRelayError` agrega el sufijo de `laneCleanupFailuresSuffix` (`:357`). El sufijo es `"; además falló la limpieza de: …"` si `err` trae un `RollbackError` y `classified` no; si no, es vacío. El código sigue siendo el clasificado. No toqué `ClassifyError` ni `ClassifyFailure`.
    - **Test:** `TestLaneOpenSecondWorktreeCutReportsLeftovers` (`internal/commands/lane_relayfault_test.go:986`). Usa `laneOpenAt`, Git y ejecutor reales y el relevo en proceso con el proxy existente.
      - El corte es en el `worktree.pin` de `shared`. Ese mensaje no trae ruta, así que se reconoce porque la orden `git` anterior corrió en `repositories/shared`.
      - Comprueba que quedan `lanes/review/api/.git` y la rama `refs/heads/lane/review` de `api`.
      - Exige `lane.git_container_failed`, una sola lista de fallos y, en texto y JSON, la causa, la ruta y la rama.
      - **Agregado al fake:** la sesión de `DialGitRelay` tiene una consulta al daemon que siempre responde, y el campo `probeDaemon` no es exportado. `setRelayProbe` (`:972`) lo reemplaza por reflexión (`reflect.NewAt` + `unsafe`), solo en el test. La consulta nueva cancela el contexto del comando y devuelve `ctx.Err()`, como hace `probeDaemon` cuando se cancela el contexto padre. No hay cambios en producción para esto.
    - **Resultado** (fuera del sandbox, `TMPDIR=/tmp`):
      - Variante 1 (sin cancelar): **pasa**.
      - Variante 2 (cancelando durante la consulta): conserva el código, la causa clasificada (`context canceled`), la ruta de `api` y una sola lista de fallos. **Falla** en `lane_relayfault_test.go:1077` (texto y JSON) porque falta `lane/review`. Mensaje: `falló el contenedor de Git de la lane: context canceled; además falló la limpieza de: <ws>/lanes/review/api (enviar worktree.undo_add: fallo en el relevo de git: escribir cabecera de marco: io: read/write on closed pipe); <ws>/lanes/review (directory not empty)`.
    - **Por qué:**
      - El fallo de deshacer de `api` (`internal/sys/local/worktree_steps.go:70–86`) tiene `Path` igual al worktree y `Err` igual al error del relevo; no nombra la rama.
      - En la variante 1 la rama aparece solo por coincidencia: viene en la causa, que es el paso de **`shared`** (`git_worktree_add …/lanes/review/shared (lane/review)`), y todas las ramas de la lane se llaman igual.
      - La decisión agrega solo los fallos y deja la causa clasificada, así que en la variante 2 no queda nada que nombre la rama.
      - Con un relevo cortado, la spec (`lanes`, "Fallo en el segundo worktree": "informa sus rutas y ramas") hoy no se cumple para la rama por sí misma. Se cumple solo por esa coincidencia.
    - **Estado del árbol:** el código y el test quedan como se describe arriba; la suite está en **rojo** solo por la variante 2. No hice la mutación ni la verificación completa.
    - **Opciones para el planificador:**
      - **(a) Recomendada.** Que el fallo de deshacer de un worktree nombre su rama. En `worktree_steps.go`, envolver el error de `git.UndoWorktreeAdd` con `%w` (conserva `ErrRelay`), por ejemplo `…; se conservan el worktree y la rama <rama>`. Así se informa la rama del repo que quedó, en las dos variantes y en todos los comandos, sin depender de la causa. Sale del "un solo punto" de la decisión: toca `sys/local`.
      - **(b)** Agregar en el sufijo también la causa original (`formatWorkspaceApplyError(err)` en lugar de solo los fallos). La rama seguiría apareciendo solo por la coincidencia con el paso de `shared`.
      - **(c)** Bajar la exigencia de la variante 2 a causa y ruta, sin la rama. Deja la spec cubierta solo por coincidencia.
  - **Decisión del planificador sobre `B3R3-M1-I1` (Claude Code/Opus 5.5, 2026-12-17):** opción (a). El error fue del prompt del planificador, que pidió la rama sin que la decisión pudiera darla. La rama es un dato del worktree que no se pudo revertir, así que la nombra su propio fallo de deshacer:
    - En `internal/sys/local/worktree_steps.go`, el *undo* de `runGitWorktreeAddStep` envuelve el error de `git.UndoWorktreeAdd` con `fmt.Errorf("%w (rama %s)", err, stepCopy.Branch)`. Se usa una redacción neutra, porque `UndoWorktreeAdd` puede haber retirado el worktree y fallado solo al borrar la rama. `%w` conserva `ErrRelay` y los demás `errors.Is`.
    - No cambia nada más: `mapLaneRelayError` y `laneCleanupFailuresSuffix` quedan como están.
    - La variante 2 del test exige la rama de `api` en el fallo de limpieza de `lanes/review/api` (no en cualquier parte del mensaje), en texto y JSON. La variante 1 exige lo mismo, para no depender de la coincidencia con la causa de `shared`.
  - **Corrección (Claude Code/Opus 5.5:implementador, 2026-12-17).**
    - `internal/sys/local/worktree_steps.go:76–91`: en el deshacer de `runGitWorktreeAddStep`, si `git.UndoWorktreeAdd` falla, devuelve `fmt.Errorf("%w (rama %s)", err, stepCopy.Branch)` (`:89`). No cambió nada más. Quedan como estaban:
      - `formatRollbackFailures` (`internal/commands/workspace.go:329`);
      - `mapLaneRelayError` (`internal/commands/lane.go:342–350`);
      - `laneCleanupFailuresSuffix` (`lane.go:357`).
    - **Tests existentes:** ninguno comparaba el texto exacto de ese error. No toqué ninguno. Los mensajes de `UndoWorktreeAdd` que ya nombran la rama (`internal/sys/git/repofiles.go:494–546`) ahora la repiten entre paréntesis. Es redundante, pero inofensivo.
    - **Test** `TestLaneOpenSecondWorktreeCutReportsLeftovers` (`internal/commands/lane_relayfault_test.go:986`):
      - Sigue exigiendo, en las dos variantes, el código, la causa, que quedan `lanes/review/api/.git` y la rama de `api`, y una sola lista de fallos (`:1074`).
      - Ahora exige `(rama lane/review)` dentro del fallo de `lanes/review/api` (`:1086`), en texto y JSON. `cleanupEntry` (`:1096`) aísla ese fallo en la lista: va desde `<ruta> (` hasta el fallo siguiente (`; <ws>/`) o el final. Así no depende de la causa de `shared`.
      - Ya no exige la rama en cualquier parte del mensaje.
    - **Mutaciones** (`go test -count=1 -overlay` fuera del sandbox, con las dos rutas del repo; compilan y fallan por aserción, y sin overlay pasan):
      - Sin el envoltorio de la rama en `worktree_steps.go`, fallan las dos variantes en `lane_relayfault_test.go:1086`, en texto y JSON. El fallo de `api` queda como `(enviar worktree.undo_add: fallo en el relevo de git: …)`, sin la rama.
      - Sin la combinación en `mapLaneRelayError` (sufijo vacío), falla solo la variante 2, en `:1074`: "la lista de fallos una sola vez, no 0", en texto y JSON.
    - **Verificación** (fuera del sandbox, `TMPDIR=/tmp`, una suite tras otra):
      - `CGO_ENABLED=0 go build ./...` y `go vet ./...` pasan.
      - `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sale vacío.
      - `go test -count=1 -timeout=30m ./...` pasa (`commands`: 78,901 s).
      - `go test -race -timeout=30m ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/...` pasa (`commands`: 109,879 s).
  - **Cierre de rondas:** la re-revisión 4 es la última del bloque 3. El revisor revisa B3R3-M1 y hace un barrido final del bloque. Después, solo bloquea un hallazgo Alto, o un Medio que incumpla un escenario de la spec y no dependa de una carrera del contenedor dentro de los montajes.

### Bloque 3 · Re-revisión 2 (OpenCode/GPT-6.3 Astra, 2026-12-16): RECHAZADO
- **Verificación:** en `main` (`3a91af9`), fuera del sandbox, Linux amd64, Go 1.27.5, Git 2.56.1, `TMPDIR=/tmp`, en serie. Pasaron `CGO_ENABLED=0 go build ./...` y `go vet ./...`; `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida.
  - `go test -count=1 ./...` y `go test -race ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/... ./internal/cli/...` agotaron por separado los 10 min en `TestLaneRelayFaultMechanicalControl` (dos repos y recuperación del lock). Los demás paquetes pasaron. Repetí solo `./internal/commands/...` con `-timeout=30m`: pasó con `-count=1` (480,549 s) y después con `-race` (808,585 s), sin carreras detectadas.
  - Las cuatro mutaciones con `go test -count=1 -overlay` compilaron y fallaron **por aserción**. Retirar a `clones/`: `clones_test.go:418,572,641`. Sin `Unlinkat`: `clones_test.go:243,606`, `workspace_test.go:344,633` y `workspace-create-falla.txtar:45` (overlay también en el build hijo). Con `removeAllAt` de `retirados/`: `clones_test.go:624,626`. Sin el control del último `Mkdir`: `clones_test.go:694`.
  - Revisé el diff y los archivos sin rastrear. En producción `os/exec` queda en `internal/sys/*`, solo `internal/commands` aplica planes y los ganchos son `nil`; solo los tests los asignan. No encontré `ErrRelay` degradado a estado. El clonado precede al relevo. SHA-256 idénticos al inicio para el diff binario salvo este handoff y para los archivos sin rastrear.
- **Cerrados y verificados según las decisiones del planificador:**
  - `B3R-A1` · `internal/sys/local/clones.go:142–185,309–369`, `target_clone.go:21–33`: antes de retirar, prepara `retirados/` anclada con `O_NOFOLLOW` y `0700`; si falla deja el repo publicado. Retiro directo a `<nombre>-<hex>` y reposición con `RENAME_NOREPLACE`. Lo ajeno no repuesto queda con ruta en el error del ejecutor. Sin marcas ni rescate en memoria; preparación y deshacer de clones solo barren `clones/`. Además del test del mismo plan, `TestReviewPlanOpenRetry` por overlay canceló antes del checkpoint, hizo imposible la reposición y repitió `ObserveForOpen` y `PlanOpen`: publicó `shared` y conservó ambas entradas.
  - `B3R-A1-I1` · `internal/sys/local/clones.go:334–351`: solo tras borrar el clon, `Unlinkat` con `AT_REMOVEDIR` ignora únicamente `ENOTEMPTY`, `EEXIST` y `ENOENT`; no se intenta en la rama ajena. Pasaron los tests de dos repos, contenido anterior y reversión limpia de `create` sin workspace ni registro. Con reposición imposible y fallo del segundo clon, `WorkspaceCreateAt` conservó ambas entradas e informó la ruta y `ENOTEMPTY` de `.yoby`.
  - `B3R-B1` · `internal/sys/local/executor.go:35,299–341`, `clones_test.go:676–701`: el gancho crea la carpeta entre observación y `Mkdir`; se exige `ErrDirExists`, `*StepError` directo, la carpeta con su contenido y el deshacer del paso anterior.
- **Altos nuevos:**
  - `B3R2-A1` · `internal/sys/local/clones.go:246–255,273–289,310–335`, `internal/sys/local/anchored.go:120–130`. **Un inodo reutilizado puede hacer que se borre una carpeta ajena.** La decisión de identificar el clon solo por `dev:ino` es insuficiente: `identityAt` cierra el descriptor y se retienen los padres, no el clon. En `open` o `lane open`, al cancelar antes de `repo:api`, otro proceso puede borrar el clon y recrear `repositories/api` entre el primer chequeo y el retiro. Si el sistema de archivos reutiliza el número, `sameEntry` acepta el reemplazo en `retirados/` y `removeAllAt` lo borra. No requiere acceso a `.yoby`. `TestReviewOpenRetireIdentity` con pasos de `PlanOpen` confirmó que no quedaba descriptor: en `/tmp` (tmpfs) se repuso la carpeta; simulando por overlay solo el número reutilizado en `fstat`, desapareció `ajeno.txt` sin error de limpieza. Por separado, `debugfs` sobre una imagen ext4 temporal reutilizó el inodo 14 al recrear el directorio. **Propuesta:** abrir el clon privado con `O_PATH|O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC`, obtener `want` con `fstat` y retener ese descriptor desde antes del rename hasta que deje de poder ejecutarse el undo, como `PinnedWorktree` (`internal/sys/git/repofiles.go:172–175`). Probar borrado y recreación, además del reemplazo por rename.
- **Medios nuevos:**
  - `B3R2-M1` · `internal/commands/workspace.go:244–245,311–324`, `internal/commands/result.go:28–33`. **`create` oculta el fallo de limpieza si el commit falla por identidad.** Reproducido con `TestReviewCreateRetired/identity` por overlay, `WorkspaceCreateAt` y Git reales: con `user.name` configurado y `GIT_AUTHOR_NAME=""` pasa la comprobación previa y falla el commit. Con la misma reposición imposible, el `RollbackError` contiene la ruta preservada y `ENOTEMPTY`, pero el mensaje solo muestra `git.identity_missing` y `Cause` no se serializa. Incumple `Sin workspaces a medio crear` (`openspec/specs/workspaces/spec.md:79`). **Propuesta:** conservar el código y usar `formatWorkspaceApplyError(err)` para el mensaje; exigir causa y ruta en texto y JSON.
- **Bajos nuevos:**
  - `B3R2-B1` · `internal/sys/local/clones_test.go:577–579,600–606,619–626`. Forcé por overlay un error antes de preparar `clones/` en el reintento y, aparte, en los tests de dos repos y contenido anterior. Los tres pasaron sin ejercitar el recorrido esperado. **Propuesta:** exigir `KindPublishRepo` y `fs.ErrExist` en el segundo `Apply`; en los otros dos, comprobar que el `*StepError` directo corresponde al último paso forzado.
- **Decisiones del planificador (Claude Code/Opus 5.5, 2026-12-16):**
  - **`B3R2-A1`:** **no se corrige; queda fuera del modelo de amenaza del ADR-0021.** Para que ocurra, el contenedor tiene que borrar el clon y crear otra carpeta en `repositories/api`, que está montada con escritura. Lo que yoby borraría lo creó el propio contenedor, en un lugar donde ya puede borrar cualquier cosa: no gana ningún poder nuevo. El error de origen fue del planificador: `design.md` decía "una entrada ajena nunca se borra", una promesa más fuerte que el ADR, y las rondas B3-A1, B3-A2, B3R-A1 y B3R2-A1 la persiguieron con carreras cada vez más finas. `design.md` fija ahora el criterio ("Alcance de la protección"): una reversión no actúa fuera de `repositories/<nombre>` y no borra ni reemplaza nada anterior al comando. Lo demás es de mejor esfuerzo. El código actual de `retirados/` se conserva tal cual (funciona y está probado), sin agregar retención de descriptores. Tampoco hay que abrir un fast-track para `anchored.go`, por el mismo motivo.
  - **`B3R2-M1`:** se acepta. Incumple `Sin workspaces a medio crear` ("informar la causa original y la ruta que quedó a medias").
    - Regla: en `create`, todo error de `Apply` que contenga un `*local.RollbackError` se informa con `formatWorkspaceApplyError(err)`, conservando el código: `git.identity_missing`, `identity.passphrase_required`, `workspace.dir_exists` o `workspace.create_failed`. Sin `RollbackError`, el mensaje no cambia.
    - El mensaje se serializa en `--json`, así que lleva la causa y la ruta en los dos formatos.
    - Revisar los mismos mapeos después de `Apply` en `open` (`commands/open.go`) y `lane open` (`commands/lane.go`), y aplicar la misma regla si alguno descarta los fallos de limpieza.
    - Test: el escenario del revisor (`GIT_AUTHOR_NAME=""` con `user.name` configurado, reposición imposible) exige `git.identity_missing` y, en el mensaje de texto y en el JSON, la causa, la ruta conservada en `retirados/` y el fallo de limpieza de `.yoby`.
  - **`B3R2-B1`:** se corrige como propone el revisor: en el segundo `Apply`, exigir `KindPublishRepo` y `fs.ErrExist`; en los tests de dos repos y de contenido anterior, exigir que el `*StepError` directo sea el del paso forzado.
- **Correcciones (Claude Code/Opus 5.5:implementador, 2026-12-16).**
  - **`B3R2-A1`: no se corrige**, según la decisión. Por error, había empezado a retener el descriptor del clon en `clones.go`; lo quité a mano antes de seguir y `runPublishRepoStep` vuelve a tomar `want` con `identityAt`. No se tocó `anchored.go` ni la lógica de `retirados/`.
  - **`B3R2-M1`** · `internal/commands/workspace.go:244–252`: en la rama de `git.identity_missing`, si el error contiene un `*local.RollbackError`, el mensaje es `formatWorkspaceApplyError(err)`; si no, sigue siendo `local.ErrMissingGitIdentity.Error()`.
    - Las ramas `identity.passphrase_required`, `workspace.dir_exists` y `workspace.create_failed` ya usaban `formatWorkspaceApplyError`, que sin `RollbackError` da lo mismo que `formatWorkspaceStepError`: no cambian.
    - El código se conserva en todas las ramas.
  - **Revisión de `open` y `lane open`:** sin cambios. Ninguno descarta los fallos de limpieza en el clonado.
    - El clonado de los dos pasa por `applyTargetPlan` → `mapTargetApplyError` (`internal/commands/open.go:863,874`; `lane.go:929`), que usa `formatWorkspaceApplyError` en todos sus códigos.
    - La estructura y `lanes/` también pasan por `mapTargetApplyError`.
    - `mapLaneRelayError` (`lane.go:333`) usa `err.Error()` o `%v`, y `RollbackError.Error()` ya incluye los fallos.
    - Fuera del clonado, `mapLayersError` (`open.go:839`) reemplaza el diagnóstico por la cola de mise si hay `CommandError`. Pero el plan de capas (`workspace.LayersPlan`) son dos `ExecStep` sin deshacer ni `AlwaysSteps`, así que ahí no puede haber `RollbackError`.
  - **Test de `B3R2-M1`:** `TestWorkspaceCreateIdentityFailureReportsCleanupFailures` (`internal/commands/workspace_test.go:657`).
    - Usa `WorkspaceCreateAt` con agente y Git reales, `user.name` en la configuración global y `GIT_AUTHOR_NAME=""`.
    - Reposición imposible con los ganchos de `sys/local`: antes del retiro aparta el repo y planta "primero"; después del retiro vuelve a ocupar el destino.
    - Exige `git.identity_missing`, un `RollbackError` y la entrada ajena en `.yoby/retirados/api-*`. En el mensaje de texto y en el JSON de `ErrorEnvelope` (ida y vuelta), exige la causa (`ErrMissingGitIdentity`), la ruta conservada en `retirados/` y el fallo de limpieza de `<ws>/.yoby` con `directory not empty`.
    - **Decisión de implementación, a revisar:** los ganchos de `sys/local` no son exportados y no hay API de prueba entre paquetes. El test los alcanza con `//go:linkname` (`workspace_test.go:647,650`, más `import _ "unsafe"`), solo en el archivo de test y sin tocar producción. La restricción de linkname de Go 1.23+ aplica solo a la biblioteca estándar.
    - Alternativas descartadas: un setter exportado en producción, que agrega API; el test en `sys/local` como `package local_test`, que tendría que rehacer el entorno de `commands`; un `inotify` concurrente, que no es determinista.
  - **`B3R2-B1`** (`internal/sys/local/clones_test.go`):
    - el segundo `Apply` de `TestUnpublishForeignEntrySurvivesSecondOpenApply` exige un `*StepError` de `KindPublishRepo` y `fs.ErrExist` (`:595`);
    - `TestUnpublishTwoReposLeavesNoRetiredZone` y `TestUnpublishKeepsPreviousRetiredContent` usan `assertForcedStepError` (`:62`; llamadas en `:618` y `:635`), que exige un `*StepError` directo cuyo `Index` y `Step` sean los del último paso, el forzado.
  - **Mutaciones** con `go test -count=1 -overlay` (las dos rutas del repo en el overlay), sin tocar el árbol. Todas compilan y fallan por aserción; sin overlay pasan.
    - `formatWorkspaceStepError` en la rama de identidad: `workspace_test.go:719`, en texto y JSON (faltan la ruta de `retirados/`, `.yoby (` y `directory not empty`).
    - Un fallo forzado antes de la preparación en el segundo `Apply`: `clones_test.go:597`.
    - Un fallo forzado tras `PrepareClones` en el test de dos repos: `:619` (falló el paso 1, no el 6).
    - Un fallo forzado al inicio en el de contenido anterior: `:636` (falló el 0, no el 4).
  - **Verificación** (fuera del sandbox, `TMPDIR=/tmp`, en serie):
    - `CGO_ENABLED=0 go build ./...` y `go vet ./...` correctos; `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida;
    - `go test -count=1 -timeout=30m ./...` en verde (`commands`: 80,863 s);
    - `go test -race -timeout=30m ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/...` en verde (`commands`: 112,816 s).
  - **tasks.md:** 3.1 y `Tests: internal/sys/local/clones_test.go` marcados `[x]`.

### Bloque 3 · Re-revisión (OpenCode/GPT-6.3 Astra, 2026-12-16): RECHAZADO
- **Verificación:** en `main` (`3a91af9`), fuera del sandbox, Linux amd64, Go 1.27.5, Git 2.56.1 y `TMPDIR=/tmp`. `CGO_ENABLED=0 go build ./...` y `go vet ./...` correctos; `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida. Al correr en paralelo la suite y `-race`, ambas agotaron los 10 min en `internal/commands` (`TestLaneRelayFaultMechanicalControl`). Por separado pasaron `go test -count=1 ./...` y `go test -race ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/... ./internal/cli/...` (`commands`: 306,680 s y 391,764 s respectivamente), sin ampliar el plazo.
  - Inspeccioné el diff y los archivos nuevos de 3.1–3.4 y 4.1. En producción `os/exec` queda en `internal/sys/*`, solo `internal/commands` aplica planes y los tres ganchos son `nil` (solo `clones_test.go` los instala y retira). No encontré `ErrRelay` convertido en estado; el clonado precede al relevo.
  - Mutaciones aisladas con `go test -count=1 -overlay` (rutas lógicas de `go env GOMOD`): quité la comparación tras publicar (A1), el rescate y la marca y, aparte, solo la marca (A2), la exclusividad de `wsDir` y, aparte, su control en el ejecutor (M1); repuse `filepath.Join` (M2) y `Lstat` por ruta completa (M3). Todas compilaron y fallaron por aserción; sin overlays los mismos tests pasaron. Diff idéntico salvo este handoff y SHA-256 idéntico en los archivos sin rastrear.
- **Cerrados y verificados según las decisiones del planificador:**
  - `B3-A1` · `internal/sys/local/clones.go:286–306,336`: compara el `dev:ino` privado antes de registrar el deshacer. Los deshacer de clonado y preparación solo limpian `clones/`; el reemplazo en `repositories/` sobrevive. Sin la comparación falla `clones_test.go:360`.
  - `B3-A2` · `internal/target/resolve.go:74–75`, `internal/workspace/{create.go:112–113,compose.go:318–319,open.go:262–282,clones.go:75–91}`: los tres flujos forman `<RootDir>/workspaces/<id>/.yoby/clones/<nombre>-<nonce>` sin resolver la raíz. Coinciden la marca, `s.Dir` y el padre de `untouchableIn`. El rescate anclado crea `rescatados/` con `0700`, informa la ruta y queda fuera de la limpieza. Fallaron ambos subtests (`clones_test.go:395,428,431`); sin marcar, solo el segundo (`:428`). El límite al siguiente `Apply` es `B3R-A1`.
  - `B3-M1` · `internal/sys/local/executor.go:297–336`: tanto la existencia observada como `EEXIST` en el último `Mkdir` cortan antes del deshacer y de preparar clones. `workspace.dir_exists` y JSON de ida y vuelta correctos. Dos planes observan libre el mismo ID y el segundo aplica con el primer clon en disco; sin exclusividad se pierde ese clon (`workspace_test.go:741`); sin control falla `clones_test.go:448`.
  - `B3-M2` · `internal/commands/origin.go:37–41,55–72`: se conserva `enlace/../api`. Con `Join`, `open_test.go:2988` obtiene `nil` en lugar de `workspace.plan_failed`. En un caso permitido comprobé el argumento literal de `git clone` con `GIT_TRACE2_EVENT`.
  - `B3-M3` · `internal/workspace/open.go:91–107`, `checkout.go:111–155`, `observer.go:56–83`: desde la raíz se abre cada carpeta con `O_NOFOLLOW`. La entrada final usa `openat(O_PATH|O_NOFOLLOW)` + `fstat`, equivalente aquí a `fstatat(AT_SYMLINK_NOFOLLOW)`; basta `Exists`. Con `Lstat` observó los dos repos ajenos sin error (`open_test.go:448,451`).
  - `B3-M4` · Aceptado sin cambio: solo `create` consume la rama (`internal/commands/workspace.go:232,260`); `open.go:543–546` y `lane.go:933–935` recogen nombres. 3.2 lo aclara.
  - `B3-B1` · `internal/archtest/target_access_test.go:125–144,373–375`: valida la ruta decodificada antes de descartar `_` o `.`. Pasaron las mutaciones de import en blanco y dot import crudo (`:307,458`).
  - `B3-B2` · `internal/workspace/repo_format_test.go:46` y `checkout_test.go:80`: topes propios `1 << 20` y `4 << 20`, independientes de producción.
  - `B3-B3` · `internal/sys/local/clones_test.go:216`: la aserción directa `err.(*StepError)` excluye `*RollbackError`.
- **Altos nuevos:**
  - `B3R-A1` · `internal/sys/local/clones.go:223,383–385`, `internal/sys/local/executor.go:220–233`, `internal/workspace/open.go:262,282`. **El reintento borra una entrada ajena.** Reproducido con `TestReviewPlanOpenRetry` (overlay solo de test, pasos de clonado de dos `PlanOpen` reales). Con `api` y `shared` pendientes, cancelar tras publicar `api` dispara la reversión antes del checkpoint. Si fallan reposición y rescate como en el segundo subtest de A2, el primer `Apply` preserva e informa `clones/api-abc`. Al reabrir para clonar `shared`, la marca en memoria se perdió y la preparación borra `api-abc/ajeno.txt`. Afecta a `open` y `lane open`. La decisión de proteger solo los deshacer de esa ejecución es insuficiente. **Propuesta:** retirar a una zona privada fuera del barrido de `clones/`; si no puede garantizarse esa ubicación, no retirar. Probar la conservación tras dos aplicaciones.
- **Medios nuevos:** ninguno.
- **Bajos nuevos:**
  - `B3R-B1` · `internal/commands/workspace_test.go:705–737`, `internal/sys/local/clones_test.go:437–453`: los dos tests siguen verdes si se quita solo el control del último `Mkdir` (`executor.go:314–316`), porque `missingDirs` ya ve la carpeta. Simulé la observación obsoleta con otro overlay: el código actual sí rechazó el `EEXIST` y sin ese control fallaron ambos tests. **Propuesta:** forzar en un test la creación entre `missingDirs` y `Mkdir`, y exigir `ErrDirExists` y la conservación de la entrada.
- **Decisiones del planificador (Claude Code/Opus 5.5, 2026-12-16):**
  - **`B3R-A1`:** se acepta. Proteger la entrada ajena con una marca en memoria no sirve, porque la siguiente aplicación no la ve. La zona de retiro sale de `clones/`:
    - El *undo* de `PublishRepoStep` retira `repositories/<nombre>` directamente a `.yoby/retirados/<nombre>-<aleatorio>` con `RENAME_NOREPLACE`. Ya no lo devuelve a `clones/<clon>`.
    - `.yoby/retirados/` se crea con `0700` o, si existe, se abre anclada (`O_NOFOLLOW`) y se le aplica `fchmod(0700)` **antes** de retirar. Si no se puede, no se retira nada: el repo publicado queda en su sitio y el error lo dice.
    - Si lo retirado es el clon (mismo `dev:ino`), se borra en `retirados/`. Si es ajeno, se repone sin reemplazar; si no se puede, queda en `retirados/` y el error informa la ruta.
    - Se eliminan `runState.untouchable`, `markUntouchable`, `isUntouchable`, `untouchableIn`, el `keep` de `removeChildrenAt`, la comprobación del *undo* del clonado (`target_clone.go`) y `rescue`. `.yoby/rescatados/` se renombra a `.yoby/retirados/`.
    - Ni `PrepareClonesStep` ni su *undo* tocan `retirados/`. ~~No se limpia sola~~ (corregido por la decisión sobre `B3R-A1-I1`: el undo la quita si queda vacía). Lo que quede ahí es ajeno o un borrado fallido, y se informó.
    - Tests: el escenario de `TestReviewPlanOpenRetry` (dos `Apply` del mismo plan de `open`, con reposición imposible) conserva la entrada tras la segunda aplicación; y `retirados/` ocupada por un archivo deja el repo publicado intacto.
  - **`B3R-B1`:** se acepta. Un gancho de test `nil` en producción entre `missingDirs` y el `Mkdir` del `MkdirStep` crea la carpeta con contenido; el test exige `ErrDirExists`, que la carpeta y su contenido sigan y que la reversión no la toque.
- **Correcciones (Claude Code/Opus 5.5:implementador, 2026-12-16).** Las líneas son las actuales, tras aplicar la decisión sobre `B3R-A1-I1`; las de las mutaciones y la verificación de esta entrada, las de esa corrida.
  - `B3R-A1` · `internal/sys/local/clones.go:309` (`unpublish.run`): si `repositories/<nombre>` no conserva `want`, error sin tocar nada. Antes de retirar, `openRetired` (`:356`) crea `.yoby/retirados/` con `0700` (`Mkdirat` sobre `.yoby` anclada, tolera `EEXIST`), la abre con `O_NOFOLLOW` y le aplica `fchmod(0700)`; si falla, no retira y el error lo dice (`:313`). Retira con `RENAME_NOREPLACE` a `retirados/<nombre>-<hex>` (`:328`). Si es el clon, lo borra ahí (`:334`). Si es ajeno, lo repone sin reemplazar; si no puede, queda en `retirados/` y el error da la ruta (`:348`). Se eliminaron `runState.untouchable`, `markUntouchable`, `isUntouchable`, `untouchableIn`, `rescue`, el `keep` de `removeChildrenAt` (`:118`) y los campos `state`, `clonesFD` y `clone` de `unpublish`. El undo de `PrepareClonesStep` vuelve a retirar `clones/` entera (`:170`) y el del clonado solo hace `os.RemoveAll` (`target_clone.go:29`). `rescuedDirName`/`rescatados` → `retiredDirName`/`retirados` (`:48`). Se conservan los tres ganchos; `unpublishBeforeRetireHook` corre ahora después de preparar `retirados/` y justo antes del rename.
  - Tests (`internal/sys/local/clones_test.go`):
    - `TestUnpublishNeverDeletesForeignEntry` (`:391`): el subtest de reposición imposible (`:404`) deja la entrada en `.yoby/retirados/api-*`, con `0700`, y una preparación posterior no la toca. El subtest de rescate imposible ya no aplica; lo reemplaza "lo ajeno que se puede reponer vuelve a repositories" (`:438`). "Deshacer con el repo intacto" exige además que no quede `retirados/` (ver la corrección de `B3R-A1-I1`).
    - `TestUnpublishForeignEntrySurvivesSecondOpenApply` (`:536`), el escenario del revisor. `workspace` se importa desde el test de `sys/local` sin ciclo. `openCloneSteps` arma un `PlanOpen` real (catálogo en disco, `api` y `shared` pendientes, orígenes locales, `AgentAlive: true`) y conserva solo `PrepareClones`, `GitClone`, `GitSwitchBranch`, `PublishRepo` y los `Checkpoint` `repo:*`, sin estructura, agente ni compose. `publishAfterRenameHook` cancela el contexto tras publicar `api`. Usa `shortClonesFixture` (raíz con `os.MkdirTemp`) porque `PlanOpen` rechaza un socket de agente de más de 107 bytes bajo `t.TempDir()`.
    - `TestUnpublishWithoutRetiredZoneKeepsPublishedRepo` (`:631`): `.yoby/retirados` es un archivo, `repositories/api` sigue siendo el clon (`git rev-parse HEAD`), el archivo sigue y el error nombra ambas rutas.
    - `B3R-B1` · gancho `mkdirAfterObserveHook` (`internal/sys/local/executor.go:35`, llamado en `:306`, `nil` en producción). Test: `TestMkdirExclusiveCreatedAfterObservation` (`clones_test.go:676`), con un paso previo con deshacer para que corra la reversión: `ErrDirExists`, `*StepError` directo, la carpeta y su archivo siguen y el paso previo se deshizo.
  - **Mutaciones**, con `go test -overlay` fuera del sandbox. Todas compilan y fallan por aserción; sin overlay pasan.
    - Código anterior (`clones.go`, `executor.go` y `target_clone.go` previos, más la variable del gancho nuevo): fallan `:419`, `:584` y `:599`.
    - Código anterior con el rescate bloqueado, que es el escenario exacto del revisor: la segunda aplicación borra la entrada ajena (`:581`).
    - Zona de retiro dentro de `clones/` (`retiredDirName = "clones"`): fallan `:419`, `:573` y `:599`.
    - Sin el control del último `Mkdir` (`executor.go:319`): falla `:652`.
  - **Verificación** (fuera del sandbox, `TMPDIR=/tmp`, una suite tras otra): `CGO_ENABLED=0 go build ./...` y `go vet ./...` correctos; `gofmt -l` sin salida.
    - **`go test -count=1 ./...` FALLA** en `internal/commands` (`TestWorkspaceCreateValidationsAndDefaults/falla_el_segundo_clonado…`, `workspace_test.go:344`; `TestWorkspaceCreateUndoesPublishedRepoOnLaterFailure`, `:633`) y en `internal/cli` (`TestE2E/workspace-create-falla`, `workspace-create-falla.txtar:45`).
    - `-race` sobre `sys/local`, `workspace`, `commands` y `archtest`: fallan los mismos dos de `commands`; el resto en verde.
  - **Contradicción (`B3R-A1-I1`, hallazgo del implementador).** En `create`, cuando falla algo después de publicar, el undo de `PublishRepoStep` crea `.yoby/retirados/` y borra ahí el clon, así que la carpeta queda vacía. Como "ni `PrepareClonesStep` ni su undo tocan `retirados/`" y "no se limpia sola", el undo del `MkdirStep` de `.yoby` falla con `ENOTEMPTY`, y en cadena fallan los de `workspaces/<id>` y `workspaces/`.
    - Resultado: `workspace.create_failed` con fallo de limpieza y el workspace a medio crear (`.yoby/retirados/` vacía). Contradice el escenario `Sin workspaces a medio crear` y "La reversión de `create` retira `.yoby/clones/`" (tasks 3.1).
    - En `open` y `lane open` solo queda una `retirados/` vacía, sin error.
    - No improviso una solución. Opciones para el planificador:
      - (a) tras borrar el clon, el undo de la publicación hace `unlinkat(AT_REMOVEDIR)` de `retirados/`, que solo la quita si está vacía (con algo ajeno dentro, `ENOTEMPTY` la conserva);
      - (b) el plan de `create` registra un deshacer propio que quita `retirados/` solo si está vacía;
      - (c) aceptar `retirados/` vacía en `create` y cambiar el escenario.
  - **tasks.md:** en esa corrida, 3.1 y `Tests: internal/sys/local/clones_test.go` quedaron `[ ]` porque la suite no pasaba. Lo resuelve la corrección de `B3R-A1-I1`.
- **Decisión del planificador sobre `B3R-A1-I1` (Claude Code/Opus 5.5, 2026-12-16):** opción (a). Fue un error de la decisión anterior: "no se limpia sola" dejaba una `retirados/` vacía que impide la reversión de `create`.
  - En `unpublish.run`, después de borrar el clon con éxito, `unlinkat(yobyFD, "retirados", AT_REMOVEDIR)` sobre el descriptor anclado de `.yoby`. `ENOTEMPTY` (y `EEXIST`, que Linux también puede dar) significa que dentro hay algo ajeno o de otro retiro: se conserva y no es error. `ENOENT` tampoco es error. Cualquier otro error se informa.
  - Si lo retirado es ajeno y queda en `retirados/`, no se intenta quitarla. En `create`, el undo de `.yoby` fallará entonces con `ENOTEMPTY` y la limpieza informará el fallo. Es lo correcto: hay datos ajenos conservados y la ruta ya se informó.
  - Se descarta (b) porque duplica el mismo `rmdir` en otro sitio, y solo en `create`. Se descarta (c) porque contradice el escenario `Sin workspaces a medio crear`.
  - Tests: "deshacer con el repo intacto" exige que `retirados/` **no exista** después; el subtest de reposición imposible exige que `retirados/` siga, con la entrada; y vuelven a pasar los tres que fallaban (`workspace_test.go:344`, `:633` y `workspace-create-falla.txtar:45`).
- **Corrección de `B3R-A1-I1` (Claude Code/Opus 5.5:implementador, 2026-12-16).**
  - `internal/sys/local/clones.go:341`, en `unpublish.run`: después de borrar el clon con éxito en `retirados/`, se llama a `unix.Unlinkat(yobyFD, retiredDirName, AT_REMOVEDIR)` sobre el descriptor anclado de `.yoby`.
    - `ENOTEMPTY`, `EEXIST` y `ENOENT` no son error. Cualquier otro error se informa.
    - Con lo ajeno que queda en `retirados/` (`:348`) no se intenta quitarla.
    - No se agregó limpieza en ningún otro sitio.
  - Tests (`internal/sys/local/clones_test.go`):
    - "deshacer con el repo intacto" (`:243`): `.yoby/retirados` no existe;
    - `TestUnpublishTwoReposLeavesNoRetiredZone` (`:589`), nuevo: dos repos propios revertidos en la misma aplicación; `*StepError` directo y al final no existe `retirados/`;
    - `TestUnpublishKeepsPreviousRetiredContent` (`:612`), nuevo: `retirados/` con algo ajeno de antes; el undo del clon propio la conserva con ese contenido y sin error de reversión;
    - el subtest de reposición imposible (`:404`) y `TestUnpublishForeignEntrySurvivesSecondOpenApply` (`:536`) siguen exigiendo la entrada ajena en `retirados/`.
    - Vuelven a pasar `TestWorkspaceCreateValidationsAndDefaults/falla_el_segundo_clonado…` y `TestWorkspaceCreateUndoesPublishedRepoOnLaterFailure` (`internal/commands/workspace_test.go:344,633`) y `TestE2E/workspace-create-falla` (`internal/cli`). Exigen que la carpeta del workspace no exista, que es el estado del escenario `Sin workspaces a medio crear`; ninguno pide un estado concreto de `.yoby/`.
  - **Mutaciones** (overlay fuera del sandbox; compilan, fallan por aserción y sin overlay pasan):
    - **Sin el `Unlinkat`** fallan:
      - `clones_test.go:243` y `:606`;
      - `workspace_test.go:344` y `:633`;
      - `workspace-create-falla.txtar:45`. El `go build` hijo del E2E corre desde `/mnt/SSD-Linux/…`, otra ruta del mismo repo: el overlay necesita las dos rutas y pasa por `GOFLAGS=-overlay=…`.
    - **Con `removeAllAt` de `retirados/` en su lugar** falla `clones_test.go:624` (y `:626`).
  - **Verificación** (fuera del sandbox, `TMPDIR=/tmp`, una suite tras otra):
    - `CGO_ENABLED=0 go build ./...` y `go vet ./...` correctos; `gofmt -l $(git ls-files -co --exclude-standard '*.go')` sin salida;
    - `go test -count=1 ./...` en verde (`commands`: 79,955 s);
    - `go test -race ./internal/sys/local/... ./internal/workspace/... ./internal/commands/... ./internal/archtest/...` en verde (`commands`: 130,270 s).
  - **tasks.md:** 3.1 y `Tests: internal/sys/local/clones_test.go` marcados `[x]`.

### Bloque 3 · Revisión (Antigravity/Gemini 4 Neon, 2026-12-16): RECHAZADO
- **Verificación:** revisé el diff de 3.1–3.4 y 4.1, incluidos los archivos nuevos, contra el diseño, el ADR-0021 y la especificación de workspaces. Seguí los planes, el alcance del candado y el orden del rollback. Confirmé por inspección el `fchmod(0700)` sobre la carpeta existente, `RENAME_NOREPLACE` con `EEXIST`, el clonado y el cambio de rama privados, la ocupación por archivo o enlace, y los límites de 1 MiB y 4 MiB con lectura de tope+1 y error sin datos. La dependencia directa de `x/sys` corresponde a `unix.Renameat2`. Comprobé la lista de símbolos, la detección de accesos prohibidos con alias y de dot imports en los archivos cubiertos (con la salvedad de B3-B1 para la regla de permisos), la exclusión de tests, los cuatro archivos que otorgan permiso, el traslado de los tres auxiliares a `open.go` y las mutaciones existentes. Revisé `privdir`, los escenarios del script, la ayuda y la ausencia de una vía de escape para Git de lanes. En el diff revisado no encontré un `ErrRelay` degradado a estado u otro código ni `os/exec` de producción fuera de `internal/sys/*`. Para `init`, el diseño de 3.2 pide resolver el relativo y no le asigna la comprobación de la raíz del target. Fuera del sandbox, con `TMPDIR=/tmp` y un overlay temporal, la prueba puntual `TestReviewB3RelativeOriginWithSymlinkParent` reprodujo B3-M2. Usé revisión estática para los otros hallazgos y no repetí la suite.
- **Altos:**
  - `B3-A1` · `internal/sys/local/clones.go:223–256`: si entre el rename y `identityAt(reposFD, s.Name)` el contenedor aparta el clon y coloca otra entrada, y luego falla el commit de `create`, el rollback toma como propio el inodo ajeno y lo borra. Capturar y retener la identidad del clon en privado **antes** de publicar y usarla en el rollback. Cubrir el reemplazo inmediatamente después del rename. El test actual sustituye el destino después de que termina `runPublishRepoStep`.
  - `B3-A2` · `internal/sys/local/clones.go:265–278`, `internal/sys/local/target_clone.go:20–29`: si la entrada cambia entre el primer chequeo y el rename del rollback, la segunda comprobación detecta el cambio. Si entretanto se vuelve a ocupar el destino, la reposición falla con `EEXIST` y el repo ajeno queda en el nombre privado. El ejecutor continúa con el undo del clonado y el de preparación, que borran ese nombre o la carpeta entera. Preservar la entrada ajena aunque falle su reposición y excluirla de las limpiezas del rollback y de la preparación siguiente.
- **Medios:**
  - `B3-M1` · `internal/commands/workspace.go:201–235`, `internal/sys/local/clones.go:140–163`: `open` y `lane open` comparten el candado durante la aplicación. `create` no lo toma. Dos `create` del mismo ID pueden planificar antes de que exista el directorio. El segundo tolera que el primero lo haya creado y puede vaciar `.yoby/clones` mientras el primero clona, o retirarlo durante su rollback. Serializar también `create` desde la comprobación de existencia hasta el final de la aplicación y el rollback, o reservar en exclusiva el directorio antes de tocar los clones. Probar dos creaciones concurrentes.
  - `B3-M2` · `internal/commands/origin.go:30–38`: desde el cwd, un origen relativo con enlace seguido de `..` cambia de significado porque `filepath.Join` elimina `..` antes de resolver el enlace. En la prueba, la ruta original existe dentro de `workspaces/` y la que verifica y pasa el comando apunta fuera y no existe. Si allí existiera otro repo, se seleccionaría ese repo. Conservar los componentes al anteponer el cwd, resolverlos en orden y verificar el mismo origen que recibirá Git. Agregar el caso relativo a los escenarios de rechazo.
  - `B3-M3` · `internal/workspace/open.go:73–81`: `Lstat` protege el componente final y cuenta correctamente un enlace o archivo como ocupado. La ruta completa sigue resolviendo sus padres por nombre. Si `repositories/` se sustituye por un enlace después de `CheckWorkspacePaths`, la observación consulta el destino del enlace y puede marcar como presente un repo de otra carpeta. Usar una lectura de metadatos relativa a un descriptor anclado, conservando que cualquier entrada final ocupa el nombre.
  - `B3-M4` · `internal/sys/local/clones.go:212–221`, `internal/commands/open.go:477` y `internal/commands/lane.go:929`: el requisito de 3.2 incluye leer la rama en los tres flujos. Solo `create` instala el observador, así que `open` y `lane open` publican sin leerla. Ejecutar la lectura privada en los tres flujos y usar el observador para entregar el dato cuando haya consumidor. El diseño no fija un error de publicación si falla la lectura. El valor vacío de `create` conserva la salida anterior ante un fallo de observación.
- **Bajos:**
  - `B3-B1` · `internal/archtest/target_access_test.go:129–141,363–367`: un import en blanco de un paquete prohibido pasa porque `parseImports` lo descarta antes de comprobar su ruta. La regla de permisos también deja pasar un dot import de `sys/git` con literal crudo porque compara la grafía con `strconv.Quote`. Comprobar la ruta decodificada antes de descartar imports en blanco y reutilizar esa comparación para el dot import. Agregar ambas mutaciones.
  - `B3-B2` · `internal/workspace/repo_format_test.go:45–75` e `internal/workspace/checkout_test.go:78–97`: los casos de borde usan las constantes de producción para construir los archivos. Pasarían si se intercambiaran 1 MiB y 4 MiB. Fijar los tamaños esperados independientemente en los tests o afirmarlos de forma explícita.
  - `B3-B3` · `internal/sys/local/clones_test.go:205–215`: `errors.As(err, &stepErr)` también pasa con un `RollbackError` que envuelve el fallo original. Un undo podría dejar las rutas finales correctas pero reportar un fallo de reversión y el test pasaría. Exigir un `*StepError` directo o comprobar explícitamente la ausencia de `RollbackError`.
- **Decisiones del planificador (Claude Code/Opus 5.5, 2026-12-16):**
  - **Alcance de A1 y A2:** el ejecutor registra los deshacer en todos los planes. En `open` y `lane open` el contenedor está vivo mientras corre la reversión, así que los dos son alcanzables. Se corrigen.
  - **`B3-A1`:** tomar `dev:ino` del clon con `identityAt(clonesFD, s.Clone)` **antes** del rename, porque el rename conserva el inodo, y usarlo como `want`. Después del rename, comparar: si lo publicado no coincide, no registrar el deshacer como propio y fallar el paso.
  - **`B3-A2`:** la reversión nunca borra una entrada ajena.
    - Si lo retirado no es lo publicado y no se puede reponer, se mueve a `.yoby/rescatados/<nombre>-<aleatorio>`, creada con `0700` y anclada, fuera de `clones/`.
    - El error de reversión informa esa ruta.
    - Ni el deshacer de `PrepareClonesStep` ni la siguiente preparación tocan `rescatados/`.
    - Si también falla ese rename, la entrada queda donde está y el estado marca ese nombre del clon como intocable para los deshacer siguientes.
  - **`B3-M1`:** reservar el workspace en exclusiva. El `MkdirStep` de `wsDir` en `create.go` pasa a exclusivo: un campo nuevo o un paso propio, sin tolerar `EEXIST`. Un `EEXIST` da el mismo `workspace.dir_exists` de `commands/workspace.go`. No hace falta un candado nuevo.
  - **`B3-M2`:** al anteponer el cwd, concatenar sin `filepath.Join` ni `Clean`, para que `RealPathNearest` resuelva los componentes en orden. A Git le llega exactamente la ruta que se comprobó.
  - **`B3-M3`:** `ObserveForOpen` observa `repositories/<nombre>` con una lectura anclada (`fstatat` con `AT_SYMLINK_NOFOLLOW` sobre el descriptor de `repositories/`, vía el observador de `internal/workspace/observer.go` o `sys/local`). Cualquier entrada final sigue contando como ocupada.
  - **`B3-M4`:** no se corrige. `open` y `lane open` no informan la rama (solo `create` la consume: `WorkspaceCreateResult`). Leerla sin consumidor es una invocación de Git inútil. Era un error de redacción de tasks.md 3.2, ya aclarado ahí.
  - **`B3-B1`, `B3-B2` y `B3-B3`:** se corrigen como propone el revisor.
- **Correcciones (Claude Code/Opus 5.5:implementador, 2026-12-16).** Cada test falla con la corrección revertida a mano por su aserción, no por compilación; después se restauró. Fuera del sandbox con `TMPDIR=/tmp`: `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `go vet ./...` y `gofmt -l` sobre los `.go` versionados, limpios; `go test -race` en `sys/local`, `workspace`, `commands`, `archtest` y `cli`, en verde.
  - `B3-A1` · `internal/sys/local/clones.go:293` (identidad del clon antes del rename) y `:304` (tras el rename, si lo publicado no coincide, el paso falla sin registrar el deshacer). Test: `TestPublishRepoReplacedRightAfterRename` (`clones_test.go:347`), con el gancho `publishAfterRenameHook` entre el rename y la comprobación.
  - `B3-A2` · `clones.go:358` (`unpublish.run`: repone; si no, `rescue` en `:390` mueve a `.yoby/rescatados/<nombre>-<hex>`, 0700, anclada, e informa la ruta; si tampoco, `:384` marca el nombre privado como intocable en `runState.untouchable`, `executor.go:190`). El deshacer de `PrepareClonesStep` vacía `clones/` alrededor de lo intocable y lo conserva (`clones.go:197`); el del clonado lo salta (`target_clone.go:30`). `rescatados/` está bajo `.yoby/`, fuera de `clones/`: ninguna preparación la toca. Test: `TestUnpublishNeverDeletesForeignEntry` (`clones_test.go:368`), con los ganchos `unpublishBeforeRetireHook` (cambia la entrada entre la comprobación y el retiro) y `unpublishAfterRetireHook` (vuelve a ocupar el destino antes de reponer); un subtest rescata y comprueba que una preparación posterior no toca `rescatados/`, el otro bloquea el rescate y comprueba que la entrada sobrevive a toda la reversión.
  - `B3-M1` · Campo nuevo `MkdirStep.Exclusive` (`internal/plan/plan.go:96`, con su sobre JSON); el ejecutor da `local.ErrDirExists` si la carpeta ya existe (`internal/sys/local/executor.go:301`) y no registra deshacer para ella; `create` lo usa para `wsDir` (`internal/workspace/create.go:169`) y `commands/workspace.go:248` lo mapea a `workspace.dir_exists`. Tests: `TestWorkspaceCreateConcurrentSameID` (`commands/workspace_test.go:696`: el segundo planifica con la carpeta libre y aplica mientras el primero tiene su clon en `.yoby/clones`), `TestMkdirExclusive` (`clones_test.go:437`), la aserción de `create_test.go:187` y el caso JSON de `plan_test.go:248`.
  - `B3-M2` · `internal/commands/origin.go:37`: `cwd + "/" + rel`, sin `Join` ni `Clean`. Test: caso "relativo con un enlace seguido de .." en `TestOpenRejectsLocalOriginInsideWorkspaces` (`commands/open_test.go:2961`).
  - `B3-M3` · `internal/workspace/open.go:91`: `repositories/` se abre anclado desde la raíz (`openAnchored`, `O_NOFOLLOW` por componente) y cada repo se observa con `statAtNoFollow` sobre ese descriptor; cualquier entrada final ocupa el nombre. Test: `TestObserveForOpenAnchorsRepositories` (`workspace/open_test.go:424`), con `repositories/` reemplazada por un enlace después de `CheckWorkspacePaths`.
  - `B3-B1` · `internal/archtest/target_access_test.go:134` (la ruta prohibida se comprueba antes de descartar `_` o `.`) y `:125` (`strconv.Unquote` para el dot import de `sys/git`). Mutaciones nuevas: "import en blanco prohibido" (`:307`) y "dot import de sys/git escrito como literal crudo" (`:371`).
  - `B3-B2` · `internal/workspace/checkout_test.go:80` (`4 << 20`) y `repo_format_test.go:46` (`1 << 20`), fijos en el test.
  - `B3-B3` · `internal/sys/local/clones_test.go:216`: exige un `*StepError` directo.

### Bloque 2 · Re-revisión (Antigravity/Gemini 4 Neon, 2026-12-16): APROBADO
- **Verificación fuera del sandbox:** `CGO_ENABLED=0 go build ./...`, `go vet ./...` y `gofmt -l` limpios; `go test -count=1 ./...` en verde 3 veces seguidas; `go test -race` en `commands`, `cli`, `sys/git` y `sys/local` en verde; `TestLaneRelayFaultMechanicalControl -v` pasó los 9 escenarios × 2 modos con `k sin alcanzar: []` en todos (`N`: 10, 21, 26, 38, 38, 43, 105, 156, 161).
- **Altos:** ninguno.
- **Medios:** ninguno.
- **Cerrados y verificados:**
  - `B2-A1` / `B2-B1`: `--includes` en `ReadGlobalIdentity` (`sys/git/git.go:75`) y `git.check_failed` sin abrir el relevo (`commands/lane.go:368-374`); todos los llamadores propagan el error y ambos tests fallan sin la corrección.
  - Test de corte (`B2-A2`, `B2-A3`, `B2-M2`, `B2-M3`, `B2-M4`): proxy corta realmente tras reenviar sin entregar la respuesta (`lane_relayfault_test.go:203-244`), `cut` distingue ejecuciones que no alcanzan `k` y exige éxito sin corte, `N` es el máximo de 3 corridas sin corte, `Skipped` se compara contra `k=0` (no vacío en `apply` con 1 repo), `Applied`/`Unverified`/`Pending` particionan `k=0` contra `HEAD` en disco, `wantPartial` se verifica tras esperar ambos modos paralelos y `close` contrasta `git worktree list` contra `RemovedWorktrees`/`PendingWorktrees`.
  - Paralelismo: `TestLaneRelayFaultMechanicalControl` fija el entorno una vez en el padre; ningún subtest toca `Setenv`/`Chdir` ni comparte catálogo, `rootDir`, `workspaceLockBase`, `sessions` ni `HOME` del relevo; limpio bajo `-race`.
  - `B2-F1` (`commands/lane.go:1836-1855`): tras `ErrRelay` al retirar un worktree, `closeObs.StatLaneRepo` (`workspace/observer.go:285-310`, `O_DIRECTORY|O_NOFOLLOW` + `fstatat(AT_SYMLINK_NOFOLLOW)`) decide si el checkout ya desapareció y mantiene siempre `wrapCloseRelayErr` (`lane.git_container_failed`/`docker.unavailable`). Cumple ADR-0021 y la regla de `ErrRelay`; el límite anotado (corte entre borrar el checkout y borrar `.git/worktrees/<id>`) es aceptable.
  - `B2-B2` (`sys/local/executor.go:178-189`): `RollbackError.Unwrap() []error` expone `Cause` primero y luego los fallos; `errors.As` sigue encontrando `Cause` primero, ningún `undo` de `open`/`create` emite `ErrPassphraseRequired`/`ErrMissingGitIdentity`, y un `ErrRelay` en el rollback de `lane open` ya no se oculta como `lane.open_failed`.
  - `B2-B3` (`commands/lane_integration.go:130-149`): `unverified` como `[]LaneUnverifiedRepo{repository, target_branch, commit}` encaja con la spec de `lanes`, es simétrico con `applied` y no choca con scripts ni `cli_test.go`.
  - `B2-M1`, `B2-B4`–`B2-B7`: verificados (imagen del relevo en `lane open`, cancelación en el último repo `shared` sin dar `lane.base_not_found`, aserciones de mensaje y `Details == nil` en `lane list`, `fakedocker relevo` con `--mount` CSV y `src==dst` + `repositories/` obligatorio, y retirada de `GitVersion`/`Version`/`ParseVersion`/`CheckRelativeWorktreesSupport` más comentarios de `ErrIncompatible` y `DialGitRelay`).
- **Bajos (guía, no bloqueantes):**
  - `B2-R1` · `internal/commands/lane_relayfault_test.go:851-884`: el bucle `for k := 1..n` solo registra `unreached` con `t.Logf` sin fallar si un modo completo nunca alcanzara a cortar (`len(unreached) == int(n)`), y `partialSeen` se comparte entre `"antes de reenviar"` y `"después de reenviar"`. Hoy los 18 subtests alcanzan el 100% de sus `k`, pero exigir `reached > 0` y `partialSeen` por modo blindaría el test ante regresiones futuras del proxy.
  - `B2-R2` · `internal/commands/lane_relayfault_test.go:434-440`: en `assertApplyCriteria`, para `Unverified` se valida `u.Commit == now` cuando `HEAD` avanzó, pero no que `u.TargetBranch != ""` y `u.Commit != ""` (cubierto aparte en `lane_integration_test.go:1545`).
    - **Estado (B2-R1 y B2-R2):** Corregidos (implementador, 2026-12-16): cada modo exige al menos un k que corte y su propio `lane.partial_apply` cuando el escenario lo pide; `Unverified` exige `TargetBranch` y `Commit` no vacíos. `TestLaneRelayFaultMechanicalControl` en verde.

### Bloque 2 · Revisión (Claude Code/Opus 5.5, 2026-12-16): RECHAZADO → corregido (2026-12-16)
Fuera del sandbox, la suite completa falló una vez en `TestLaneRelayFaultMechanicalControl/lane_apply_con_2_repos` (k=161), y pasó al repetirla: es `B2-A2`. Fuera de eso todo pasa, también `-race`, `go vet` y `gofmt`. El planificador corrigió `design.md` para `B2-A1` y `B2-A2`.
- **Altos:**
  - `B2-A1` · `sys/git/git.go:70`: la identidad global se lee sin `--includes`, y con `--global` Git no sigue los `include`. Con una identidad en `~/.gitconfig.local` incluido, `lane apply` da `lane.identity_missing`, o una identidad mezclada, aunque Git en el target hace el commit. Fue un error del diseño, ya corregido (`design.md`, "El Git que sigue en el target": `--includes`, y el límite de `includeIf gitdir:`). Corrección: agregar `--includes` y un test con un `include`.
    - **Estado:** Corregido (`sys/git/git.go`: `--includes`). Tests: `TestReadGlobalIdentity/B2-A1:…` en `internal/sys/git/runner_test.go` (include relativo, anidado y orden) y `TestLaneApplyIdentityWithIsolatedGit/B2-A1:…` en `internal/commands/lane_integration_test.go` (saludo y commit).
  - `B2-A2` · `commands/lane_relayfault_test.go:669-689`: N cambia entre ejecuciones porque la cantidad de `proc.read` depende de los tiempos. Una ejecución con k = N que manda un mensaje menos nunca corta y termina bien: el test es intermitente, y cuando la ejecución manda más mensajes, los del final nunca se cortan. Corrección según el diseño ("N estable"): el proxy registra si cortó; una ejecución que no llegó a k se repite, y N es el máximo observado.
    - **Estado:** Corregido (`lane_relayfault_test.go`: `relayFaultConfig.cut`, N como máximo de 3 ejecuciones sin corte, hasta 5 intentos por k; un k sin alcanzar se registra con `t.Logf`, y una ejecución sin corte debe terminar bien).
  - `B2-A3` · `lane_relayfault_test.go:329-333`: el control de `Skipped` busca `desconocida` y `no_disponible`, que no son estados de diff, y no mira `sin_rama`, `conflicto` ni `pendiente`. Por eso no detecta que un `ErrRelay` se convierta en `sin_rama`. Corrección: `Skipped` igual al de k = 0.
    - **Estado:** Corregido (`assertApplyCriteria`: `slices.Equal(details.Skipped, base.Skipped)`; sin detalle, ningún repo avanzó).
- **Medios:**
  - `B2-M1` · `commands/lane_test.go:1999-2050`: el test de que `lane open` reutiliza la imagen no mira qué imagen recibe el relevo. Corrección: capturar `opts.Image` en `deps.openGitRelay` y exigir `storedLocalID`.
    - **Estado:** Corregido. Test: `TestLaneImageResolution/lane_open_reutiliza…` exige un solo relevo con `storedLocalID`.
  - `B2-M2` · `lane_relayfault_test.go:363-393`: `lane close` no compara lo retirado en disco con lo que informa. Corrección: `git worktree list` de los dos repos contra `RemovedWorktrees` y `PendingWorktrees`.
    - **Estado:** Corregido (`assertCloseCriteria` con `laneWorktreeRegistered`). Destapó un fallo real, ver `B2-F1`.
  - `B2-M3` · `lane_relayfault_test.go:315-321`: en la integración parcial no se comprueba `Pending`, ni en k = 0 que se aplicaron los 2 repos, ni que algún k llegue a `lane.partial_apply`. Corrección: comprobar las tres cosas.
    - **Estado:** Corregido (`checkBase` exige 2 integrados en k = 0; `Applied`/`Unverified`/`Pending` reparten sin repetir los integrados en k = 0, contra HEAD en disco; `wantPartial` exige algún `lane.partial_apply`).
  - `B2-M4` · diseño, "Dos cortes por k": falta el corte después de reenviar el mensaje k sin entregar la respuesta (un `merge` que avanzó y cuya respuesta se pierde). Corrección: agregarlo a todos los escenarios. Con `B2-A2` y este corte se duplican las ejecuciones: vigilar que `internal/commands` no pase el plazo de 10 minutos de `go test` (con `t.Parallel` por escenario, si hace falta).
    - **Estado:** Corregido (`faultRun.after`: el proxy reenvía, espera la respuesta y corta sin entregarla). Escenarios y modos en paralelo (`t.Parallel`), con el entorno fijado una vez en el padre y fixtures sin `Setenv` (`setupOpenFixtureFiles`, `setupTwoRepoLaneFixtureFrom`). El test baja de ~81 s en serie a ~60 s con el doble de cortes.
  - `B2-F1` (nuevo, producción) · `commands/lane.go`, fase 3 de `laneCloseAt`: con el corte después de reenviar `git worktree remove`, el worktree se retiraba y `lane close` lo informaba pendiente. Corregido: tras un `ErrRelay` en el retiro, `closeObs.StatLaneRepo` (lectura anclada) decide; si el checkout ya no está, figura retirado y el código sigue siendo el del contenedor. Límite: un corte a mitad de `git worktree remove` puede dejar el registro sin el checkout (Git borra primero el checkout), y entonces figura retirado aunque `git worktree list` lo muestre podable.
- **Bajos (guía):**
  - `B2-B1` · `commands/lane.go:368-372`: un fallo al leer la identidad da `lane.git_container_failed`, aunque todavía no hay contenedor. Debe dar `git.check_failed` (decisión del planificador, ya en el diseño).
    - **Estado:** Corregido (`commands/lane.go`, `openLaneGitRelaySession`). Test: `TestLaneApplyIdentityWithIsolatedGit/B2-B1:…` (config global rota → `git.check_failed`, sin abrir el relevo).
  - `B2-B2` · `sys/local/executor.go:175`: `RollbackError.Unwrap` devuelve solo `Cause`, y un `ErrRelay` del *rollback* termina como `lane.open_failed` o como el código de cierre. Corrección: `Unwrap() []error` con `Cause` primero y después los fallos.
    - **Estado:** Corregido (`sys/local/executor.go`). Test: `TestRollbackErrorUnwrapsCauseThenFailures` en `internal/sys/local/executor_test.go`.
  - `B2-B3` · `lane_integration.go:384-405`: `Unverified` pierde `CreatedCommit`. Corrección: incluir el repo, la rama y el commit.
    - **Estado:** Corregido: `Unverified` pasa a `[]LaneUnverifiedRepo{repository, target_branch, commit}` (`commands/lane_integration.go`). Tests: "Contenedor de Git caído al verificar" en `lane_integration_test.go` exige repo, rama y commit; el test de corte exige que el commit sea el HEAD en disco si avanzó.
  - `B2-B4` · `lane.go:596-601`: `BaseMissing` no mira `ctx.Err()`, y una cancelación da `lane.base_not_found` (ya pasaba en HEAD).
    - **Estado:** Corregido (`commands/lane.go`, `observeLaneRepos`: `ctx.Err()` va por `mapLaneRelayError`). Test: `TestLaneOpenCanceledWhileResolvingBaseIsNotBaseNotFound` en `lane_test.go` (cancela al resolver la base del último repo; falla sin la corrección).
  - `B2-B5` · `lane_integration_test.go`, "caído a mitad de la consulta": `len(res.Lanes)==0` siempre se cumple con un error. Hay que comprobar que el mensaje no diga `desconocida` ni "no disponible".
    - **Estado:** Corregido: el test exige que el error no diga `desconocida` ni "no disponible" y que no traiga detalle parcial.
  - `B2-B6` · `cli/e2e_test.go`, `fakedocker relevo`: exigir `src==dst` en `--mount` y el montaje de `repositories/`.
    - **Estado:** Corregido (`internal/cli/e2e_test.go`: `--mount` con y sin comillas CSV; `src==dst` para `repositories/` y `lanes/`, y `repositories/` obligatorio). `lanes.txtar` y `lane-integracion.txtar` en verde.
  - `B2-B7`: código muerto y comentarios viejos:
    - `git.Version` y `CheckRelativeWorktreesSupport` ya solo se usan en tests;
    - el comentario de `ErrIncompatible` (`worktree.go:14`) todavía culpa al Git del target;
    - `DialGitRelay` es exportado solo para los tests, y debe decirlo.
    - **Estado:** Corregido: retirados `GitVersion`, `Version`, `ParseVersion` y `CheckRelativeWorktreesSupport` (y el alias `local.GitVersion`); los tests de `sys/git` y `sys/local` usan `requireHostGitRelativeWorktrees`. El comentario de `ErrIncompatible` nombra el Git del contenedor, y el de `DialGitRelay` dice que es solo para tests.
- **Verificado bien:**
  - **Sesión:**
    - se abre después del candado;
    - `lane open` crea `lanes/` anclado antes de abrirla y la cierra antes de conectar;
    - `attach --lane` la cierra antes de `PlanLaneAttach`;
    - todos los comandos la cierran con `defer`.
  - **Puente retirado:** ya no existen `gitCheckRelative`, `ensureLaneGitRunner`, `RepoFileRunner` ni `targetPins`. En producción, `AllowTargetExecution` queda solo en el clonado, la identidad, la rama inicial y el catálogo.
  - **Regla de `ErrRelay`:** se aplica en la observación, en `inspectPostIntegrateState`, en `checkUnder*Prepare` (con `idxBefore`/`idxAfter`), en `pinErr` y en `formatProcWaitError`. Ningún `%v` pierde el error.
  - **Integración parcial:** con 0 repos integrados da `lane.git_container_failed`; con al menos uno, `lane.partial_apply` con la causa, y los repos sin verificar aparecen con la sugerencia de `lane diff`. Se cerraron `B1-B5` y `B1-M6`.
  - **Identidad:** el formato `--null` y "vale la última por clave" funcionan; el código 1 cuenta como vacío. La identidad se escribe en el tmpfs con `useConfigOnly`, la del repo gana, y los 6 casos de identidad tienen test.
  - **Imagen de las lanes:**
    - primero el registro y después el contenedor del workspace, rechazando uno ajeno;
    - las sugerencias correctas en `image_missing`;
    - sin `pull` ni `observeExperienceVersions`;
    - con la precedencia de la especificación.
  - **Test de corte:**
    - el corte es brusco;
    - están los 9 escenarios, con la recuperación del *lock* real y los cortes durante la limpieza;
    - no quedan relevos vivos;
    - detecta que `lane list` convierta `ErrRelay` en un repo omitido.
  - **CLI:**
    - el subcomando oculto no sale en la ayuda;
    - no hay ninguna variable ni flag que evite el contenedor;
    - los scripts se adaptaron sin perder aserciones;
    - `newLaneCmd` recibe manejadores inyectables.

### Bloque 2 · Implementación cerrada (Antigravity/Gemini 4 Neon, 2026-12-16)
- **Bloqueos resueltos por el planificador (Claude Code/Opus 5.5, 2026-12-16):**
  - `B2-BLQ1` → adelantados desde `4.1` en 2.2/2.3: subcomando oculto `__git-relay` (`internal/cli/cli.go`, `internal/commands/lane.go`), `newLaneCmd` con manejadores inyectables en `internal/cli/lane.go` y `cli_test.go`, modo `fakedocker relevo` en `internal/cli/e2e_test.go` y los scripts `lanes.txtar` y `lane-integracion.txtar` (`workspace-create.txtar` intacto para después de la sección 3). Anotado en `tasks.md` 4.1.
  - `B2-BLQ2` → vale `design.md:88`: en `internal/sys/local/executor_test.go`, `R3-A2` corre sobre el relevo en el proceso y prueba el rechazo antes y después de la operación; la no escritura fuera de lo montado queda en `5.1` con Docker real.
- **Cerrado en Bloque 2:**
  - `B1-B9` (`internal/sys/gitrelay/server.go`, `relay_test.go`): respuesta > 64 MiB emite `ErrorKindProtocol` (`errors.Is(err, git.ErrRelay)`) manteniendo viva la sesión.
  - `B1-B10` (`internal/sys/docker/relay.go`, `docker_test.go`): `-e TMPDIR=/tmp` en `RelayRunArgs`.
  - `2.1` (`internal/sys/git/git.go`, `runner_test.go`, `internal/sys/local/executor.go`, `relay.go`, `internal/commands/lane_integration_test.go`): `ReadGlobalIdentity` con `--null` desde `/`, entorno limpio, último valor por clave, salida 1 = vacío, pasado en el saludo; 6 casos probados en `TestLaneApplyIdentityWithIsolatedGit`.
  - `2.2` (`internal/commands/workspace_experience.go`, `lane.go`, `lane_integration.go`, `lane_test.go`): `resolveLaneGitImage` solo sobre Docker local (registro por ID o `observeWorkspaceContainers`, sin `pull` ni `observeExperienceVersions`, exigiendo `relative-worktrees`); `lane open` reutiliza las reglas de `open`; `TestLaneImageResolution` en verde.
  - `2.3` (`internal/commands/open.go`, `lane.go`, `lane_integration.go`, `internal/sys/local/{git,worktree_steps,lane_integrate}.go`, `internal/sys/git/{repofiles,integrate}.go`):
    - Sesión única del relevo abierta tras el candado en `lane open`/`list`/`diff`/`apply`/`close` y `attach --lane`; `lane open` asegura `lanes/` anclado antes del relevo y cierra la sesión antes de `PlanLaneAttach`/`PlanLaneLaunch`; `attach --lane` la cierra antes de `PlanLaneAttach`.
    - Retirados `gitCheckRelative`, la culpa al Git del target en `lane.git_incompatible`, el puente `ensureLaneGitRunner` y `RepoFileRunner`/`targetPins` del target en producción (`B1-M6` cerrado). Verificado con `git grep -n AllowTargetExecution internal/`: en producción solo aparece en `internal/sys/git/runner.go` y en clonado, identidad y catálogo de `internal/sys/local/executor.go`.
    - Regla de `ErrRelay` aplicada en observación, integración (`LaneIntegrateUnverifiedRelayError` y campo `Unverified` en `LaneApplyResult`) y cierre (`B1-B5` cerrado: `ErrRelay` en `lane close` devuelve `lane.git_container_failed`/`docker.unavailable` preservando `LaneCloseResult` parcial, nunca `lane.close_failed`).
    - Tests añadidos y en verde: `TestLaneRelaySessionLifecycleAndGuards` (`lane_test.go`, incl. Git 2.47 en target, cierre antes de conectar, `lanes/` anclado, precedencia y `B1-B5`), `TestLaneRelayFailureScenarios` (`lane_integration_test.go`) y control mecánico `TestLaneRelayFaultMechanicalControl` (`internal/commands/lane_relayfault_test.go`) con los 9 escenarios para `k=1..N` (`list` N=21, `diff` N=43, `apply` 1 repo N=105, `apply` 2 repos N=161, `apply` recuperación de *lock* N=157 con `UpdateRefCASIfHead` verificado en `k=0`, `close` N=38, `open` nuevo N=38, `open --resume` N=26, `attach --lane` N=10; 599 cortes) más corte durante la limpieza (`worktree.release` y cierre de sesión), verificando cero servidores vivos tras cada ejecución.
- **Trampa técnica anotada (`DialGitRelay`):** `DialGitRelay` inicializa `probeDaemon` como no-op (`return nil`) para que las pruebas en el proceso que pasan por `ClassifyError` no invoquen `docker info` del host. → `internal/sys/local/relay.go`.

### Bloque 1 · Re-revisión (Claude Code/Opus 5.5, 2026-12-16): APROBADO
- Cerrados, cada uno con su test: `B1-A1`, `B1-A2`, `B1-M1`…`B1-M5`, `B1-M7` y `B1-B1`…`B1-B4`, `B1-B6`…`B1-B8`. `B1-M6` y `B1-B5` siguen en 2.3, como estaba previsto.
- Suite completa y `-race` en `gitrelay`, `docker`, `local` y `git` en verde fuera del sandbox. Dentro del sandbox solo fallan los sockets de `ssh-agent` y el candado en `/tmp`, que no son de este cambio.
- **Bajos nuevos (guía para el bloque 2):**
  - `B1-B9` · `gitrelay/server.go:202-207`: la respuesta demasiado grande sale como `ErrorKindOpError`, que el cliente convierte en un error sin `ErrRelay`. Debe ser `ErrorKindProtocol`, que conserva la sesión y da `ErrRelay`. Es un cambio de una línea, más la aserción `errors.Is(err, git.ErrRelay)` en el test de `B1-M2`.
  - `B1-B10` · `gitrelay/server.go:237`: `HOME` con `os.MkdirTemp("", …)` usa el `TMPDIR` que traiga la imagen (su `ENV`). Con la raíz de solo lectura, eso solo puede fallar en el saludo, sin riesgo. Para cumplir el diseño (`/tmp` en tmpfs), el relevo puede fijar `-e TMPDIR=/tmp` en `RelayRunArgs`.

### Bloque 1 · Revisión (Claude Code/Opus 5.5, 2026-12-16): RECHAZADO → corregido (2026-12-16)
Suite completa en verde fuera del sandbox; dentro fallan los tests que crean en `/tmp` fijo (`B1-B1`). `go vet`, `gofmt` y `archtest` limpios.
- **Altos:**
  - `B1-A1` · `gitrelay/protocol.go:73-76,93-94`: `Dir`, `Args`, `Stdout` y `Stderr` viajan como `string` de JSON, que cambia los bytes no UTF-8 por U+FFFD. Un nombre de archivo Latin-1 se corrompe en `ls-files -z` → `update-index --index-info` (`git.go:206,273`), `worktree list -z`, `diff`/`merge-tree -z` y en los argumentos. Corrección: `[]byte` en esos campos, y un test con `\xe9` que haga ese ciclo por el relevo.
    - **Estado:** Corregido (`protocol.go`, `client.go`, `server.go`, `repofiles.go`: `Dir`/`Stdout`/`Stderr` como `[]byte` y `Args` como `[][]byte`). Test: `TestNonUTF8BytesRoundTripThroughRelay` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-A2` · `docker/relay.go:338-357`: `StartRelay` usa `exec.CommandContext(ctx)` sin `Setsid`. Al cancelar el comando (Ctrl-C), muere el relevo, también a mitad de lo que corre con `WithoutCancel` (`lane_integrate.go:535`, `worktree_steps.go:45,60`), y el SIGINT de la terminal llega al cliente de Docker, que lo reenvía al contenedor. Corrección: `exec.Command` con `Setsid` (o `--sig-proxy=false`); la vida del relevo termina solo con `Close` (EOF) o `Kill`. Un test que cancela `ctx` y después opera con `WithoutCancel`.
    - **Estado:** Corregido (`docker/relay.go`: `exec.Command` con `SysProcAttr{Setsid: true}`, sin atar el hijo a `ctx`). Tests: `TestStartRelaySurvivesContextCancelAndStopRemovesStuckContainer/B1-A2:...` en `internal/sys/docker/docker_test.go` y `TestOpenGitRelaySessionSurvivesCancelWithWithoutCancel` en `internal/sys/local/relay_test.go`.
- **Medios:**
  - `B1-M1` · `gitrelay/server.go:696-703`, `client.go:253`: las operaciones sobre archivos devuelven `op_error`, y el cliente lo convierte en `errors.New`. Se pierden `ErrRelay` (p. ej. de `serverLocalRunner.Run`, `repofiles.go:227`) y `ExitError`. Corrección: mapear `ErrRelay` a `ErrorKindProtocol` y transportar `ExitError` con su código; agregar un test.
    - **Estado:** Corregido (`gitrelay/protocol.go`, `server.go`, `client.go`: `git.ErrRelay` → `ErrorKindProtocol`, `*git.ExitError` → `ErrorKindExit` con código/detalle y `remoteWrappedError`). Test: `TestFileOpErrorPreservesRelayAndExitError` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M2` · `gitrelay/server.go:186-188`: una respuesta de más de 64 MiB cierra toda la sesión, incluido un `update-ref --stdin` abierto. Con JSON, `\u0000` multiplica por 6 la salida `-z`. Corrección: comprobar el tamaño antes de escribir y responder un error de la operación sin cerrar la sesión (con `B1-A1` la inflación baja a 4/3).
    - **Estado:** Corregido (`gitrelay/server.go`: `writeResponseFrame` comprueba `len(payload) > MaxFrameSize` antes de escribir y responde `ErrorKindOpError` sin cerrar la sesión). Test: `TestOversizedResponseReturnsOpErrorAndKeepsSessionAlive` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M3` · `relay_test.go:330-393`: "EOF con un hijo ocupado" no cubre un `git` bloqueado en el bucle principal. Corrección: `client.Run` con un `sleep` en una gorutina, cerrar stdin y comprobar que el hijo muere y que `Serve` vuelve.
    - **Estado:** Corregido. Test: `TestEOFKillsBusyChildProcessGroup/git_bloqueado_en_el_bucle_principal_muere_con_EOF` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M4` · `relay_test.go:143-175`: el tope de 64 MiB solo se prueba al leer. Corrección: `writeRawFrame` con `MaxFrameSize+1` devuelve `ErrFrameTooLarge`, y un `Run` con stdin demasiado grande devuelve `ErrRelay`.
    - **Estado:** Corregido (`client.go` preserva `%w` de `ErrFrameTooLarge`/`git.ErrRelay`). Test: `TestOversizedFrameRejected` en `internal/sys/gitrelay/relay_test.go`.
  - `B1-M5` · `docker/relay.go:397-413`: si vence el plazo, `Stop` mata solo el cliente `docker`. Un relevo que no termina deja su contenedor vivo, y la limpieza no lo quita porque el PID sigue vivo. Corrección: después de `Kill`, `RemoveRelayContainer(WithoutCancel(ctx), nombre)` con plazo.
    - **Estado:** Corregido (`docker/relay.go`: tras `Kill` en `Stop`, llama `RemoveRelayContainer(WithoutCancel(startCtx), containerName)` con `relayForceRemoveTimeout`). Test: `TestStartRelaySurvivesContextCancelAndStopRemovesStuckContainer/B1-M5:...` en `internal/sys/docker/docker_test.go`.
  - `B1-M6` (la aserción de `R3-A2` se corrigió por `B2-BLQ2`: la no escritura va a 5.1) · `sys/local/git.go:27-37`, `lane_integrate.go:398`, `worktree_steps.go:14,98`, `executor_test.go:3427-3467`: se quitó el gitdir anclado y el puente corre Git en el target por ruta, así que un `.git` cambiado por un enlace a otro repo vuelve a escribir fuera, hasta 2.3. Es transitorio. El planificador agregó a 2.3 quitar el puente y el `RepoFileRunner` del target, y recuperar la aserción de `R3-A2` con el relevo. Hasta entonces, no publicar ni instalar desde `main`.
    - **Estado:** Cerrado en 2.3 (retirados `ensureLaneGitRunner` y `RepoFileRunner`/`targetPins` del target en producción; `R3-A2` en `executor_test.go` pasa sobre el relevo en proceso según `B2-BLQ2`/`design.md:88`).
  - `B1-M7` · `commands/lane.go:451,471,479,1288,1299,1307,1364,1375,1383`: un repo declarado cuyo `repositories/<repo>` o `.git` es un enlace hace fallar `lane open`, `list`, `close` y `attach` enteros con `workspace.symlink`, un código que la especificación no define para repos. Para el mismo caso, `diff` y `apply` dan `lane.repo_unavailable` por repo. Decisión del planificador: tratarlo en todos los comandos como repo no disponible, igual que un repo ausente (en `list`, lane incompleta; en `open`, el código de repo no disponible). Sin cambio de especificación.
    - **Estado:** Corregido (`commands/lane.go`: `observeMainRepoAvailable` trata repos o `.git` enlazados igual que ausentes, sin emitir `workspace.symlink`). Test: `TestLaneSymlinkRootAndAnchoredObservation/B1-M7:...` (subtests por `open`, `list`, `close`, `attach --lane`, `diff` y `apply` para enlace en repo y en `.git`) en `internal/commands/lane_test.go`.
- **Bajos (guía):**
  - `B1-B1` · `sys/git/repofiles.go:1126` (y `gitrelay/server.go:214` en los tests): `/tmp` fijo. Usar `os.MkdirTemp("", …)`, que en el relevo cae en `/tmp`, o una raíz temporal configurable en los tests.
    - **Estado:** Corregido (`os.MkdirTemp("", …)` en ambos archivos; verificado con `TMPDIR` propio y `TestIdentitySpecialCharsLocalPrecedenceAndHomeCleanup` en `internal/sys/gitrelay/relay_test.go`).
  - `B1-B2` · `repofiles.go:466-497`: `PinWorktreeIdentityLocal` vuelve a abrir el `.git` por ruta. Usar `openat(dirFD, ".git", O_NOFOLLOW)` y comparar con `gitSt`.
    - **Estado:** Corregido (`resolveWorktreeAdminDirFromFD` usa `openat(dirFD, ".git", O_RDONLY|O_NOFOLLOW)` y compara `dev`/`ino` con `gitSt`). Test: `TestResolveWorktreeAdminDirConfinement` en `internal/sys/git/repofiles_test.go`.
  - `B1-B3` · `repofiles.go:335-357`: el confinamiento acepta más de un componente bajo `worktrees/`, a diferencia de `:956`. Exigir uno solo.
    - **Estado:** Corregido (`isDirectChildPath` exige exactamente un componente bajo `.git/worktrees/`). Test: `TestResolveWorktreeAdminDirConfinement/B1-B3:...` en `internal/sys/git/repofiles_test.go`.
  - `B1-B4` · `repofiles_test.go`: faltan `.git/worktrees` como enlace intermedio y el `.git` del repo como enlace al fijar.
    - **Estado:** Corregido. Tests: `TestResolveWorktreeAdminDirConfinement/B1-B4:...` (dos subtests) en `internal/sys/git/repofiles_test.go`.
  - `B1-B5` · `commands/lane.go:1676-1680`: `ErrRelay` termina como `lane.close_failed`. Se corrige en 2.3 con la regla de `ErrRelay`.
    - **Estado:** Cerrado en 2.3 (`commands/lane.go`: `ErrRelay` en `lane close` devuelve `lane.git_container_failed`/`docker.unavailable` preservando `LaneCloseResult` parcial; probado en `lane_test.go` y `lane_relayfault_test.go`).
  - `B1-B6` · `docker/relay.go:425`: `docker run` antepone `docker: ` a sus errores, y `looksLikeDaemonError` no lo reconoce (plausible). Si la consulta al daemon vence, queda `ErrRelay` en vez de `docker.unavailable`. Quitar el prefijo y usar el formato real en el test.
    - **Estado:** Corregido (`docker/docker.go`: `looksLikeDaemonError` quita el prefijo `docker: `). Tests: `TestStartRelaySurvivesContextCancelAndStopRemovesStuckContainer/B1-B6:...` en `internal/sys/docker/docker_test.go` y `TestGitRelayErrorClassification` en `internal/sys/local/relay_test.go`.
  - `B1-B7` · `local/relay.go:244-254`: comprobar que `RepositoriesDir` y `LanesDir` son `WorkspaceDir/repositories` y `WorkspaceDir/lanes`.
    - **Estado:** Corregido (`local/relay.go`: exige coincidencia exacta con `WorkspaceDir/repositories` y `WorkspaceDir/lanes`). Test: `TestOpenGitRelaySessionAndServeGitRelay` en `internal/sys/local/relay_test.go`.
  - `B1-B8` · `gitrelay/server.go:200-211`: exigir rutas absolutas en el saludo. `server.go:318-320`: el `ExtraEnv` de un mensaje no debe pisar `HOME`, `XDG_CONFIG_HOME`, `PATH` ni `GIT_CONFIG_NOSYSTEM`.
    - **Estado:** Corregido (`gitrelay/server.go`: `filepath.IsAbs` en `handleHello` y `protectedChildEnvKeys` en `childEnv`). Test: `TestHelloRejectsRelativeMountPathAndProtectsChildEnv` en `internal/sys/gitrelay/relay_test.go`.
- **Verificado bien:**
  - 1.1: el entorno del target coincide con la lista del diseño; hay permiso explícito y error sin ejecutor.
  - 1.2: marco, saludo, `HOME` `0700`, `Setpgid`, EOF que mata los grupos y los 12 tests (salvo `B1-M3`), sin carreras con `-race`.
  - 1.3:
    - todo lo de "Qué se mueve" está como operaciones con nombre;
    - no quedan `openAnchoredRepo`, `/proc/self/fd` ni `canonical*Path`;
    - el observador devuelve `dev:ino`;
    - `sys/local` no importa `workspace`;
    - se conservan la revalidación, la publicación, el *lock* y las operaciones en curso de L2.
  - 1.4: los flags y su orden; `--mount` con `csv` (probado con comas, comillas y `=`); etiquetas y `pid_start`; limpieza por raíz, workspace, PID y espacio de PID; clasificación de Docker.

### Bloque 1 · Hallazgos del implementador (2026-12-15)
- **1.1 · B1/B2/B3 (autorizados por el usuario):** `init-falla-commit.txtar` migrado a `GIT_CONFIG_GLOBAL`; `signal_test.go` adelantado a `ssh` falso en `PATH` desde 4.1; llamadores del target en `sys/local` usan `git.AllowTargetExecution`, y caminos de lanes mantienen puente temporal `ensureLaneGitRunner` en `sys/local/git.go` hasta 2.3.
- **1.1 · `ExitError` con receptor de puntero:** `go vet` rechaza `%w` con `*ExitError` si `Error()` usa receptor de valor (`defeats errors.Is`). Usar `func (e *ExitError) Error() string`. → `internal/sys/git/runner_test.go`
- **1.2 · Entorno del servidor de relevo:** `gitrelay/server.go` limpia `GIT_*` y `EMAIL` del host y fija `HOME`/`XDG_CONFIG_HOME` en el tmpfs del relevo para evitar que `GIT_CONFIG_GLOBAL` del host pise la identidad del saludo en pruebas en el proceso. → `internal/sys/gitrelay/relay_test.go`
- **1.3 · `WriteIndexTree` vs `git write-tree`:** `git write-tree` directo reescribe la extensión *cache-tree* de `.git/index`; `WriteIndexTree` sobre copia en `/tmp` conserva intacto `.git/index` y su SHA-256 (`ReadIndexHash`). → `internal/sys/git/repofiles_test.go`
- **1.4 · Listado de relevos huérfanos en una sola llamada `docker ps`:** `ListRelayContainers` usa `docker ps -a --no-trunc --format` con `{{.Label "…"}}` separados por tabulador en vez de `ps` + `inspect`, evitando la carrera con `--rm` y alineado con `fakedocker relevo` (4.1). → `internal/sys/docker/docker_test.go`, `internal/sys/local/relay_test.go`

### 0.1 · Planificación aprobada (Rondas 1–7, compactadas)
- **Rondas 1–6 (2026-12-13/14):** cerraron relevo, `proc.*`, `HOME` con `MkdirTemp`, entorno limpio, clonado privado, 8 deltas `MODIFIED`, identidad del checkout en el relevo, `archtest` con lista blanca de `os` sin `syscall`/`unix`/`io/ioutil`/`os/exec` y test de fallo del relevo (`6fa3555`).
- **Ronda 7 (2026-12-15, APROBADO, `605ecb2`):** 0 altos, 0 medios; incorporados `R7-B1` (`os.TempDir` y `Mode*`) y `R7-B2` (`fs.Lstat`, `fs.ReadLink`, alias y sin *dot imports*) a `design.md`. `openspec validate --strict` y `go test ./...` en verde.

### Antecedentes (spike 2026-12-13, compactado)
- Relevo por stdin ~310 ms (~460 ms con 112 llamadas; arranque ~350 ms) frente a `docker exec` (~80 ms c/u) y `docker run --rm` (5–9 s).
- Con `runGitSafe` en target se ejecutaron *clean*, *smudge*, `filter.<n>.process` y *merge driver*; en contenedor desechable nada corre en target. `commit-tree` no dispara `gpg.program`. Copia local `main` (Git 2.47.3) pendiente fuera de H9.

## Decisiones menores
- Lanes congeladas (decisión del usuario, 2026-12-17): siguen en el código y funcionando; no se invierte más en ellas hasta retomarlas. H9 cierra sin las pruebas de lanes con Docker real (`tasks.md`, "Diferido"). `docs/ROADMAP.md` marca L2b y L3 como congelados.
- Tests lentos (decisión del usuario, 2026-12-17): el test de fallo del relevo corre por defecto solo en los k representativos. El barrido completo queda con `YOBY_EXHAUSTIVE=1` (`design.md`, "Test de fallo del relevo"). Para trabajar se puede usar `go test ./...` con caché; `-count=1` queda para la verificación que se anota en el handoff.
- Límite conocido (`B3R4-B2`): si `lane open` falla en el pin de un worktree recién creado y además se cancela la consulta al daemon, el mensaje informa los fallos de limpieza registrados, pero no ese worktree, que solo figuraba en la causa clasificada.
- 4.1 · `workspace-create.txtar` comprueba `.yoby/clones` (0700 y vacía) con un comando nuevo del harness, `privdir` (`e2e_test.go`), porque el `PATH` aislado no trae `stat`. Agrega un origen relativo (`--repo repos/api.git` desde `$WORK`) y uno dentro de `workspaces/` (`workspace.plan_failed`). La ayuda sin el subcomando ya la cubre `cli_test.go`; vía de escape: ninguna variable de entorno de producción (solo `XDG_*` y las de identidad de Git) ni flag de lanes evita el contenedor.
- 3.4 · Las reglas viven en `internal/archtest/target_access_test.go` (línea agregada a tasks.md). Excepciones por función con exactamente los símbolos que usan; el test falla si una excepción permite un símbolo que su función no usa. `canonicalLanesDir` figura con lista vacía (no necesita ninguno: delega en `resolveStructurePath`, que es "la resolución de `repositories/` y `lanes/`").
- 3.4 · Regla del permiso del ejecutor del target: para que nombrar archivos signifique algo, los usos salieron de `executor.go` a `sys/local/git_identity.go` (identidad), `target_clone.go` (clonado, rama inicial y `CheckBranchName`) y `target_catalog.go` (init y commit del catálogo); `clones.go` lee la rama del clon privado. La regla recorre todo el módulo salvo `sys/git` y los tests, por la ruta de importación de `sys/git`.
- 3.3 · El diseño no fija el valor de los topes: 1 MiB para `.git/config` y `gitdir` (`maxGitMetaFile`, `repo_format.go`) y 4 MiB para `Checkout.ReadFile` (`MaxCheckoutFile`, `checkout.go`: `mise.toml` y archivos de tareas). Superarlo da `ErrCheckoutTooLarge`, sin datos.
- 3.2 · `ObserveForOpen` usa `os.Lstat` y cuenta como ocupado **cualquier** `repositories/<nombre>` (también un enlace o un archivo): no se clona, y la observación anclada lo da como no disponible. Cambiar solo `Stat` por `Lstat` manteniendo `IsDir()` habría hecho que `lane open` clonara por red para fallar con `EEXIST`, y rompía B1-M7 (`lane.base_not_found`, `lane_test.go`). `internal/workspace/open.go` (`ObserveForOpen`).
- 3.2 · Reparto del origen local: el clasificador puro `workspace.LocalOriginPath` (también lo usa el plan, que rechaza un local relativo con `ErrRelativeLocalOrigin`), la resolución de enlaces por el ancestro más cercano en `local.RealPathNearest` (sin limpiar la ruta, para que un `..` tras un enlace se resuelva como el núcleo) y la orquestación en `commands/origin.go`. `open` y `lane open` solo comprueban los repos que van a clonar. `yoby init` resuelve el relativo pero no comprueba `workspaces/`.
- 3.2 · El nombre del clon privado es `<nombre>-<CloneNonce>`; `commands` pasa `randomSuffix()` y, sin nonce, el plan usa `clon`. La rama la lee el ejecutor en `PublishRepoStep` (antes del rename, solo si hay observador en el contexto); un fallo al leerla deja la rama vacía, como antes. `local.CurrentBranch` se retiró.
- 3.1: el efecto vive en `internal/sys/local/clones.go` (tests en `clones_test.go`, línea agregada a tasks.md). `PrepareClonesStep` crea `.yoby` si falta (0755) y `clones` (0700, con `fchmod` si ya existía); su deshacer retira `clones` entero. El deshacer de `PublishRepoStep` comprueba el inodo antes y después de devolverlo a la carpeta privada; si lo devuelto no es el publicado, lo repone sin borrarlo. El destino ocupado se informa envolviendo `EEXIST` (`errors.Is(err, fs.ErrExist)`). `golang.org/x/sys` pasa a dependencia directa.
- Test de corte en paralelo: el padre fija el entorno aislado una vez (`setupIsolatedEnv` y `XDG_RUNTIME_DIR`) y los subtests con `t.Parallel` crean fixtures sin `Setenv` — `t.Setenv` solo entra en pánico si el propio test o un ancestro es paralelo, y ningún código de producción de estos comandos cambia el entorno del proceso (`grep os.Setenv`).
- `lane close`, tras un `ErrRelay` en el retiro: decide con `StatLaneRepo` (lectura anclada) si el checkout ya no está (`B2-F1`) — sin relevo no hay otra forma de saberlo, y la regla de lecturas ancladas del ADR-0021 lo permite.
- Clonado privado en `.yoby/clones/` (target, con red y agente, ADR-0008); identidad por `.gitconfig` en tmpfs (`git config --file`), no `GIT_AUTHOR_*`.
- Montajes en las mismas rutas del target; `HOME` del relevo por `MkdirTemp` en `/tmp`; `update-ref --stdin` vía `proc.*` del relevo.
- Salvo `lane open`, las lanes no descargan ni usan la experiencia actual de yoby; operaciones sobre archivos expuestos como funciones Go con nombre.
- Se conservan `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `GIT_CONFIG_NOSYSTEM` y `GIT_TEMPLATE_DIR` (R3); origen local relativo contra `cwd` (R3).
- Testscripts con `docker` falso en `PATH` aislado, sin vía de escape en producción; ADR-0021 `Propuesto` hasta 6.1, ADR-0017 `Reemplazado en parte`.
- Autorizado por el usuario (2026-12-15) para mantener `go test ./...` en verde en 1.1: migrar `init-falla-commit.txtar` a `GIT_CONFIG_GLOBAL`, adelantar `signal_test.go` (falso `ssh` en `PATH`) desde 4.1, otorgar `git.AllowTargetExecution` en `sys/local` y mantener el puente temporal `ensureLaneGitRunner` en `sys/local/git.go` hasta 2.3.
- `Runner` (`Run` + `StartProc`/`Proc`) y `AllowTargetExecution` como única función de permiso del target — permite que `UpdateRefCASIfHead`/`VerifyHeadLocked` pasen por el ejecutor sin duplicar `os/exec` y deja un único símbolo que vigilar en `archtest` (3.4). `CheckIdentity` usa `dir = ""` (`cmd.Dir = "/"`).
- Subcomando oculto del relevo fijado como `__git-relay` (`docker.RelayHiddenSubcommand` / `local.GitRelayHiddenSubcommand`), a registrar en `internal/cli` en 4.1. `commands` resuelve rutas estructurales (`resolveWorkspaceStructurePaths`) y pasa las resueltas a `PlanLane*` manteniendo `lc.wsDir` crudo en `observeWorkspaceContainers`, `PlanOpen` e `IsStale`.

## Descartado
- Lista permitida + pausa de Compose (incompleta); `docker exec` al workspace (no sirve apagado ni es confiable) o por llamada (lento); montar en `/workspace/...` con traducción de rutas (rompe operandos y worktrees externos); clonar en contenedor desechable (sin red ni agente).

## Preguntas para el usuario
(ninguna)
