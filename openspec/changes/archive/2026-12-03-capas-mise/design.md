# Design

## Context

H2c dejó `yoby open` con un proyecto de compose por workspace y una imagen con contrato versionado ([ADR-0013](../../../docs/adr/0013-motor-con-docker-compose.md)). La imagen ya crea los padres de los montajes de mise (`/workspace/.mise`, `~/.config/mise`, `~/.local/share/mise`), y `workspace create` ya crea `workspaces/<ws>/mise/`. Pero no hay mise en la imagen, ni montajes de capas, y el catálogo solo lee `project.toml`.

Las decisiones que siguen vigentes después de archivar están en un ADR nuevo, en estado *Propuesto* hasta archivar:

- **[ADR-0014](../../../docs/adr/0014-aplicacion-de-las-capas-de-mise.md), "Aplicación de las capas de mise":** quién aplica las capas y cuándo, cómo se ignoran la configuración y las tareas de los repositorios, la autoinstalación apagada, el origen y la escritura de cada capa, qué pasa con un contenedor de otra imagen, cómo se generan los lockfiles y cómo declara la imagen sus herramientas. Reemplaza en parte al ADR-0005 y al ADR-0007. Este diseño solo explica cómo implementarlo.

## Goals / Non-Goals

**Goals:**
- Que el plan del target siga siendo datos puros, para que H4 lo lleve por SSH. La sincronización del perfil y las capas se arman con pasos que llevan el contenido, no con una copia hecha por el ejecutor.
- No cambiar lo que H2c especifica de `open`, `attach` ni el aviso de desactualizado.

**Non-Goals:**
- Dotfiles por defecto de la experiencia, y personalizar zellij con `vars` (H3b, con la imagen completa).
- Informar qué herramientas del perfil quedaron reemplazadas con `symlink` (H3c).

## Decisions

### Paquetes

| Paquete | Cambio |
| :--- | :--- |
| `experience/` | `Dockerfile`: mise fijado por versión y checksum (amd64 y arm64, como zellij), el entorno de mise del ADR-0014 (incluida `MISE_TASK_DISABLE_PATHS`), `eval "$(mise activate bash)"` en `/etc/bash.bashrc`, un `/etc/mise/config.toml` mínimo, la etiqueta `dev.yoby.experience.tools="git,mise,zellij"` y el contrato `2` |
| `internal/experience` | `ContractVersion` pasa a `2`. Lee la lista de herramientas de las etiquetas de la imagen. Un test comprueba que el `Dockerfile` declara la misma lista, el mismo contrato y el mismo entorno de mise |
| `internal/catalog` | Lee `projects/<id>/mise.toml`, `profile/config.toml` y sus `mise.lock` si existen, y valida que sean TOML (los `mise.lock` de mise 2026.12 usan `[[tools.<clave>]]`). Expone las claves de sus `[tools]`, con cualquier valor, y las del lockfile. Rechaza enlaces simbólicos en `profile/`. yoby no interpreta nada más de esos archivos. Arma también los planes del lockfile (§Lockfiles): la primera fase, la de escritura o borrado con su commit y el de limpieza. Están aquí porque el segundo escribe y commitea en el catálogo, como `PlanWriteEntityAndLocal` |
| `internal/workspace` | Normaliza nombres de herramientas y detecta conflictos (perfil contra experiencia, perfil contra proyecto, herramientas sin lockfile). Genera `config.local.toml` y arma los pasos de las capas y del perfil. Suma los tres montajes y `user/mise/` y `user/profile/` a la estructura. Arma el plan de las capas |
| `internal/plan` | Pasos nuevos: `ExecStep`, un comando no interactivo en un contenedor con usuario, carpeta y entorno (el paso es solo datos: la salida capturada viaja en el error que devuelve el ejecutor, como en `ComposeUp`); `MiseLockStep`, `mise lock` en un contenedor efímero; y `WriteBytesStep`, una escritura atómica de bytes (JSON en base64) que siempre fija el permiso pedido |
| `internal/sys/docker` | `Exec` no interactivo con la salida capturada, y `RunEphemeral` (`docker run --rm`) |
| `internal/sys/local` | Ejecuta los tres pasos nuevos |
| `internal/commands` | En `open`: las comprobaciones de lockfile y de perfil, el plan de las capas con el contenedor listo y antes de conectar (o el aviso si el contenedor tiene otra imagen), y el aviso de perfil y proyecto. Comandos nuevos `project lock` y `profile lock` |
| `internal/cli` | `yoby project lock <id>` y `yoby profile lock` |

Lista blanca de `internal/archtest/archtest_test.go`: no entra ninguna dependencia nueva, porque go-toml/v2 ya está.

### Orden de `yoby open`

Hasta "imagen compatible" no cambia nada. Después, antes de modificar nada:

1. **Perfil contra experiencia:** con la lista de la etiqueta de la imagen, ya leída al comprobar el contrato, falla con `profile.experience_tool`. Va primero para no pedir un `yoby profile lock` de una herramienta que después se rechaza.
2. **Lockfiles:** si el proyecto o el perfil declaran herramientas y falta su `mise.lock`, o falta alguna de sus herramientas en él (comparando nombres normalizados), falla con `mise.lock_missing`, nombrando el archivo y las herramientas.
3. **Perfil contra proyecto:** solo un aviso para el resultado.

Después siguen el candado del workspace y la observación de los contenedores.

**La sincronización del perfil** va en un plan propio, antes del plan del target. `user/profile/` la comparten todos los workspaces del target, así que `commands` toma un candado del perfil (en la carpeta de locks, `<target>-_perfil.lock`, esperando si lo tiene otra apertura), observa `user/profile/`, aplica el plan y lo suelta. Sin ese candado, una apertura de otro workspace podría ver el temporal de una escritura atómica y fallar al leerlo, o borrarlo antes de su `rename` (revisión del código, P2). El núcleo compara dos observaciones: el árbol de `profile/` del catálogo (sin `.gitkeep`, con el contenido y el bit de ejecución de cada archivo) y el de `user/profile/`. Con eso arma:
  - un `MkdirStep` por carpeta nueva;
  - un `WriteBytesStep` por archivo nuevo o cambiado, con `0755` si en el catálogo es ejecutable y `0644` si no;
  - un `RemoveStep` por archivo o carpeta que ya no está (si un archivo pasó a ser carpeta, o al revés, primero se borra).

Los enlaces simbólicos no llegan hasta aquí, porque `catalog validate` los rechaza.

El plan del target ahora incluye:

- `user/mise/` y `user/profile/` en la estructura.
- `mise/config.toml`, `mise/mise.lock` y `mise/config.local.toml` del workspace, con escritura atómica. Si el proyecto no tiene `mise.lock`, se borra el que haya quedado.
- `compose.json` con los tres montajes nuevos, y `compose up`.

Con el contenedor listo ya elegido:

- **Si su imagen no es la imagen de experiencia actual**, no se aplican las capas. Se agrega el aviso de la spec y se pasa directo a conectar la terminal (`TerminalLaunchStep`, o `AttachStep` con `--here`).
- **Si es la actual**, `commands` aplica un segundo plan con dos `ExecStep` (usuario `yoby`, carpeta `/workspace`):
  1. `flock /home/yoby/.local/share/mise/.yoby-install.lock mise install --locked`. Si falla, da `mise.install_failed`, con las últimas líneas de la salida y la sugerencia de `yoby project lock` o `yoby profile lock`.
  2. `mise dot apply --yes --force` (ADR-0014). Si falla, da `mise.apply_failed`, con las últimas líneas. Sin `--yes`, mise se niega a sobrescribir un dotfile que ya copió; sin `--force`, a reemplazar un archivo que trae la imagen, como `~/.bashrc`.

  Mientras corren, el progreso dice "Aplicando las capas de mise…". Después se conecta la terminal, igual que hoy.

El `flock` es lo que protege las instalaciones simultáneas. El test de la 4.4 fija que el comando lo lleve, porque el de integración de la 7.2 depende del azar.

`mise install --locked` desde `/workspace` instala lo que se ve desde ahí. Si el proyecto tapa una herramienta del perfil, la versión del perfil no se instala, y fuera de `/workspace` esa herramienta no está. Es coherente con la regla del directorio de trabajo del ADR-0005.

**Alternativa descartada:** `docker compose exec` dentro del primer plan. Evita el segundo plan, pero el contenedor ya se elige después de aplicar el primero, y el `ExecStep` por identificador reutiliza esa elección.

### Lockfiles

`yoby project lock <id>` y `yoby profile lock` comprueban, en este orden: catálogo válido, que el proyecto existe (solo en `project lock`), que existe su configuración e identidad de git. Docker, la imagen y su contrato se comprueban solo si la configuración declara herramientas.

**Si la configuración no declara herramientas**, no se ejecuta Docker: mise 2026.12.1 termina con código 0 sin crear el lockfile. Si había un `mise.lock`, un plan de `internal/catalog` lo borra (`RemoveStep`) y lo pasa a `GitCommitStep`. `git.CommitFiles` quita del índice un archivo que ya no existe (`git rm --cached --ignore-unmatch`, que no falla si git no lo conocía) y solo hace el commit si queda una diferencia con `HEAD`: hay commit si el lockfile estaba en `HEAD`, y no lo hay si solo estaba preparado en el índice o git no lo conocía. Si el commit falla (por ejemplo, un hook lo rechaza), `CommitFiles` devuelve el índice de esos archivos a como estaba, incluida una versión preparada distinta, y el `RemoveStep` deshace el borrado en disco (revisión del código, P2).

**Si declara herramientas**, hay dos fases, porque el contenido del lockfile no se conoce al armar el plan:

1. `commands` elige una ruta única bajo la carpeta temporal del sistema; solo el nombre, no la crea. El plan tiene un `MkdirStep` (`0700`), un `WriteFileStep` de `.mise/config.toml` con el `mise.toml` del proyecto (o el `config.toml` del perfil), un `CheckpointStep` y un `MiseLockStep`. El `CheckpointStep` evita que, si `mise lock` falla con archivos en la carpeta, el deshacer del `MkdirStep` (un `os.Remove` no recursivo) convierta `mise.lock_failed` en un error de deshacer. El `MiseLockStep` ejecuta `docker run --rm --entrypoint mise --user <uid>:<gid> -e HOME=/tmp -e MISE_TRUSTED_CONFIG_PATHS=/lock -v <tmp>:/lock -w /lock <imagen> lock`. Si el host tiene `GITHUB_TOKEN` o `MISE_GITHUB_TOKEN`, los pasa por nombre (`-e NOMBRE`), sin escribir su valor en los argumentos, para no chocar con el límite de consultas sin autenticar. Si falla, da `mise.lock_failed` con el diagnóstico.
2. `commands` lee el `mise.lock` resultante. Si difiere del catálogo, un segundo plan lo escribe con un `WriteBytesStep` en `0644` (mise lo deja en `0600`, y `WriteFileStep` conservaría el permiso de un archivo anterior) y hace el commit local.

La carpeta temporal **no** se borra con `AlwaysSteps` en la primera fase, porque `Executor.Apply` los ejecuta antes de volver (`internal/sys/local/executor.go`), y `commands` ya no podría leer el lockfile. En su lugar, `commands` registra con `defer`, apenas elige la ruta, un plan de limpieza con el `RemoveStep` de la carpeta. Corre siempre, también si falla la primera fase.

**Resultado:** `project` (solo en `project lock`), `path` (ruta relativa al catálogo) y `status`, que vale `created`, `updated`, `removed` o `unchanged`, con las mismas claves en `--json`.

El spike y la segunda revisión lo verificaron: `mise lock` funciona con un UID que no está en `/etc/passwd` y `HOME=/tmp`, y da el mismo resultado byte a byte en dos corridas.

### Nombres de herramientas

Una función pura de `internal/workspace` lleva cada clave de `[tools]` a su nombre, con la regla del ADR-0014: quita las opciones entre corchetes y se queda con lo que hay después del último `:` y de la última `/`, en minúsculas. Los conflictos y la comparación con el lockfile se calculan sobre esos nombres. `internal/catalog` entrega las claves tal como están escritas.

### Migración

Un contenedor de H2c usa la imagen anterior, que no trae mise, y no tiene los montajes nuevos. Con el contrato `2` hay que reconstruir la imagen. Desde entonces, `open` avisa que el contenedor está desactualizado, no aplica las capas, lo avisa y conecta igual. La guía de verificación dice que hay que usar `yoby open <ws> --recreate` una vez.

## Risks / Trade-offs

- **[mise cambia nombres de variables o de comandos entre versiones]** → La versión de mise está fijada en la imagen, la integración la ejerce de punta a punta, y el test de `internal/experience` fija el entorno de mise en el `Dockerfile`. Subir mise es un cambio con su propia verificación (H3c).
- **[El perfil o el proyecto redefinen las variables `MISE_*` en su `[env]`]** → Son capas del usuario (ADR-0014). La importación desde repositorios, que es un cambio posterior, no debe copiar esas claves.
- **[La integración necesita red]** → Instalar herramientas descarga de GitHub. La integración usa una sola herramienta chica (`jq`, en dos versiones para la precedencia), y queda detrás de `YOBY_INTEGRATION=1`, como hoy.
- **[Cada `open` ejecuta mise]** → Unos 40 ms si no hay nada que instalar.
