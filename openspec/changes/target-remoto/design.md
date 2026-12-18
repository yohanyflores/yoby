# Diseño

## Contexto

Las reglas que duran están en el [ADR-0023](../../../docs/adr/0023-yoby-en-el-target-remoto.md): qué corre dónde, el binario y su verificación, la conexión, el protocolo, la aplicación retenida, los candados, el agente para clonar y el formato de la raíz. Aquí va solo cómo se construye.

Lo que hay hoy y que este cambio toca, en los comandos del alcance (`open.go`, `workspace.go`, `agent.go`, `experience.go`, `experience_apply.go`, `workspace_experience.go`, `mise_import.go`, `image.go` y `origin.go` de `internal/commands`). Para medirlo de nuevo, usar `bash -c` (zsh no separa la lista de archivos) y `grep -nE` con los nombres de abajo:

- **Accesos directos al disco del target:** `syscall.Flock`, `os.Lstat`, `os.Stat`, `filepath.EvalSymlinks`, `os.ReadFile`, `os.OpenFile`, `os.MkdirAll` y `os.Mkdir`, más `os.Getwd` y `local.RealPathNearest` en `origin.go`, y `os.TempDir` para el config SSH temporal.
- **Bordes de otras slices que leen el target:** `workspace.ObserveTarget`, `ObserveForOpen`, `ObserveImport`, `ObserveImportedDir`, `ObserveWorkspaceReposFormat`, `CheckWorkspacePaths`, `WorkspaceCheckout(...).ReadFile` y `.CheckDir`; `agent.ObserveAgent`, `ObserveNode`, `ReadNodeVersion` y `ReadVersionOutput`. `workspace.ObserveTree` aparece dos veces en `open`: una lee el perfil del catálogo (host) y otra `user/profile/` (target).
- **Dependencias inyectadas que tocan el target:** los `planApplier`, `docker*`, `agentIsAlive`, `ownerUID`/`ownerGID` y `workspaceLockBase`. Las del relevo de Git son de las lanes, que no entran.
- **Dos homes:** `os.UserHomeDir()` sirve hoy para las llaves y la expansión de `local.toml` (host), para la raíz (`target.Resolve`, que solo expande en la máquina actual) y para el `known_hosts` del config SSH (target).
- **Planes que mezclan host y target:** `PlanCreate` (`internal/workspace/create.go`) junta el agente, la estructura, los clones y el commit del catálogo en un solo plan. La rama clonada vuelve por `WithClonedBranchObserver` en el contexto. `PlanCreate` y `PlanOpen` (`create.go`, `compose.go`) rechazan un target que no es la máquina actual. `PlanProfileSync` (`mise.go`) crea la raíz.
- **Agente:** `identity.BuildAgentPlan` arranca el agente en `user/ssh-agents/<perfil>/` del target, escribe el config SSH y registra la detención en `AlwaysSteps`, que el ejecutor corre al terminar ese `Apply`. El PID del agente vive en el `runState` de ese `Apply` y se pierde al terminar. `agentIsAlive` se observa antes de tomar cualquier candado.
- **Ejecutor:** al terminar `Apply` se sueltan los descriptores de los pasos anclados, de los que depende el deshacer.
- **Candados:** el del workspace está en `/tmp/yoby-<uid>/` con el proyecto de Compose como clave (`acquireWorkspaceLock`, no bloqueante). Los del perfil, los agentes y el catálogo usan `acquireLockFile` (con espera), con el id del target como clave y `XDG_RUNTIME_DIR` o `TMPDIR`. El del catálogo usa `syscall.Flock` en `mise_import.go`.
- **Terminal:** la ventana ejecuta `yoby attach <ws>` en el host, y `attach` aplica un `AttachStep` (`docker exec -it`).
- **El relevo de Git** ya resolvió un protocolo de mensajes con tamaño (`internal/sys/gitrelay`).

## Objetivos y límites del diseño

- **Una sola costura:** la capa de comandos habla con el target por un puerto. La versión local envuelve lo que hay hoy, sin cambiar el comportamiento. La remota es un cliente del servidor del target.
- **No es un objetivo** cambiar los núcleos puros, salvo para separar lo del host de lo del target en los planes que hoy los mezclan.

## Criterio de amenaza

El atacante es el contenedor del workspace ([ADR-0021](../../../docs/adr/0021-git-del-workspace-en-un-contenedor-desechable.md), [ADR-0022](../../../docs/adr/0022-carpetas-que-el-contenedor-puede-escribir.md)). Un hallazgo solo se corrige como seguridad si le da al contenedor un poder que hoy no tiene: escribir lo que yoby ejecuta, alcanzar el agente reenviado, hacer que yoby escriba o lea fuera de su lugar, o hacer que Git del target procese un repo que el contenedor escribe. Lo que solo puede hacer otro proceso del mismo usuario queda fuera, y no se promete en las specs.

## Criterio de alcance

El de concurrencia es el del [ADR-0024](../../../docs/adr/0024-modelo-de-uso-y-concurrencia.md). Aplicado a este cambio: la laptop y el escritorio, o un host y el yoby local del servidor, pueden actuar a la vez sobre el mismo target y el mismo workspace, y por eso las exclusiones van en el target (decisión 8). Quedan fuera las dos altas simultáneas del mismo id hacia targets distintos, un `open` del workspace que se está creando justo cuando un corte libera la exclusión mientras el host hace el commit (combina dos fuentes), un `git commit` que falla después de guardar, la primera preparación de una raíz en carrera con otro comando, y los enlaces entre la raíz y la caché.

## Decisiones

### 1. El puerto del target

En `internal/commands`, un puerto agrupa todo lo que toca el target: aplicar un plan (también retenido, decisión 12), las observaciones de las slices, las consultas a Docker, los candados, el `docker exec` no interactivo, las sesiones (el reenvío del agente, decisión 6) y la identidad del target (sistema, arquitectura, UID, GID y home).

- **Versión local:** envuelve las funciones actuales, en el mismo proceso.
- **Versión remota:** un cliente de `internal/sys/remote`, que es solo transporte: mensajes con nombre y JSON, sin tipos de dominio ni ejecución de planes.
- **El servidor** está en `internal/commands`, porque necesita las slices, y `internal/sys/*` no puede importarlas. Llama a la versión local del puerto. El subcomando oculto lo registra `internal/cli`.
- Cada comando obtiene su puerto después de las comprobaciones que no necesitan el target, y lo cierra al terminar.
- **Clasificar y expandir:** `target.Resolve` sigue clasificando sin E/S (máquina actual, remoto, inalcanzable). La raíz de un remoto se expande después del sondeo, con el home del target.
- **Lo que se queda en el host:** el catálogo (incluido el `ObserveTree` del perfil del catálogo), las llaves y `local.toml`, la validación de la rama, la terminal, el ejecutable propio y `agentIsAlive` del agente del host.

**Alternativa descartada:** un puerto por slice. Habría muchas conexiones y una frontera más difusa.

### 2. Control mecánico del puerto

`internal/archtest` extiende la regla de accesos al target a los archivos de comandos del alcance. Fuera de los archivos de la versión local del puerto y de las funciones de host que nombra el test, no se permiten:

- `os` con rutas (incluidos `Getwd` y `TempDir`), `syscall` ni `filepath.EvalSymlinks`;
- los bordes de la lista de "Contexto" ni `local.RealPathNearest`;
- `local.Docker*`.

El candado del catálogo se mueve a un archivo de host propio, para que `mise_import.go` no importe `syscall`. Las excepciones que queden sin uso se quitan junto con 1.1, y el test las rechaza. `internal/sys/remote` entra en `archtest` como adaptador de transporte: no está en la lista de ejecutores de planes. Una mutación agregada a propósito tiene que hacer fallar el test.

### 3. Tipos que cruzan la conexión

Antes de escribir el protocolo se inventarían las **peticiones y las respuestas** de cada operación: tipos con campos sin exportar (por ejemplo, `ObserveForOpen` recibe un `catalog.Project`), errores dentro de estructuras y mapas (`ImportObservation`), datos del sistema que no son JSON (el `dev:ino` del montaje) y tamaños grandes (árboles, archivos del checkout). Se cuentan los DTO distintos. Las peticiones llevan lo mínimo que la operación necesita, no el tipo del catálogo. Las lecturas ancladas que hoy devuelven un manejador (el checkout) se exponen como operaciones completas: leer un archivo, comprobar una carpeta. Un test de ida y vuelta compara cada observación no vacía del puerto local con la que llega por un servidor en el proceso.

### 4. Errores

- **Clases:** los errores que la capa de comandos clasifica con `errors.Is` o `errors.As` viajan con su clase y se reconstruyen en el host: los centinelas de `local` que usa hoy, los de las slices y el nuevo del motor de Docker, que se mapea a `docker.unsupported_engine` en local y en remoto.
- **Transporte primero:** si la conexión se corta, cualquier error de la operación en curso se reemplaza por `target.ssh_failed`, con el alias y el diagnóstico. El 255 de SSH se distingue del código de salida del comando remoto.
- **Control:** un test recorre cada centinela que los comandos mapean y comprueba el mismo código de error con el puerto local y con el remoto, en texto y en JSON, también en lotes (experiencia, agentes).

### 5. Arranque de la conexión

Todas las conexiones usan `-a`, `--` antes del alias y, las del protocolo, `-T`. Los scripts fijos ejecutan la copia sin `exec` y convierten un código 255 de ella en 1: así un 255 solo puede venir de SSH y da `target.ssh_failed`.

1. **Sondeo:** `ssh -T -a -- <alias> sh -c '<script fijo>'` imprime una marca y después `uname -s`, `uname -m` y `$HOME`. No escribe nada. El cliente descarta lo previo a la marca, con un tope. El host comprueba la plataforma y los caracteres del home, y expande la raíz con ese home.
2. **Raíz y caché separadas:** si la raíz que usará yoby (expandida y limpia) es la caché `~/.cache/yoby/`, la contiene o está dentro de ella, comparando componentes, `target.root_conflict`, indicando las dos rutas. Se comprueba en el host antes de subir o ejecutar nada, así que tiene prioridad sobre `target.binary_mismatch`. Los enlaces simbólicos entre la raíz y la caché quedan fuera del alcance.
3. **Subida, si falta:** un script fijo de `sh`, con la ruta de la copia y el tamaño en decimal como argumentos posicionales, crea `~/.cache/yoby/bin/` con `umask 077`, copia la entrada a un temporal y comprueba que tiene el tamaño esperado. Si no, lo borra y falla con `target.ssh_failed`: una subida cortada no se publica y el siguiente comando la reintenta. Con el tamaño correcto, le da `0500`, comprueba que el destino no existe ni es un enlace, lo enlaza con `ln` y borra el temporal. Si otro proceso ganó la carrera, se usa la copia ganadora, que el saludo verifica. SSH ya garantiza la integridad de los bytes que entrega; el tamaño cubre el corte.
4. **Servidor:** `ssh -T -a -- <alias> sh -c '<script fijo>' sh '<copia>'`. El script comprueba que la copia es un archivo regular y no un enlace, y la ejecuta con el subcomando oculto. El servidor escribe la marca, el saludo con su huella y espera mensajes. En modo servidor ignora `SIGPIPE`, para que escribir en una salida cerrada dé un error en lugar de terminar el proceso (decisión 12, «Cierre único»).
5. **Copia que no sirve:** `target.binary_mismatch`, con la ruta, si la copia no es regular, si la huella del saludo no coincide, o si el proceso termina sin escribir la marca y SSH no informó un fallo de conexión (código distinto de 255).

Las conexiones cortas comparten una conexión maestra (`ControlMaster=auto`, `ControlPersist` corto, `ControlPath` en una ruta corta del host). El reenvío del agente y `attach` usan `ControlPath=none`.

**Lo que no cuenta como cambio en el target:** la caché del binario. Las promesas de "no modificar nada" de las specs se refieren a la raíz, al catálogo y a Docker; un comando que falla después de subir la copia la deja en la caché.

### 6. Agente para clonar

El agente se maneja como una **sesión**: un plan aplicado de forma retenida (decisión 12), cuyo cierre corre los `AlwaysSteps` y con ellos detiene el agente si lo arrancó. El `runState` retenido conserva el PID, que hoy se pierde al terminar `Apply`.

- **Máquina actual, sin cambios:** el agente sigue en `<raíz>/user/ssh-agents/<perfil>/`, se reutiliza el `agent.sock` publicado, y en `open` la raíz, el agente, el clonado y la detención van en el mismo plan y en el mismo orden que hoy: la detención sigue cerrando la preparación, antes de Compose y de `--here`. `workspace create` se parte en tres planes (decisión 12), también en la máquina actual. `BuildAgentPlan` no cambia para la máquina actual.
- **Target remoto:** el host aplica de forma retenida un plan que solo tiene el agente, en `$XDG_RUNTIME_DIR/yoby/agents/<perfil>/` o `/tmp/yoby-<uid>/agents/<perfil>/`, con la terminal del host para `ssh-add`. El largo que se valida es el de ese socket, no el de la raíz del target. Si `ssh-add` falla, el deshacer detiene el agente. El config SSH del target sale de una función aparte de `identity`, con el home y las rutas del target.
- **Candado del agente:** uno con espera, cuya clave es la carpeta del agente: en la máquina actual, la de la raíz; en remoto, la del host. Cubre desde observar si el agente vive hasta cerrar la sesión, y lo toman todos los comandos que usan el agente. La observación de `agentIsAlive`, que hoy va antes de cualquier candado, pasa bajo él.
- **Orden de las exclusiones:** primero la del workspace (no bloqueante, en el target), después el candado del agente. Así un segundo `open` del mismo workspace falla al instante con `workspace.busy` y no espera por el agente.
- **Observar bajo la exclusión:** `open` toma la exclusión del workspace antes de observar el workspace (hoy observa antes, `open.go`), vuelve a leer `workspaces/<ws>.toml` bajo ella (si ya no está, `workspace.not_found`), y todas sus decisiones (repos que faltan, llaves, agente) salen de observaciones hechas bajo ella. Así no actúa sobre lo que vio de una creación del mismo workspace que todavía estaba en curso. Las lanes no cambian: no llegan a un target remoto.
- **En el target, antes del reenvío:** el servidor crea `/tmp/yoby-<uid>/fwd/<id>/` (`0700`) y escribe ahí el config SSH (`IdentityFile none`, `IdentityAgent` del socket reenviado y el `known_hosts` del home del target) y las variables de Git.
- **Reenvío:** una sesión del puerto. El cliente abre `ssh -N -a -o ControlPath=none -o StreamLocalBindUnlink=yes -o ExitOnForwardFailure=yes -R <socket remoto>:<socket del agente> -- <alias>` y el servidor espera a que exista el socket, con un plazo. Si no aparece, `target.ssh_failed` con el diagnóstico.
- **Supervisión:** el cliente vigila las dos conexiones hasta el cierre intencional. Si cae el reenvío, cancela la operación en curso y la informa como `target.ssh_failed`, no como un error de Git. Si cae el protocolo, cierra el reenvío y espera a que termine. El servidor, al recibir EOF, borra `fwd/<id>/`.
- **Orden en remoto:** exclusión del workspace, candado y sesión del agente, reenvío, plan del target con el clonado, cierre del reenvío y limpieza de `fwd/<id>/`, cierre de la sesión del agente.
- **Montaje:** `user/ssh-agents/<perfil>/` se crea vacía si falta, porque es un punto de montaje, y no se toca si existe.

### 7. `attach` remoto

El host ejecuta `ssh -t -a -o ControlPath=none -- <alias> sh -c '<script fijo>' sh '<copia>' <paso>`. El paso es el `AttachStep` en JSON codificado en base64url. El binario del target lo aplica con el mismo código de `docker exec -it`. El código de salida vuelve por `ssh`: 255 es `target.ssh_failed` (decisión 5) y cualquier otro distinto de 0 es el de hoy. La ventana de `open` sigue ejecutando `yoby attach <ws>` en el host. Con `--here`, el candado del workspace se suelta antes de conectar, como hoy.

### 8. Candados

Todo candado del target va bajo `/tmp/yoby-<uid>/locks/`, comprobada con `ensureOwnedPrivateDir`, sin `XDG_RUNTIME_DIR` ni `TMPDIR`. Las claves:

- **workspace:** el proyecto de Compose, no bloqueante, como hoy (vale para dos raíces, lanes y experiencia);
- **perfil sincronizado y agentes instalados:** un hash de la raíz que usa yoby (expandida y limpia), con espera;
- **agente de una identidad:** la carpeta del agente (decisión 6).

Al correr en el servidor, el proceso del target los toma y los suelta al terminar. Las esperas reciben contexto: si se corta la conexión, el servidor las cancela y termina. El candado del catálogo y el del agente de un target remoto se quedan en el host.

En 2.3 la espera cancelable se prueba con un candado simulado; el `flock` real, en 3.3.

### 9. Formato de la raíz

`<raíz>/yoby.toml` con `format = 1`.

- **Lectura:** todo comando que lee o escribe la raíz la lee antes, también los que hoy no miran los permisos (`agent list`, `attach` y la importación de mise). Un archivo ilegible o inválido da `target.format_invalid`; un formato mayor, `target.format_unsupported`.
- **Escritura:** la hacen los planes que crean o preparan la raíz (incluido `PlanProfileSync`), sin reemplazar un archivo existente. Si otro proceso lo escribió primero, se relee.

### 10. Motor de Docker

Al comprobar Docker se lee `docker info` para detectar el modo rootless (opciones de seguridad) y Podman (nombre del motor). El formato exacto se verifica al implementar contra la documentación de Docker y de Podman, y el test usa la salida documentada.

### 11. `--target` en agentes y experiencia

Un flag común resuelve el target como `workspace create --target`: uno que no existe da `target.not_found`, antes de conectarse. La selección de workspaces de `experience` filtra por ese target, y todos los nombrados se validan antes de conectarse: uno de otro target da `workspace.other_target` y no hay conexión, aunque los demás sean del target elegido.

### 12. Aplicación retenida y `workspace create` en fases

**Retención en el ejecutor.** El ejecutor local gana una aplicación que devuelve un estado abierto en lugar de cerrarlo: conserva el `runState` completo (los descriptores de los pasos anclados, las identidades de lo que creó, los PID de los agentes y el deshacer). El estado se cierra una sola vez, con **el mismo código de cierre que `Apply`**, que se extrae para compartirlo:

- **Confirmar:** corre los `AlwaysSteps` sin cancelación y suelta los descriptores al final.
- **Revertir:** como `Apply` cuando falla un paso: primero los `AlwaysSteps` sin cancelación (liberan sockets y archivos dentro de carpetas a deshacer, y `AgentStop` encuentra el PID), después el deshacer en orden inverso, con los mismos retiros por identidad (lo que el contenedor reemplazó se conserva; editar dentro de una carpeta no cambia su identidad), y por último soltar los descriptores. Se conservan todos los fallos.

El clonado sigue siendo privado y la publicación, con `RENAME_NOREPLACE`.

**Cierre único en el servidor.** EOF en la entrada, un error al escribir en la salida (con `SIGPIPE` ignorado), `SIGHUP`, `SIGTERM` y la cancelación llevan al mismo cierre: revertir lo retenido si no se confirmó, cerrar las sesiones, borrar `fwd/<id>/` y soltar los candados. La confirmación es una operación del protocolo que termina cuando el host recibe el acuse. Si el servidor ya confirmó, el cierre no revierte, aunque el acuse no llegue.

**Raíz compartida.** Lo que comparten los workspaces de una raíz (la raíz, `yoby.toml` y lo que falte de `user/`) se prepara en un plan aparte, aplicado y cerrado antes del plan retenido. Si falla ese plan, se deshace como cualquier otro. Una vez cerrado, no se revierte si después falla la creación: son carpetas vacías y la declaración del formato, y otros workspaces pueden estar usándolas. Así nadie adopta algo que después se borra, sin candados nuevos.

**Sin montaje durante la retención.** `workspace create` toma la exclusión del workspace (proyecto de Compose) antes de reservar la estructura y la suelta después de confirmar o revertir. `open` la toma antes de observar (decisión 6).

**Fases:**

1. Exclusión del workspace; preparación de la raíz compartida; candado y sesión del agente; reenvío (decisión 6).
2. Plan del target, retenido: estructura del workspace reservada en exclusiva, clonado privado y publicación. Devuelve las ramas clonadas, que hoy van por `WithClonedBranchObserver`.
3. Plan del host: escribir `workspaces/<id>.toml` de forma atómica (`WriteFileStep{Atomic: true}`: un fallo a mitad de escritura no deja un archivo truncado que rompa el catálogo) y el commit.
4. Confirmar en el target.

**El commit decide el resultado.** El servidor no puede saber si el host hizo el commit, así que decide el host, con lo que devuelve el paso del commit, como hoy:

- **El commit falló, o la conexión se cortó antes:** el comando falla, el host deshace su parte como hoy y el target revierte, por pedido del host o por su cierre. Es un fallo de la creación.
- **El commit terminó bien:** el workspace existe, aunque el corte haya llegado mientras Git trabajaba. Si después no se puede confirmar, o el acuse no llega, el comando falla con `target.ssh_failed`, dice que el workspace quedó registrado y sugiere `yoby open <ws>`, que completa la estructura y los clones. El commit no se deshace.
- Un `git commit` que devuelve error después de guardar el commit queda fuera del alcance: se trata como un commit fallido, igual que hoy.

**Reversión que falla.** Con el canal vivo, el servidor informa la causa y la ruta, y el host las incluye en el error, como hoy con `RollbackError`, junto con la acción de recuperación: apartar esa carpeta (renombrarla) y repetir `yoby workspace create`. Sin canal, el servidor no sabe si el host hizo el commit, así que agrega a `~/.cache/yoby/log/server.log` del target (`0600`) la causa, la ruta y las dos salidas: si `workspace create` informó que el workspace quedó registrado, `yoby open <ws>`; si no, apartar la carpeta sin sobrescribir nada y repetir la orden original. El mensaje de `target.ssh_failed` de `workspace create` dice que la limpieza del target no se pudo confirmar, nombra ese registro e indica cuál de los dos casos fue, porque el host sí lo sabe.

En la máquina actual se usan las mismas fases, en el mismo proceso. `PlanCreate` se parte en tres planes: la raíz compartida, el del target (retenido) y el del host. El control de montajes del ADR-0022 recorre los tres.

### 13. Origen local en un target remoto

`resolveCloneOrigins` pasa al puerto: en un target remoto, la ruta local o `file://` se resuelve en el target con `RealPathNearest`, y la comparación con `<raíz>/workspaces/` también. Un origen relativo se rechaza solo si hay que clonar ese repositorio, porque en el target no hay una carpeta actual que tenga sentido: en `workspace create`, antes de conectarse; en `open`, después de observar qué repositorios faltan. Un workspace con un origen relativo cuyos repositorios ya existen se sigue abriendo.

### 14. Orden de implementación

1. El puerto con la versión local y el control de `archtest`, juntos, con todos los tests en verde sin cambios de comportamiento.
2. El inventario de tipos (decisión 3), el protocolo, el servidor y el cliente, probados en el proceso.
3. El arranque por SSH, el `ssh` falso, los candados nuevos y el formato de la raíz.
4. La aplicación retenida en el ejecutor, la sesión del agente y el reenvío.
5. `workspace create`, y con él la primera prueba del arranque de punta a punta.
6. `open` y `attach` juntos.
7. Motor de Docker, lanes sin conexión, verificación del núcleo y la prueba con un servidor real.
8. **Parada:** se anota en el handoff que la suite está en verde y se espera al usuario, que decide si agentes, experiencia e importación de mise siguen en este cambio o pasan a otro.
9. Agentes, experiencia e importación de mise.
10. Documentación y verificación final.

## Pruebas

- **Remoto en el proceso:** los tests de `internal/commands` pueden correr con un puerto remoto cuyo servidor corre en el mismo proceso sobre un par de tuberías. Así cada escenario remoto se prueba sin SSH.
- **`ssh` falso:** es un modo del binario de prueba de `e2e_test.go`, como el Docker falso. Registra sus argumentos. Ejecuta el comando remoto con `sh -c` y un home de target propio. Implementa `-R` hacia un socket Unix con un proxy observable (se puede ver vivo y cerrarlo) y puede simular un rechazo del reenvío. El `PATH` aislado quita el `ssh` real antes de instalar el falso, suma `uname` y `ln`, y la guarda falla si el `ssh` real queda alcanzable.
- **Lanes:** los seis comandos de lanes se prueban contra un target remoto con el `ssh` falso, que no tiene que registrar ninguna invocación.
- **Candados:** en `open_test.go` y `agent_test.go`, con y sin `XDG_RUNTIME_DIR` y `TMPDIR`, con barreras para fijar el orden.
- **Cortes:** el `ssh` falso y el servidor en el proceso permiten cortar cada conexión por separado (protocolo, reenvío, PTY) y en un punto elegido (antes, durante y después del commit, y al perder el acuse de confirmación).
- **SSH real:** con `YOBY_SSH_TARGET=<alias>`, una suite optativa crea, abre, se conecta con una PTY real, clona con el agente reenviado e instala un agente en un servidor real. Si no hay servidor, la corre el usuario.

## Riesgos y costos

- **Demasiados DTO** → si el inventario (decisión 3) pasa de quince DTO distintos, se anota en el handoff y decide el planificador antes de escribir el protocolo.
- **Salida de la shell de login** → marca y descarte con tope, en el sondeo y en el servidor.
- **La shell de login del target es fish u otra** → la línea remota solo lleva un script fijo, la ruta de la copia entre comillas simples sin `'` ni `\`, el tamaño en decimal y base64url, que son literales en sh, bash, zsh y fish. Se prueba el comando remoto concatenado, tal como lo recibe la shell de login, no solo el vector de argumentos.
- **`ControlMaster` o `ForwardAgent` en el `~/.ssh/config` del usuario** → yoby pasa sus propias opciones `-o` y `-a`, que tienen prioridad.
- **Un yoby anterior en la misma máquina** sigue tomando los candados del perfil y de los agentes en otra ruta → durante la transición no se excluyen. Se anota en las notas de la versión.
- **Binarios viejos en `~/.cache/yoby/bin/`** → nadie los borra. Queda como trabajo futuro.
- **Confirmación perdida** → el host y el target no pueden acordar el final en todos los casos. Decide el commit del host (decisión 12), y `open` completa lo que falte en el target.
- **Revisión sin fin** → el criterio de alcance fija qué carreras se cubren; un hallazgo fuera de él se rechaza en vez de agregar un mecanismo.

## Migración

- Una raíz sin `yoby.toml` es de formato 1, y se escribe en la siguiente preparación.
- Volver a una versión anterior del host deja en el target copias de binario que no molestan.
