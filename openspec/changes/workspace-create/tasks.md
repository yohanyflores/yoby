# Tasks

## 1. Decisiones y estructura

- [x] 1.1 Escribir `docs/adr/0010-un-target-es-una-maquina.md` y `docs/adr/0011-configuracion-ssh-generada-por-perfil.md` con la plantilla `docs/adr/0000-plantilla.md`, a partir de las decisiones de `design.md`, y sumarlos a la tabla de ADRs de `docs/ARCHITECTURE.md` §6 y a la lista de `AGENTS.md` §1; verificar que los enlaces de `design.md` apuntan a archivos existentes.
- [x] 1.2 Crear los paquetes nuevos de la tabla de `design.md` (`internal/target`, `internal/identity`, `internal/workspace`, `internal/sys/sshagent`) con su `doc.go`, y completar la tabla del test de fronteras según `design.md` (incluidos `internal/commands` → `internal/target`, `internal/identity` e `internal/workspace`, e `internal/sys/local` → `internal/sys/sshagent`); verificar que `go test ./internal/archtest/` pasa y que falla si `internal/workspace` importa temporalmente `os/exec`.
- [x] Tests: internal/archtest/archtest_test.go

## 2. local.toml con esquema

- [x] 2.1 Leer `local.toml` con un esquema estricto (`this_target` e `[identities.<id>]` con `keys`, rutas absolutas o con `~/`), que rechaza los campos desconocidos indicando el archivo y el campo; con todos sus errores como código 1 (`config.local_invalid`); verificar los escenarios "Campo desconocido en local.toml", "Llaves de una identidad" y "Error de local.toml con el catálogo válido", y que los escenarios de `local.toml` de H1 siguen pasando después de cambiar en sus tests el contenido de ejemplo `terminal = "kitty"` (`internal/config/config_test.go` e `internal/commands/catalog_test.go`).
- [x] 2.2 Implementar la edición de `local.toml` como texto (insertar `this_target` al principio y agregar `[identities.<id>]` al final), volviendo a parsear el resultado antes de escribirlo de forma atómica; verificar con archivos de referencia que conserva los comentarios y el orden (escenario "local.toml con comentarios"), incluido un archivo sin salto de línea final.
- [x] Tests: internal/config/config_test.go
- [x] Tests: internal/config/edit_test.go

## 3. Esquemas del catálogo

- [x] 3.1 Agregar `ssh` y `root` a los targets, con la raíz por defecto y el rechazo de una raíz relativa; verificar los escenarios de "Esquema de los targets".
- [x] 3.2 Agregar `[[repositories]]` a los proyectos: nombre derivado de la URL (con barra final y sintaxis SCP sin organización), repositorio principal, nombres válidos y únicos, y URLs vacías o que empiezan con `-` rechazadas; verificar los escenarios de "Repositorios de un proyecto", "Nombres de repositorio válidos y únicos" y "URLs de repositorio utilizables".
- [x] 3.3 Rechazar las URLs de repositorio con secretos sin mostrarlos, incluida la contraseña en una URL SCP (la redacción de H1 en `internal/sys/git` solo cubre URLs con `://`), y validar las referencias de `local.toml` al catálogo en una función aparte de `catalog.Load`, invirtiendo el orden de H1 (catálogo primero, `local.toml` después) según `design.md`; verificar los escenarios de "URLs de repositorio sin secretos" y "Máquina actual inexistente", y que un catálogo roto con un `local.toml` también roto da código 3.
- [x] Tests: internal/catalog/validate_test.go
- [x] Tests: internal/cli/testdata/script/validate-repositorios.txtar

## 4. Comandos que crean entidades

- [x] 4.1 Implementar las comprobaciones comunes "Catálogo válido antes de modificarlo" (código 3 si el catálogo ya es inválido, código 1 si la entidad nueva lo dejaría inválido) e "Identidad de git comprobada antes de modificar", y usarlas en los tres comandos de este grupo y en `workspace create` (tarea 8.2); verificar sus escenarios.
- [x] 4.2 Implementar `yoby target add <id> [--ssh] [--root] [--this-machine]`, con el catálogo y `local.toml` cambiando juntos; verificar los escenarios de "Registrar un target", "Declarar la máquina actual" y "Falla el commit del catálogo".
- [x] 4.3 Implementar `yoby identity add <id> [--key …]`, guardando las rutas tal como se indicaron y expandiendo `~` solo para comprobarlas; verificar los escenarios de "Registrar una identidad", incluido "Ruta relativa".
- [x] 4.4 Implementar `yoby project create <id> [--identity …] [--repo …]`; verificar el escenario "Proyecto con dos repositorios" y que cada commit incluye solo el archivo creado.
- [x] Tests: internal/commands/entities_test.go
- [x] Tests: internal/cli/testdata/script/target-add.txtar
- [x] Tests: internal/cli/testdata/script/identity-add.txtar
- [x] Tests: internal/cli/testdata/script/project-create.txtar

## 5. Resolución de targets

- [x] 5.1 Implementar en `internal/target` (núcleo puro) la resolución de un target como máquina actual, remoto o inalcanzable, y el cálculo de su raíz con `~` expandido al home del usuario en la máquina actual; verificar con tests unitarios todos los escenarios de `specs/targets/spec.md`.
- [x] Tests: internal/target/resolve_test.go

## 6. Plan con deshacer y ejecución sin terminal

- [x] 6.1 Sumar a `internal/plan` los pasos de este cambio (carpeta con permisos, enlace simbólico, iniciar y detener el agente, cargar llaves, clonar con entorno, cambiar de rama), cada uno con lo necesario para deshacerlo, y la marca de los pasos que corren siempre. Ningún paso lleva datos que solo existen al ejecutar, como el PID del agente: el de detener referencia el socket; verificar que se serializan y se leen de vuelta sin pérdida.
- [x] 6.2 Extender el ejecutor de `internal/sys/local` para que guarde en memoria el PID del agente que inicia, corra los pasos marcados como siempre **antes** de deshacer, deshaga en orden inverso solo lo que creó en esa ejecución, corra siempre los pasos marcados e informe la causa original y la ruta si el deshacer falla; verificar con un plan de prueba que falla a mitad, incluida una carpeta que ya existía y no se borra.
- [x] 6.3 Detectar si hay terminal y, sin ella, lanzar `ssh-add` y `git` en una sesión nueva (`Setsid`), siempre con `SSH_ASKPASS_REQUIRE=never`; verificar con un test que un proceso lanzado sin terminal no tiene terminal de control.
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/local/executor_test.go

## 7. Agente y credenciales del perfil

- [x] 7.1 Implementar `internal/sys/sshagent`: comprobar si un agente responde (`ssh-add -l`), iniciarlo con `-a` y `-t 900` leyendo su PID, cargar llaves y detenerlo; verificar con un `ssh-agent` real y llaves generadas con `ssh-keygen` en el test, sin dejar procesos vivos.
- [x] 7.2 Implementar en `internal/identity` el plan del agente del perfil (reutilizar un agente vivo, según lo que observa `internal/commands` a través de `internal/sys/local`; borrar un socket viejo; enlace `agent.sock` relativo) y el contenido del config SSH generado, con `UserKnownHostsFile` absoluto y las rutas entre comillas; verificar los escenarios "Agente con las llaves del perfil", "Agente ya iniciado" y "Comando que termina con error".
- [x] 7.3 Implementar las comprobaciones previas del perfil (llaves declaradas y existentes, largo de la ruta de `agent-local.sock`); verificar los escenarios "Perfil sin llaves en esta máquina" y "Raíz demasiado larga", y el de "Llave con passphrase sin terminal" con una llave con passphrase.
- [x] Tests: internal/sys/sshagent/sshagent_test.go
- [x] Tests: internal/identity/identity_test.go

## 8. `yoby workspace create`

- [x] 8.1 Implementar en `internal/workspace` el borde que observa la raíz (si existe y sus permisos) y la carpeta del workspace, y el núcleo que arma el plan en las tres fases de `design.md`; verificar con tests unitarios que el plan no toca el disco y que el commit es el último paso.
- [x] 8.2 Implementar el comando en `internal/commands` y `internal/cli`, con el target y la identidad por defecto y el resultado en texto y en JSON; verificar los escenarios de "Crear un workspace", "Target por defecto", "Identidad por defecto" (incluido "Proyecto sin identidades"), "Workspace sin identidad de git", "No sobrescribir un workspace", "Estructura del workspace", "Clonado de los repositorios" y "Resultado de la creación", con repositorios bare locales (`file://`).
- [x] 8.3 Implementar la rama inicial del repositorio principal sin llamadas extra a la red; verificar los escenarios "Rama por defecto", "Rama que ya existe en el remoto" y "Rama nueva".
- [x] 8.4 Verificar los escenarios de "Sin workspaces a medio crear" (falla el segundo clonado) y los de "Targets remotos no soportados todavía" y "Target inalcanzable" a través de `workspace create`.
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/commands/workspace_test.go
- [x] Tests: internal/cli/testdata/script/workspace-create.txtar
- [x] Tests: internal/cli/testdata/script/workspace-create-rama.txtar
- [x] Tests: internal/cli/testdata/script/workspace-create-falla.txtar
- [x] Tests: internal/cli/testdata/script/workspace-create-target.txtar
- [x] Tests: internal/cli/signal_test.go
- [x] Tests: cmd/yoby/main_test.go

## 9. Aislamiento contra un servidor SSH real

- [x] 9.1 Montar el test de integración: un `sshd` sin privilegios en `127.0.0.1`, en un puerto libre, con host key y `known_hosts` en el `HOME` del test, que solo corre con `YOBY_INTEGRATION=1` y se salta con un mensaje si no hay `sshd`; verificar los escenarios "Llave personal autorizada y llave del perfil no", "Llave del perfil autorizada" y "Host desconocido sin terminal" con `YOBY_INTEGRATION=1 go test ./internal/cli/ -run Integration`.
- [x] Tests: internal/cli/integration_test.go
- [x] Tests: internal/cli/testdata/integration/aislamiento.txtar

## 10. Cierre

- [x] 10.1 Correr `gofmt -l .`, `go vet ./...`, `go test -count=1 ./...` y `YOBY_INTEGRATION=1 go test -count=1 ./internal/cli/ -run Integration`, y dejar el resultado en `handoff.md`.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] 10.2 Reflejar el ADR-0010 en `docs/GLOSARIO.md` (un target es una máquina; `this_target`); verificar que la entrada **Target** coincide con el ADR.
- [x] 10.3 Pasar el ADR-0010 y el ADR-0011 de *Propuesto* a *Aceptado* y quitar "(propuesto)" de la tabla de `docs/ARCHITECTURE.md` §6; verificar con `grep -n Propuesto docs/adr/0010* docs/adr/0011*`, que no debe devolver nada.
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- En `docs/ROADMAP.md`, dividir H2 en H2a (este cambio, archivado) y H2b (`open`: runtime fijado, imagen de experiencia local y `yoby open`), como parte del chequeo de Roadmap.
- Archivar el cambio con `/openspec-archive-change` una vez revisado.
