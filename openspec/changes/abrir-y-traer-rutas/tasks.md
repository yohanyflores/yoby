# Tareas

## 0. Revisión

- [ ] 0.1 El revisor revisa la propuesta, las specs de `interaccion` y `catalogo`, el diseño y el ADR-0031 contra el código de:
  - `internal/commands` (`receive.go`, `send.go`, `transfer_session.go`);
  - `internal/terminal/terminal.go`;
  - `internal/config` (`local.go`, `edit.go`);
  - `internal/sys/clipboard`.

  Son una o dos rondas (AGENTS.md §3.8), y los hallazgos bajos no bloquean. El revisor registra su dictamen en `handoff.md`.

## 1. Núcleo

- [ ] 1.1 En `internal/interaction` (diseño, decisión 1), agregar `ParsePointed`, `ClipboardPath`, `PointedCandidates`, `HostOpenKind`, `FreeName` y `HintsRegex`. Probar:
  - el sufijo `:12` y `:12:3`, y un nombre que termina en `:abc` (sin sufijo);
  - textos rechazados: dos líneas, un carácter de control, más de 4096 bytes y `hunter2`;
  - el orden de los candidatos, con y sin carpeta del panel;
  - `viewer` para PNG y PDF con su extensión, `text` para un `.sh` y un `.txt` UTF-8, y `none` para un PNG llamado `.desktop`, un ELF, un HTML con su extensión y un archivo con bytes nulos;
  - `FreeName` con y sin extensión;
  - que `HintsRegex` encuentra `internal/x.go:12`, `/workspace/out.png` y `./a.txt` dentro de una línea de texto.
- [ ] Tests: internal/interaction/interaction_test.go

## 2. Configuración

- [ ] 2.1 En `internal/config` (diseño, decisión 6), agregar `[interaction]`, `[interaction.keys]` y `[interaction.workspaces.<ws>]` a `LocalConfig`, junto con `ParseUserDirs` y `FormatSetWorkspaceSetting`. Probar:
  - un lugar desconocido y un atajo con un espacio (`config.local_invalid` con el campo);
  - un campo desconocido dentro de `[interaction]`;
  - una ruta relativa en `downloads`;
  - `user-dirs.dirs` con `$HOME`, sin la línea y sin el archivo;
  - agregar, cambiar y quitar (`inherit`) una clave conservando los comentarios y las demás tablas, con y sin la tabla del workspace.
- [ ] Tests: internal/config/config_test.go
- [ ] Tests: internal/config/edit_test.go
- [ ] 2.2 En `yoby catalog validate`, rechazar una tabla `[interaction.workspaces.<ws>]` de un workspace que no existe, indicando `local.toml` y la referencia. Probar en el script de validación.
- [ ] Tests: internal/cli/testdata/script/validate-roto.txtar

## 3. Bordes del host

- [ ] 3.1 Crear `internal/sys/desktop` (diseño, decisión 5) con `Open`, `OpenAsText` y `ShowFolder`. Probar con binarios falsos en un `PATH` aislado con guarda (AGENTS.md §4, nunca antepuesto):
  - los argumentos exactos;
  - un `xdg-mime` sin aplicación por defecto;
  - un `gtk-launch` que falla.
- [ ] Tests: internal/sys/desktop/desktop_test.go
- [ ] 3.2 En `internal/sys/clipboard`, agregar `NotifyChoose` y hacer que `NotifyConfirm` la use. Probar con un `notify-send` falso: la acción elegida, la notificación cerrada y un demonio sin botones.
- [ ] Tests: internal/sys/clipboard/clipboard_test.go

## 4. Comandos

- [ ] 4.1 Crear `internal/commands/pointed.go` (diseño, decisión 2) y agregarlo a `targetPortRule`, con una mutación que lo verifique. Probar en local y en remoto con el doble de Docker:
  - relativa a la carpeta del panel;
  - encontrada en un repositorio;
  - `path.ambiguous` con los dos candidatos en el mensaje;
  - `path.not_found`;
  - el nombre completo con `:12` que gana al sufijo;
  - sin cliente o con una lane (salta la carpeta del panel en `receive`);
  - rutas con espacios y con `$(…)`, que llegan como argumentos sin ejecutarse.
- [ ] Tests: internal/commands/pointed_test.go
- [ ] Tests: internal/archtest/target_access_test.go
- [ ] 4.2 Crear `yoby view` (diseño, decisión 3). Probar en local y en remoto los argumentos de `zellij` en cada lugar (`floating`, `right` con `focus-pane-id` antes, `down` y `tab`), la línea, y el lugar configurado del workspace y el general. Errores: `view.no_client` con cero y con dos clientes, `view.lane_unsupported`, `view.binary` y `workspace.busy`. Con `--from-clipboard`: `path.invalid` sin conectarse al target y `clipboard.empty`.
- [ ] Tests: internal/commands/view_test.go
- [ ] 4.3 Extender `receive` (diseño, decisión 4) con `--from-pane`, `--from-clipboard`, `--downloads`, `--open` y `--notify`. Probar:
  - la carpeta por defecto y la del workspace;
  - `out.png` ocupado, que da `out-1.png`;
  - `<destino>` junto con `--downloads`, que es un error de uso;
  - `--open` para cada tipo (`viewer`, `text`, `none` con la notificación y sus botones), `open.failed` con la ruta, y que la exclusión ya está suelta al abrir o notificar (otro comando no da `workspace.busy`);
  - `--from-clipboard` con un texto inválido, que no se conecta al target;
  - que el comportamiento sin flags no cambia.
- [ ] Tests: internal/commands/receive_test.go
- [ ] 4.4 Crear `yoby workspace settings` (diseño, decisión 6). Probar:
  - mostrar en texto y en `--json` con los orígenes `default`, `local` y `workspace`;
  - cambiar `--open-in` y `--downloads`, y volver con `inherit`;
  - `workspace.not_found`, un lugar inválido y una carpeta relativa;
  - que el resto de `local.toml` no cambia.
- [ ] Tests: internal/commands/workspace_settings_test.go

## 5. CLI y kitty

- [ ] 5.1 En `internal/cli`, agregar `view`, los flags nuevos de `receive` y `workspace settings`, con su ayuda en español. Probar con scripts los errores de uso (código 2), `path.invalid` y `workspace.not_found`.
- [ ] Tests: internal/cli/testdata/script/view.txtar
- [ ] Tests: internal/cli/testdata/script/send-receive.txtar
- [ ] Tests: internal/cli/testdata/script/workspace-settings.txtar
- [ ] 5.2 En `internal/terminal/terminal.go` (diseño, decisión 7), agregar los atajos de rutas a la ventana de kitty desde la configuración. Probar:
  - las diez líneas `-o map` por defecto, con hints y sin ellos para las de `shift`;
  - un atajo cambiado y uno desactivado;
  - un binario de yoby con espacios y comillas, citado con `kittyQuote`;
  - que ghostty no recibe atajos de rutas.
- [ ] Tests: internal/terminal/terminal_test.go

## 6. Integración

- [ ] 6.1 Con Docker (`YOBY_INTEGRATION=1`), en `internal/cli/testdata/integration-open/`:
  - `view` con zellij real y un cliente en un PTY, que abre en flotante, a la derecha y en una pestaña (lo comprueba `list-panes`);
  - la ruta relativa a la carpeta del panel;
  - `receive --downloads` con un nombre ocupado;
  - `receive --open` con un `xdg-open` falso.
- [ ] Tests: internal/cli/testdata/integration-open/view.txtar
- [ ] 6.2 En remoto (`YOBY_SSH_TARGET`, fuera del sandbox), sumar un caso de `view` y de `receive --from-pane --downloads`.
- [ ] Tests: internal/cli/remote_integration_test.go

## 7. Verificación y documentación

- [ ] 7.1 Verificación: `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `gofmt` sin salida, `go test ./...` (fuera del sandbox), la integración con Docker y `mise exec -- openspec validate abrir-y-traer-rutas --strict`.
- [ ] 7.2 Pasar el ADR-0031 a «Aceptado» y actualizar `docs/ROADMAP.md` (H6).
- [ ] 7.3 Validación en vivo con el usuario, en kitty:
  - `ctrl+alt+o` sobre una ruta que imprimió un agente, y los atajos de lugar;
  - `ctrl+alt+d` con una imagen, un PDF y un script (la notificación con «Abrir como texto»);
  - `ctrl+alt+c`;
  - `c c` en yazi seguido de `ctrl+alt+shift+d`;
  - `yoby workspace settings`.

  Confirmar cómo pasa la ruta `kitten hints` y cómo se comporta `gtk-launch` con el editor de texto.
- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
