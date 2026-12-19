# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, las deltas de `targets`, `workspaces`, `identidades`, `agentes`, `experiencia` y `capas`, el diseño y el ADR-0023 contra el código actual de `internal/commands`, `internal/sys/local`, `internal/identity`, `internal/workspace` y `internal/target`. Registra su dictamen en `handoff.md`. Se verifica con los hallazgos altos y medios cerrados antes de implementar.

## 1. Puerto del target con la versión local

- [x] 1.1 Definir en `internal/commands` el puerto del target (diseño, decisión 1) y su versión local, que envuelve las funciones de hoy. Llevar a él, en los comandos del alcance, todo lo que el diseño lista en "Contexto", y separar `target.Resolve` (clasificar) de la expansión de la raíz con el home del target. Mover el candado del catálogo a un archivo de host propio. En el mismo paso, extender la regla de `archtest` a esos archivos (decisión 2), quitar las excepciones que queden sin uso y registrar `internal/sys/remote` como adaptador de transporte, para que el test siga en verde en cada commit. Se verifica con `go test ./...` en verde sin cambiar ningún test existente, salvo sus dependencias inyectadas, y con `archtest` fallando ante mutaciones agregadas a propósito: un `os.Stat`, un `os.Getwd`, un `syscall.Flock`, un `workspace.ObserveTree`, un `local.RealPathNearest` y un `local.DockerCheckAvailable` fuera del puerto local, y una excepción sin uso.
- [x] Tests: internal/commands/target_port_test.go
- [x] Tests: internal/target/resolve_test.go
- [x] Tests: internal/archtest/target_access_test.go
- [x] Tests: internal/archtest/archtest_test.go

## 2. Protocolo, servidor y cliente

- [x] 2.1 Inventariar las peticiones y las respuestas de cada operación del puerto (diseño, decisión 3): tipos con campos sin exportar, errores dentro de estructuras y mapas, datos que no son JSON y tamaños. Anotar en el handoff la tabla y la cantidad de DTO distintos. Si pasan de quince, detenerse: lo decide el planificador.
- [x] 2.2 Implementar en `internal/sys/remote` el marco de mensajes (reutilizando o extrayendo el del relevo de Git), el saludo con la versión de protocolo, la huella, el sistema, la arquitectura, el UID, el GID y el home, la marca de inicio con descarte acotado y el cierre por EOF. Probar: un mensaje demasiado grande, otra versión de protocolo, basura antes de la marca dentro y fuera del tope, y el servidor que muere a mitad de un mensaje.
- [x] Tests: internal/sys/remote/protocol_test.go
- [x] 2.3 Implementar el servidor del target en `internal/commands`, que despacha cada operación al puerto local, y la versión remota del puerto sobre el cliente, con los DTO de 2.1, la reconstrucción de errores y la prioridad del error de transporte (diseño, decisión 4). Al llegar EOF, el servidor cancela su contexto y termina. Probar solo la infraestructura: la ida y vuelta de cada observación no vacía contra el puerto local, cada centinela que mapean los comandos con el mismo código en los dos puertos, en texto, JSON y lotes, un corte durante una espera de candado (con un candado simulado y cancelable; el `flock` real se prueba en 3.3) y un corte durante una consulta a Docker (`target.ssh_failed`).
- [x] Tests: internal/commands/target_server_test.go
- [x] Tests: internal/commands/target_errors_test.go
- [x] 2.4 Registrar en `internal/cli` los subcomandos ocultos del servidor y de `attach`, sin listarlos en la ayuda. Se verifica con la ayuda sin los subcomandos y un test que los invoca.
- [x] Tests: internal/cli/cli_test.go

## 3. Conexión, candados y formato

- [x] 3.1 Implementar en `internal/sys/remote` el arranque (diseño, decisión 5): opciones comunes (`-a`, `-T`, `--`), sondeo con marca, validación de la plataforma y de los caracteres del home, comparación de la raíz expandida y limpia con la caché antes de escribir nada, subida con comprobación del tamaño, publicación sin reemplazo con `0500`, inicio del servidor con el 255 de la copia convertido en 1, y conexión maestra. Mapear los errores a `target.ssh_failed`, `target.arch_unsupported`, `target.root_conflict` y `target.binary_mismatch`. Probar con un ejecutor falso de `ssh`: los argumentos exactos, un alias que empieza con `-`, un home con espacios (aceptado) y con `'`, `\` o un salto de línea (rechazado), el binario ausente, el ya subido, la carrera con otra subida, una subida cortada (no se publica y el reintento la completa), una copia que es un enlace (el testigo no se ejecuta), una copia con otro contenido, una copia regular que termina sin marca, una que termina con 255, otra plataforma con la misma arquitectura, una raíz igual a `~/.cache/yoby`, ancestro de ella, dentro de ella (también `~/.cache/yoby/log`) y vecina con un prefijo común (aceptada), con `root_conflict` antes de `binary_mismatch`, ruido antes de la marca del sondeo y el código 255 de SSH. Probar además el comando remoto concatenado tal como lo recibe la shell de login, en sh, bash, zsh y fish, con espacios y metacaracteres en la ruta.
- [x] Tests: internal/sys/remote/bootstrap_test.go
- [x] 3.2 Preparar el `ssh` falso de los testscripts (diseño, "Pruebas"): quitar el `ssh` real del `PATH` aislado antes de instalar el falso, sumar `uname`, `ln` y `wc`, agregar `ssh` a la guarda, y un modo de `e2e_test.go` que registra los argumentos, ejecuta con `sh -c` y un home de target propio, implementa `-R` con un proxy observable, puede rechazar el reenvío y cortar cada conexión por separado. Se verifica con la guarda fallando si el `ssh` real queda alcanzable y un test del proxy.
- [x] Tests: internal/cli/isolatedpath_test.go
- [x] Tests: internal/cli/e2e_test.go
- [x] 3.3 Candados (diseño, decisión 8): todos bajo `/tmp/yoby-<uid>/locks/`, con el proyecto de Compose para el workspace y la raíz para el perfil sincronizado y los agentes instalados, sin `XDG_RUNTIME_DIR` ni `TMPDIR`, con esperas que reciben contexto. Probar en la máquina actual: dos `open` con y sin las dos variables, dos raíces a la vez, una espera sobre un `flock` real ocupado que se cancela, y que `--here` suelta el candado antes de conectar. Los escenarios remotos de «Exclusión entre procesos de yoby en un target» van en 5.2 y 7.1.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/agent_test.go
- [x] 3.4 Formato de la raíz (diseño, decisión 9): lectura en todo comando que lee o escribe la raíz y escritura sin reemplazo en los planes que la crean o preparan, incluido `PlanProfileSync` (adaptar `TestPlanProfileSync`, que compara el plan completo). Probar los escenarios de «Formato de la raíz del target» en la máquina actual, la creación concurrente y una raíz nueva.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/agent_test.go
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/workspace/mise_test.go
- [x] Tests: internal/target/format_test.go

## 4. Aplicación retenida, agente y reenvío

- [x] 4.1 Aplicación retenida en el ejecutor local (diseño, decisión 12): un estado abierto con el `runState` completo, que se cierra una sola vez con el mismo código de cierre que `Apply`, extraído para compartirlo (pasos finales sin cancelación, deshacer inverso, descriptores al final). Probar: confirmar, revertir, cerrar dos veces (error), una reversión que falla (causa y ruta, conservando todos los fallos), una reversión diferida con un directorio sustituido (se conserva), un destino reocupado, un archivo editado dentro de una carpeta creada (se retira la carpeta), un paso final que quita un archivo dentro de una carpeta a deshacer, y revertir después de arrancar un agente (el agente se detiene).
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/sys/local/clones_test.go
- [x] 4.2 La aplicación retenida en el servidor, con el cierre único (diseño 12): EOF, error al escribir con `SIGPIPE` ignorado, `SIGHUP`, `SIGTERM` y cancelación llevan al mismo cierre; la confirmación termina con el acuse; una reversión que falla sin canal se registra en `~/.cache/yoby/log/server.log`. Probar en un subproceso con tuberías reales, con la carpeta `fwd/` simulada: confirmar, revertir, corte antes de confirmar, cerrar primero la salida con la entrada abierta (al devolver las ramas y al enviar el acuse), `SIGHUP` y `SIGTERM` con la entrada abierta y la lectura bloqueada, revertir solo si no se confirmó, salida acotada, un solo cierre, candados sueltos, y una reversión que falla con canal y sin él (sin canal, el registro tiene la causa, la ruta y las dos recuperaciones).
- [x] Tests: internal/commands/target_server_test.go
- [x] 4.3 Sesión del agente y orden de las exclusiones (diseño, decisiones 6 y 8): en la máquina actual, sin cambios de plan ni de orden; en remoto, el plan del agente del host retenido y el config SSH del target en una función aparte de `identity`. El candado del agente por carpeta, tomado después de la exclusión del workspace, con `agentIsAlive` bajo él; `open` toma la exclusión del workspace antes de observarlo y relee su archivo del catálogo bajo ella. Adaptar `TestWorkspaceCreateConcurrentSameID`: con la exclusión previa, el perdedor falla sin esperar (`workspace.busy`), y la reserva exclusiva del ejecutor se sigue probando aparte, sin la exclusión. Probar en la máquina actual que «Agente vivo reutilizado», «Agente temporal» y «Passphrase de las llaves» no cambian (con y sin terminal), que la detención sigue cerrando la preparación de `open` antes de Compose y de `--here`, dos comandos del mismo perfil con barreras (ninguno detiene el agente del otro), que un segundo `open` del mismo workspace falla con `workspace.busy` sin esperar al agente, y un `open` cuyo workspace desaparece del catálogo antes de tomar la exclusión (`workspace.not_found`, sin clones ni Compose). En remoto: el agente del host, un `ssh-add` que falla (el agente se detiene) y el socket del host de más de 107 bytes, con la ruta y la sugerencia de `XDG_RUNTIME_DIR`.
- [x] Tests: internal/identity/identity_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/workspace_test.go
- [x] Tests: internal/cli/e2e_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] 4.4 La sesión de reenvío del agente en el puerto (cliente en `internal/sys/remote`, carpeta `fwd/<id>/` y espera del socket en el servidor), con la supervisión de las dos conexiones y la limpieza también por EOF. Probar con el ejecutor falso de `ssh`: éxito, clonado fallido, reenvío rechazado (`target.ssh_failed`), solo el reenvío cortado después de aparecer el socket (`target.ssh_failed`, no un error de Git), solo el protocolo cortado (el reenvío se cierra), y que al terminar no queda socket, proceso ni la carpeta `fwd/<id>/` real.
- [x] Tests: internal/sys/remote/forward_test.go
- [x] Tests: internal/commands/target_server_test.go

## 5. Crear, abrir y conectarse

- [x] 5.1 `workspace create` en fases (diseño, decisión 12), con la preparación de la raíz compartida aparte y sin revertir, la exclusión del workspace durante la retención y el origen local resuelto en el target (decisión 13). Partir `PlanCreate` en el plan de la raíz compartida, el del target y el del host, adaptar los controles de orden y de limpieza de `create_test.go` (el plan retenido no vuelve a crear la estructura compartida), escribir la ficha del catálogo con `WriteFileStep{Atomic: true}`, y extender el control de montajes de `mount_rule_test.go` a los tres planes, con una mutación por fase que escribe bajo un montaje escribible. Quitar el rechazo de `create.go`. Probar los escenarios de «Target remoto», «Origen local de un repositorio en un target remoto» (los de `create`), «Creación remota interrumpida» (sin la reapertura), «Limpieza remota sin conexión» y «Sin workspaces a medio crear» (también «Falla en una raíz nueva», en local), y los de `identidades` que usan `create`. Probar cortes antes, durante (con el commit terminado y sin terminar) y después del commit, el acuse perdido, el commit fallido (sin restos en el target), un `open` local del mismo workspace durante la retención (`workspace.busy`, con una barrera antes de intentarlo), un fallo en la preparación compartida (se deshace) frente a un fallo del primer clon después de cerrarla (queda), un fallo a mitad de la escritura de la ficha (no queda ficha, el catálogo carga y repetir `create` funciona), la limpieza fallida al cortar el protocolo antes de confirmar, con el commit fallido (el mensaje dice «no registrado»; apartar la carpeta y repetir la orden original termina con código 0 y conserva lo apartado) y con el commit hecho (el mensaje dice «registrado» y sugiere `open`; la recuperación con `open` se prueba en 5.2), y con canal (causa, ruta y acción en el error), y `--json`; en cada corte, comprobar `HEAD`, el TOML, las ramas y el mensaje. La recuperación con `open` remoto va en 5.2. Adaptar `workspace-create-target.txtar` y agregar `remoto-create.txtar`, que prueba con el `ssh` falso la primera conexión con subida, la segunda sin subida, un `.bashrc` que escribe en la salida, un yoby del target que no se toca, y la recuperación de «Limpieza remota sin conexión»: apartar la carpeta y repetir `yoby workspace create api-fix --project api --target server`, comprobando el target y el contenido apartado.
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/workspace/mount_rule_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/commands/workspace_test.go
- [x] Tests: internal/cli/testdata/script/workspace-create-target.txtar
- [x] Tests: internal/cli/testdata/script/remoto-create.txtar
- [x] 5.2 `open` y `attach` sobre un target remoto, con y sin `--here` (diseño, decisión 7). Quitar el rechazo de `compose.go`. Probar los escenarios de «Abrir un workspace en un target remoto», «Conectarse a un workspace de un target remoto», «Docker no disponible en el servidor», «La copia del binario no es un cambio del target», «Raíz separada de la copia del binario», «Terminal antes que la conexión», «Servidor apagado», «Corte durante una consulta a Docker», «Primera operación sobre una raíz incompatible», «Clonar en un servidor», «Raíz larga en un servidor», «Socket del host demasiado largo», «Dos clonados del mismo perfil a la vez», los dos de `open` de «Exclusión entre procesos de yoby en un target», la reapertura de «Creación remota interrumpida» (con el commit hecho y el target revertido, `open` clona lo que falta con las ramas correctas antes de Compose) y «Limpieza que falla después del commit» (`open` sobre la carpeta que no se pudo borrar); la carpeta `user/ssh-agents/<perfil>/` creada vacía si falta; un origen relativo con el repositorio presente (se abre) y ausente (falla sin Git), y una ruta y un `file://` con `%20` que se resuelven distinto en el host y en el target; los argumentos exactos de `ssh -t`, un paso con espacios y comillas que llega igual, el código de salida que vuelve, un 255 de SSH (`target.ssh_failed`) y un 255 del paso (código 1). Adaptar `open-errores.txtar` y agregar `remoto-open.txtar`.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/sys/remote/attach_test.go
- [x] Tests: internal/cli/testdata/script/open-errores.txtar
- [x] Tests: internal/cli/testdata/script/remoto-open.txtar

## 6. Motor, lanes y verificación del núcleo

- [x] 6.1 Detectar Docker rootless y Podman (diseño, decisión 10) en `internal/sys/docker`, con su mapeo a `docker.unsupported_engine` en los comandos. Anotar en el handoff la fuente que confirma el formato de cada salida. Probar las dos salidas documentadas y una de Docker normal, en local y en remoto.
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/commands/open_test.go
- [x] 6.2 Comprobar que los seis comandos de lanes rechazan un target remoto sin conectarse: con el `ssh` falso, ninguna invocación registrada.
- [x] Tests: internal/commands/lane_test.go
- [x] 6.3 Ejecutar `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, el control de `gofmt` del repositorio, la suite de integración optativa y `mise exec -- openspec validate target-remoto --strict`. Anotar los resultados en el handoff.
- [x] 6.4 Con un servidor real (`YOBY_SSH_TARGET=<alias>`): crear, abrir, conectarse con una PTY real y clonar con el agente reenviado. Si el implementador no tiene un servidor, lo deja constar en el handoff: es un paso del usuario.
- [x] Tests: internal/cli/remote_integration_test.go
- [x] 6.5 **Parada:** anotar el resultado de 6.3 en el handoff y detenerse. El usuario decide si el bloque 7 sigue en este cambio o pasa a otro; si pasa, el planificador traslada las deltas de `agentes`, `experiencia` y `capas`, sus tareas, de `targets` los escenarios «Dos instalaciones de agentes desde dos hosts», «Agente desconocido en un servidor apagado» y «Conexión antes que los permisos de la raíz», y la instalación de un agente en un servidor real.

## 7. Agentes, experiencia e importación de mise

- [x] 7.1 `agent list|install|upgrade` con `--target` (diseño, decisión 11). Probar los escenarios de `agentes`, «Agente desconocido en un servidor apagado» y «Dos instalaciones de agentes desde dos hosts», y con un servidor real, instalar un agente (como en 6.4).
- [x] Tests: internal/commands/agent_test.go
- [x] Tests: internal/cli/testdata/script/agent-errores.txtar
- [x] Tests: internal/cli/remote_integration_test.go
- [x] 7.2 `experience upgrade|rollback` con `--target`, incluido el retiro de imágenes en el target. Probar los escenarios de `experiencia` (también un target inexistente y un lote mixto, con el registro de SSH vacío), «Conexión antes que los permisos de la raíz» y un lote con un corte. Adaptar `experience-errores.txtar`.
- [x] Tests: internal/commands/experience_test.go
- [x] Tests: internal/cli/testdata/script/experience-errores.txtar
- [x] 7.3 `project import-mise` desde un workspace remoto: las lecturas del `mise.toml`, de los scripts y de las carpetas de las tareas por el puerto, en las dos lecturas de `--yes`, con el catálogo, `--clear`, el candado y el commit en el host. Probar los escenarios de `capas`, una carpeta que existe en el host y no en el target, un enlace en el checkout del target y un cambio entre las dos lecturas.
- [x] Tests: internal/commands/mise_import_test.go
- [x] Tests: internal/cli/testdata/script/mise-import.txtar
- [x] 7.4 Repetir 6.3 y anotar los resultados en el handoff.

## 8. Cierre

- [x] 8.1 Documentación: `docs/GLOSARIO.md` si cambia algún término, el estado del ADR-0023 a `Aceptado` y el del ADR-0008 a `Reemplazado en parte por ADR-0023`.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
