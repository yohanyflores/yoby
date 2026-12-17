# Diseño

Las reglas que duran (la carpeta del agente, la regla de montajes, la de escrituras, los contenedores con montajes anidados y el alcance) están en el [ADR-0022](../../../docs/adr/0022-carpetas-que-el-contenedor-puede-escribir.md). Aquí va solo lo táctico.

## Ruta del agente

- `target.Resolved.IdentityAgentDir` es el único lugar que arma la ruta (`internal/target/resolve.go`). Pasa a devolver `<raíz>/user/ssh-agents/<perfil>`. Se renombra a `SSHAgentDir` para que el nombre no sugiera que vive en `identities/`. Sus consumidores están listados en la tarea 1.1.
- `renderComposeJSON` (`internal/workspace/compose.go`) deriva hoy la carpeta del perfil con `filepath.Dir(in.AgentDir)`. Con la ruta nueva, eso daría `user/ssh-agents/`. `ComposeConfigInput` recibe la carpeta del perfil como un campo propio, y el nombre del perfil sale del workspace, no de una ruta.
- El montaje de `/run/yoby/agent` usa `readOnly(...)`. `SSH_AUTH_SOCK` no cambia.
- Las carpetas: `addUserDirs` (`internal/workspace/open.go`) y `PlanCreate` (`internal/workspace/create.go`) crean `user/identities/<perfil>/` y `user/ssh-agents/<perfil>/` con `700`. Hasta ahora, la primera aparecía como efecto de `MkdirAll` sobre la del agente.
- `agent.IdentitySSHAgentDir` y su motivo en `ReservedIDs` (`internal/agent/layout.go`, `builtin.go`): `agent` sigue reservado, porque en las máquinas que ya existían queda la carpeta vieja. Cambia el motivo: «es la carpeta vieja del agente SSH de cada perfil (user/identities/<perfil>/agent/)». El test de `internal/commands/catalog_test.go` que hoy deriva `agent` del nombre de `IdentityAgentDir` pasa a comprobar el literal `agent`.

## Detectar montajes anidados

Una sola función pura en `internal/workspace` recibe una lista de montajes (fuente, destino, con o sin escritura) y devuelve los que están anidados: una fuente igual a una fuente con escritura, o dentro de ella, salvo la misma entrada. Compara las rutas limpias por componentes, sin `EvalSymlinks`: seguir un enlace sería dejar que el contenedor decida el resultado. La usan dos lugares:

- **El test de la regla**, sobre los montajes del `compose.json` generado.
- **`open` y `lane open`**, sobre los montajes binds que informa `docker inspect` del contenedor existente (`ContainerInfo.Mounts`), en marcha o detenido. Si hay alguno, el comando falla con `workspace.unsafe_mounts` antes de aplicar ningún paso y antes de `compose up --no-recreate`, que arrancaría el detenido con sus montajes viejos y haría que Docker resolviera otra vez la fuente reemplazable. El mensaje sugiere `yoby open <ws> --recreate`. Con `--recreate`, `compose up --force-recreate` lo elimina y crea otro sin arrancarlo antes, y el control no aplica. Se rechaza también uno en marcha, aunque reutilizarlo no remonta nada: entre la observación y `compose up` el propio contenedor puede terminar, y entonces compose lo arrancaría. La comprobación va en esos dos llamadores, después de que `observeWorkspaceContainers` vuelva sin error y antes de `pickCurrentContainer`. No va dentro de esa función compartida, porque también la usan `attach` y la retirada por cambio de experiencia, que no arrancan el contenedor ni remontan nada.

## Test de la regla

Va en `internal/workspace/mount_rule_test.go` y comprueba el código real, sin una lista de carpetas escrita a mano:

1. Arma los planes de `PlanCreate`, `PlanOpen`, `PlanOpenPublish` y `PlanLaneOpen` con los fixtures que ya existen, para el **mismo** workspace y perfil que el compose que se compara. Usa al menos un fixture con `$` en la raíz (como `compose_dollar_root`), con y sin repos por clonar y con y sin agente vivo, para que aparezcan los pasos del agente. Recorre `Steps` y `AlwaysSteps`.
2. Del `compose.json` que escribe el plan de `open`, saca las fuentes de los montajes y cuáles no son de solo lectura, deshaciendo el escape `$$` → `$` de `composeLiteral`.
3. **Montajes:** aplica la función de «Detectar montajes anidados» y falla si devuelve algo.
4. **Rutas que escribe cada paso:** cada tipo de paso tiene una función del test que devuelve sus rutas en el target:
   - **por ruta:** `MkdirStep.Path`, `WriteFileStep.Path`, `WriteBytesStep.Path`, `RemoveStep.Path`, `SymlinkStep.Link`, `AgentStartStep.SocketPath`, `AgentStopStep.SocketPath` y `LinkPath`, `AgentVersionStep.Output`, y `Dir` de `git_init`, `git_clone`, `git_switch_branch` y `git_commit`;
   - **anclados o sin reemplazo:** `Root` de `anchored_*`, `prepare_clones` y `publish_repo`. `Rel` no se comprueba, porque se recorre sin seguir enlaces;
   - **sin rutas en el target:** el resto. Por ejemplo, `git_worktree_*` y `git_lane_integrate`, que pasan por el relevo.

   Una ruta **por ruta** falla si es igual a una fuente con escritura o está dentro de ella. La única excepción es `MkdirStep.Path` igual a la fuente, que es crear el punto de montaje. Un `Dir` de Git igual a la fuente falla, porque Git escribe dentro. Un `Root` falla si es igual a una fuente con escritura o está dentro de ella.
5. **Clasificación cerrada:** el test lee con `go/parser` las constantes `Kind… StepKind` de `internal/plan/plan.go` y exige que cada una esté en exactamente una de las tres listas, y que las listas no nombren tipos que no existen. Así, un tipo nuevo falla aunque ningún fixture lo emita.

Para comprobar que el test detecta lo que debe, la tarea incluye volver temporalmente a la ruta vieja y ver que falla por montajes y por escrituras.

## Test con Docker real

En `internal/cli/testdata/integration-open/open.txtar` (con `YOBY_INTEGRATION=1`):

- **Agente publicado:** antes de `open`, el script arranca un `ssh-agent` de prueba con una llave generada para el test, publicado en `user/ssh-agents/<perfil>/` como lo hace yoby (`agent-local.sock` y el enlace relativo `agent.sock`). Dentro del contenedor, `ssh-add -l` muestra la huella de esa llave, y `touch` y `ln -s` en `/run/yoby/agent` fallan. Al final se detiene el agente y se borran sus archivos.
- **Carpeta vieja:** `/persistent/identities/<perfil>/agent` no existe en un workspace nuevo.
- **Enlace plantado:** el script crea una carpeta testigo fuera de las que usa yoby, con un archivo y un enlace conocidos. Desde el contenedor crea `/persistent/identities/<perfil>/agent` como un enlace hacia ella. Tras `open --recreate`, la carpeta testigo no aparece entre los montajes del contenedor, y sus nombres, su contenido y su enlace siguen iguales.
- **Contenedor de la versión anterior:** el script crea con `docker compose` un contenedor con la configuración vieja (el agente en `user/identities/<perfil>/agent/` montado con escritura), lo detiene y planta el enlace. `yoby open` falla con `workspace.unsafe_mounts`, el contenedor sigue detenido y la carpeta testigo no cambia. Después, `open --recreate` funciona. El script guarda el ID viejo antes de recrear y comprueba, por ID y con `timeNano` de `docker events`, que entre su `die` y su `destroy` no hubo ningún `start`. Con `checkmounts`, comprueba que el contenedor nuevo, con otro ID, tiene los montajes nuevos. Así se comprueba también que `docker inspect` informa la fuente tal como se configuró.

## Migración

No hay datos que mover: la carpeta del agente solo tiene sockets que se recrean en cada uso. Los contenedores existentes tienen los montajes anidados de la versión anterior, así que `open` y `lane open` se niegan a usarlos hasta un `open --recreate`, una vez por workspace. La carpeta vieja no se toca: borrarla por ruta sería justo la escritura que este cambio evita.

## Fuera de este cambio

`docs/ROADMAP.md` reduce el hito de escrituras ancladas a este cambio y explica por qué quedó fuera lo demás. `docs/ARCHITECTURE.md` reemplaza la frase que dice que la preparación, el clonado y `.yoby/` «todavía escriben por ruta» por la regla del ADR-0022, y cambia la fila «Agentes SSH por perfil» de su tabla de componentes.
