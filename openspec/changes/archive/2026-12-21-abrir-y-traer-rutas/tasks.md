# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, las specs de `interaccion` y `catalogo`, el diseño y el ADR-0031 contra el código de:
  - `internal/commands` (`receive.go`, `send.go`, `transfer_session.go`);
  - `internal/terminal/terminal.go`;
  - `internal/config` (`local.go`, `edit.go`);
  - `internal/sys/clipboard`.

  Son una o dos rondas (AGENTS.md §3.8), y los hallazgos bajos no bloquean. El revisor registra su dictamen en `handoff.md`.

## 1. Núcleo

- [x] 1.1 En `internal/interaction` (diseño, decisión 1), agregar `ParsePointed`, `ClipboardPath`, `PointedCandidates`, `HostOpenKind`, `TextChecker` y `FreeName`. Probar:
  - el sufijo `:12` y `:12:3`, y un nombre que termina en `:abc` (sin sufijo);
  - textos rechazados: dos líneas, un carácter de control, 4097 bytes y `hunter2`, sin que el error repita el texto;
  - textos aceptados: 4096 bytes y una ruta con un salto de línea final;
  - el candidato del panel aparte de los de los repositorios, con y sin carpeta del panel;
  - `viewer` para PNG y PDF con su extensión, y no para un PNG llamado `.desktop`;
  - `TextChecker` acepta un `.sh`, un HTML y un `.txt` en UTF-8, y rechaza un byte nulo tardío, UTF-8 inválido tardío y un ELF; acepta un carácter de varios bytes partido entre dos bloques;
  - `FreeName` con y sin extensión.
- [x] Tests: internal/interaction/interaction_test.go

## 2. Configuración

- [x] 2.1 En `internal/config` (diseño, decisión 6), agregar `[interaction]`, `[interaction.keys]` y `[interaction.workspaces.<ws>]` a `LocalConfig`, junto con `ParseUserDirs` y `FormatSetWorkspaceSetting`. Probar:
  - un lugar desconocido, un atajo con un espacio y un atajo que empieza con `-` (`config.local_invalid` con el campo);
  - un campo desconocido dentro de `[interaction]`;
  - una ruta relativa en `downloads`;
  - `user-dirs.dirs` con `$HOME`, sin la línea y sin el archivo;
  - agregar, cambiar y quitar (`inherit`) una clave conservando los comentarios y las demás tablas, con y sin la tabla del workspace.
- [x] Tests: internal/config/config_test.go
- [x] Tests: internal/config/edit_test.go
- [x] 2.2 En `yoby catalog validate`, rechazar una tabla `[interaction.workspaces.<ws>]` de un workspace que no existe, indicando `local.toml` y la referencia. Probar en el script de validación.
- [x] Tests: internal/cli/testdata/script/validate-roto.txtar

## 3. Bordes del host

- [x] 3.1 Crear `internal/sys/desktop` (diseño, decisión 5) con `Open`, `OpenAsText` y `ShowFolder`, y registrarlo en `allowedInternalImports` y en las importaciones de `internal/commands`. Probar con binarios falsos en un `PATH` aislado con guarda (AGENTS.md §4, nunca antepuesto):
  - los argumentos exactos;
  - un `xdg-mime` sin aplicación por defecto;
  - un `gtk-launch` que falla.
- [x] Tests: internal/sys/desktop/desktop_test.go
- [x] Tests: internal/archtest/archtest_test.go
- [x] 3.2 En `internal/sys/clipboard`, agregar `NotifyChoose` y hacer que `NotifyConfirm` la use. Probar con un `notify-send` falso: la acción elegida, la notificación cerrada y un demonio sin botones.
- [x] Tests: internal/sys/clipboard/clipboard_test.go
- [x] 3.3 En `internal/sys/local` (diseño, decisión 4), agregar `ReceiveFile.PublishFree(candidatos, tope)`, que devuelve el nombre elegido, y la creación de la carpeta de descargas. Extender `receiveTemp` y su doble `fullTemp`. Probar:
  - `out.png` ocupado, que da `out-1.png`, y `out.png` y `out-1.png` ocupados, que da `out-2.png`;
  - el tope agotado, que borra el temporal;
  - que un nombre ocupado por un enlace no se sigue ni se reemplaza;
  - que no queda ningún temporal en la carpeta.
- [x] Tests: internal/sys/local/hostfiles_test.go

## 4. Comandos

- [x] 4.1 Crear `internal/commands/pointed.go` (diseño, decisión 2) y agregarlo a `targetPortRule`, con una mutación que lo verifique. Probar en local y en remoto con el doble de Docker:
  - relativa a la carpeta del panel, y la carpeta del panel que gana a dos repositorios con el mismo archivo;
  - encontrada en un repositorio, con la carpeta del panel fuera de los repositorios;
  - `path.ambiguous` con los dos candidatos en el mensaje;
  - `path.not_found`;
  - el nombre completo con `:12` que gana al sufijo;
  - el panel tomado de `terminal_N` cruzado con la entrada `id` N que no es un plugin, con un plugin con el mismo número;
  - sin cliente o con una lane (salta la carpeta del panel en `receive`);
  - rutas con espacios y con `$(…)`, que llegan como argumentos sin ejecutarse.
- [x] Tests: internal/commands/pointed_test.go
- [x] Tests: internal/archtest/target_access_test.go
- [x] 4.2 Crear `yoby view` (diseño, decisión 3) y agregar `view.go` a `targetPortRule`, con su mutación.
  - Probar en local y en remoto, con el doble, los argumentos de `zellij` en cada lugar (sin `focus-pane-id`), el comando fijo con la línea y la ruta como argumentos, y el lugar configurado del workspace y el general.
  - Errores: `view.no_client` con cero y con dos clientes, `view.lane_unsupported`, `view.binary` y `workspace.busy`. `view.failed` en tres casos: el editor no existe (sin crear panel), zellij no devuelve un id, y el panel o la pestaña ya no tienen el panel tras la espera.
  - Con `--from-clipboard`: `path.invalid` sin conectarse al target y `clipboard.empty`.
  - **Con zellij real**, en la imagen por defecto y sin perfil, con `runPTYWhileAttached` y un cliente conectado, en una sesión con dos paneles:
    - `floating`, `right`, `down` y `tab` abren `nvim` en el archivo y la línea reales;
    - la geometría en los dos ejes demuestra que se partió el panel con foco;
    - la pestaña tiene el nombre del archivo y un id;
    - el panel original sigue vivo;
    - con `EDITOR=editor-no-instalado` en mise, falla con `view.failed` antes de crear un panel;
    - con `EDITOR=/bin/false` en `/workspace/.mise/config.toml`, falla con `view.failed` en panel y en pestaña, sin dejar paneles nuevos (ejercita el control posterior);
    - `/tmp/informe.txt` con `EDITOR=micro` en `/workspace/.mise/config.toml` abre `micro`, no `nvim`, en `/tmp`;
    - al terminar la 4.3, `receive --from-pane` con el panel con foco en una carpeta fuera de los repositorios, con el archivo solo ahí, demuestra que se usó `pane_cwd`.
- [x] Tests: internal/commands/view_test.go
- [x] Tests: internal/cli/open_integration_test.go
- [x] Tests: internal/cli/view_integration_test.go
- [x] 4.3 Extender `receive` (diseño, decisión 4) con `--from-pane`, `--from-clipboard`, `--downloads`, `--open` y `--notify`. Probar:
  - la carpeta por defecto y la del workspace, y el nombre final (`out-1.png`) en `--json`, en `--clipboard` y en `--open`;
  - `<destino>` junto con `--downloads`, que es un error de uso;
  - `--open` para cada tipo: `viewer` (PNG), `text` (un `.sh` y un HTML, nunca con `xdg-open`) y `none` (un ELF, con la notificación y sus dos botones), en el texto y en `--json`;
  - `open.failed` con la ruta escapada;
  - con un `notify-send` falso, que una ruta con `&` y `<` llega escapada al cuerpo;
  - la exclusión: suelta al abrir y al notificar, también cuando abrir falla, y tomada durante la publicación y `copyReceived`;
  - `path.not_found` como notificación con `--notify`;
  - que el comportamiento sin flags no cambia, incluido `receive.exists` antes de conectarse.
- [x] Tests: internal/commands/receive_test.go
- [x] Tests: internal/commands/notice_test.go
- [x] 4.4 Con `--from-clipboard`, en `view` y en `receive`, probar con un catálogo roto, un portapapeles falso y un `notify-send` falso:
  - un texto inválido, que falla con `path.invalid` antes de leer el catálogo y sin repetir el texto;
  - una ruta válida con un salto de línea final;
  - el portapapeles vacío (`clipboard.empty`) y sin portapapeles (`clipboard.unavailable`).
- [x] Tests: internal/commands/pointed_test.go
- [x] 4.5 Crear `yoby workspace settings` (diseño, decisión 6). Probar:
  - mostrar en texto y en `--json` con los orígenes `default`, `local` y `workspace`;
  - cambiar `--open-in` y `--downloads`, y volver con `inherit`;
  - `workspace.not_found`, un lugar inválido y una carpeta relativa;
  - que el resto de `local.toml` no cambia.
- [x] Tests: internal/commands/workspace_settings_test.go

## 5. CLI y kitty

- [x] 5.1 En `internal/cli`, agregar `view`, los flags nuevos de `receive` y `workspace settings`, con su ayuda en español. La de `--from-clipboard` advierte que un texto con forma de ruta viaja al target. Probar con scripts los errores de uso (código 2), `path.invalid` y `workspace.not_found`.
- [x] Tests: internal/cli/testdata/script/view.txtar
- [x] Tests: internal/cli/testdata/script/send-receive.txtar
- [x] Tests: internal/cli/testdata/script/workspace-settings.txtar
- [x] 5.2 En `internal/terminal` (diseño, decisión 7), agregar `HintsRegex` y los atajos de rutas a la ventana de kitty desde la configuración. Probar:
  - que `HintsRegex` encuentra `internal/x.go:12`, `/workspace/out.png` y `./a.txt` dentro de una línea de texto;
  - las diez líneas `-o map` por defecto, con hints y `--` al final del programa, y sin hints las de `shift`;
  - un atajo cambiado y uno desactivado;
  - un binario de yoby con espacios, comillas o `$`, que deja la ventana sin atajos de rutas;
  - el argv que resulta de partir la línea como kitty, con un binario válido;
  - que ghostty no recibe atajos de rutas.
- [x] Tests: internal/terminal/terminal_test.go

## 6. Integración

- [x] 6.1 Con Docker (`YOBY_INTEGRATION=1`), en `internal/cli/testdata/integration-open/`:
  - `receive --downloads` con un nombre ocupado;
  - `receive --open` con un `xdg-open` falso.
- [x] Tests: internal/cli/testdata/integration-open/send-receive.txtar
- [x] 6.2 En remoto (`YOBY_SSH_TARGET`, fuera del sandbox), sumar un caso de `view` con un cliente conectado y uno de `receive --from-pane --downloads`.
- [x] Tests: internal/cli/remote_integration_test.go

## 7. Verificación y documentación

- [x] 7.1 Verificación: `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt` sin salida, `go test ./...` (fuera del sandbox), la integración con Docker y `mise exec -- openspec validate abrir-y-traer-rutas --strict`.
- [x] 7.2 Pasar el ADR-0031 a «Aceptado» y actualizar `docs/ROADMAP.md` (H6).
- [x] 7.3 Validación en vivo con el usuario, en kitty:
  - `ctrl+alt+o` sobre una ruta que imprimió un agente, y los atajos de lugar;
  - `ctrl+alt+d` con una imagen y un PDF (su visor), un script (directo en el editor de texto) y un ejecutable ELF (la notificación con «Abrir como texto» y «Mostrar carpeta»);
  - `ctrl+alt+c`;
  - `c c` en yazi seguido de `ctrl+alt+shift+d`;
  - `yoby workspace settings`.

  Confirmar que `kitten hints` pasa la ruta, y que `gtk-launch` con `micro.desktop` (`Terminal=true`) muestra el archivo, no solo que lo lanza.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
