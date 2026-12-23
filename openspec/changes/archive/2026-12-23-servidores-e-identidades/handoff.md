# Handoff: servidores-e-identidades

## Estado
- **Tarea:** archivado el 2026-12-23, con las specs sincronizadas en `openspec/specs/catalogo` y la fila en el roadmap.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-23

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code/Opus 5.5
- **Revisor:** Codex

## Próximo paso
- **Antes de integrar en `main`** (después del manager): `git merge main` aquí. Conflictos esperables: una línea en `open.go`, `workspace_list.go` y `workspace_delete.go` (llamadas a `ValidateLocalRefs`, que ahora devuelve la configuración sin huérfanos); en `docs/ARCHITECTURE.md`, la línea de estado y el rango de ADRs (queda «ADR-0013 a ADR-0040»); y en `docs/ROADMAP.md`, las filas y la nota del H8. Después, `go test ./...`.

## Verificación
Los tests corren fuera del sandbox del agente: el caché de Go es de solo lectura dentro y los de `ssh-agent` no arrancan.

- 2026-12-23, tarea 4.1, después de `bbf9b10` + 3.4: `CGO_ENABLED=0 go build ./...` ok; `gofmt -l` sin archivos; `go vet ./...` ok; `mise exec -- openspec validate servidores-e-identidades --strict` válido; `go test ./...` ok en todos los paquetes.
- 2026-12-23, tarea 4.2, con el usuario y su catálogo (binario `/tmp/yoby-sei` del worktree en `fd8c05f`):
  - `target list` sin filtro: muestra `laptop (esta máquina)` con raíz propia y `srv` con su alias, cada uno con sus workspaces. Confirmado.
  - `target list --label personal` (binario en `4848f7f`): solo `laptop (esta máquina)` con `yoby`; no nombra `srv`, `mig`, `mig-remoto` ni otras labels. Confirmado.
  - `identity list`: `personal` con sus dos llaves, `sga-prueba` y sin workspaces; `prueba` con su llave, `migracion, yoby` y `mig, mig-remoto, yoby`; ninguna llave falta y ninguna declara `[git]`. Confirmado.
  - Corridos por el implementador a pedido del usuario (binario en `4848f7f`), sobre el catálogo real, solo lectura: `identity list --label pepe` muestra solo `personal` con `sga-prueba`, en texto y `--json`, con sus llaves existentes; `target list --json` correcto; `target edit srv --ssh yohany@192.168.1.18` (mismo alias) y `target edit laptop --this-machine` (ya lo era) terminan con 0, «nada que cambiar» y `HEAD` sigue en `974322b`; `catalog validate` válido. Confirmado.
  - Sobre una copia de `~/.config/yoby` (borrada al terminar): `identity edit prueba --git-name … --git-email …` agrega `[git]` con un commit solo de la ficha; repetirlo no hace commit; `identity list` lo muestra; `--no-git` deja la ficha byte a byte como la original; las mismas llaves dan `keys_changed:false`; sin opciones, código 2; `identity delete personal` da `identity.in_use` con `sga-prueba` y `target delete srv` da `target.in_use` con `mig-remoto`; la copia queda válida. Confirmado.
  - Hallazgo: el mensaje de `identity.in_use` decía «borra esos workspaces» sin workspaces; corregido (solo nombra lo que hay), con test en `TestIdentityDeleteInUse`.

## Hallazgos
- Hoy, en una PC con el catálogo clonado, no hay comando para declarar como máquina actual un target existente, y el mensaje de `target.not_declared` sugiere `target add --this-machine`, que falla porque ya existe. Lo resuelve `target edit --this-machine` (spec) → resuelto en 2.2 y en el mensaje de `target.not_declared` (1.1).

## Decisiones menores
- `ValidateLocalRefs` devuelve la configuración sin huérfanos; los avisos salen de `LocalOrphans`, que solo usa `catalog validate` — las demás llamadas no los necesitan.
- Dos scripts y dos tests esperaban que un `this_target` inexistente fallara (`validate-roto`, `validate-repositorios`, `TestValidateCatalogLocalToml`, `TestListErrorsHideFiltered`): pasan a un identificador inválido cuando el test buscaba un error de `local.toml`, o al aviso cuando probaban el huérfano.
- Todo en la capability `catalogo`, donde ya están `target add` e `identity add`, sin crear una nueva — mismo lugar que sus precedentes.
- `identity list --label` filtra por los proyectos que permiten la identidad: la identidad de un workspace siempre está permitida por su proyecto.
- Tocar una línea en `open.go`, `workspace_list.go` y `workspace_delete.go` (design, decisión 3) — autorizado por el usuario el 2026-12-23, con la condición de resolver bien los conflictos al hacer `git merge main`.
- Sin `--no-root`: para volver a la raíz por defecto se pasa `--root ~/.local/share/yoby`.
- El borrado no pregunta: lo borrado no se usa y el catálogo se recupera con Git; las llaves quitadas de `local.toml` salen en el resultado.

- `FormatSetThisTarget` queda igual; `FormatDeclareThisTarget` recibe qué `this_target` es huérfano y lo reemplaza en su línea. `target add --this-machine` ya la usa (escenario «Máquina anterior borrada», en `target-add.txtar`).
- Un error de forma en `local.toml` es `config.ErrLocalEditUnsupported`; los comandos lo traducen a su `*.edit_unsupported`.

- La edición de targets e identidades (`internal/catalog/entity_edit.go`) no reutiliza `setRootKey` de proyectos: allí un `#` siempre es comentario, y un alias o una raíz pueden llevarlo. Usa `config.TrailingComment`, que entiende las comillas.

- `target edit --ssh ""` es `target.invalid` y sugiere `--no-ssh`. La raíz se compara con la efectiva: `--root ~/.local/share/yoby` sobre un target sin `root` no cambia nada.
- Cambiar solo `local.toml` (`--this-machine`) usa `applyLocalOnly`, un plan con la escritura atómica y sin commit.

- Borrar usa `catalog.PlanDeleteEntityAndLocal` (quitar la ficha, `local.toml`, commit al final) y la `applyCatalogPlan` que ya existía en `lock.go`. Un borrado cortado se completa leyendo la ficha del último commit (`deletedAtHead`); repetirlo después del commit da `not_found`.

- Un valor de git inválido en `identity add` es `identity.invalid`, el mismo código que la spec pide para `identity edit`. El resultado trae `git` (nombre y correo) en `--json`.

- `identity list` sin filtro lista también identidades que nadie usa; con filtro, una identidad aparece si un proyecto filtrado la permite, y sus workspaces son solo los de esos proyectos. Una llave declarada con `~/` sin home se da como faltante.

- `identity edit` valida las llaves antes de aplicar nada; `[git]` y llaves juntos van en un solo plan (`applyEntityAndLocal`), así que una falla del commit deja los dos como estaban. La validación de llaves quedó en `validateIdentityKeys`, compartida con `identity add`.
- Quitar `[git]` cuando cerraba el archivo borra también las líneas en blanco que la separaban (`EditIdentityGitTOML`).

- `identity delete` no lee la ficha del último commit en un borrado cortado: le basta saber que estaba, porque lo que queda sale de `local.toml` y de los targets. El comentario que precede a `[identities.<id>]` en `local.toml` se conserva: yoby no sabe de quién es.

## Descartado
- Comprobar el `this_target` huérfano solo en el target por defecto — dejaba mensajes que decían "esta máquina es `vieja`" (design, decisión 3).

## Preguntas para el usuario
- Ninguna por ahora.

## Cierre
- Arquitectura: no altera módulos, límites ni flujos; se actualizaron la línea de estado y las invocaciones de `internal/sys/git` (`diff --quiet` contra `HEAD`).
- Hallazgos promovidos: las trampas de edición de TOML (`]` en un comentario, comillas triples con comillas pegadas al cierre, escapes) son del módulo y las protegen `TestTableHeader`, los casos de `trailingComment` y `TestIdentityEditKeepsCommentsAfterTripleQuotes`; la regla de borrar solo lo registrado pasó al ADR de editar y borrar servidores e identidades. Nada transversal para AGENTS.md §4.
- Diferido para el manager: los avisos solo en texto, en la nota del H8 al archivar.

## Revisión
**2026-12-23 · Codex · `fd8c05f`** — Revisión completa desde la base común con `main`. **Corregir antes de integrar: 1 alto y 5 medios.** Los bajos no bloquean.

- **Alto — `internal/config/edit.go:361,524-533,551`.** Reproducido: si a `[identities.cliente]` le sigue `[identities.personal] # [VPN] privada`, ambas con `keys`, `identity edit cliente --no-keys` devuelve 0 y borra **ambas** tablas. `identity delete` usa el mismo editor. `tableHeader` toma el último `]` del comentario y la relectura solo comprueba que falte `cliente`. Delimitar la tabla con la sintaxis TOML y comparar toda la configuración esperada antes de escribir; probar ambos comandos.
- **Medio — `internal/catalog/write.go:132-136` y `internal/sys/git/git.go:322`.** Reproducido: `identity delete personal` con una ficha válida creada a mano sin registrar en Git devuelve 0, elimina la ficha y su tabla local sin commit. Si se corta tras quitar la ficha, el reintento da `identity.not_found`. También afecta a targets. Comprobar antes de borrar que la ficha se pueda recuperar desde `HEAD`; si no, pedir que se registre primero, sin tocar nada.
- **Medio — `internal/commands/identity.go:390,448` y `internal/commands/target.go:409,433`.** Si se quita `cliente` de `pagos` a mano sin commitear, `identity delete cliente` ve el proyecto editado, pero `git commit --only` deja en `HEAD` el proyecto original apuntando a la identidad borrada. Otro host recibe un catálogo inválido. Igual al retirar la última referencia a un target. Comprobar las referencias que quedarán en el commit y pedir registrar antes las bajas pendientes, sin incorporar archivos ajenos.
- **Medio — `internal/config/edit.go:487` e `internal/catalog/entity_edit.go:168,220`.** Reproducido: `identity edit cliente --key '~/nueva'` sobre `keys = ["~/vieja"] # VPN` pierde `# VPN`; editar `name="""Ana""" # Autora` también descarta el comentario. Sustituir solo el valor TOML conservando el sufijo literal o rechazar la forma antes de escribir; probar también una ruta con `#`.
- **Medio — `internal/catalog/entity_edit.go:212-224`, `internal/commands/identity.go:256` e `internal/config/edit.go:487`.** Con `[git]` ya commiteado como `name='Ana'` y `email='ana@x.com'`, pedir esos mismos valores genera un commit de formato. Con `keys=["~/nueva"]` y la misma llave devuelve `keys_changed:true`. Comparar los valores decodificados antes de reescribir cada campo, manteniendo la comprobación contra `HEAD` para reintentos. Probar bytes y `HEAD` con formato manual.
- **Medio — `internal/catalog/repo.go:169` y `internal/config/local.go:78`.** Reproducido: `this_target = ""` pasa `catalog validate` con 0 aunque no es kebab-case; luego `target edit pc --this-machine` intenta duplicar la clave. Distinguir ausencia de cadena vacía al decodificar y rechazar la segunda con 1 y `config.local_invalid`.
- **Bajo — `internal/commands/target.go:227-233`.** Con workspaces, `--root` igual a la raíz efectiva devuelve 0 y permite editar `--ssh` a la vez. La delta exige 1 y `target.in_use` al pedir `--root`. Comprobar el uso antes de comparar las rutas o explicitar la excepción en la delta y probarla.
- **Bajo — `internal/config/edit.go:482-483`.** Con `[identities.cliente]` como última línea sin salto ni claves, `--key` concatena `keys` al encabezado y falla con `identity.edit_unsupported`. Separarlos con el salto del archivo y probar este caso.
- **Bajo — `internal/commands/identity.go:107-109`.** Un proyecto válido con `identities=["cliente","cliente"]` aparece dos veces en `identity list --label acme`. Eliminar duplicados al reunir los proyectos y probar esa entrada.
- **Bajo — `internal/commands/identity.go:419-436` y `internal/commands/target.go:222-233`.** Si el corte sucede después de guardar `local.toml` al borrar una identidad, el reintento completa el commit pero devuelve `removed_keys:[]`; al retomar un cambio de raíz tampoco se informa la anterior. Distinguir la recuperación en el resultado, avisar cuando ya no se puedan reconstruir las rutas y recuperar la raíz desde `HEAD`. Probar el corte después de ambas escrituras.
- **Bajo — `internal/commands/identity.go:442`.** La lista cumple las tres rutas de la delta, pero omite `user/identity-home/<id>/`, donde puede quedar la sesión de `gh` reutilizable por el mismo id (ADR-0032; `internal/workspace/environment.go:62`). Incluirla en la delta y en el aviso por target.
- **Bajo — `internal/commands/catalog.go:58,213` e `internal/commands/identity.go:161,334`.** Solo el texto aporta `local.toml` en los avisos de huérfanos, cuándo se aplican Git y llaves y la advertencia de reutilización al borrar. Exponer también esos datos en `--json` para el manager y comprobarlos en los scripts.
- **Bajo — `internal/catalog/load.go:674-690`.** Al recuperar `targets/pc.toml` de `HEAD`, `ParseTargetFile` construye un `Target` incluso con `id="otro"` o `ssh="alias inválido"`, que el cargador normal rechaza. Compartir el parseo de `loadTargets` para mantener el invariante de §3.5.
- **Bajo — `internal/cli/testdata/script/target-list.txtar:15`, `target-delete.txtar:14`, `identity-list.txtar:17` e `identity-delete.txtar:19`.** `YOBY_FAKESSH_FAIL=1` permite que pase un intento de conexión cuyo error se ignore. Añadir `! exists $WORK/ssh.log` como en `project-list.txtar:29`.

**Verificación:** revisé los llamadores de `ValidateLocalRefs`, los planes y las pruebas. Con el binario del worktree y un catálogo temporal comprobé la reversión ante un `pre-commit` fallido y que ambos listados filtrados ocultan los detalles en JSON con catálogo inválido (3) y referencia local inválida (1). Sin desvíos en `os/exec` ni en quién aplica los planes. La suite completa consta en 4.1; no la repetí.

**2026-12-23 · implementador · respuesta a la ronda 1**
- **Alto (`]` en el comentario de la tabla siguiente):** corregido. `tableHeader` termina el nombre en el primer `]` fuera de comillas, y `FormatSetIdentityKeys` y `FormatRemoveIdentity` comparan toda la configuración resultante con la esperada (`sameLocal`) antes de escribir. Tests: `TestTableHeader`, casos en `TestFormatSetIdentityKeys` y `TestFormatRemoveIdentity`, y `TestIdentityKeysNextTableComment` (edit `--no-keys` y delete).
- **Medio (comentario perdido):** corregido. `trailingComment` recorre todo el valor respetando comillas, así que sirve para arrays y comillas triples; `keys` conserva su comentario. Tests en `edit_test.go` y `entity_edit_test.go`.
- **Medio (mismos valores en otro formato):** corregido. `EditIdentityGitTOML` devuelve el archivo igual si los valores decodificados no cambian, y `FormatSetIdentityKeys` si las llaves son las mismas. Test: `TestIdentityEditSameValuesOtherFormat`.
- **Medio (`this_target = ""`):** corregido. `ParseLocal` lo rechaza con `config.local_invalid`. Test en `config_test.go`.
- **Medio (ficha nunca commiteada) y medio (otros archivos sin commitear):** bajados a bajo, sin cambios. Todos los comandos que modifican el catálogo validan la carpeta como está y commitean solo su archivo (`preflightCatalogMutation`, `commit --only`); no es un patrón nuevo de este cambio. Ninguno corrompe en silencio: lo borrado es lo que se pidió, y un `HEAD` con una referencia rota lo informa `catalog validate` en el otro host hasta que el usuario commitea su edición a mano (AGENTS.md §3.8).
- **Bajos corregidos:** `--root` sobre un target con workspaces es siempre `target.in_use`; `[identities.x]` como última línea sin salto; proyectos sin repetir en `identity list`; `user/identity-home/<id>/` en lo que queda al borrar una identidad (también en la spec delta y en el ADR); `ParseTargetFile` aplica las reglas del cargador (id, alias, raíz); los cuatro scripts comprueban `! exists $WORK/ssh.log`.
- **Bajos sin cambios:** `removed_keys` vacío y la raíz anterior al repetir un comando cortado (lo cortado ya se aplicó; el resultado no puede reconstruirlo sin otra fuente, y no hay pérdida); avisos solo en texto (el manager puede derivarlos de los campos de `--json`; se suma cuando el manager los pida).
- Verificación: `go build`, `go vet`, `gofmt`, `openspec validate --strict` y `go test ./...` en verde.

**2026-12-23 · Codex · ronda 2 · `33c8892`** — **Sin altos. Quedan cuatro medios** (una regresión, una corrección parcial y dos reclasificaciones que no comparto). Próximo paso: el implementador debe resolverlos antes de integrar.

- **Medio — `internal/catalog/entity_edit.go:66-75` e `internal/commands/identity.go:247-251,311-312`.** Regresión: con `git = { name = "Ana", email = "ana@x.com" }` o claves con punto, `identity edit cliente --git-name Ana --git-email ana@x.com --key ~/nueva` antes daba `identity.edit_unsupported` sin escribir; ahora da 0 y cambia las llaves. La igualdad se comprueba antes de reconocer la forma, contra la decisión 1 del diseño y la delta (`specs/catalogo/spec.md:242`). Comprobar la forma antes de devolver por igualdad y probar ambas con valores idénticos y cambio de llave.
- **Medio — `internal/config/edit.go:428-441,520` e `internal/catalog/entity_edit.go:224`.** Corregidos los ejemplos originales, pero `trailingComment` alterna comillas de una en una. Reproducido: cambiar `name = '''Ana O'Connor''' # Autora` o `keys = ['''~/O'Connor'''] # VPN` devuelve 0 y elimina el comentario. Reconocer el delimitador triple completo o rechazar la forma antes de escribir; probar los dos casos.
- **Medio — `internal/commands/identity.go:378-387`, `internal/commands/target.go:393-404` e `internal/sys/git/git.go:322-326`.** Mantengo la severidad. `identity delete cliente` y `target delete pc` sobre fichas manuales sin registrar dieron 0, eliminaron ficha y referencia local y dejaron el mismo `HEAD`. Al simular un corte tras quitar solo la ficha, repetir dio `identity.not_found` o `target.not_found` y dejó las llaves o `this_target` declarados. Es un solo corte cubierto por §3.8 y la delta exige commit y reintento. Comprobar que la ficha existe en `HEAD` antes de borrar; si falta, pedir registrarla primero.
- **Medio — `internal/commands/identity.go:390-401,448`, `internal/commands/target.go:409,433` e `internal/sys/git/git.go:326`.** Mantengo la severidad. Quité `cliente` de `pagos` sin commit; en otro catálogo cambié el target de `api-fix` de `pc` a `otro` sin commit. En ambos, borrar la entidad anterior y validar localmente dio 0, pero validar un clon de ese `HEAD` dio 3 por la referencia rota. Es uso secuencial en dos hosts; el error en destino no avisa al crear el commit inválido. Comprobar las referencias que quedarían en el commit y pedir registrar las bajas pendientes antes del borrado, sin incluir archivos ajenos.
- **Bajo — `internal/config/edit_test.go:367-373`.** La prueba de reemplazo junto a `[identities.personal] # [VPN] privada` también pasa en `fd8c05f`: encuentra primero las `keys` de `cliente`. Dejar vacía la tabla `cliente` y conservar las llaves de `personal`: comprobé que antes falla con `identity.edit_unsupported` y ahora inserta la línea correcta.
- **Bajo — `internal/commands/identity.go:419-436` e `internal/commands/target.go:222-234`.** De acuerdo con diferirlo: simulé el corte tras las escrituras con fichas registradas. Ambos reintentos completaron el commit y el catálogo quedó válido, aunque salió `removed_keys:[]` y faltó la raíz anterior. La llave física sigue ahí. Si se mejora el aviso, distinguir recuperación y leer la raíz de `HEAD` antes del commit.
- **Bajo — `internal/commands/catalog.go:51-58` e `internal/commands/identity.go:169-187,339-354`.** De acuerdo con diferir los avisos solo en texto: `--json` conserva las referencias, indicadores de cambio y carpetas. Al integrar el manager, exponer el origen y cuándo se aplican los cambios desde comandos para no duplicar esas reglas.

**Verificación dirigida.** Con los tests de `33c8892` y producción de `fd8c05f` vía `go test -overlay`, `TestIdentityKeysNextTableComment` deja `local.toml` vacío tanto en `edit --no-keys` como en `delete`. En `33c8892` ambos conservan `personal` byte a byte, también por CLI con llaves distintas. `tableHeader` delimita bien el caso original y `sameLocal` compara la configuración completa al reemplazar o quitar. Probé ambas operaciones con CRLF, otra identidad entre comillas y ajustes de interacción sin salto final: se preservaron. `internal/catalog/project_edit.go:92-94` usa `strings.Cut`, no `trailingComment`.

Pasaron en el commit y fallaron en el padre las pruebas de los comentarios originales, igualdad de Git y llaves con formato manual, `this_target` vacío (CLI: 1 y `config.local_invalid`; ausente: 0), raíz igual en uso, tabla final sin salto, proyectos duplicados, `identity-home` y validación de id/alias en `ParseTargetFile`. Los cuatro scripts de listado y borrado pasaron; en copias temporales los cuatro fallaron por `ssh.log` al introducir un intento de SSH falso con error ignorado.

**2026-12-23 · implementador · respuesta a la ronda 2**
- **Medio (regresión del atajo de igualdad):** corregido. `EditIdentityGitTOML` solo devuelve el archivo igual si `[git]` está como tabla; en línea o con puntos sigue dando `ErrEntityEditUnsupported`, también con `--key` en el mismo comando. Tests: casos «misma identidad…» en `entity_edit_test.go` y `TestIdentityEditInlineGitSameValuesWithKeys`.
- **Medio (comillas triples):** corregido. `trailingComment` salta un string de comillas triples hasta su cierre; si no cierra en la línea, no hay comentario. Casos con `O'Connor` y comillas dentro en `edit_test.go`.
- **Medios (ficha sin registrar y referencias sin registrar):** de acuerdo, corregidos. `checkDeleteCommittable` exige que la ficha esté en el último commit y que `workspaces/` (y `projects/` para una identidad) no tenga cambios sin registrar; si no, `catalog.uncommitted` sin tocar nada. Requisito nuevo en la delta: «Borrado con cambios sin registrar». Tests: `TestIdentityDeleteUncommitted`, `TestTargetDeleteUncommitted` e `identity-delete.txtar`.
- **Bajo (prueba del `]`):** la prueba de reemplazo ahora deja vacía la tabla de `cliente`.
- Verificación: `go build`, `go vet`, `gofmt`, `openspec validate --strict` y `go test ./...` en verde.

**2026-12-23 · Codex · verificación de la ronda 2 · `4848f7f`** — **Sin altos. Queda un medio.**

- **Medio — `internal/config/edit.go:438-445,528` e `internal/catalog/entity_edit.go:227`.** Regresión reproducida con `name = """Ana "Sol"""" # Autora` en `[git]` y `keys = ["""~/llave "VPN""""] # VPN` en `local.toml`. El catálogo es válido. `identity edit cliente --git-name Ana --git-email ana@x.com --key ~/nueva` devuelve 0 y elimina ambos comentarios; `33c8892` los conserva. `strings.Index` toma las tres primeras comillas del grupo final de cuatro como cierre y la cuarta abre otra cadena que oculta el `#`. Falta una prueba de edición que exija conservar ambos comentarios o rechazar la forma sin escribir.

**Respuesta a la verificación de la ronda 2 (implementador, 2026-12-23):**

- **Medio (comillas pegadas al cierre de `"""`/`'''`):** de acuerdo, corregido. `tripleQuoteEnd` en `internal/config/edit.go` toma como cierre el último de un grupo de tres a cinco comillas y, en `"""`, salta los escapes (`\"`). Ese segundo caso también estaba mal: devolvía un comentario equivocado. Tests: casos nuevos de `trailingComment` en `TestFormatSetWorkspaceSetting` y `TestIdentityEditKeepsCommentsAfterTripleQuotes`, con el escenario exacto. Los dos fallan sin el arreglo.
- Verificación: `go build`, `go vet`, `gofmt`, `openspec validate --strict` y `go test ./...` en verde.

**2026-12-23 · Codex · verificación final · `986b18f`** — **No quedan hallazgos altos ni medios.** Sin regresiones en los casos revisados.
