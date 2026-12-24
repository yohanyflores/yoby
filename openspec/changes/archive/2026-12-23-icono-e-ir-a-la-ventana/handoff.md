# Handoff: icono-e-ir-a-la-ventana

## Estado
- **Tarea:** archivado el 2026-12-23 con autorización del usuario, con las specs sincronizadas (manager, terminal, workspaces) y ADR-0041 aceptado. Nada pendiente; en `main` no se commitea: el usuario revisa el diff.
- **Agente y fecha:** Claude Code/Opus 5.5:implementador, 2026-12-23

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code/Opus 5.5 (asignado por el usuario, 2026-12-23)
- **Revisor de la propuesta:** Codex (asignado por el usuario, 2026-12-23)
- **Revisor del código:** Agy (asignado por el usuario, 2026-12-23)

## Próximo paso
Ninguno: el cambio está archivado.

## Hallazgos
- En el host del usuario, `hyprctl clients -j` muestra la clase `dev.yoby.ws-mig-remoto` de una ventana de yoby (comprobado por el usuario el 2026-12-23). Las de yobydev tienen otra clase (`dev.yobydev.project.…`): hay que comparar la clase entera → ADR-0041.
- `internal/terminal.ParseWindow` ya reconoce la ventana principal y las de lane por clase y título, y `internal/sys/clipboard.ActiveWindow` ya usa `hyprctl activewindow -j` → design.md, decisión 1.

- Hyprland 0.57 (el del usuario es 0.57.2) cambió `hyprctl dispatch` a Lua: `focuswindow address:<a>` falla con código 7, y la forma nueva es `hl.dsp.focus({ window = "address:<a>" })`, que responde `ok`, o `warning: … window not found` con código 0 si la ventana no existe. `hyprctl clients -j` no cambió. → promovido a test `internal/sys/desktop/desktop_test.go` (las dos formas, y qué error se informa); design.md, decisión 1. No va a AGENTS.md §4: es propio del adaptador de escritorio.

- kitty y ghostty aplican `--class`/`--title` de la línea a toda ventana nueva del proceso → promovido a ADR-0041 y a los tests de `internal/terminal/terminal_test.go` (sesión de kitty); el límite de ghostty, al ADR.

## Decisiones menores (implementación)
- `hyprctl` también tiene el plazo de 1 s al enfocar, no solo al listar: un foco colgado no traba `open`.
- `desktop.Windows` descarta una ventana con una dirección que no es `0x` y hasta 16 dígitos hexadecimales, y `Focus` la rechaza sin llamar a `hyprctl`.
- Un `$XDG_DATA_HOME` relativo se ignora, como dice XDG.
- El plan de la entrada escribe primero el SVG y después el `.desktop`, para que la entrada nunca apunte a un ícono que falta.
- Con `focused`, el manager deja `estimated` en `false` al actualizar la última apertura: así una consulta en curso, que trae una hora más vieja, no la pisa.
- `o` va en el menú y en la ayuda, no en la barra de abajo, que ya no tiene lugar.
- `--here --new-window` se rechaza antes que `--here --json`.
- Los tests de `commands` quedan sin Hyprland por defecto: `setupIsolatedEnv` vacía `HYPRLAND_INSTANCE_SIGNATURE` y aísla `XDG_DATA_HOME`, y `makeTestDeps` trae un `windows` falso.
- `TestStepKindsClassified` (`internal/workspace/mount_rule_test.go`) clasifica `window_focus` entre los pasos que no escriben en el target.
- `▣`: una sola búsqueda de ventanas por `workspace list`, también con `NoState`; un fallo no avisa (el manager consulta cada pocos segundos); una lista sin `window` no quita una `▣` que se sabía; en la vista previa, «▣ ventana» si «▣ con ventana» no entra (80×24) — lo que Agy pidió en la revisión del prototipo.
- La columna de `▣` va entre el workspace y el ícono, como en el prototipo; `TestColumnsStayTogether` sube su tope en esas 2 celdas.
- Panel del workspace: el usuario propuso abrir ya una pestaña de panel vacía; se dejó para su propio cambio (una pestaña que no hace nada estorba y su diseño está pendiente); la sesión de kitty es la base para sumarla.
- `setupIsolatedCLIEnv` también aísla `HYPRLAND_INSTANCE_SIGNATURE` y `XDG_DATA_HOME`: los tests del CLI en el mismo proceso no deben ver el escritorio real.

## Validación en vivo
- 2026-12-23: con el binario corregido, el usuario confirmó que `yoby open` va a la ventana abierta en Hyprland («parece funcionar»), sin decir si estaba en otro escritorio. Faltan los demás pasos de la tarea 5.2.
- 2026-12-23: el usuario confirmó `yoby open mig --new-window` (abre una segunda ventana), `o` en el manager (abre otra) y `⏎` (va a la ventana, sin abrir otra).
- 2026-12-23: borrada la entrada de `mig-remoto` y reabierto desde el manager (entrada recreada a las 20:59), DMS mostró el ícono del proyecto `migracion`. Apareció sin reiniciar DMS, y siguió después de reiniciarlo (confirmado por el usuario). Su barra es DMS, no waybar.
- 2026-12-23, ghostty: el usuario confirmó que `yoby open mig` la segunda vez fue a la ventana de ghostty sin abrir otra. Después confirmó que, con una ventana nueva (`ctrl+shift+n`) y la de `mig` cerrada, `yoby open mig` fue a la ventana nueva. Causa (documentación de ghostty 1.4): `class` es el app id y el nombre de D-Bus de todo el proceso, y `title` vale para todas sus ventanas, así que esa ventana contaría como la del workspace. Decisión del usuario: límite conocido de ghostty, anotado en el ADR; no se reconoce la ventana por su proceso.
- 2026-12-23: el usuario creó `borrar-prueba`, lo abrió (se crearon su `.desktop` y su SVG) y lo borró: desaparecieron los dos. Validación 5.2 completa.
- Paso de la lane: se omite, las lanes están en pausa (lo recordó el usuario).
- 2026-12-23, bug hallado por el usuario: si desacopla una pestaña de la kitty del workspace y cierra la ventana principal, `yoby open` va a la ventana desacoplada. Causa (código de kitty, `boss.py` `add_os_window`): `--class` y `--title` de la línea de comandos valen para toda ventana nueva del proceso. Arreglado (tarea 4.3, decisión 9): kitty recibe clase y título en una sesión por la entrada. Confirmado en vivo por el usuario el 2026-12-23: con la pestaña desacoplada y la principal cerrada, `yoby open mig` abrió una ventana nueva, con su ícono y su título.
- 2026-12-23: con `mig-remoto` abierto y `mig` cerrado, el usuario confirmó que `yoby open mig` abrió una ventana nueva de `mig` (no tomó la de `mig-remoto`). No confirmó la segunda vuelta.
- 2026-12-23: el usuario confirmó que `yoby open mig` desde otro escritorio lo llevó al escritorio de `mig` y enfocó su ventana, sin abrir otra.
- 2026-12-23: el usuario confirmó que `▣` funciona en el manager reinstalado («todo funciona bien»): aparece con la ventana abierta y se quita al cerrarla.
- El usuario pidió sumar a este cambio la señal `▣` (tarea 4.2, con `window` en `workspace list`); `!` y la rama quedan para su propia entrega.

## Revisión

### Ronda 1 — propuesta (Codex)

1. **[Alta]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #2 y #3), `openspec/changes/icono-e-ir-a-la-ventana/tasks.md` (§3.1) y `openspec/changes/icono-e-ir-a-la-ventana/specs/terminal/spec.md` (§Ícono de la ventana)
   - **Problema:** `design.md` #3 incluye `DesktopEntryStep` en el *mismo* `plan.Plan` que `WindowFocusStep` (al enfocar) y que `TerminalLaunchStep` (al abrir, además *después* del lanzamiento). `Executor.Apply` (`internal/sys/local/executor.go`) aborta el plan y devuelve error cuando cualquier paso falla, por lo que un error al escribir el `.desktop` o el SVG haría fallar `yoby open` en vez de terminar bien con un aviso como exige la spec. Además, al abrir una ventana nueva, escribir la entrada *después* de `TerminalLaunchStep` crea una carrera con la barra de Wayland (waybar puede leer la clase al mapear la ventana antes de que exista el `.desktop` en disco).
   - **Corrección sugerida:** Aplicar `DesktopEntryStep` en un plan separado con `deps.hostApplier.Apply`, convirtiendo cualquier fallo en un aviso sin abortar `open`. Al abrir una ventana nueva, aplicarlo *antes* de `TerminalLaunchStep` (cuando el contenedor ya está listo y antes de lanzar kitty/ghostty).

2. **[Alta]** `openspec/changes/icono-e-ir-a-la-ventana/specs/workspaces/spec.md` (frente a `openspec/specs/workspaces/spec.md` §Comprobaciones antes de abrir y §Aperturas simultáneas) y `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #3)
   - **Problema:** La spec vigente de `workspaces` mantiene dos `MUST` sin modificar: «Comprobaciones antes de abrir» (que exige comprobar en orden fijo target alcanzable, terminal, permisos de raíz, socket, llaves, Docker e imagen) y «Aperturas simultáneas» (que exige que `yoby open` tome la exclusión por workspace y falle con `workspace.busy`). La delta spec de `workspaces` no añade la salvedad para cuando `open` va a la ventana abierta. Además, `design.md` #3 no define si la comprobación local de target inalcanzable (`target.Classify` → `target.unreachable`) queda antes o después de buscar la ventana.
   - **Corrección sugerida:** Agregar `MODIFIED Requirements` en `specs/workspaces/spec.md` para «Comprobaciones antes de abrir» (aclarando qué comprobaciones se hacen antes de buscar la ventana, incluyendo explícitamente si `target.unreachable` se comprueba antes o después) y para «Aperturas simultáneas» (aclarando que ir a una ventana ya abierta no muta el workspace ni toma la exclusión). Reflejar el mismo orden exacto en `design.md` #3.

3. **[Media]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #1 y #2), `openspec/changes/icono-e-ir-a-la-ventana/tasks.md` (§1.1, §1.3 y §2.1) e `internal/archtest/archtest_test.go` (`allowedInternalImports`)
   - **Problema:** `design.md` #1 describe `internal/sys/desktop` como un adaptador nuevo, pero el paquete ya existe (`internal/sys/desktop/desktop.go` y `desktop_test.go`, ADR-0031). Además, `internal/archtest/archtest_test.go` no autoriza a `internal/sys/local` a importar `internal/sys/desktop`, así que la tarea 1.3 romperá `TestArchitecturalBoundaries`. Tampoco se aclara dónde se genera el SVG: `internal/terminal` no tiene permiso en `archtest` para importar `internal/icon`.
   - **Corrección sugerida:** Indicar en `design.md` #1 que se amplía el adaptador existente `internal/sys/desktop`; añadir en `tasks.md` 1.3 la actualización de `allowedInternalImports["internal/sys/local"]` en `internal/archtest/archtest_test.go`; y explicitar en `design.md` #2 / `tasks.md` 2.1 que `internal/commands` genera el SVG con `icon.SVG(..., 256)` y lo pasa a `terminal.PlanDesktopEntry`.

4. **[Media]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #6) y `openspec/changes/icono-e-ir-a-la-ventana/tasks.md` (§1.2 y §3.3)
   - **Problema:** Hay contradicción entre `tasks.md` 1.2 (que pide un paso de plan en `internal/plan` para el retiro de la entrada de escritorio) y `design.md` #6 (que dice llamar directamente a `desktop.Remove` en `workspace delete`, saltándose el plan del host y obligando a inyectar otra dependencia en `lifecycleDeps` para aislar `workspace_delete_test.go`).
   - **Corrección sugerida:** Unificar por la vía del plan (ADR-0009): definir el paso de retiro en `internal/plan` (construido en `internal/terminal`) y aplicarlo en `workspaceDeleteAt` mediante `deps.open.hostApplier.Apply`, tratando `os.ErrNotExist` como éxito y cualquier otro error como aviso.

5. **[Media]** `openspec/changes/icono-e-ir-a-la-ventana/specs/terminal/spec.md` (§Ir a la ventana abierta), `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #3) y `openspec/changes/icono-e-ir-a-la-ventana/tasks.md` (§3.1)
   - **Problema:** No se especifica qué debe hacer `yoby open` si `hyprctl clients -j` encuentra la ventana pero `WindowFocusStep` (`hyprctl dispatch focuswindow address:<a>`) falla (por ejemplo, si la ventana se cerró entre ambas llamadas o `hyprctl` devuelve error). El implementador tendría que inventar si devolver error (y con qué código) o caer a abrir una ventana nueva.
   - **Corrección sugerida:** Especificar en `specs/terminal/spec.md` y `design.md` #3 que, si falla el foco, `yoby open` continúa abriendo una ventana nueva con un aviso (coherente con «La búsqueda falla»), o fijar un código de error concreto si se prefiere fallar.

6. **[Media]** `openspec/changes/icono-e-ir-a-la-ventana/specs/workspaces/spec.md` (§Resultado de la apertura), `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #3), `openspec/changes/icono-e-ir-a-la-ventana/tasks.md` (§3.2) e `internal/commands/open.go` (`OpenResult`)
   - **Problema:** Hoy `OpenResult.Container` es un struct por valor sin `omitempty` y `ClonedRepos` es `[]string` sin `omitempty`. Con `Window: "focused"`, `--json` emitiría `"container":{"id":"","state":""}` y `"cloned_repositories":null`, contradiciendo que solo se informan si se abrió una ventana. Tampoco se especifica el texto que devuelve `OpenResult.Text()` para `"focused"`.
   - **Corrección sugerida:** Definir en `design.md` #3 y `tasks.md` 3.2 el contrato exacto: `Window` (`json:"window,omitempty"`, valores `"opened"` / `"focused"`), `Container *OpenContainerResult` (`json:"container,omitempty"`), `ClonedRepos` omitido en `"focused"` (y `[]` al abrir sin clones), y el formato legible de `OpenResult.Text()` cuando fue a la ventana.

7. **[Media]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #5), `openspec/changes/icono-e-ir-a-la-ventana/tasks.md` (§4.1) e `internal/tui/model.go` (`opened`, `applyTarget`, `startOpen`)
   - **Problema:** Tres interacciones del manager actual no están contempladas:
     - En `opened()`, asignar `e.changed = m.seq` cuando `res.Window == "focused"` hará que `applyTarget()` considere que el target acaba de responder bien (`fresh == true`), suprimiendo errores de un target caído e ignorando el `item.State` de consultas en curso, aunque `focused` nunca se conectó al target.
     - En `opened()`, si `o` (`NewWindow: true`) falla con `identity.passphrase_required` y cede la terminal, `startOpen(e, true)` perdería `NewWindow: true` si no se guarda en `action`, enfocando la ventana vieja tras ingresar la passphrase en vez de abrir otra.
     - Si el aviso de `focused` en `m.notice` nombra el workspace, debe comprobar `inFilter(m.projects[e.project], m.filter)` para no violar «El filtro no nombra lo demás» si el usuario cambió el filtro mientras corría.
   - **Corrección sugerida:** Recoger estas tres reglas en `design.md` #5 y añadir sus casos de prueba en `tasks.md` 4.1 (`internal/tui/window_test.go`).

8. **[Baja]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #4), `openspec/changes/icono-e-ir-a-la-ventana/tasks.md` (§1.1, §1.2 y §2.1) y `docs/adr/0041-ir-a-la-ventana-y-su-icono.md` (§Decisión)
   - **Problema:** En el contenido del `.desktop` falta explicitar la cabecera `[Desktop Entry]`, la creación de carpetas padres (`applications/`, `yoby/icons/`) con sus permisos, y validar/sanear `Icon=` (sin caracteres de control ni saltos de línea si `$XDG_DATA_HOME` es anómalo). Tampoco se aclara si `$XDG_DATA_HOME` se resuelve en `internal/config` (pasando rutas absolutas en el paso) o dentro de `internal/sys/desktop`. En ADR-0041 línea 33, «con el mismo nombre» para el SVG conviene aclararlo como `dev.yoby.ws-<ws>.svg`.
   - **Corrección sugerida:** Explicitar `[Desktop Entry]`, permisos, saneamiento de `Icon=`, la resolución de `$XDG_DATA_HOME` (preferiblemente en `internal/config` para que el paso del plan lleve rutas explícitas) y `dev.yoby.ws-<ws>.svg` en ADR-0041.

9. **[Baja]** `docs/adr/0041-ir-a-la-ventana-y-su-icono.md` (§Decisión) y `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #4)
   - **Problema:** Por AGENTS §3.2, el formato duradero de los archivos que yoby escribe en el host pertenece al ADR, no solo a `design.md`. Las claves exactas del `.desktop` (`Type`, `Name`, `NoDisplay`, `StartupWMClass`, `Icon`, `Exec`) solo figuran completas en `design.md` #4 y faltan en la sección «Decisión» del ADR-0041.
   - **Corrección sugerida:** Documentar las claves del `.desktop` en la sección «Decisión» del ADR-0041 y dejar en `design.md` #4 solo el enlace y los detalles tácticos de implementación (`SafeBinaryPath`, tamaño 256 de `icon.SVG`).

**Veredicto:** requiere cambios.

#### Correcciones del planificador (ronda 1)
1. La entrada de escritorio va en su propio `Apply`, antes del foco o del lanzamiento, y un fallo es un aviso (design.md, decisión 4). Nuevos escenarios en la spec de terminal: «No se puede escribir» y la entrada escrita antes de abrir o enfocar.
2. `workspaces`: se modifican «Comprobaciones antes de abrir» (para ir a la ventana, solo las tres primeras) y «Aperturas simultáneas» (ir a la ventana no toma la exclusión), con los escenarios «Ir a la ventana sin Docker» e «Ir a la ventana durante una actualización». El orden exacto está en design.md, decisión 4, y en el ADR-0041.
3. Se amplía el `internal/sys/desktop` que ya existe, se suma la regla de `archtest` (tarea 1.3), y el SVG lo genera `internal/commands` (design.md, decisión 2).
4. El retiro va por el plan, con `RemoveStep`, que ya trata un archivo inexistente como hecho (design.md, decisión 7). No hay pasos nuevos para la entrada: solo `WindowFocusStep`.
5. Si el foco falla: aviso y se abre una ventana nueva (spec de terminal, escenario «El foco falla»).
6. Contrato de `OpenResult` y su texto (design.md, decisión 5; tarea 3.2).
7. Manager: `action` guarda `newWindow`, y `focused` no toca `e.changed` ni la fila. Tampoco agrega aviso propio, así que no nombra nada fuera del filtro (design.md, decisión 6).
8. El ADR-0041 detalla `[Desktop Entry]`, el nombre `dev.yoby.ws-<ws>.svg` y que una ruta con caracteres no admitidos no se escribe. Los permisos (0755 y 0644) y `$XDG_DATA_HOME` en `internal/config` están en design.md, decisiones 2 y 3.
9. Las claves del `.desktop` pasan al ADR-0041; el design.md solo deja lo táctico.

Specs validadas con `--strict`. «Comprobaciones antes de abrir» se acortó para quedar bajo el límite de 500 caracteres: «el largo de la ruta del socket del agente» pasa a «el largo de la ruta del socket».

### Ronda 2 — confirmación (Codex)

**Verificación de los 9 hallazgos de la ronda 1:**
1. **Resuelto.** `design.md` (§Decisions #2 y #4), `tasks.md` (§3.1), `specs/terminal/spec.md` (§Ícono de la ventana) y `ADR-0041` dejan la entrada de escritorio en su propio `Apply`, antes del foco o del lanzamiento, convirtiendo cualquier fallo en aviso.
2. **Resuelto.** `specs/workspaces/spec.md` añade `MODIFIED Requirements` para «Comprobaciones antes de abrir» (solo las tres primeras para ir a la ventana, con `target.unreachable` antes de buscar) y «Aperturas simultáneas» (sin exclusión al enfocar), coherente con `design.md` #4, `ADR-0041` y `tasks.md` §3.1.
3. **Resuelto.** Se amplía el `internal/sys/desktop` existente, `tasks.md` §1.3 y `design.md` #1 incluyen `allowedInternalImports["internal/sys/local"]` en `archtest`, y `design.md` #2 explicita que `internal/commands` genera el SVG con `icon.SVG(..., 256)`.
4. **Resuelto.** `PlanRemoveDesktopEntry` usa dos `plan.RemoveStep` aplicados con `deps.open.hostApplier`; `internal/sys/local/executor.go` ya trata `os.ErrNotExist` como éxito.
5. **Resuelto.** Foco fallido especificado en `specs/terminal/spec.md` («El foco falla»), `ADR-0041`, `design.md` #4 y `tasks.md` §3.1: aviso y apertura de ventana nueva.
6. **Resuelto** (con un detalle menor abajo en `Text()`). `design.md` #5 y `tasks.md` §3.2 fijan `Window`, `Container *OpenContainerResult` con `omitempty`, la omisión de `ClonedRepos`/`Terminal` en `focused` (manteniendo `[]` al abrir) y el formato de `Text()`.
7. **Resuelto** (con dos detalles menores abajo en `tui`). `action` guarda `newWindow`, `focused` no toca `e.changed` ni el estado de la fila, y no agrega `m.notice` propio.
8. **Resuelto.** `[Desktop Entry]`, `dev.yoby.ws-<ws>.svg` y rechazo de rutas con caracteres no admitidos están en `ADR-0041` y `design.md` #2–#3; permisos `0755`/`0644` y `config.DefaultDataDir`/`ResolveDataDir`, en `design.md` y `tasks.md` §2.1–§2.2.
9. **Resuelto.** Las seis claves del `.desktop` pasaron a `ADR-0041` (§Decisión) y `design.md` conserva solo los detalles tácticos.

**Sobre el recorte en «Comprobaciones antes de abrir»:**
Acortar «el largo de la ruta del socket del agente» a «el largo de la ruta del socket» pierde algo de precisión en una spec viva porque en yoby hay otros sockets con límite de 108 bytes (`ControlPath`, `ZELLIJ_SOCKET_DIR`), aunque en el orden de `open` (justo antes de «las llaves del perfil») el contexto sigue apuntando al del agente. No es bloqueante; si se quiere recuperar «del agente» bajo los 500 caracteres, basta acortar `(la gráfica, o una terminal interactiva con \`--here\`)` a `(gráfica, o interactiva con \`--here\`)`.

**Hallazgos nuevos (ninguno bloqueante):**
1. **[Baja]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #5) frente a `openspec/changes/icono-e-ir-a-la-ventana/specs/workspaces/spec.md` (§Resultado de la apertura)
   - **Problema:** La spec exige que, sin `--here`, `yoby open` informe «el workspace, el target, si abrió una ventana o fue a la que ya estaba, y los avisos», pero el texto de `OpenResult.Text()` en `design.md` #5 (`<ws> ya tenía una ventana: se enfocó.`) omite el target (en `--json` sí va).
   - **Corrección sugerida:** Incluir el target en `Text()` al enfocar (por ejemplo, `<ws> (en <target>) ya tenía una ventana: se enfocó.`) para cumplir literalmente el `SHALL`.
2. **[Baja]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #6) e `internal/tui/model.go` (`opened`, `applyTarget`, `retryInTerminal`)
   - **Problema:** Dos bordes menores al implementar el manager: (a) si `opened()` con `focused` actualiza `e.lastOpened` marcando `e.estimated = true` sin subir `e.changed`, una consulta en curso (`applyTarget`, `e.estimated && e.changed <= msg.seq`) pisará `e.lastOpened` con la hora vieja; (b) en `retryInTerminal` (`t` tras `target.ssh_failed` en `o`), `e.action` ya es `nil`, así que si no se toma `e.failure.act.newWindow`, el reintento perderá `NewWindow: true`.
   - **Corrección sugerida:** Con `focused`, actualizar `e.lastOpened` sin `e.estimated = true` (o solo si es más reciente), y en `retryInTerminal` propagar `e.failure.act.newWindow` a `startOpen`.
3. **[Baja]** `openspec/changes/icono-e-ir-a-la-ventana/design.md` (§Decisions #4)
   - **Problema:** Si en el paso 4.2.1 falla escribir la entrada de escritorio y acto seguido falla el foco (4.2.2), al caer al paso 4.3 se vuelve a intentar escribir la entrada y el aviso puede salir duplicado.
   - **Corrección sugerida:** Recordar que la entrada ya se intentó en esa llamada de `openAt` para no repetirla al caer al lanzamiento.

**Veredicto:** lista para implementar.

#### Correcciones del planificador (ronda 2)
- «del agente» recuperado en «Comprobaciones antes de abrir», acortando la frase de la terminal.
- Baja 1: `Text()` con `focused` incluye el target (design.md, decisión 5).
- Baja 2: con `focused`, `lastOpened` solo si es más reciente y sin marcarla como estimada; `retryInTerminal` propaga `newWindow` (design.md, decisión 6).
- Baja 3: la entrada de escritorio se intenta una sola vez por `open` (design.md, decisión 4).

### Ronda 1 — código (Antigravity / Gemini)

**Verificación ejecutada:**
- `CGO_ENABLED=0 go build ./...` — OK
- `go vet ./...` — OK
- `gofmt -l $(git ls-files -co --exclude-standard '*.go')` — sin diferencias
- `go test ./...` — todos los paquetes en verde (incluido `internal/archtest` y `internal/workspace/mount_rule_test.go`)
- `mise exec -- openspec validate icono-e-ir-a-la-ventana --strict` — válido

**Hallazgos (0 altos, 0 medios, 3 bajos; ninguno bloqueante):**

1. **[Bajo]** `internal/sys/desktop/windows.go:81-89` (`Focus`)
   - **Problema:** Si el primer intento con Lua (`hl.dsp.focus`) falla, `Focus` siempre ejecuta el segundo intento (`focuswindow address:<a>`) con otro plazo de `1 s` y, si también falla, devuelve el error del primero (`first`).
   - **Escenario concreto:** (a) Si `hyprctl` está colgado, `Focus` tarda ~2 s en total (dos plazos de `1 s`) antes de caer a abrir otra ventana; (b) en Hyprland < 0.57, si la ventana se cerró justo antes de enfocarla, el segundo intento responde `No such window found`, pero el aviso de `yoby open` muestra `Invalid dispatcher` (el error del primer intento).

2. **[Bajo]** `internal/plan/plan_test.go:88-96` (`TestStepRoundTripJSON`)
   - **Problema:** El caso de `TerminalLaunchStep` en `TestStepRoundTripJSON` no incluye `Stdin` no vacío, por lo que la ida y vuelta JSON de `TerminalLaunchStep.Stdin` (`internal/plan/plan.go:938` y `:1099`) queda sin prueba directa en `internal/plan`.
   - **Escenario concreto:** Si un cambio futuro omitiera copiar `Stdin` en `toEnvelope` o `fromEnvelope`, `go test ./internal/plan/...` seguiría pasando (aunque hoy `TerminalLaunchStep` solo se ejecuta en el host).

3. **[Bajo]** `internal/sys/desktop/windows.go:122-135` (`runHyprctl`)
   - **Problema:** `runHyprctl` acumula toda la salida estándar en un `bytes.Buffer` antes de verificar `stdout.Len() > max`, y reporta cualquier `ctx.Err() != nil` (incluida una cancelación del contexto padre) como `"hyprctl no respondió en 1s"`.
   - **Escenario concreto:** Si el usuario cancela `yoby open` mientras corre `hyprctl clients -j`, `findOpenWindow` genera el aviso de tiempo vencido antes de que el comando aborte; y si `hyprctl` devolviera una salida anómalamente grande, se alojaría completa en memoria antes de descartarla.

**Veredicto:** lista para cerrar.

**Respuesta del implementador (Claude Code/Opus 5.5):** los tres bajos se corrigieron.
1. `Focus` no reintenta si `hyprctl` no respondió ni si el contexto se canceló, y devuelve el error de la forma que ese Hyprland entiende (`errNotUnderstood`: código de salida en 0.57, `Invalid dispatcher` antes). Tests `sin respuesta no reintenta` y `ventana inexistente` (antes de 0.57 ahora espera `No such window found`) en `internal/sys/desktop/desktop_test.go`.
2. `TestStepRoundTripJSON` lleva `Stdin` en `TerminalLaunchStep`.
3. `runHyprctl` distingue la cancelación (`hyprctl cancelado`) del plazo vencido, y guarda hasta `max` bytes (`capped`). Test `cancelado no dice plazo vencido`.

## Preguntas para el usuario
- Ninguna abierta. Revisor del código: Agy (asignado el 2026-12-23).
