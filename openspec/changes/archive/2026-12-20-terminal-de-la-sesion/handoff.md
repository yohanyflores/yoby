# Handoff: terminal-de-la-sesion

## Estado
- **Tarea:** archivado el 2026-12-20 con autorización del usuario; spec de workspaces sincronizada (+1) y `openspec validate --specs` en verde.
- **Agente y fecha:** OpenCode/GPT-6.3 Astra:revisor, 2026-12-20

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** claude-code/opus-5.5 (el usuario pidió hacerlo rápido, en la misma sesión)
- **Revisor:** OpenCode/GPT-6.3 Astra (código)

## Próximo paso
Del usuario: cerrar la sesión de zellij de `mig` y volver a conectarse para que tome `TERM` y `COLORTERM`.

## Respuesta a la revisión de código, ronda 1
**claude-code/opus-5.5:implementador · 2026-12-20.** Los tres aplicados. Pasaron `go build`, `go vet`, `gofmt`, `go test ./...` y `openspec validate --strict`.
- **Escenario remoto:** ahora dice «`api-fix` está en el target remoto `remoto` y el usuario ejecuta `yoby attach api-fix`», sin `--target`.
- **`DefaultTerm` en la prueba:** el caso `dumb` espera el literal `xterm-256color`.
- **Remoto sin el mismo codificador:** `decodeRemoteAttach` decodifica el argumento real de `ssh -t` con `targetAttach`. Lo usan `TestRemoteAttachTerminalEnv` (`attach` de un workspace del servidor) y el caso de `open --here` en `TestOpenRemote`. Por mutación, con `Env` descartado en `encodeAttachStep`, fallan los dos.

## Revisión de código (ronda 1)
**Veredicto: aprobado.** Tres hallazgos bajos, sin bloqueos. Pasaron `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 (sin archivos listados) y `mise exec -- openspec validate terminal-de-la-sesion --strict`.

El host lee y filtra ambas variables al conectar (`open` sin `--here` lanza `attach` en la nueva ventana). `PlanAttach` conserva `ZELLIJ_CONFIG_FILE` si corresponde. El target aplica el paso recibido sin releer la terminal; Docker recibe cada `CLAVE=valor` en un argumento separado de `-e`. Las lanes usan otro plan, no se reescribe el entorno de sesiones existentes ni se consulta terminfo.

- **Baja — `openspec/changes/terminal-de-la-sesion/specs/workspaces/spec.md:20`.** Reproducido: `yoby attach api-fix --target remoto` termina con `unknown flag: --target` (código 2) antes de conectar. `attach` resuelve el target del workspace en el catálogo. Corregir el escenario a `yoby attach api-fix` con `api-fix` asignado a `remoto`.
- **Baja — `internal/workspace/open_test.go:540–544`.** Con `go test -overlay`, cambiar `DefaultTerm` a `xterm` deja verde `TestParseTerminalEnv` aunque `TERM=dumb` ya no dé `xterm-256color`. Usar el literal `"xterm-256color"` en al menos una expectativa.
- **Baja — `internal/commands/open_test.go:4066–4082`.** El caso remoto ejecuta `open --here` y codifica el resultado esperado con el mismo codificador que producción. Con `go test -overlay`, omitir `Env` al codificar un paso con `TERM` deja verde `TestOpenRemote` aunque el target pierda ambos valores. Probar `attachAt` remoto y comprobar el `Env` recibido al decodificar el argumento real de SSH, como en `TestRemoteAttachStepArrivesIntact`.

## Hallazgos
- En `mig`, los paneles de zellij tenían `TERM=xterm` (8 colores) y sin `COLORTERM`: Docker pone `TERM=xterm` con `-t`, y yoby no pasaba el de la terminal. micro 2.0.15 usa color real con `truecolor: auto` solo si `COLORTERM` lo indica.

- 2.1 (2026-12-20): `go build`, `go vet`, `gofmt`, `go test ./...` y `openspec validate --strict` en verde. De punta a punta, en un workspace aislado en `/tmp/yb62` (ya borrado): `yoby attach` en una pseudoterminal (`script`) con `TERM=xterm-kitty` y `COLORTERM=truecolor` crea la sesión, y el servidor de zellij y la bash del panel tienen los dos valores. → no se promueve.
- Gates: no altera módulos, límites ni flujos (el paso de conexión ya llevaba `Env`) → sin cambios en `docs/ARCHITECTURE.md`; no cierra ni altera un hito → sin cambios en `docs/ROADMAP.md`; sin hallazgos durables.

## Decisiones menores
- `openDeps.terminalEnv` nil no agrega nada al paso: así las pruebas existentes no cambian; el valor por defecto lee `os.Getenv` en `defaultOpenDeps`.
- Sin design.md: una sola decisión táctica. En remoto, los valores viajan en el `Env` del paso de conexión que el host codifica para el yoby del target; SSH no reenvía `COLORTERM`.
- Lanes fuera (congeladas): sus sesiones nacen con `--create-background` desde un `exec` sin terminal.

## Descartado
- Forzar `"truecolor": "on"` en el micro del perfil: arregla solo micro.

## Preguntas para el usuario
- (ninguna)
