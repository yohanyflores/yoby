# ADR-0027: Identidad de git del workspace

- **Estado:** Propuesto
- **Fecha:** 2026-12-19

## Contexto

Dentro del workspace, git no tiene identidad: la imagen no fija ninguna, y el `~/.gitconfig` del perfil es el mismo para todas las cuentas, así que no puede llevar un nombre y un correo. Un perfil de identidad del catálogo ya agrupa lo que pertenece a una cuenta: las llaves SSH, con las que se clona ([ADR-0011](./0011-configuracion-ssh-generada-por-perfil.md)), y la sesión de los agentes de código ([ADR-0015](./0015-agentes-de-codigo-en-el-target.md)). Cada workspace elige uno. El usuario quiere que, por defecto, se use la identidad que ya tiene en su host.

## Opciones Consideradas

Dónde se declara:

1. **En el `~/.gitconfig` del perfil** — Ya existe / es la misma para todas las cuentas.
2. **En cada workspace** — Máxima flexibilidad / se repite el correo en cada workspace de la misma cuenta.
3. **En el perfil de identidad, con la del host por defecto** — Va con la cuenta, como las llaves y las sesiones / no se puede variar entre workspaces de la misma cuenta.

Cómo llega al contenedor:

- **a. Variables `GIT_AUTHOR_*` y `GIT_COMMITTER_*` en el entorno del contenedor** — Simple / pisan `~/.gitconfig` y la configuración de cada repositorio, y un cambio obliga a recrear el contenedor.
- **b. Escribirla en `~/.gitconfig`** — Choca con el dotfile del perfil, que mise reemplaza en cada `open`.
- **c. Un archivo generado, montado en solo lectura e incluido desde `/etc/gitconfig`** — Tiene la menor prioridad y se actualiza en cada `open` sin recrear / la imagen tiene que incluirlo.

## Decisión

Elegimos la **opción 3** y la entrega **c**.

- **Declaración:** `[git]` en `identities/<id>.toml`, con `name` y `email`, los dos obligatorios si la tabla está y sin caracteres de control.
- **Por defecto:** si el perfil de identidad no declara `[git]`, se usan `user.name` y `user.email` de la configuración global de git (con sus `include`) del host que ejecuta yoby, también para un target remoto: es la máquina del usuario. Un valor del host con caracteres de control se ignora. Si no hay ninguno, la identidad queda vacía.
- **Entrega:**
  - En cada `open`, yoby reescribe de forma atómica `workspaces/<id>/git/config` con `[user]`, o vacío si no hay identidad.
  - `git/` se monta como carpeta, en solo lectura, en `/etc/yoby/git`, para que el contenedor vea el archivo nuevo sin recrearse.
  - El `/etc/gitconfig` de la imagen tiene `[include] path = /etc/yoby/git/config`. Git ignora un include que no existe.
  - Los valores se escriben entre comillas, con `\` y `"` escapados.
- **Prioridad:** al ser configuración del sistema, la pisan `~/.gitconfig` y la configuración de cada repositorio.
- **Imagen:**
  - La experiencia lo declara con la etiqueta `dev.yoby.experience.git-identity`.
  - Con una imagen sin esa etiqueta, `open` funciona igual, pero si hay una identidad que aplicar avisa que no se aplica y sugiere `yoby experience upgrade`.

## Consecuencias

- **Positivas:**
  - La identidad va con la cuenta: los commits de un proyecto del cliente salen con su correo sin configurar cada workspace.
  - Un cambio se aplica en el siguiente `open`, sin recrear, y un repositorio puede seguir fijando la suya.
  - Sin configuración, se usa la identidad que el usuario ya tiene en su host.
- **Negativas / Trade-offs:**
  - No se puede variar entre workspaces de la misma cuenta. Si hace falta, se puede agregar más adelante.
  - El relevo de Git de las lanes ([ADR-0021](./0021-git-del-workspace-en-un-contenedor-desechable.md)) sigue tomando la identidad global del target, no esta.
  - La identidad del host se lee en cada `open`: si el usuario la cambia, el siguiente `open` aplica la nueva.
