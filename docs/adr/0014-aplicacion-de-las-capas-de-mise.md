# ADR-0014: Aplicación de las capas de mise

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0018](./0018-experiencia-de-cada-workspace.md), [ADR-0019](./0019-importacion-mise-al-catalogo.md) y [ADR-0046](./0046-worktrees-del-workspace.md)
- **Fecha:** 2026-12-02

## Contexto

El [ADR-0005](./0005-mise-como-motor-de-capas.md) eligió mise como motor de capas. Un spike con mise 2026.12.1 sobre la imagen de experiencia confirmó el modelo, pero mostró tres cosas que el ADR-0005 no anticipó:

- `ignored_config_paths`, escrito en `/etc/mise/config.toml`, no tiene efecto: mise lo lee después de buscar las configuraciones. Además, `mise run` marca como confiable la carpeta actual sin preguntar, y las tareas de archivo de un repositorio (`mise-tasks/`, `.mise/tasks/`) se listan y se ejecutan aunque su configuración esté ignorada; una de ellas puede tapar una tarea del proyecto con el mismo nombre.
- Por defecto, mise instala herramientas y reescribe el lockfile por su cuenta, por ejemplo al ejecutar `mise exec`.
- Dos workspaces que instalan a la vez sobre `user/mise/`, compartido, se rompen la instalación: los candados de mise viven en la caché de cada contenedor.

Las revisiones de la planificación agregaron que `mise dot apply` sin `--yes` falla al actualizar un dotfile ya copiado, y sin `--force` al reemplazar un archivo que trae la imagen. También mostró que `mise lock` resuelve de una vez todas las plataformas para las que cada herramienta publica binarios.

## Opciones Consideradas

Para aplicar las capas:

1. **El *entrypoint* de la imagen, al iniciar el contenedor** (lo que describe el ADR-0005) — Las capas viajan con el contenedor / un error de red o de lockfile se convierte en un *healthcheck* que nunca pasa, sin un diagnóstico para el usuario, y un cambio en el catálogo exige recrear el contenedor.
2. **yoby, solo al crear el contenedor** — Una sola vez / el mismo problema con los cambios del catálogo.
3. **yoby, en cada `yoby open`** — Los errores salen con un código y un mensaje, y los cambios del catálogo llegan sin recrear / cada apertura ejecuta mise, y si no hay nada que instalar tarda unos 40 ms.

## Decisión

Elegimos la **opción 3**. Reemplaza, del ADR-0005, la forma de ignorar la configuración de los repositorios, el arranque y la forma de generar los lockfiles, y del [ADR-0007](./0007-formato-del-catalogo.md), que las herramientas del proyecto estén en `project.toml`. El resto de los dos sigue vigente.

- **Aplicación:** con el contenedor listo y antes de conectar la terminal, yoby ejecuta en el contenedor, como el usuario `yoby` y desde `/workspace`, `mise install --locked` y después `mise dot apply --yes --force`. `~` es desechable ([ADR-0004](./0004-persistencia-y-montaje.md)) y lo que el perfil declara le pertenece, así que mise puede sobrescribir un dotfile que ya copió y reemplazar un archivo que trae la imagen. La instalación va dentro de un `flock` sobre un archivo de `~/.local/share/mise`, que es `user/mise/` y comparten todos los workspaces del target. `yoby attach` no aplica las capas.
- **Configuración y tareas de los repositorios y de las lanes ignoradas:** la imagen fija en su entorno `MISE_IGNORED_CONFIG_PATHS` y `MISE_TASK_DISABLE_PATHS`, las dos con `/workspace/repositories:/workspace/lanes` (rutas separadas por `:`), y `MISE_TRUSTED_CONFIG_PATHS=/workspace/.mise`. Las variables de entorno ganan sobre los ajustes de los archivos de configuración, así que ningún repositorio puede deshacerlo. El perfil y el proyecto sí podrían, con un `[env]` que redefina esas variables en la shell: son capas del usuario, y yoby no lo impide. Lo que venga de un repositorio solo llega a esas capas si el usuario lo copia.
- **mise nunca instala por su cuenta:** la imagen fija en su entorno `MISE_AUTO_INSTALL`, `MISE_EXEC_AUTO_INSTALL`, `MISE_NOT_FOUND_AUTO_INSTALL` y `MISE_TASK_RUN_AUTO_INSTALL` en `false`. Solo instala yoby al abrir, desde los lockfiles.
- **Origen de cada capa:**
  - Proyecto: una copia de `projects/<id>/mise.toml` del catálogo y de su `mise.lock` en `workspaces/<ws>/mise/`. Las herramientas, el entorno y las tareas del proyecto viven en ese archivo, en el formato que lee mise, y no en `project.toml`.
  - Workspace: `config.local.toml`, generado por yoby en la misma carpeta.
  - Perfil: `profile/` del catálogo copiado en `user/profile/`.

  Las tres se montan en solo lectura. yoby las escribe en cada `open`, archivo por archivo, dentro de la carpeta montada, y nunca reemplaza la carpeta: un *bind mount* sigue apuntando a la carpeta original aunque se renombre otra en su lugar.
- **Contenedor con otra imagen:** si el contenedor elegido no usa la imagen de experiencia actual, yoby no aplica las capas, porque esa imagen puede no traer mise o traer otra versión, y lo avisa junto al aviso de desactualizado. El usuario las recupera con `--recreate`.
- **Lockfiles:** `yoby project lock` y `yoby profile lock` ejecutan `mise lock` en un contenedor efímero de la imagen de experiencia, con el UID del usuario y sin el *entrypoint*. El lockfile resultante cubre las plataformas para las que cada herramienta publica binarios, y yoby lo guarda en el catálogo con un commit local. yoby solo cambia un lockfile cuando el usuario ejecuta uno de esos comandos.
- **Herramientas de la experiencia:** la imagen declara las herramientas que fija en la etiqueta `dev.yoby.experience.tools`, una lista de nombres separados por comas. Dos herramientas son la misma si coincide su nombre: la clave sin las opciones entre corchetes, y de lo que queda, lo que hay después del último `:` y de la última `/`, en minúsculas. Por ejemplo, `aqua:zellij-org/zellij` y `ubi:zellij-org/zellij[exe=zellij]` son `zellij`. Con los *backends* de plugins (`asdf:`, `vfox:`), el nombre es el del plugin. Esta etiqueta y el entorno de mise son parte del contrato de la imagen del [ADR-0013](./0013-motor-con-docker-compose.md), que sube a la versión `2`.

## Consecuencias

- **Positivas:**
  - Un cambio en el proyecto o en el perfil llega con el siguiente `open`, sin recrear el contenedor.
  - Los errores de instalación tienen código y diagnóstico.
  - Un repositorio no puede ejecutar código ni cambiar herramientas al entrar a su carpeta, aunque alguien lo marque como confiable, ni ofrecer tareas propias.
  - Las versiones solo cambian con una acción del usuario.
- **Negativas / Trade-offs:**
  - Cada apertura ejecuta mise dentro del contenedor.
  - Las herramientas del proyecto no se instalan hasta abrir el workspace, así que la primera apertura necesita red.
  - Un contenedor con otra imagen se usa sin las capas hasta recrearlo.
  - Las tareas y las herramientas que un repositorio declara en su propio `mise.toml` no están disponibles, salvo que se copien al proyecto del catálogo.
  - El contrato de la imagen depende de nombres de variables de mise, que yoby tiene que revisar al subir la versión de mise.
