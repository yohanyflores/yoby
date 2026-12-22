# Tasks

## 1. Agente con ventanas en el target local

- [x] 1.1 `internal/sys/sshagent`: arranque sin vencimiento que escribe `agent.pid` y, tras el último `ssh-add`, `agent.ready`; «vivo y listo» por el socket propio más `agent.ready`; detención por PID solo si `/proc/<pid>/cmdline` es `ssh-agent -a <socket propio>` (design.md, decisión 2). Verificar con un agente real: se detiene; un PID ajeno o reutilizado no se mata y solo se limpian los archivos; un agente sin `agent.ready` no cuenta como listo.
- [x] Tests: internal/sys/sshagent/sshagent_test.go
- [x] 1.2 Sesión retenida del agente fuera del plan del clonado, para `open` (persistente) y para `workspace create` y `lane open` (temporal, `-t 900`), local y remota (design.md, decisión 1). Los tres pasan `CloneEnv` al plan del clonado, con la configuración SSH apuntando al socket propio, y `addMissingClones` deja de agregar pasos del agente. Verificar:
  - una tabla de planes: vivo y listo, vivo sin `agent.ready` (se reemplaza), muerto, revertido y confirmado;
  - que las sesiones temporales siempre detienen lo que arrancaron y nunca tocan el selector;
  - que la configuración SSH del clonado nunca usa el selector público `user/ssh-agents/<p>/agent.sock`: en local apunta a `agent-local.sock` y en remoto al socket privado `fwd/<id>/agent.sock`;
  - un repositorio faltante en `create` y en `lane open` con una publicación remota viva en el selector: clonan con el agente propio y el selector no cambia;
  - con el selector ausente, `create` y `lane open` no lo crean;
  - que el plan de `create` consume `CloneEnv` sin pasos del agente (hoy `TestPlanCreatePureAndOrdered` exige la detención en `AlwaysSteps`);
  - que una sesión temporal nunca escribe `agent.ready`.
- [x] Tests: internal/identity/identity_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/commands/workspace_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] 1.3 `plan.AgentLinkStep` en el executor de `internal/sys/local`: borra los `agent-*.sock` muertos y reemplaza `agent.sock` de forma atómica según `Prefer` y `Exclude`, anclado y sin seguir enlaces (design.md, decisión 4). Verificar con sockets reales vivos y muertos, un enlace roto, un `agent.sock` que es un archivo o una carpeta, que una publicación viva ajena nunca se borra, y que nada fuera de la carpeta cambia.
- [x] Tests: internal/sys/local/executor_test.go
- [x] 1.4 Referencias y traspaso en `internal/commands/agent_refs.go`, porque un nombre terminado en `_windows.go` solo compila en Windows: `LOCK_SH` y, al salir, `LOCK_EX|LOCK_NB`; marca de traspaso con su archivo de confirmación; espera de 30 s sin otros candados tomados (design.md, decisión 3). Verificar:
  - dos ventanas, se cierra una;
  - dos que cierran juntas detienen el agente una sola vez;
  - un proceso muerto suelta su referencia;
  - el orden workspace → referencias → agente;
  - el traspaso confirmado;
  - el plazo vencido sin otras ventanas detiene el agente, retira la publicación local y avisa.
- [x] Tests: internal/commands/agent_refs_test.go
- [x] 1.5 `open` local:
  - toma la referencia después de la exclusión del workspace;
  - asegura el agente si hay llaves y lo publica;
  - limpia la carpeta;
  - revierte la sesión si falla;
  - traspasa la referencia a la ventana con `--agent-handoff`, o la conserva con `--here`;
  - avisa según «Abrir sin poder cargar las llaves».

  Verificar con dobles:
  - segunda apertura sin `ssh-add`;
  - `--recreate` con una ventana abierta que se cierra durante Compose, y el agente sigue;
  - un clon bueno seguido de un fallo de Compose: el repo queda y el agente nuevo no;
  - un agente sin `agent.ready` que se reemplaza pidiendo la passphrase, también un temporal huérfano de un `create` cortado después de cargar las llaves, y un solo `open` lo reemplaza por uno sin vencimiento;
  - un agente persistente listo que se sigue reutilizando;
  - un `agent.sock` que apunta a una publicación ajena viva: se arranca el agente propio y la ajena se conserva;
  - sin terminal y sin clonar, código 0 con aviso;
  - un proyecto solo HTTPS, sin aviso;
  - que kitty y ghostty pasan la marca a `attach` (`--agent-handoff`) con los argumentos exactos.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/terminal/terminal_test.go
- [x] 1.6 `attach` local y `open --here`: toman la referencia antes de conectarse, confirman el traspaso si traen la marca, publican `agent-local.sock`, avisan si no hay agente y, al terminar, la última ventana detiene el agente y reapunta excluyéndolo. Verificar también:
  - que un `attach` que falla con `workspace.not_running` suelta la referencia y, si era la última, detiene el agente;
  - que al volver de la única ventana `--here` el agente y su publicación quedan retirados;
  - con una ventana local y la publicación de una ventana remota en la misma carpeta, que se cierren en cualquier orden y `agent.sock` termine apuntando a la que sigue viva, o no exista.
- [x] Tests: internal/commands/attach_agent_test.go
- [x] 1.7 La regla de montajes sigue en verde con las escrituras nuevas en `user/ssh-agents/<p>/` y en `ssh/`.
- [x] Tests: internal/workspace/mount_rule_test.go

## 2. Agente en las ventanas de un target remoto

- [x] 2.1 `internal/sys/remote`: arranque del servidor del protocolo con el `-R` al socket de la publicación, las opciones del ADR-0035 y Pdeathsig; cierre acotado, con 5 s en total desde el inicio del cierre (design.md, decisión 5). Verificar los argumentos exactos y que un `ssh` que termina se informa como corte. Verificar también, con un transporte que no sale al recibir EOF ni SIGTERM, que el proceso termina antes de 5 s medidos desde que empieza el cierre.
- [x] Tests: internal/sys/remote/forward_test.go
- [x] 2.2 Sesión `AgentPublish` del servidor del target: espera el socket con plazo, publica con `AgentLinkStep` y el candado del agente, y en la limpieza de sesiones reapunta excluyendo el suyo y borra su socket. Verificar por los dos caminos del puerto: publicación, socket que no aparece, cierre limpio y entrada cortada.
- [x] Tests: internal/commands/target_server_test.go
- [x] Tests: internal/commands/target_port_test.go
- [x] 2.3 `open` remoto: la sesión del agente del host se confirma sin detenerlo si `open` termina bien (y lo detiene si falla), con el traspaso de la tarea 1.4; la limpieza de la carpeta va en el target después del clonado; una ruta de publicación de más de 107 bytes da un aviso. Verificar que el reenvío del clonado no cambia (spec «Reenvío del clonado»).
- [x] Tests: internal/commands/open_test.go
- [x] 2.4 `attach` remoto:
  - toma la referencia sobre el agente del host;
  - publica antes de `ssh -t`, con plazo y aviso;
  - mientras siga conectado, reconecta con espera creciente y tope, sin escribir en la terminal;
  - al terminar, cierra la publicación con el cierre acotado, suelta la referencia y, si es la última, detiene el agente del host.

  Verificar con un transporte de prueba:
  - corte y reconexión con sufijo nuevo;
  - agente del host muerto;
  - reenvío rechazado;
  - un canal abierto al cerrar: el cierre termina en menos de 5 s desde que empieza y la referencia se suelta igual;
  - ventanas en dos targets, donde cerrar la de uno retira solo esa publicación y el agente sigue.
- [x] Tests: internal/commands/attach_agent_test.go

## 3. Claves de los servidores Git

- [x] 3.1 Núcleo puro: patrones de las URLs SSH del proyecto (`user@host:ruta`, `ssh://user@host:2222/…`, HTTPS, rutas locales, duplicados); reescritura de líneas de `ssh-keygen -F` (varios nombres, comodín con `@cert-authority`, `@revoked`, entrada cifrada, comentario); y contenido de `yoby.conf` (design.md, decisión 6).
- [x] Tests: internal/workspace/knownhosts_test.go
- [x] 3.2 Observación en el target con `ssh-keygen -F` sobre `known_hosts` y `known_hosts2`, por el puerto local y el remoto. Verificar con archivos reales: entrada en claro, cifrada, con puerto, con varios nombres y comentario, ausente, y archivo inexistente.
- [x] Tests: internal/sys/local/known_hosts_test.go
- [x] Tests: internal/commands/target_port_test.go
- [x] 3.3 `ssh/` en la estructura de `create` y de `open`; `open` escribe sus dos archivos con pasos anclados en cada apertura; compose lo monta en solo lectura en `/etc/ssh/ssh_config.d`; aviso de hosts ausentes; `lane open` solo asegura la carpeta. Antes de empezar, comprobar que `/etc/ssh/ssh_config.d` de la imagen actual está vacío y anotarlo en el handoff; si no lo está, detenerse y avisar al usuario. Verificar:
  - los montajes exactos y las once carpetas;
  - que el contenido no cambia el hash;
  - el aviso de desactualizado sin el montaje;
  - un host ausente sin clonado (código 0 y aviso) y con clonado pendiente (código 1);
  - una lane que arranca el contenedor sin vaciar `ssh/`.
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lane_test.go

## 4. Integración y documentación

- [x] 4.1 Integración con Docker real en la máquina actual, con un agente y una llave de prueba:
  - después de `open`, `ssh-add -l` dentro del contenedor muestra la llave;
  - con dos ventanas, cerrar una no la quita y cerrar la última sí;
  - un `kill -9` de la ventana deja el agente, y el siguiente `open` lo reutiliza y limpia;
  - `open --recreate` con una ventana abierta conserva el agente;
  - `ssh -G github.com` dentro del contenedor usa `GlobalKnownHostsFile`, y `ssh/known_hosts` tiene solo los hosts del proyecto, sin otros nombres.
- [x] Tests: internal/cli/agent_integration_test.go
- [x] 4.2 Integración remota con el servidor de pruebas (`YOBY_SSH_TARGET`): la ventana publica el agente en `user/ssh-agents/<p>/`, `ssh-add -l` lo ve desde el contenedor, un corte provocado (matar el `ssh` del reenvío) se reconecta con otro socket, y al cerrar no queda su socket ni una conexión que pueda firmar.
- [x] Tests: internal/cli/remote_integration_test.go
- [x] 4.3 Documentación: en `docs/ARCHITECTURE.md`, el componente «Agentes SSH por perfil», los invariantes de clonado y del agente, el flujo de `open` y la tabla de ADRs; en los ADR 0006 y 0023, solo `Estado`, con el ADR-0035 en «Reemplazado en parte por». Verificar que `docs/ARCHITECTURE.md` sigue en su tope.

## 5. Verificación

- [x] 5.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, las integraciones de 4.1 y 4.2, y `mise exec -- openspec validate agente-ssh-en-el-workspace --strict`. Anotar los resultados en el handoff.
- [x] 5.2 Validación en vivo con el usuario, un paso a la vez. Requiere un proyecto con una URL `git@github.com:…` y un perfil de identidad con una llave real autorizada en GitHub (por ejemplo, `personal`).
  - **En local:**
    - instalar el binario y comprobar que es el nuevo;
    - `open --recreate` pide la passphrase una vez;
    - `git pull` y `git push` en la ventana;
    - segunda ventana sin passphrase;
    - cerrar una y hacer push en la otra;
    - cerrar todas y comprobar que el push falla;
    - reabrir.
  - **En remoto:** lo mismo. Además, un corte de red de un minuto en la laptop y, si la ventana sigue conectada, un push después, sin passphrase.

  Anotar en el handoff solo lo que el usuario confirmó.

## 6. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Archivar solo con la autorización del usuario, después de la revisión.
- El ADR-0035 pasa a `Aceptado` al archivar.
