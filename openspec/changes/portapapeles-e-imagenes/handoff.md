# Handoff: portapapeles-e-imagenes

## Estado
- **Tarea:** 0.1 aprobada en la ronda 2 (última). Pasan `go test ./...` y `mise exec -- openspec validate portapapeles-e-imagenes --strict`.
- **Agente y fecha:** OpenCode/openai/gpt-6.3-astra:revisor, 2026-12-20

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** claude-code/opus-5.5, en una sesión nueva, no en la del planificador
- **Revisor:** OpenCode/openai/gpt-6.3-astra (rondas 1 y 2)

## Próximo paso
El implementador, en una sesión nueva, sigue con 1.1: hacer las comprobaciones en vivo de la decisión 1 antes de escribir código y registrar cada resultado aquí. Si algo contradice la spec, detenerse y consultar.

## Hallazgos
- Un default de micro chocaría con el reemplazo completo de `settings.json` del perfil en `dot apply` → sin defaults de micro ni nvim.
- El protocolo limita cada marco a 64 MiB y JSON reemplaza UTF-8 inválido → bytes por SSH propio (ADR-0028).

## Decisiones menores
- `--workspace` deja los posicionales de `send` para archivos. `LockWorkspace` protege la operación y `O_EXCL` la creación de cada archivo.
- `YOBY_LANE`: rutas al portapapeles. Hyprland opcional para ghostty; el usuario acepta que el atajo no actúe en ventanas ajenas y pide `xclip` además de `wl-paste`.

- Hallazgo 1 (2026-12-20): el usuario eligió confirmar en el host la lista de archivos del portapapeles (terminal o notificación con botones). Las capturas se envían sin confirmar.

## Descartado
- `scp` sigue enlaces y elude la copia de yoby; trocear en JSON exige base64 y retener descriptores (ADR-0028). El usuario eligió `ctrl+alt+v` frente a `ctrl+v` inteligente.

## Preguntas para el usuario
- Ninguna.

## Respuesta a la ronda 1

Todos aceptados (planificador, 2026-12-20):
1. **Lista de archivos falsa (alto):** confirmación en el host con las rutas reales, elegida por el usuario. Es un requisito nuevo en la spec, y está en el ADR («Portapapeles»), en el diseño (decisiones 2 y 3) y en las tareas 2.1, 3.1, 4.1 y 7.2. La tarea 1.1 comprueba OSC 5522 y `notify-send --action`.
2. **Exclusión:** `LockWorkspace` en `send` y `receive`; la confirmación ocurre antes de tomarla (decisión 2, spec, tareas 4.1 y 4.2).
3. **Contenedor:** `observeWorkspaceContainers` y `ReadyContainer` como en `attach`, más `MountMatches` de `inbox` (decisión 2, tarea 4.1).
4. **`receive`:** flujo aparte de la salida de errores, temporal y `RENAME_NOREPLACE` tras comprobar el tamaño (ADR, decisión 4, escenario «Corte a la mitad», tareas 3.3 y 4.2).
5. **Línea de comandos:** sin datos del usuario; pedido enmarcado por la entrada; `Marker` y `SkipToMarker` sobre el mismo lector (ADR, decisión 4, tarea 3.3).
6. **`xclip`:** `-selection clipboard` en las tres operaciones; sin portapapeles, las rutas se informan con código 0 (spec, decisiones 3 y 5, tareas 3.1 y 4.1).
7. **Copia:** garantía acotada a configuraciones que no la desactivan; ghostty con `--clipboard-write=allow` (spec, decisión 6, riesgos). Si falla el reenvío, se detiene en 1.1.
8. **Destino ambiguo:** un único cliente, `YOBY_LANE` o una ventana de lane por título, y en esos casos al portapapeles (spec, decisiones 5 y 8, tarea 4.1).
9. **archtest:** en la tarea 2.1, con su línea de Tests.
10. **Pruebas:** comprobar el entorno del hijo de kitty en 7.2; nueva tarea 6.2 con `open_integration_test.go`; 6.3 anota que `TestRemoteSSH` necesita `YOBY_SSH_TARGET`.

## Revisión 0.1, ronda 1

**Veredicto: rechazado.** OpenCode / `openai/gpt-6.3-astra` · revisor · 2026-12-20. Revisión estática; 1.1 pendiente. `spec.md` = `specs/interaccion/spec.md`.

1. **Alto — `spec.md:45`, `design.md:75`, ADR-0028:42–50.** Kitty 0.51.1 permite MIME arbitrarios por OSC 5522 con `write-clipboard` (`kitty/clipboard.py:303–312,451–460,521–525`). Si el contenedor publica `text/uri-list`, el atajo para una captura podría entregarle archivos del host que no podía leer. Autorizar las rutas efectivas en el host antes de abrirlas. Probar lista no confiable sola y junto a PNG.
2. **Medio — `design.md:36`, `tasks.md` 4.1–4.2.** `O_EXCL` no excluye `open --recreate` ni otro envío (ADR-0024). Tomar `targetPort.LockWorkspace` desde antes de observar hasta terminar la transferencia. Probar `workspace.busy` por ambos puertos.
3. **Medio — `design.md:37`, `spec.md:19`.** Dos raíces pueden compartir etiquetas; `Running` incluye `starting`. Reutilizar `observeWorkspaceContainers` y `ReadyContainer` como en `open.go:737–760`. Probar rechazo sin efectos de raíz ajena, contenedor no listo y bind de `inbox` incorrecto al enviar.
4. **Medio — ADR-0028:39–41, `design.md:54`, `tasks.md` 3.3 y 4.2.** `DockerExec` mezcla stderr y stdout en memoria (`sys/docker/exec.go:156–168`). Un `receive` truncado bloquea el reintento. Separar bytes, comprobar tamaño y éxito antes de publicar sin reemplazo. Probar >64 MiB, stderr, corte SSH (`target.ssh_failed`) y reintento al mismo destino.
5. **Medio — ADR-0028:27–30, `design.md:53–56`.** Los nombres en argv y encabezado arriesgan exceder el límite de un argumento. Dejarlos solo en el encabezado. Usar `remote.Marker` y `SkipToMarker` con el mismo lector (ADR-0023:43); probar ruido de login en ambos sentidos y lote largo.
6. **Medio — `spec.md:64`, `design.md:46–50`.** `xclip -i` escribe en PRIMARY. Probar `-selection clipboard` al listar, leer y escribir. Sin cliente y sin `wl-copy`/`xclip`, informar y probar las rutas ya enviadas en texto y JSON.
7. **Medio — `proposal.md:7`, `spec.md:4–16`, `design.md:64,79`.** El perfil puede desactivar la copia (ADR-0025, `compose.go:536–549`). Acotar la garantía a configuración compatible y programas que emiten OSC 52. Si falla el reenvío, parar según 1.1. Ghostty separa permisos: fijar `--clipboard-write=allow` y probar escritura y lectura denegada en ambas terminales.
8. **Medio — `spec.md:64`, `design.md:58–71`.** Hyprland no hereda `YOBY_LANE` de la ventana; la clase coincide con la principal (`terminal.go:103–119`). Puede escribir en otra sesión. Definir y probar destino con lane activa, sesión inexistente y clientes con focos distintos; usar portapapeles ante ambigüedad.
9. **Bajo — `tasks.md` 2.1, 3.1 y 4.** Registrar `interaction`, `sys/clipboard` e importadores en `internal/archtest/archtest_test.go:154–178` para pasar las fronteras; extender `targetPortRule` a los comandos nuevos.
10. **Bajo — `tasks.md` 5.1, 6.1–6.2.** Verificar `YOBY_WORKSPACE`/`YOBY_LANE` en el hijo real de kitty (ADR-0006:70). Añadir `Tests: internal/cli/open_integration_test.go` para el PTY; `TestRemoteSSH` requiere SSH real con `YOBY_SSH_TARGET`, aunque sea localhost.

## Revisión 0.1, ronda 2

**Veredicto: aprobado.** OpenCode / `openai/gpt-6.3-astra` · revisor · 2026-12-20. Revisión estática final de los cierres; las comprobaciones en vivo corresponden a 1.1.

1. **Cerrado.** El host exige confirmar las rutas reales por terminal o botones, incluso con PNG junto a la lista; sin confirmación no salen archivos. La imagen sola se envía sin confirmar.
2. **Cerrado.** Ambos comandos toman `LockWorkspace` tras la posible confirmación y antes de observar, hasta terminar; 4.1 y 4.2 cubren `workspace.busy`.
3. **Cerrado.** Se reutilizan `observeWorkspaceContainers` y `ReadyContainer` de `attach`; `send` comprueba además el origen de `inbox` con `MountMatches`.
4. **Cerrado.** `receive` separa stderr y publica el temporal con `RENAME_NOREPLACE` solo tras comprobar tamaño y éxito; 3.3 y 4.2 cubren más de 64 MiB, corte y reintento.
5. **Cerrado.** El pedido viaja enmarcado por stdin, sin nombres en argv; se conserva el lector de `SkipToMarker` y 3.3 prueba ruido en ambos sentidos y un lote largo.
6. **Cerrado.** Las tres operaciones de `xclip` usan `-selection clipboard`; si no se pueden copiar las rutas, se informan en texto y JSON con código 0.
7. **Cerrado.** La garantía se limita a configuraciones compatibles y programas que emiten OSC 52; 5.1 prevé probar los argumentos que permiten escribir y deniegan leer en ambas terminales.
8. **Cerrado.** Solo se escribe en una sesión existente con un cliente y destino inequívoco; `YOBY_LANE` o el título de lane desvían las rutas al portapapeles.
9. **Cerrado.** 2.1 incluye paquetes, importadores y `targetPortRule`. Nota baja de trazabilidad: esta regla está en `internal/archtest/target_access_test.go:82`, cuya línea `Tests:` falta en 2.1.
10. **Cerrado.** 5.1 remite a 7.2 para verificar el entorno del hijo real de kitty; 6.2 identifica el test con PTY y 6.3 exige SSH real con `YOBY_SSH_TARGET`.
