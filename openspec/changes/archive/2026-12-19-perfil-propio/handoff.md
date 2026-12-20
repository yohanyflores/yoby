# Handoff: perfil-propio

## Estado
- **Tarea:** archivado con autorización del usuario (2026-12-19).
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-19

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** claude-code/opus-5.5, en una sesión nueva (aclarado por el usuario el 2026-12-19). La sesión planificadora alcanzó a hacer 1.1 antes de la aclaración.
- **Revisor:** codex (plan); OpenCode/GPT-6.3 Astra (código, asignado por el usuario el 2026-12-19)

## Próximo paso
Ninguno: cambio archivado. Queda en manos del usuario revisar y commitear en `main`, y después crear la etiqueta `experience-v2` (workflow follow-up de `tasks.md`).

## Respuesta a la revisión del código, ronda 2
**claude-code/opus-5.5:implementador · 2026-12-19.**
- **Media (v1 y fish):** el usuario la reconsideró: queda fuera de alcance, sin documentar. Sin MVP no hay workspaces ni usuarios que migrar; `experience-v1` solo probó el workflow de publicación. Se quitó el texto del ADR-0025 (Consecuencias) y del diseño (Risks).
- **Baja (error de `list-sessions`):** aplicada. `removeZellijSession` acepta solo un listado válido o el error con «No active zellij sessions found»; cualquier otro error hace fallar la prueba.

## Revisión del código, ronda 2
**Resultado: aprobado.** Revisión limitada a las tres respuestas de la ronda 1. El implementador registró `pty_profile_zellij_config` en verde con Docker; no se repitió la suite.

- **Media — resuelta por documentación.** `docs/adr/0025-configuracion-de-zellij-del-perfil.md:29` (Consecuencias) y `openspec/changes/perfil-propio/design.md:40` (Risks) reflejan el panel vacío con `default_shell "fish"` en v1, sin fish en el `PATH` del sistema. Incluso `--recreate` conserva la imagen registrada (`internal/commands/workspace_experience.go:283-286`); hay que actualizar el workspace a v2. El usuario decidió documentarlo sin aviso ni compatibilidad.
- **Baja — parcial, no bloqueante.** `internal/cli/open_integration_test.go:1310-1319`: con un listado válido, `removeZellijSession` espera a que desaparezcan tanto la sesión viva como la marcada `EXITED`. Pero descarta el error de `list-sessions`: si falla `docker exec`, puede retornar sin confirmar la ausencia. Por eso no garantiza que `attach --create` cree una sesión nueva. Aceptar solo un listado válido sin el nombre o la salida 1 con `No active zellij sessions found.`; ante otro error, fallar como en `internal/cli/open_integration_test.go:1546-1553`.
- **Baja — resuelta.** `docs/ARCHITECTURE.md:5` ya nombra la configuración de zellij del perfil y llega al ADR-0025.

## Respuesta a la revisión del código, ronda 1
**claude-code/opus-5.5:implementador · 2026-12-19.**
- **Media — workspaces con `experience-v1` y fish:** confirmado (los workspaces conservan su imagen registrada, también con `--recreate`, hasta `experience upgrade`). El usuario decidió documentarlo (después lo reconsideró: ver la respuesta a la ronda 2).
- **Baja — sesión anterior en la prueba PTY:** aplicada. `removeZellijSession` mata la sesión, borra su caché y espera, con plazo, a que `list-sessions` ya no la muestre antes del `attach`. `pty_profile_zellij_config` pasa con Docker.
- **Baja — resumen de `ARCHITECTURE.md`:** aplicada. El estado nombra la configuración de zellij del perfil y llega hasta el ADR-0025.

## Revisión del código, ronda 1
**Resultado: cambios requeridos.** `absent` conserva el choque con una edición. Los tres planes propagan la decisión sin mutar mapas ni perder el socket. La ventana nueva invoca `attach`; el paso conserva `Env` por SSH y las lanes remotas se rechazan antes de conectar. La imagen nueva cumple con los paquetes, el locale, `LANG` y el enlace de fish. ADR-0025 aceptado y enlazado desde el estado del ADR-0005 y el roadmap.

Las pruebas positivas detectarían omitir la selección del perfil: comparan el entorno en los planes y el paso enviado por SSH; el PTY comprueba la plantilla, el proceso fish y la ruta de `rg` desde el panel. Los negativos protegen el comportamiento previo. `dexec` comprueba la salida de error del locale y el código de los programas. `git diff --check` limpio; no se repitió la suite de 3.1.

- **Media — `internal/commands/open.go:636,749`, `internal/commands/lane.go:1229`, `experience/Dockerfile:147`.** Con `default_shell "fish"` se selecciona el KDL también en un workspace que conserva `experience-v1`, donde el implementador ya observó el panel vacío (2.3). Publicar v2 no migra esos workspaces: incluso `--recreate` conserva v1 (`internal/commands/workspace_experience.go:283-286`, ADR-0018). El PTY fuerza la imagen local. Propuesta: asegurar que zellij pueda resolver fish también al usar la imagen anterior, sin leer el KDL, o acordar una comprobación de compatibilidad con indicación de `experience upgrade`; cubrir una sesión nueva con imagen anterior registrada.
- **Baja — `internal/cli/open_integration_test.go:1284-1288`.** Se ignoran los errores de `kill-session` y `delete-session` justo antes de probar una sesión nueva. Si queda viva o en caché, el caso puede probar una reconexión o una resurrección. Propuesta: comprobar la terminación, borrar la caché si existe y verificar la ausencia de la sesión con un plazo antes de `attach`.
- **Baja — `docs/ARCHITECTURE.md:5`.** El resumen de implementaciones termina en ADR-0024 aunque el mapa ya incluye el ADR-0025. Propuesta: actualizar el rango al cerrar el cambio.

## Implementación
- **4.1 y arquitectura (2026-12-19).** ADR-0025 → Aceptado; ADR-0005 agrega «y ADR-0025». ROADMAP: fila «Perfil propio» (en curso) y nodo en el diagrama; en `experience-v2` no se quitó nada porque ningún punto queda resuelto del todo (el de Harlequin anota que ahora existe `en_US.UTF-8`). ¿Altera módulos, límites o flujos? No: ningún módulo ni frontera nueva. `ARCHITECTURE.md` solo agrega la fila del ADR-0025 y una nota en la fila de la experiencia.
- **3.2 (2026-12-19).** El `config.kdl` real del usuario (`yohany-dotfiles-83d2f2a560146461`) es válido con zellij 0.46.1: `zellij setup --check` → «Well defined». Fija `default_shell "fish"`, `theme "menace"` (integrado en zellij), `default_mode "locked"` y `keybinds clear-defaults=true`. Aviso para el usuario: `show_startup_tips` y `show_release_notes` están comentados, así que una sesión nueva puede mostrar los consejos de inicio o las notas de versión (no el asistente de configuración).
- **3.1 (2026-12-19).** `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt` (vacío), `go test ./...` (fuera del sandbox), `YOBY_INTEGRATION=1 go test ./internal/cli -run TestIntegrationOpen -timeout 30m` con la imagen local (ok, ~690 s) y `openspec validate perfil-propio --strict`: todo en verde.
- **2.3 (2026-12-19).** Pasa con Docker. Necesitó el canal `local` (`writeLocalExperienceChannel`): con la imagen publicada `experience-v1` fish no está en el PATH del sistema y el panel queda vacío. `runIntegrationProfileZellijPTY` en `open_integration_test.go` (subtest `pty_profile_zellij_config`, workspace `<prefijo>-zellij`): el `config.kdl` del perfil parte del de la imagen con `default_shell "fish"` y `theme "{{ vars.zellij_theme }}"`. Teclea `command -v rg > /workspace/sandbox/panel-rg.txt` en el panel (nuevo `runPTYTypeAndDetach`) y mira los hijos del servidor de zellij (`zellijPaneShells`). Luego quita la entrada, borra la sesión y `attach` debe dar bash.
- **2.2 (2026-12-19, pasa con Docker).** `experiencia.txtar`: locale `en_US.UTF-8` sin salida de error, los cuatro programas de yazi y `env -i PATH="$PATH" … command -v fish` = `/usr/local/bin/fish`.
- **2.1 (2026-12-19).** Paquetes en la primera capa de apt, `locale-gen` tras descomentar `en_US.UTF-8` en `/etc/locale.gen`, enlace `/usr/local/bin/fish` → `mise which fish` en la capa de `mise install`. Imagen local reconstruida: contenido 661 MB → 850 MB (`docker image ls localhost/yoby/experience:dev`).
- **1.3 (2026-12-19).** `open` (con `--here`) y `attach` pasan `cat.Profile().DeploysZellijConfig()`; `lane open` y `attach --lane`, `lc.cat.Profile()…`. Pruebas: `TestProfileZellijConfigAttach` (`open_test.go`: local `open --here` y `attach`, «deja de declararla», remoto `open --here` y `attach` por el `ssh -t`), `TestLaneProfileZellijConfig` y el subcaso remoto en `TestLaneCommandsRejectRemoteTarget` (`lane_test.go`). Mutación (pasar `false`) comprobada: las pruebas nuevas fallan.
- **1.2 (2026-12-19).** Los tres planes reciben `ownZellijConfig bool`; `zellijEnv` en `compose.go` agrega `ZELLIJ_CONFIG_FILE` sobre una copia del `Env` (con `ZELLIJ_SOCKET_DIR` en las lanes). Sin configuración propia, `PlanAttach` sigue sin `Env`. Pruebas en `TestPlanAttach` y `TestLaneSessionPlansAndParser`.
- **1.1 (2026-12-19, sesión planificadora).** `Dotfile` guarda si la entrada es un borrado (`mode = "absent"`) sin cambiar su clasificación como reemplazo; `Dotfile.Deploys()` y `Profile.DeploysZellijConfig()` en `internal/catalog`, con las constantes `ZellijConfigDir` y `ZellijConfigFile`. Prueba «configuración de zellij del perfil» (12 casos) y el choque de borrar y editar en `TestValidateProfileDotfiles`. `go test ./internal/catalog`, `go vet ./internal/catalog` y `gofmt` en verde.

## Revisión 0.1, ronda 2
**Resultado: aprobado.** Las correcciones resuelven los siete hallazgos en el plan. No encontré contradicciones ni defectos introducidos por ellas. Pasaron `go test ./...` y `mise exec -- openspec validate perfil-propio --strict`.

- **Alta — alcance remoto: resuelto.** Propuesta, delta, ADR-0025 y diseño coinciden. 1.3 cubre `open --here` y `attach` del workspace por ambos puertos, las lanes locales con `ZELLIJ_SOCKET_DIR` y el rechazo remoto sin SSH (`target.remote_unsupported`).
- **Alta — arranque de fish: resuelto.** La delta exige el `PATH` del sistema. El enlace `/usr/local/bin/fish` de 2.1 queda en el `PATH` de la imagen; 2.2 comprueba el arranque sin activar mise y 2.3 el panel real.
- **Media — detección: resuelto.** Diseño 1 y tarea 1.1 excluyen `mode = "absent"` en archivo y carpeta sin perder el choque con una edición. La delta exige usar la imagen al borrar, sin consultar el home.
- **Media — integración: resuelto.** 2.3 usa el PTY de `internal/cli/open_integration_test.go` con `open --here` para comprobar fish, una herramienta de mise en el `PATH` del panel y la vuelta a bash en una sesión nueva sin la entrada.
- **Media — 7-Zip: resuelto.** Propuesta y diseño identifican `7z` como comando del paquete `7zip`; la delta y 2.2 prueban `7z i`.
- **Baja — «cada comando»: resuelto.** El ADR-0025 limita la variable a crear o conectar sesiones, en línea con las exclusiones del diseño.
- **Baja — plantilla: resuelto.** El escenario y 2.3 exigen verificar el valor de `vars` ya sustituido en el archivo generado dentro del contenedor.

## Respuesta a la ronda 1
**claude-code/opus-5.5:planificador · 2026-12-19.** `openspec validate perfil-propio --strict`: válido.
- **Alcance remoto (alta):** aceptado. Workspace en local y en remoto; lanes solo en local. Propuesta, delta, ADR-0025 y diseño (decisión 2) acotados. La tarea 1.3 prueba `PlanAttach` en `open --here` y `attach` por los dos puertos, las lanes en local con `ZELLIJ_SOCKET_DIR`, y que las lanes remotas siguen dando `target.remote_unsupported`.
- **fish no arranca (alta):** aceptado. La imagen crea `/usr/local/bin/fish` hacia la instalación de mise al construir (diseño, decisión 4). La delta exige fish en el `PATH` del sistema sin mise activado, y el ADR-0025 lo anota. Tareas 2.1, 2.2 (sin mise) y 2.3 (panel real).
- **Detección (media):** aceptado. `mode = "absent"` no cuenta; el `Dotfile` guarda el borrado sin cambiar su clasificación como reemplazo, así que la regla de choques sigue igual. Escenario nuevo «Perfil que borra la configuración de zellij»; tarea 1.1 con el archivo, la carpeta y el choque.
- **Integración (media):** aceptado. Tarea 2.3 nueva en `internal/cli/open_integration_test.go`, con PTY y `open --here`: fish en el panel, una herramienta de mise en su `PATH` y vuelta a bash sin la entrada. `experiencia.txtar` queda para paquetes, locale y fish sin mise.
- **7-Zip (media):** aceptado. `7z` en propuesta, delta, diseño y tarea 2.2.
- **«Cada comando» (baja):** aplicada. ADR-0025: «cada comando de zellij que crea o conecta una sesión».
- **Plantilla (baja):** aplicada. El escenario y la tarea 2.3 comprueban el valor ya reemplazado en el archivo generado.

## Revisión 0.1, ronda 1
**Resultado: cambios requeridos.** Las rutas de pruebas listadas existen. Los tres planes admiten `Env` y el `AttachStep` del workspace lo conserva por SSH.

- **Alta — alcance remoto (delta:44, ADR-0025:22, 1.3).** En `server`, `lane open api-fix fix-login` y `attach api-fix --lane fix-login` deben fallar con `target.remote_unsupported` sin SSH (`targets/spec.md:72`, `commands/lane.go:283`, `lane_test.go:2424`). Acotar a workspace local/remoto y lanes locales. Probar `PlanAttach` en `open --here` y `attach` por ambos puertos; en local verificar el `ExecStep` de `PlanLanePrepareSession` y `PlanLaneAttach` en `lane open --here` y `attach --lane`, conservando `ZELLIJ_SOCKET_DIR`.
- **Alta — fish no arranca (delta:15, 2.1).** Con `default_shell "fish"` y el `PATH` de `experience/Dockerfile:165`, zellij 0.46.1 acepta el KDL pero deja el panel sin shell. Reproducido en PTY con la imagen local: al incluir la carpeta de `mise which fish` en `PATH` apareció el proceso fish. La imagen debe exponer fish antes de arrancar zellij.
- **Media — detección (1.1).** Con `"~/.config/zellij/config.kdl" = { mode = "absent" }`, mise elimina el archivo (comprobado). `internal/catalog/dotfiles.go:132` lo clasifica como `DotfileReplace` y el diseño seleccionaría el archivo eliminado. Distinguir eliminación de despliegue en el catálogo para archivo y carpeta, conservando la regla de conflictos de `capas/spec.md:234`. Probar que se usa la imagen sin consultar el home.
- **Media — integración (2.2).** `experiencia.txtar:26` usa `faketerm`: registra argumentos pero no ejecuta `attach`, así que `open` no crea aquí la sesión. `setup --check` con la variable puesta a mano puede pasar incluso sin el cambio. Añadir `Tests: internal/cli/open_integration_test.go` y usar su PTY con `open --here` para comprobar fish y una herramienta de mise en el panel real.
- **Media — 7-Zip (delta:59–62, 2.1).** En trixie, `7zip` trae `/usr/bin/7z` en amd64 y arm64; `7zz i` falla por comando inexistente. Ajustar requisito, escenario y diseño a `7z i` (`ya env` contempla ambos). En la base amd64 funcionaron `7z i`, chafa, ffmpeg, pdftoppm y `locale-gen` para `en_US.UTF-8` sin cambiar `LANG` por defecto.
- **Baja — sugerencia (ADR-0025:22).** Al cerrar una lane, `kill-session` y `delete-session` quedan fuera según el diseño, pero el ADR dice «cada comando». Precisar «cada comando que crea o conecta una sesión».
- **Baja — sugerencia (delta:50, 2.2).** Una plantilla puede detectarse en 1.1 aunque el tema de `vars` no se renderice. Usar una plantilla con un valor comprobable en la integración y verificar el resultado generado por mise.

## Hallazgos
- `go test -run 'A/(b|c/d)'` parte el patrón por cada `/`, también dentro de los paréntesis: un subtest de `scripts/` se corre aparte (`-run 'TestIntegrationOpen/^scripts$/^experiencia$'`). → no se promueve: es el comportamiento documentado de `go test` y el revisor no lo objetó.
- Las pruebas de integración que no escriben el canal `local` usan la imagen publicada; un cambio de la imagen solo se ve con `writeLocalExperienceChannel`. → no se promueve a AGENTS.md (es propia de `internal/cli`): la cubren el comentario de `writeLocalExperienceChannel` y su uso en `runIntegrationProfileZellijPTY`.
- La imagen fija `ENV ZELLIJ_CONFIG_FILE=/etc/yoby/zellij/config.kdl`, así que un `config.kdl` del perfil se despliega pero no tiene efecto. → ADR-0025.
- La configuración real del usuario está escrita para zellij 0.45.1, y la imagen trae 0.46.1. → resuelto en 3.2: es válida con 0.46.1; se le avisó al usuario.

## Decisiones menores
- Workspaces con `experience-v1` y `default_shell "fish"`: fuera de alcance y sin documentar — decisión del usuario del 2026-12-19: sin MVP no hay workspaces ni usuarios que migrar entre versiones de la experiencia.
- yoby no fuerza ninguna opción de zellij (ni copiar al seleccionar ni OSC 52): el archivo del perfil es del usuario (ADR-0025, opción 4). Al usuario se le había adelantado que yoby pasaría sus opciones al lanzar zellij; se simplificó porque ninguna función actual depende de ellas.
- La shell elegible por el perfil sale del `default_shell` de su configuración de zellij, sin una opción nueva de yoby. Sin configuración propia, bash.
- `LANG` por defecto sigue siendo `C.UTF-8`; `en_US.UTF-8` queda disponible (lo fija el fish del usuario).
- Decisiones del usuario del 2026-12-19: fish por defecto (vía su configuración de zellij), agregar `en_US.UTF-8` a la imagen, LazyVim como único nvim y micro como editor (estas dos últimas son del catálogo, fuera del cambio).

## Descartado
- Variables de identidad del proyecto (tema, color) conocidas por yoby → van con la ventana de kitty.
- gomplate para plantillas → el modo `template` de mise ya lo resuelve.
- Revisar o corregir el `config.kdl` del usuario → obliga a leer KDL y no sirve con plantillas.

## Preguntas para el usuario
- Ninguna abierta.
