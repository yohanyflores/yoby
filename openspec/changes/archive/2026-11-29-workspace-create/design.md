# Design

## Context

H1 dejó el catálogo, `local.toml` (leído como un mapa sin esquema), el plan como datos, el ejecutor local y el test de fronteras ([ADR-0009](../../../docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)). Los requisitos están en `specs/`. Este cambio es el primero con efectos fuera del catálogo: carpetas en el target, un `ssh-agent` y clonados. Dos decisiones de este cambio siguen vigentes después de archivarlo y están en ADRs nuevos, en estado *Propuesto* hasta archivar:

- **[ADR-0010](../../../docs/adr/0010-un-target-es-una-maquina.md), "Un target es una máquina":** los targets nombran máquinas, y `local.toml` declara cuál es la actual (spec `targets`).
- **[ADR-0011](../../../docs/adr/0011-configuracion-ssh-generada-por-perfil.md), "Configuración SSH generada para actuar en nombre de un perfil":** git y ssh corren con `ssh -F <config generado>`, que ignora la configuración SSH del usuario (spec `identidades`).

## Goals / Non-Goals

**Goals:**
- Que todo lo que puede fallar se compruebe antes de tocar el disco, y que lo que falle después se deshaga sin tocar lo que ya existía.
- Probar el aislamiento de credenciales contra un servidor SSH real, no solo la configuración resuelta.

**Non-Goals:**
- El ejecutor SSH y la resolución de rutas en un target remoto (H4).
- Mantener vivo el agente entre comandos (H2b y H5).

## Decisions

### Paquetes

| Paquete | Tipo (ADR-0009) | Responsabilidad |
| :--- | :--- | :--- |
| `internal/target` | Slice | Núcleo: resolver un target como máquina actual, remoto o inalcanzable, y calcular sus rutas |
| `internal/identity` | Slice | Núcleo: plan del agente del perfil y contenido del config SSH generado |
| `internal/workspace` | Slice | Núcleo: plan de `workspace create`. Borde: observar si existen la raíz, sus permisos y la carpeta del workspace |
| `internal/sys/sshagent` | Adaptador | `ssh-agent` y `ssh-add` por `os/exec` |
| `internal/sys/local` | Adaptador | Ejecutor: suma los pasos nuevos (carpeta con permisos, enlace simbólico, agente, clonado con entorno, cambio de rama) |

Las reglas del test de fronteras no cambian, pero su tabla es una lista blanca estricta y hay que completarla:

| Paquete | Puede importar (además de lo de H1) |
| :--- | :--- |
| `internal/commands` | `internal/target`, `internal/identity`, `internal/workspace` |
| `internal/target`, `internal/identity` | `internal/catalog`, `internal/config`, `internal/plan` |
| `internal/workspace` | lo anterior, más `internal/target` e `internal/identity` |
| `internal/sys/local` | `internal/sys/sshagent` |
| `internal/sys/sshagent` | — |

**Quién observa el agente.** `internal/identity` es solo núcleo. Saber si un agente responde en `agent.sock` requiere ejecutar `ssh-add -l`, así que lo observa `internal/commands` a través de `internal/sys/local`, que lo reexporta desde `internal/sys/sshagent`, igual que `CheckGitIdentity` en H1. El núcleo recibe ese dato ya observado. El borde de `internal/workspace` solo usa `os.Stat` sobre la raíz y la carpeta del workspace.

### `workspace create` en tres fases

1. **Comprobar, sin tocar el disco:** catálogo y `local.toml` válidos, **identidad de git** (si faltara, el commit final fallaría después de clonar todo), target resuelto como máquina actual, identidad resuelta, llaves existentes, largo de la ruta de `agent-local.sock`, permisos de la raíz si existe (con `os.Stat`, que sigue un enlace simbólico; `os.Lstat` daría `0777`), y que el workspace no exista ni en el catálogo ni en el target.
2. **Plan con deshacer:** cada paso registra si creó algo nuevo. Ante un fallo, el ejecutor deshace en orden inverso solo lo que creó en esa ejecución. Es el mismo patrón que la limpieza de `yoby init` en H1.
3. **Pasos que siempre corren**, haya éxito o fallo: detener el agente si lo inició yoby (lo que borra su socket y su enlace) y borrar el config SSH temporal. **Ante un fallo, corren antes de deshacer:** si no, borrar una carpeta `agent/` recién creada fallaría con `ENOTEMPTY`, porque el socket del agente sigue adentro.

El commit del catálogo es el último paso. Si algo falla antes, no queda nada que revertir en git.

**El plan es solo datos.** Se arma antes de ejecutar nada, así que no puede llevar el PID del agente. El paso de detener el agente referencia la ruta del socket, y el ejecutor guarda en memoria, durante esa misma ejecución, el PID del agente que él inició.

**`target add --this-machine` e `identity add --key`** usan el mismo patrón: comprueban la identidad de git, crean el archivo de la entidad, escriben `local.toml` guardando una copia del original y hacen el commit al final. Para deshacer:
- Si falla la escritura de `local.toml`, se borra el archivo de la entidad.
- Si falla el commit, se borra el archivo de la entidad y se restaura `local.toml`: desde la copia si existía, o **borrándolo** si el comando lo creó (escenario "Primera máquina").

### Rama inicial sin llamadas extra a la red

`git clone` ya trae todas las ramas remotas y crea la rama local por defecto. Después del clonado, en este orden:
1. Si ya existe `refs/heads/<rama>` (es la rama por defecto), no hace nada más. `git switch -c` fallaría con "a branch named 'main' already exists", comprobado con git 2.56.
2. Si existe `refs/remotes/origin/<rama>`, `git switch -c <rama> --track origin/<rama>`.
3. Si no, `git switch -c <rama>`, desde la rama por defecto. **Alternativa descartada:** `git ls-remote` antes de clonar, que suma una conexión autenticada más.

### Agente temporal del perfil

- **Vivo o no:** `ssh-add -l` contra `agent.sock`. Las salidas 0 o 1 significan que el agente responde; la 2, que no. Si no responde y quedó un socket viejo, se borra antes de iniciar uno nuevo, porque `ssh-agent -a` falla si el socket existe.
- **Inicio:** `ssh-agent -a <agent>/agent-local.sock -t 900`. `internal/sys/sshagent` lee el PID de su salida al iniciarlo, y el ejecutor lo guarda en memoria. `-t` hace que las llaves caduquen aunque yoby muera a mitad del comando, por ejemplo con un `kill -9`, y el agente quede huérfano.
- **Detención:** `ssh-agent -k` con `SSH_AGENT_PID`, y después se borran el socket y el enlace.

### Terminal y passphrases

Yoby considera que hay terminal si su entrada estándar es una terminal real (`ioctl(TCGETS)` en `os.Stdin`; no basta `os.ModeCharDevice`, porque `/dev/null` también es un dispositivo de caracteres). Sin terminal, el ejecutor lanza `ssh-add` y `git` en una sesión nueva (`Setsid`), sin terminal de control. Así nunca pueden pedir nada por `/dev/tty`, ni siquiera dentro de `go test` lanzado desde una terminal. Siempre se define `SSH_ASKPASS_REQUIRE=never`, para que no se abra un diálogo gráfico.

### Config SSH generado

Un archivo temporal, en una carpeta propia con permisos `700`, con `Host *` y, con las rutas entre comillas:
- `IdentityFile none`
- `IdentityAgent "<socket del perfil>"`
- `UserKnownHostsFile "<home>/.ssh/known_hosts" "<home>/.ssh/known_hosts2"`, con `<home>` de `os.UserHomeDir()`. OpenSSH resuelve el valor por defecto, y también un `~` dentro del config, con el home de `/etc/passwd`, no con `$HOME` (comprobado con OpenSSH 10.6). Escribirlo explícito no cambia nada en uso normal y permite que el test de la tarea 9.1 use su propio `known_hosts`.

Git recibe `GIT_SSH_COMMAND="ssh -F '<ruta>'"`, con la ruta entre comillas porque git la pasa por la shell, y `SSH_AUTH_SOCK` apuntando al mismo socket. La razón y lo que se pierde están en el ADR-0011.

### Escritura de `local.toml`

Se edita como texto, no como TOML serializado, para conservar los comentarios y el orden:
- `this_target` se inserta al principio del archivo, antes de cualquier tabla, porque una clave de primer nivel no puede ir después de una.
- `[identities.<id>]` se agrega al final, precedido de un salto de línea si el archivo no termina en uno.
- Las rutas de `--key` se guardan tal como se indicaron (con `~/` si lo traían); solo se expanden para comprobar que el archivo existe.

El resultado se vuelve a parsear antes de escribirse, y se escribe de forma atómica (archivo temporal y `rename`). **Alternativa descartada:** cargar y volver a serializar con go-toml, que pierde los comentarios.

`local.toml` pasa a leerse con un esquema estricto (campos desconocidos rechazados), en lugar del mapa de H1. Todos sus errores son código 1 (`config.local_invalid`), como en H1. Los tests de H1 usan `terminal = "kitty"` como contenido de ejemplo y hay que cambiarlo: el campo `terminal`, que el ADR-0007 pone en `local.toml`, llega con `open` en H2b.

**Orden de la validación.** En H1, `ValidateCatalogAt` carga `local.toml` antes que el catálogo. Ahora el orden se invierte: primero `catalog.Load`, para que un catálogo roto dé siempre código 3 y para tener un `Catalog` contra el cual validar; después `local.toml`. Las referencias de `local.toml` al catálogo se validan con una función propia de `internal/catalog`, fuera de `catalog.Load`, para que `internal/commands` las traduzca a `config.local_invalid` (código 1) y no a un error de validación del catálogo (código 3).

### Tests

- **Núcleo, unitarios:** resolución de targets, nombres y URLs de repositorios, el plan de `workspace create` y la edición de `local.toml`, comparada con archivos de referencia.
- **testscript, en `go test ./...`:** repositorios bare locales con URLs `file://`. Cubren los comandos nuevos, la estructura de carpetas, la rama inicial, el deshacer y los commits del catálogo. `ssh-agent` real, con llaves sin passphrase generadas con `ssh-keygen` en el test.
- **Integración, solo con `YOBY_INTEGRATION=1`:** un `sshd` sin privilegios en `127.0.0.1`, en un puerto libre, con su host key y `known_hosts` en el `HOME` del test. Prueba los tres escenarios de "Solo las llaves del perfil" con URLs `ssh://`.

## Risks / Trade-offs

- **[El test de aislamiento solo corre con `YOBY_INTEGRATION=1`]** → `tasks.md` lo lista con su comando, y el revisor lo corre antes de aprobar.
- **[`sshd` puede no estar instalado]** → el test se salta con un mensaje que lo dice, nunca en silencio.
- **[Un `local.toml` de H1 con campos libres deja de ser válido]** → hoy solo existe el del autor. El error indica el archivo y el campo.
- **[Los alias de `~/.ssh/config` para servidores git dejan de funcionar al clonar]** → es intencional (ADR-0011), y el mensaje de un fallo de conexión recuerda que el clonado no usa `~/.ssh/config`.
