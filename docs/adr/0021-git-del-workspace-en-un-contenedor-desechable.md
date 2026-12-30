# ADR-0021: Git del workspace en un contenedor desechable

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0033](./0033-apagar-y-borrar-workspaces.md) y [ADR-0046](./0046-worktrees-del-workspace.md)
- **Fecha:** 2026-12-13

## Contexto

Los agentes corren dentro del contenedor del workspace con acceso total, porque el contenedor es el aislamiento ([ADR-0015](0015-agentes-de-codigo-en-el-target.md)). Desde ahí se puede escribir todo lo que Git lee en `repositories/` y `lanes/`: la configuración local, `config.worktree`, los `include`, los archivos `.git`, `commondir`, `gitdir` y `.gitattributes`. Git no tiene una opción para ignorar la configuración del repo, ni una lista de las claves que ejecutan comandos. Según `man git` (SECURITY), no es seguro correrlo sobre un `.git` no confiable, y `safe.directory` no ayuda cuando el dueño es el mismo usuario. Las lanes ([ADR-0017](0017-lanes.md), [ADR-0020](0020-integracion-de-lanes.md)) corren Git en el target sobre esos repos, y las anulaciones con `-c` de yoby no cubren filtros, *merge drivers* ni `textconv`. Además, yoby lee y escribe en el target archivos dentro de esos repos (el `.git` de los worktrees, su registro administrativo, el índice) siguiendo lo que encuentra.

En el spike del 2026-12-13, un *clean*, un *smudge*, un `filter.<n>.process` y un *merge driver* plantados en la config local se ejecutaron en el target con `status`, `merge --ff-only` y `merge-tree`. Anularlos con `-c` funcionó solo para los nombres ya conocidos: con una sola familia olvidada, se ejecutó igual.

## Opciones consideradas

1. **Lista permitida y anulaciones en el target, con el contenedor en pausa.** Antes de cada operación, yoby lee la config y la forma de `.git`, se niega si encuentra algo fuera de la lista y anula con `-c` los drivers que vio. Para cerrar la carrera entre leer y ejecutar, pausa el proyecto de Compose. Ventaja: Git sigue corriendo en el target, sin arrancar contenedores. Desventaja: la seguridad depende de que la lista de claves y la de caminos estructurales estén completas, y el spike de L2 ya encontró varios caminos. También rechaza configuraciones legítimas, como `git lfs install --local`.
2. **Contenedor desechable con un relevo.** Ventaja: lo peor que puede pasar es lo mismo que el contenedor del workspace ya puede hacer, y no hay listas que mantener. Desventaja: necesita Docker y la imagen, y cada comando paga el arranque (unos 300 ms medidos en el spike; después, unos 1,4 ms por llamada).
3. **`docker exec` en el contenedor del workspace.** Ventaja: no arranca nada nuevo. Desventaja: no sirve con el contenedor apagado, y tanto el binario de Git como sus resultados vienen del lado no confiable.
4. **Montajes protegidos** (variante B del spike de L2): `config`, `hooks` y `commondir` de solo lectura. Desventaja: no protege las lanes, cuyo `.git` se puede reescribir, y rompe `git config`, `remote add` y `push -u` dentro del contenedor.

## Decisión

Elegimos la **opción 2**.

- **Repos expuestos.** Un repo está expuesto desde que está en `repositories/` o `lanes/`. Sobre un repo expuesto, yoby **nunca** corre Git en el target. En el target solo hace dos cosas con ellos:
  - **Lecturas ancladas:** abren cada componente sin seguir enlaces, tienen un tope de tamaño y no ejecutan nada, como los metadatos (`lstat`), el formato de los worktrees o un `mise.toml`.
  - **Escrituras ancladas de la estructura** del workspace, como crear o retirar `lanes/<nombre>`.

  yoby nunca sigue en el target una ruta que sale del contenido de un repo, como el `gitdir:` de un `.git` o una ruta que informa Git. Todo lo demás (Git, el registro administrativo de los worktrees, el índice, recorrer el checkout, deshacer un `worktree add`) corre en el contenedor desechable.
- **Sin vuelta al target.** Una operación sobre un repo expuesto sin contenedor desechable es un error. Si Docker o el contenedor fallan a mitad de un comando, el comando falla: el fallo nunca se reporta como un estado de los repos.
- **El contenedor desechable.**
  - **Imagen:** en `lane open`, la que ese comando elige para el workspace con las reglas de `open`. En los demás comandos de lanes y en `attach --lane`, la experiencia actual del workspace o, si no la tiene registrada, la imagen de su propio contenedor. Si no hay ninguna de las dos, o si no está en Docker, el comando falla y sugiere cómo recuperarla: estos comandos no descargan imágenes. Se exige la capacidad de worktrees relativos, no el contrato completo del motor, porque solo corre Git.
  - **Aislamiento:** sin red, con el usuario dueño de la raíz de yoby, sin el *entrypoint* de la imagen y con un *init* que recoge los procesos. La raíz es de solo lectura, `/tmp` va en tmpfs, sin capacidades y con `no-new-privileges`. El `HOME` de Git es una carpeta privada que el relevo crea en ese tmpfs.
  - **Montajes:** del target monta solo `repositories/` y `lanes/`, cada uno si existe y **en la misma ruta que tiene en el target**, y el binario del relevo en solo lectura. No monta el socket de Docker, `.yoby/`, identidades ni nada más del target. Con las mismas rutas, los argumentos y las salidas de Git no se traducen, y un worktree de afuera se ve igual que desde el target: una ruta que no existe. En el target, yoby resuelve enlaces solo en la estructura que el contenedor del workspace no puede reemplazar: la raíz, la carpeta del workspace y las propias `repositories/` y `lanes/`, que son puntos de montaje. Se montan en su ruta resuelta, y las rutas que informa Git se comparan como texto contra ella. Si dentro de la imagen la ruta montada pasa por un enlace, el relevo falla.
  - **Ciclo de vida:** dura las fases de Git de un comando de yoby y nunca una espera larga, como la conexión a una sesión. Cuando yoby termina, aunque sea con SIGKILL, el contenedor termina lo que esté corriendo y se elimina. Lleva etiquetas para que yoby elimine los que haya dejado una ejecución cortada, sin tocar los de otra raíz de yoby ni los de un proceso vivo. El contenedor del workspace puede estar apagado.
- **El relevo.** Es el binario de yoby, con un subcomando interno y oculto, que recibe cada operación como mensajes con tamaño y responde con el resultado. Nunca interpreta texto como shell. Ejecuta Git, también los procesos interactivos como `update-ref --stdin`, y las operaciones de yoby sobre los archivos de los repos expuestos. El protocolo lleva versión. Con un target local, el binario es el propio launcher (estático, de la misma arquitectura). Con un target remoto, es el de `user/bin/`, que llega con H4.
- **La configuración de Git en el contenedor.** No se usa la config del sistema ni la global del target. De la config global del usuario, yoby lee en el target solo la identidad (`user`, `author` y `committer`, con nombre y correo), y el relevo la escribe como config global del contenedor, en el tmpfs, con `user.useConfigOnly`. Así la config del repo sigue teniendo prioridad, igual que en el target. Se mantienen las anulaciones con `-c` de yoby como defensa adicional.
- **Repos nuevos.** El clonado, la rama inicial y la lectura de esa rama se hacen en el target, con su Git, dentro de una carpeta privada en `.yoby/` que no se monta. Después yoby mueve el repo a `repositories/<nombre>` sin reemplazar nada de lo que haya ahí. Un clonado cuyo origen es una ruta local dentro de `workspaces/` se rechaza, porque sería correr Git sobre un repo expuesto.
- **El Git que sigue en el target** (clonado, catálogo) corre en una carpeta neutral y sin las variables de entorno que eligen otro repo o inyectan config, para no descubrir por accidente un repo expuesto.
- **Compatibilidad.** El Git ≥ 2.48 que exigen las lanes se pide a la imagen (su etiqueta de capacidad), no al target.

## Consecuencias

- **Positivas:**
  - Una configuración o un `.git` escritos desde el contenedor ya no ejecutan nada en el target, ni dirigen lecturas o borrados de yoby fuera de los repos.
  - Para el Git de yoby, el anclaje de rutas en el target deja de hacer falta: lo resuelve el espacio de montajes.
  - El target solo necesita Git para clonar, lo que simplifica H4.
- **Negativas / Trade-offs:**
  - `lane list`, `lane diff` y `lane apply` necesitan Docker y la imagen del workspace en Docker, y cada comando suma el arranque de un contenedor. Una TUI que consulte seguido tiene que mantener vivo un relevo.
  - Si la imagen del workspace no está en Docker, las lanes fallan hasta que `open` o `experience upgrade` la recuperen. Los problemas de Docker con las imágenes locales también afectan ahora a las lanes.
  - Dentro del contenedor no se aplica la config global del target (LFS, firma, `autocrlf`, alias): un repo con LFS queda con los *pointers*.
  - El Git que el usuario o su IDE corren en el host sobre esos repos sigue expuesto, y yoby no lo puede evitar.
  - El [ADR-0017](0017-lanes.md) queda reemplazado en parte: yoby ya no opera Git en el target sobre las lanes, y Git ≥ 2.48 deja de ser un requisito del target.
