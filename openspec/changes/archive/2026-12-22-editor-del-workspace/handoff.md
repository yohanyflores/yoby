# Handoff: editor-del-workspace

## Estado
- **Tarea:** 1.1, 1.2 y 2.1 hechas, commiteadas en `main` a pedido del usuario. Los dos hallazgos de la ronda 1 están corregidos. Ronda 2 aprobada; su hallazgo bajo (precondición sin `VISUAL` en la spec) quedó corregido. `experience-v6` publicada y fijada por digest (PR #6, `725ac75`). Validado en vivo por el usuario en `mig` con `experience-v6` y sin `scrollback_editor` en su perfil: `e` abre micro. No informó sobre cerrar con `Ctrl q`.
- **Agente y fecha:** Claude Code/Opus 5.6:implementador, 2026-12-22

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** Claude Code/Opus 5.6
- **Revisor:** OpenCode/GPT-6.3 Astra

## Próximo paso
Ninguno: cambio archivado el 2026-12-22 con autorización del usuario, con la spec sincronizada.

## Hallazgos
- zellij busca el editor en `scrollback_editor`, `EDITOR`, `VISUAL` y `vi`, en ese orden, con el entorno del servidor. Si no lo encuentra, solo lo dice en `/tmp/zellij-<uid>/zellij-log/zellij.log`. → ADR-0034
- `pty_view_and_receive_from_pane` usaba la imagen publicada: antes de pasarlo al canal local, el caso nuevo falló con `could not find command 'vi'`, que es el fallo original. → el test usa ahora la imagen local

## Decisiones menores
- El perfil del usuario ya tiene un arreglo provisional (`scrollback_editor` con la ruta de micro, y `e` vuelve al modo bloqueado). El primero sobra con la imagen nueva; el segundo se queda, para que `Ctrl q` llegue a micro.
- El usuario confirmó en `mig`, el 2026-12-22, que `e` funciona con el arreglo provisional del perfil. No valida la imagen nueva (tarea 2.3).

## Descartado
- Pasar el editor desde yoby en el entorno de la sesión: el valor necesita un comando con varias palabras, que después heredan todos los paneles.

## Verificación
- 2026-12-22: `go build`, `go vet`, `gofmt`, `go test ./...`, `shellcheck`, la integración `pty_view_and_receive_from_pane` y `openspec validate --strict`, en verde.
- `scripts/experiencia` falló una vez de cuatro, en el `yoby open` que sigue a `rebuildchangedimage` (línea 145), y pasó las tres siguientes sin cambios. No se guardó el error. Coincide en el lugar con el fallo de Docker 29 ya anotado en el roadmap (`experience.image_missing` tras reconstruir `:dev`), sin confirmar que sea el mismo.

## Revisión
- **OpenCode/GPT-6.3 Astra:revisor, 2026-12-22.** Revisión terminada en `main` con cambios solicitados antes de publicar.
- **Media — `experience/yoby-editor.sh:9-12`.** `unset` elimina el `EDITOR` heredado de la imagen, pero mise puede volver a elegir el propio comando. Con `[env]` y `EDITOR = "yoby-editor"` (también con `VISUAL`) en `/workspace/.mise/config.toml`, `timeout 1 yoby-editor --version` termina con 124; sin esa capa imprime la versión de nvim. Esto también afecta a `view`: su comprobación encuentra el ejecutable y el panel puede seguir vivo sin abrir un editor (`internal/commands/view.go:59-64,236-253`). Detectar la autorreferencia y cubrirla con una prueba acotada.
- **Baja — `internal/cli/view_integration_test.go:308-316`.** El caso de Git deja `EDITOR=micro` en la capa, aunque la spec exige que no haya editor configurado. Pasa porque `docker exec … sh` no activa mise. Mover la comprobación antes de `setEditor("micro")` y verificar también `mise exec -- git var GIT_EDITOR` sin editor configurado.
- **Verificado:** pasaron `go test ./...`, build, vet, gofmt, ShellCheck en la imagen, OpenSpec estricto y `pty_view_and_receive_from_pane`. La PTY conserva los casos de `view` (línea, ubicación, carpeta y errores), abre el historial con nvim y luego micro en la misma sesión y conserva las rutas relativas. En la imagen local comprobé además la prioridad de `scrollback_editor` y de `VISUAL` sobre `EDITOR`, y Git sin editor con y sin mise. Sin otros hallazgos en el Dockerfile, la documentación ni el alcance de AGENTS.md §3.8.
- **Respuesta del implementador a la ronda 1 (2026-12-22):**
  - Media, corregida: `yoby-editor` se salta un `VISUAL` o `EDITOR` que lo nombre a él, con o sin ruta, y sigue con el siguiente o con `nvim`. Escenario nuevo en la spec, regla en el ADR-0034 y prueba con `timeout`.
  - Baja, corregida: la comprobación de Git va antes de `setEditor("micro")`, con y sin `mise exec`.
  - Además: `view --in right` falló una vez porque el test leía la pantalla una sola vez, antes de que nvim dibujara (sin editor configurado, `view` pasa ahora por `yoby-editor` y nvim arranca algo más tarde). El test ahora espera la línea 42.
  - Verificado tras las correcciones: `go build`, `go vet`, `gofmt`, `go test ./...`, `shellcheck`, `openspec validate --strict` y `pty_view_and_receive_from_pane` cuatro veces seguidas, en verde.
- **Ronda 2 — APROBADO.** OpenCode/GPT-6.3 Astra:revisor, 2026-12-22, `main` en `b6530b0`.
  - **Media resuelta — `experience/yoby-editor.sh:11-21`.** En la imagen local, tanto `VISUAL` como `EDITOR` omiten la autorreferencia por nombre o ruta. Se conserva el orden `VISUAL`, `EDITOR`, `nvim`, incluso cuando ambas variables nombran al propio comando. Coincide con `docs/adr/0034-editor-por-defecto-de-la-experiencia.md:20-21`.
  - **Baja resuelta — `internal/cli/view_integration_test.go:309-326`.** Git devuelve `yoby-editor` con y sin mise antes de configurar `micro`. La prueba de autorreferencia exige nvim con un plazo de 15 s. `view` espera `linea-42` en el panel creado en las cuatro ubicaciones (`internal/cli/view_integration_test.go:230-259`).
  - **Baja, no bloqueante — `openspec/changes/editor-del-workspace/specs/experiencia/spec.md:18-20`.** El escenario da por implícito que no hay un `VISUAL` válido. Con `VISUAL=micro` y `EDITOR=yoby-editor` comprobé que abre micro, como corresponde por prioridad. Conviene explicitar esa precondición para el resultado `nvim`.
  - **Verificación:** pasaron `go test ./...`, `pty_view_and_receive_from_pane` con zellij real, ShellCheck y `openspec validate editor-del-workspace --strict`.
