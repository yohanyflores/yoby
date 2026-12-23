# Handoff: cuentas-de-agentes

## Estado
- **Tarea:** todas hechas; cambio archivado con sync de specs, autorizado por el usuario.
- **Agente y fecha:** Claude Code/Opus 5.6:implementador, 2026-12-22

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** Claude Code/Opus 5.6
- **Revisor:** OpenCode/GPT-6.3 Astra (plan, rondas 1 y 2) · Antigravity/Gemini (implementación)

## Próximo paso
Integrar en `main` desde la copia principal con el skill `worktree` (`close`), autorizado por el usuario.

## Revisión del plan (ronda 1)
2026-12-22 · OpenCode/GPT-6.3 Astra · **Veredicto: con cambios** (4 altos, 6 medios, 2 bajos). Respuesta del planificador, el mismo día:

| Hallazgo | Respuesta |
| :--- | :--- |
| Alta: una credencial sin tokens podía pisar la copia buena | Aceptado: el ADR define sesión completa, sin sesión, no admitida e inválida; se comprueban origen y destino antes de escribir |
| Alta: la cuenta sin sesión de `--new` tomaba una sesión manual | Aceptado, quitando la causa: `--new` no anota nada; el comando espera el login y guarda esa sesión (design.md, decisión 5) |
| Alta: el temporal con la credencial quedaba en el perfil montado | Aceptado: se prepara en `user/agent-accounts/` y se renombra |
| Alta: la identidad y la organización, escritas por el contenedor, llegaban al host | Aceptado: solo viajan huellas; la organización no viaja; errores con mensaje fijo |
| Media: guardar B podía estropear su etiqueta | Aceptado: se compara cuenta y organización, y si no coinciden se conserva la previa |
| Media: cortes y pendientes de `--new` | Desaparece con el segundo |
| Media: raíz sin anclar y lectura sin límite | Aceptado: ADR y tarea 2.2 |
| Media: `sys/local` no puede importar `agent` | Aceptado: design.md, decisión 1 |
| Media: `Apply` no devuelve avisos | Aceptado con otra solución: la etiqueta va en un segundo plan (design.md, decisión 6) |
| Media: tomar además `LockWorkspace` | **Rechazado en parte.** Las cuentas son del perfil, no del workspace: les toca el candado de raíz que espera (ADR-0024, punto 3, como los agentes instalados). Aceptado: tomarlo antes de observar, y probar contención, raíz insegura y formato |
| Baja: renovación durante el comando | Aceptado: documentada en el ADR |
| Baja: `remove`, `ParseID` y ARCHITECTURE | Aceptado: `remove` sale; `save` con otro nombre renombra |

## Revisión del plan (ronda 2)
2026-12-22 · OpenCode/GPT-6.3 Astra · **Veredicto: con cambios** (1 alta, 1 media, 3 bajas). El revisor dio por resuelto lo demás de la ronda 1 y comprobó que todos los escenarios tienen tarea. Respuesta del planificador, el mismo día:

| Hallazgo | Respuesta |
| :--- | :--- |
| Alta: `save N` reemplazaba una N dañada, que podía ser la única copia | Aceptado: una cuenta dañada nunca se reemplaza; `_invalid` con la ruta del archivo, también si es la misma cuenta |
| Media: `use N --new` cortado no siempre se recupera repitiéndolo | Aceptado: tabla de recuperación por estado en design.md, decisión 5; 3.1 y 4.3 ajustadas |
| Baja: dos esperas a la vez | Aceptado: gana la primera; la otra da `_exists` con ese nombre |
| Baja: origen completo solo si existe, y salida sin terminal | Aceptado: ADR, design.md y un escenario nuevo |
| Baja: tope de tamaño del resultado | Aceptado: ADR y 2.2 |

El planificador no pidió una ronda 3: las correcciones siguen lo que indicó el revisor, y se comprueban en la revisión de la implementación.

## Hallazgos
Del 2026-12-22. «En vivo» es con las cuentas reales del usuario, en un workspace remoto; «falsas», con credenciales inventadas y un servidor local que imita la API.
- En vivo: Claude 2.1.353 y Codex retoman en la segunda cuenta una conversación de la primera. → ADR-0036
- En vivo: con Claude interactivo abierto, reemplazar `.credentials.json` cambia la cuenta sin reiniciar. Primero se detiene y pregunta («This session belongs to another organization»); con «Continue, and don't ask again» lo recuerda por sentido en `approvedAccountMoves` de `.claude.json`, y el cambio siguiente no preguntó. `/usage` lo confirmó. → ADR-0036
- En vivo: después del cambio, `/status` mostró el plan nuevo con la organización vieja. → ADR-0036
- Falsas: un Claude abierto vuelve a escribir en `.claude.json` el `oauthAccount` que tenía, aunque se corrija el archivo. Con Claude cerrado, la corrección se mantiene. → ADR-0036
- `.credentials.json` de Claude no es solo de la cuenta: según sus notas de versión, guarda también secretos de plugins. Por eso se cambian claves y no el archivo. → ADR-0036
- Codex (código de `main` del 2026-12-22): si la cuenta en disco cambió, al renovar da error y no escribe. Su logout puede revocar la sesión. Su cambio de cuentas propio (`chatgpt_account_switching`) está en desarrollo y apagado. → ADR-0036
- En vivo y en el código de Codex (0.172.0 y 0.179.0): la lista de `codex resume` y `--last` solo muestran las conversaciones creadas con la cuenta en uso, también con `--all`. yoby no las toca. Por ID o por nombre no filtra (`named_session_lookup.rs`). Hay un bloqueo también por ID (`cli_resume_account_check`), en desarrollo y apagado por defecto. → ADR-0036, spec y aviso de `use`
- El login de Codex dentro del contenedor funciona con `codex login --device-auth`. → indicación de `use --new`
- `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1` apaga la confirmación de Claude, según sus notas de versión. yoby no lo usa.
- La suite necesita sockets Unix: dentro del sandbox de Claude Code falla con `operation not permitted`. Se corre fuera de él, con un `HOME` falso que tenga identidad de git e `init.defaultBranch = main`. → no se promueve (es de la herramienta)

## Verificación (implementador, 2026-12-22)
`CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt` y `openspec validate --strict`, limpios. `go test ./...` en verde, con sockets Unix y un `HOME` falso; los que piden Docker real u otro servidor se omiten sin sus variables. Las mutaciones de lo delicado (temporal en el perfil, topes, cuenta dañada, huella esperada, etiqueta ajena, candado después de observar, token en un error, espera que renombra) las detecta algún test.

## Validación en vivo (5.2)
Solo lo que el usuario confirmó, con sus cuentas reales y el binario de `4db6579`:
- 2026-12-22 · `save` guardó las cuentas en `mig-remoto` (remoto) y en `mig` (local). No dijo de qué agentes ni con qué nombres.
- 2026-12-22 · Las dos cuentas de Claude quedaron creadas en `mig-remoto`. La segunda entró con `use --new`: el comando esperó y siguió solo después del login.
- 2026-12-22 · Claude, misma conversación: con la primera cuenta escribió «hola»; con la segunda, otro «hola» y respondió «Hola de nuevo», así que vio lo anterior.
- 2026-12-22 · Claude, `use` de vuelta a la primera con la sesión abierta: pidió autorizar el cambio de cuenta y recordó los dos saludos.
- 2026-12-22 · Claude recién abierto, en los dos sentidos: `/status` y `/usage` coincidieron con la cuenta activa. No dijo nada de los MCP ni de la configuración.
- 2026-12-22 · Codex: con la segunda cuenta, `codex resume` no muestra las conversaciones de la primera. El escenario de la spec se corrigió: se retoma por ID (aprobado por el usuario).
- 2026-12-22 · Codex 0.179.0: con `owner-lefp-personal` activa y sin cambiarla (`auth.json` intacto desde las 02:35 UTC), `codex resume <ID>` retomó dos conversaciones que tienen cuentas creadoras distintas, y en las dos recordó los saludos. Retomar por ID cruza de cuenta.
- 2026-12-22 · Codex: el usuario confirmó que `/rename` y `codex resume <nombre>` funcionan. En el servidor: `hola-papi` se creó y nombró con `owner-lefp-personal`, y 11 segundos después se activó `yohany2flores-personal`.
- 2026-12-22 · Codex, volver a `yohany2flores-personal`: después del cambio creó una conversación nueva y respondió, según los registros. El usuario dijo que hizo la prueba, sin reportar problemas.
- 2026-12-22 · MCP y configuración: el usuario vio que algunos MCP necesitaban reconectarse, no recuerda de qué agente, y lo da por bueno. → ADR-0036
- 2026-12-22 · Codex, aviso: entendió el aviso de `use` («Un codex abierto…») como que había uno abierto. Se reescribió como condición («Si tienes un codex abierto…»), en los dos agentes.

## Decisiones menores
- Un nombre de cuenta inválido es `cli.usage` (código 2), antes de conectarse: design.md no le daba código.
- La interrupción de la espera de `--new` es `agent.account_failed`; ese error y el de un corte de SSH dicen cómo guardar la sesión nueva y cómo volver a la anterior.
- Quitar la sesión borra el archivo si no queda nada más en él (siempre en Codex), como al cerrar la sesión en el agente.
- Si la cuenta activada no tiene guardado el nombre que muestra Claude, y el que hay es de otra, `use` avisa.
- El temporal tiene un nombre fijo, `user/agent-accounts/.pending.tmp`: lo que deja un corte lo reemplaza la escritura siguiente.
- `catalog.ID` ahora se lee de JSON (`UnmarshalText`, con las reglas de `ParseID`), para que los nombres crucen el protocolo ya validados.
- El usuario aprobó: cambiar solo la credencial, `save`/`use`/`use --new`/`list`, solo Claude y Codex, cambio manual, y dejar la confirmación de Claude.
- `use <cuenta> --new` conserva la forma aprobada por el usuario: probamos quitarle el nombre y pedir `save` después, y la aceptó solo si no había otra opción.
- El ADR es el 0036 porque el 0035 es de `agente-ssh-en-el-workspace`.

## Descartado
- Que `use codex` muestre el `codex resume <ID>` de la última conversación: propuesto; el usuario se quedó con `/rename` y el nombre.
- Una cuenta «sin sesión» anotada por `use <nombre> --new`: obligaba a adivinar de quién era la primera sesión sin guardar.
- `remove`: no estaba aprobado y ya no hace falta para corregir un nombre.
- Una carpeta por cuenta con enlaces: primera propuesta del planificador, reemplazada por la idea del usuario (ADR-0036, opción 1).

## Preguntas para el usuario
- Ninguna.

## Revisión de la implementación (ronda 1)
2026-12-22 · Antigravity/Gemini · **Veredicto: con cambios** (1 alta, 0 medias, 3 bajas). Se completó la revisión sobre los 6 puntos de comprobación (confirmando el hallazgo alto detectado inicialmente por OpenCode/GPT-6.3 Astra y reproduciéndolo también en Codex).

| Severidad | Archivo:línea | Qué falla | Cómo reproducirlo |
| :--- | :--- | :--- | :--- |
| Alta | `internal/sys/local/agent_credential.go:208,253` · `internal/sys/local/agent_account.go:314` | `parseJSONObject` no comprueba `utf8.Valid(data)`: `encoding/json` sustituye bytes UTF-8 inválidos por `U+FFFD` al validar campos de texto en `o.text`, mientras `json.RawMessage` conserva el byte crudo. Una sesión dañada con UTF-8 inválido pasa por completa y sobrescribe la copia buena; a la inversa, una cuenta guardada dañada con UTF-8 inválido figura como sana (`damaged:false`) y se sobrescribe al guardar. Afecta a `claude` y a `codex` (incluido el payload de `id_token`). | Con el CLI en una raíz temporal: (1) guardar B y A de Claude, sustituir el contenido de `refreshToken` activo por el byte `0xff` entre comillas y ejecutar `use claude b`: sale 0, `a.json` pierde el token bueno (`rt-a-GOOD`) y `list` informa `damaged:false`; (2) con ese `a.json` corrupto y una sesión válida de A, `save claude a` sale 0 (`updated`) en vez de `agent.account_invalid`; (3) con `0xff` en `tokens.refresh_token` de Codex, `save codex c` sale 0 y guarda el byte inválido. |
| Baja | `internal/sys/local/agent_credential.go:185-187` | `parseStoredAccount` carga `oauthAccount` sin comprobar `labelMatches(label, id)`. Si el archivo guardado tuviese una etiqueta alterada (solo posible fuera de yoby, porque `user/agent-accounts/` no se monta), `runAgentAccountLabelStep` la copiaría tal cual en `.claude.json`. | Escribir en `user/agent-accounts/<perfil>/claude/a.json` un `credential` válido con `"oauthAccount":"roto"` y ejecutar `use claude a` con `.claude.json` existente de otra cuenta: se escribe `"oauthAccount": "roto"`. |
| Baja | `internal/sys/local/agent_account.go:279` | `publishAccountFile` devuelve `f.Close()` directo después de `Renameat2` en vez de traducirlo a `errAccountWrite` como el resto de errores del paso. No filtra tokens (`f` usa `.pending.tmp`), pero rompe la regla de mensajes fijos si `close` fallase. | Inspección de `internal/sys/local/agent_account.go:279`. |
| Baja | `docs/ARCHITECTURE.md:99` | En §4 «Candados y concurrencia» la lista entre paréntesis no incluye el candado de cuentas de agentes (`_agent-accounts`), aunque sí aparece en la viñeta de «Cuentas de los agentes» (línea 109) y en §5 (línea 190). | Leer `docs/ARCHITECTURE.md:99` frente a `docs/ARCHITECTURE.md:109,190`. |

Comprobaciones cerradas sin hallazgos bloqueantes adicionales:
- **Pérdida de cuentas y orden de pasos:** salvo el caso de UTF-8 inválido, todo orden de pasos, corte antes de cada renombrado y cuenta dañada conserva las credenciales y nunca sobrescribe una dañada (`RENAME_NOREPLACE`, relectura con huella y verificación antes de quitar la sesión).
- **Privacidad y temporales:** ningún token ni campo de identidad sale del target en protocolo, resultados o errores (`TestTargetServerHidesCredentials`, `TestAgentAccountErrorsHideContent`); `user/agent-accounts/` nunca se monta (`TestAccountsNotMounted`, `TestMountAndWriteRule`) y `.pending.tmp` se prepara solo ahí.
- **Acceso anclado y topes:** lecturas y escrituras en `user/identities/` van ancladas con `O_NOFOLLOW`, verificando archivo regular e inodo y con topes de lectura y publicación (`1 MiB` credenciales, `32 MiB` `.claude.json`).
- **`use --new`:** suelta el candado durante la espera, vuelve a observar bajo candado antes de guardar, rechaza renombrar una cuenta ya guardada y cumple la tabla de recuperación de `design.md` (decisión 5).
- **Cobertura de escenarios y arquitectura:** todos los escenarios de `specs/agentes/spec.md` que no requieren un agente real tienen pruebas efectivas (faltará añadir el caso de UTF-8 inválido al corregir el hallazgo alto); `docs/ARCHITECTURE.md` describe con precisión los paquetes, invariantes y el flujo implementado.

Respuesta del implementador, el mismo día. Aceptados los cuatro, cada uno de código con un test que falla sin el arreglo, salvo el cierre del archivo:
- **Alta:** `parseJSONObject` rechaza lo que no es UTF-8, y `text` trata como vacío un texto con U+FFFD, porque un escape `\ud800` suelto tenía el mismo efecto. Tests: `TestInspectCredential`, `TestAgentAccountBrokenBytes`.
- **Baja (etiqueta guardada):** se ignora si no es de la cuenta. Test: `TestAgentAccountForeignStoredLabel`.
- **Baja (`Close`):** el temporal se cierra antes de renombrarlo, con el mensaje fijo.
- **Baja (ARCHITECTURE):** el candado de las cuentas está en la lista.

No se pide una ronda 2: el arreglo del hallazgo alto es de una condición y lo prueban los casos que dio el revisor.
