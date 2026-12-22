# Design

## Context

Las decisiones durables están en el [ADR-0033](../../../../docs/adr/0033-apagar-y-borrar-workspaces.md). Aquí va cómo se implementan.

Lo que ya existe y se reusa:

- `observeWorkspaceContainers` encuentra el contenedor y rechaza el ajeno; `ContainerRemoveStep` lo elimina por ID, conservando la red del proyecto.
- `inbox clean` tiene el patrón de revisión, confirmación, `--yes` y dependencias inyectables para la terminal.
- `git.InspectWorktreeStatus` y `git.ListWorktrees` corren por el relevo de Git. Hoy solo las lanes lo abren, y las lanes no funcionan en un target remoto: el puerto del target no tiene ninguna operación de Git sobre repositorios expuestos.
- `RemoveStep` recursivo usa `os.RemoveAll`, que no sigue enlaces, pero falla dentro de una carpeta de solo lectura.
- `catalog.ValidateLocalRefs` rechaza `[interaction.workspaces.<ws>]` de un workspace inexistente, y la llaman casi todos los comandos.

## Goals / Non-Goals

**Goals:**

- El mismo núcleo para local y remoto.
- Que la decisión de qué está en riesgo sea pura y se pruebe sin Docker.

**Non-Goals:**

- Llevar las lanes a targets remotos.
- Borrar imágenes de experiencia que quedan sin uso.

## Decisions

- **Una sola operación nueva del puerto para la revisión, `ReviewWork`.** Recibe la raíz, el workspace y la imagen, y devuelve datos: lo observado por repositorio y por worktree, el contenido de `inbox/`, `sandbox/` y `services/`, y si queda un `.deleting-<ws>`. En remoto la ejecuta entera la copia del target, que abre el relevo ahí mismo. Se descartó exponer el relevo por el protocolo: serían muchas idas y vueltas para el mismo resultado.
- **Relevo en solo lectura:** `internal/sys/docker/relay.go` suma la opción de montar `repositories/` y `lanes/` en solo lectura; las lanes siguen montándolas con escritura.
- **Una revisión incompleta no es limpia.** Se reprodujo que Git sale 0 con una carpeta ilegible y con una rama dañada, y solo lo dice en la salida de errores, que el cliente del relevo descarta. La revisión usa una variante que la devuelve: cualquier aviso deja el repositorio como no revisado. Antes comprueba que `rev-parse --show-toplevel` sea el checkout pedido, por `core.worktree`.
- **Lo que Git calla sin avisar** (reproducido en la revisión de la implementación): omite las ramas y los worktrees de una carpeta ilegible, así que el relevo recorre `refs/`, `packed-refs`, `reftable/` y `worktrees/`; con `core.ignorecase` o `core.checkStat` no ve ciertos archivos, así que `status` anula esas opciones; una operación a medias guarda trabajo fuera de las ramas y los stashes; y un filtro puede dar por limpio un cambio, también desde el índice, así que un archivo con el atributo `filter` deja el repositorio como no revisado, esté o no configurado el filtro.
- **Submódulos:** no se revisan por dentro. Si el índice tiene uno con contenido, o hay algo en `modules/` del directorio de Git, el repositorio queda como no revisado. Revisarlos en cadena es más código para un caso que igual queda protegido.
- **Observación por repositorio:** las entradas de `repositories/` y `lanes/` salen del disco y no del proyecto, para incluir los repositorios que el usuario clonó a mano. Los commits sin subir se cuentan por rama local y por HEAD separado de cada worktree, con `rev-list --count <commit> --not --remotes`. Una rama se informa una vez por repositorio, aunque la use una lane. Los ignorados se cuentan como los da `InspectWorktreeStatus`: una carpeta entera es una entrada.
- **Clasificación pura en `internal/workspace`:** de lo observado a la lista de trabajo en riesgo y a la confirmación que hace falta.
- **Pasos nuevos del plan:** detener un contenedor, eliminar la red del proyecto y descartar la carpeta del workspace. La red se busca por nombre y se comprueba su etiqueta `com.docker.compose.project`; que no exista no es un error. El último borra un `.deleting-<ws>` anterior, que tiene que ser una carpeta real, renombra la carpeta y borra lo apartado; antes de entrar en cada carpeta propia sin permiso de escritura se lo devuelve, por descriptor y sin seguir enlaces. Ninguno tiene deshacer.
- **Secuencia de `delete`:** comprobaciones del catálogo y de la identidad de git, conexión, exclusión, contenedor, revisión y confirmación. Después detiene el contenedor y, si se confirmó sin trabajo en riesgo, revisa otra vez. Entonces aplica el plan del target (contenedor, red y carpeta) y al final el del host, que quita el archivo y hace el commit.
- **Baja cortada antes del commit:** si el workspace no está en el catálogo pero su archivo sigue en el último commit, `delete` lee esa versión, sin escribirla en el disco, y sigue la secuencia normal. Así también se recupera quien quitó el archivo a mano.
- **`list` consulta cada target una vez,** todos en paralelo. Los 10 segundos son el `ConnectTimeout` de `ssh`, que solo `list` agrega: así no cortan la subida del binario a un servidor nuevo. Una conexión que se cuelga después la cortan los keepalives que `ssh` ya usa, a los 45 segundos.

## Risks / Trade-offs

- [El relevo se abre por primera vez desde la copia del target remoto] → comprobarlo primero, con el servidor de pruebas, antes de construir encima (tarea 1.1).
- [Un borrado cortado a la mitad pierde parte de la carpeta] → ya estaba confirmado, la carpeta está apartada, y repetir el comando termina.
- [Un repositorio con submódulos siempre exige el nombre] → se prefiere a perder una rama; si molesta en el uso, se revisan por dentro en otro cambio.
- [Otro host con el catálogo desactualizado abre un workspace borrado] → lo vuelve a crear vacío; mantener los clones al día es de la persona (ADR-0024).
