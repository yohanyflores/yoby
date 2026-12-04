# Design

## Context

Las decisiones durables están en el [ADR-0015](../../../docs/adr/0015-agentes-de-codigo-en-el-target.md) (agentes) y el [ADR-0016](../../../docs/adr/0016-publicacion-y-dotfiles-de-la-experiencia.md) (publicación, herramientas y dotfiles). Este documento solo guarda lo táctico.

Punto de partida, verificado en el código, en los spikes del 2026-12-03 y en la revisión de agy:

- `experience.DefaultImageRef` es `localhost/yoby/experience:dev`. `compose.json` usa `pull_policy: never`, y el aviso de desactualizado compara el ID de la imagen del contenedor con el de la imagen local (`internal/commands/open.go`).
- `checkExperienceImage` ya comprueba el contrato y las herramientas requeridas. `lockAt` corre `mise lock` en un contenedor efímero con `MiseLockStep`, que sirve de modelo para instalar agentes.
- El plan ya tiene `SymlinkStep`, `WriteFileStep`, `WriteBytesStep` y `RemoveStep` con deshacer.
- `/etc/mise` ya se crea con `mkdir` antes del `COPY` (fast-track `e844fc2`).
- `useradd -m` deja `/home/yoby` en `0700`. Un contenedor efímero con otro UID no puede atravesarlo (verificado por agy con `--user 1234:1234`).
- Los instaladores oficiales funcionan en un contenedor efímero, y sus binarios corren desde un montaje de solo lectura en la misma ruta.

## Goals / Non-Goals

**Goals:**
- Imagen completa y publicada, con dos canales y la versión fijada por digest en yoby.
- Agentes instalados con su instalador oficial, aislados, sin autoactualización y con sesión por perfil.
- Regla de dotfiles sin choques, validada antes de abrir.

**Non-Goals:**
- Verificar la attestation desde yoby, `experience upgrade` (H3c) y agentes en targets remotos (H4).
- Elegir el sexto agente y medir su eficiencia.
- Varios perfiles por workspace y modo `memory` (H5).

## Decisions

### Orden de implementación

1. **Imagen:** herramientas con lockfile, apt, Python, shell en `/etc`, defaults, etiquetas, permisos del home y contrato `3`. Se prueba con `experience/build.sh` y el canal `local`.
2. **Imagen elegida y descarga:** `local.toml` `experience`, resolución de la referencia, `ImagePullStep`, y su uso en `open`, `project lock` y `profile lock`. Los tests existentes fijan `experience = "local"` en este bloque, cuando `local.toml` ya acepta el campo.
3. **Dotfiles del perfil:** validación en el catálogo y en `open`.
4. **Agentes:** definiciones, instalación, actualización, envoltorios, montajes, sesión y CLI.
5. **Publicación:** workflow, fijación del digest y PR automático.
6. **Documentación.**

Cada bloque deja verdes los tests, incluidos los de integración que ya existen. El bloque 1 va primero, porque los bloques 2 y 4 necesitan la imagen nueva.

### Referencia de la imagen

- `internal/experience` expone `PublishedImage`, una referencia con digest, en `published.go`, que el workflow actualiza por PR. Mientras esté vacía (antes de la primera versión publicada), el canal por defecto se comporta como `local`, y el error de imagen ausente lo explica.
- La resolución es pura: el canal (por defecto, `main` o `local`) da una referencia y una política de descarga (`if-missing`, `always` o `never`). `commands` observa la imagen y agrega `ImagePullStep` antes de comprobar el contrato.
- Con el canal `main`, la referencia es `ghcr.io/yohanyflores/yoby-experience:main`. `docker pull` solo transfiere si cambió el manifiesto. El aviso de desactualizado sigue comparando IDs de imagen locales.
- `checkExperienceImage` exige también la etiqueta de dotfiles. El mensaje de `experience.image_incompatible` sugiere `experience/build.sh` con el canal `local`, y actualizar yoby o quitar el canal con los demás.
- `compose.json` mantiene `pull_policy: never`: la descarga la hace yoby, antes de compose.

### Herramientas de la imagen

- `experience/mise/config.toml` declara `[tools]`, y `experience/mise/mise.lock` las fija. `experience/lock.sh` regenera el lockfile con `mise lock --platform linux-x64,linux-arm64`, en un contenedor efímero de la imagen actual. Usa `GITHUB_TOKEN` si existe, por el límite de la API de GitHub.
- **Backends:**
  - Por defecto, el registro de mise (aqua), que incluye yazi, jnv, fx, lnav y dua.
  - `github:` para las que no están en el registro o no traen arm64 con el registro: `fish-shell/fish-shell`, `linebender/resvg`, `LucasPickering/slumber`, `Julien-cpsn/ATAC`, `jorgerojas26/lazysql`, `dlvhdr/gh-dash` y `YS-L/csvlens`.
  - `gitlab:` para glab.
  - Toda herramienta cuyo nombre normalizado (`workspace.ToolName`) no coincida con el que la etiqueta debe listar va con `[tool_alias]`. Por ejemplo, `fish = "github:fish-shell/fish-shell"`, para que la clave de `[tools]` sea `fish`.
- **Criterio de confianza:** se comprueba en la tarea 2.1. Para cada herramienta tiene que haber un checksum o una firma del proyecto, o el `digest` sha256 del binario en la API de releases de GitHub.
- El `Dockerfile` corre `mise install --system --locked` desde `/`.
- **Python:** `experience/python/<app>.txt` con hashes, generados con `uv pip compile --universal --generate-hashes --python-version 3.13`. Antes de fijarlos, se comprueba con `uv pip install --dry-run --only-binary :all: --python-platform {x86_64,aarch64}-manylinux_2_28` que todas las dependencias tienen wheel para las dos arquitecturas: no hay compilador en la imagen.
  - El `Dockerfile` copia `uv` desde su imagen oficial fijada por digest, solo en una etapa de construcción.
  - Instala cada aplicación con `--require-hashes` en `/opt/yoby/python/<app>`, con un enlace en `/usr/local/bin`.
  - Las aplicaciones son Posting y Harlequin, este con `harlequin-postgres` y `harlequin-mysql`.
- **apt:** `python3`, `curl`, `sqlite3`, `less`, `procps`, `ncurses-term`, `kitty-terminfo`, `file`, `unzip`, `xz-utils`, `zstd` y `libatomic1` (la necesita Node desde la 26; agregada en la implementación). Se mantiene `curl`: ya no se purga, porque los instaladores de los agentes lo necesitan.
  - `xterm-ghostty` no existe en Debian trixie. Se compila con `infocmp -x ghostty | sed 's/^ghostty|/xterm-ghostty|/' | tic -x -` (la primera línea de `infocmp` es un comentario; verificado por agy) desde la entrada `ghostty` de `ncurses-term`.
  - El locale es `LANG=C.UTF-8`, que glibc trae incluido.
- **Permisos:** `/home/yoby`, `~/.local`, `~/.local/share` y `~/.local/share/yoby` quedan en `0755`, para que un contenedor efímero con cualquier UID llegue a `~/.local/share/yoby/agents`.
- **Etiqueta:** `dev.yoby.experience.tools` es la unión de las claves de `[tools]`, `git`, `zellij`, `mise`, `posting` y `harlequin`. Un test exige que coincida.

### Shell y defaults

- `/etc/bash.bashrc` suma la inicialización de starship, zoxide, atuin, direnv y fzf, después de `mise activate`. `/etc/fish/conf.d/yoby.fish` hace lo mismo para fish, con `mise activate fish`.
- `/etc/mise/config.toml` declara los defaults con `merge = "missing"`. mise exige `source` para ese modo, así que los archivos van en `/etc/mise/dotfiles/` y las entradas usan el identificador `/yoby-experience`, que no choca con el perfil. Para empezar:
  - lazygit, con delta como pager;
  - atuin, con `auto_sync = false`, `update_check = false`, y `db_path` y `key_path` en `/persistent/state/atuin/`, para que el historial sobreviva a recrear el contenedor como el de bash;
  - starship.
- La etiqueta `dev.yoby.experience.dotfiles` lista los destinos de esos defaults. Un test exige que coincida con el `[dotfiles]` de `/etc/mise/config.toml`.
- Todo `COPY --chmod` cae en una carpeta creada antes con `mkdir` (`TestDockerfileCopyChmodTargetsExistingDirs`).

### Dotfiles del perfil

`internal/catalog` interpreta el `[dotfiles]` de `profile/config.toml`. Las rutas se comparan después de expandir `~`.

- **Edición:** una entrada con `block`, `line` o `merge`. Su destino es la clave sin el último segmento (`/<id>`).
- **Reemplazo completo:** una entrada con `source` o `content` (en `symlink`, `copy`, `template` o el modo por defecto), la forma abreviada con un string y `mode = "absent"`. Su destino es la clave entera.
- **No cuentan:** `mode = "track"` y las entradas que solo fijan `permissions`.

Validar el catálogo detecta una edición y un reemplazo sobre el mismo destino (código 3). `open` cruza los reemplazos completos con la etiqueta de dotfiles de la imagen (`profile.dotfile_conflict`), después de `profile.experience_tool` y antes de `mise.lock_missing`.

### Agentes

- **Carpetas:**
  - `user/agents/<agente>/releases/<n>/`, donde `<n>` es un entero creciente, asignado bajo el candado de agentes;
  - `.yoby-version`, dentro de cada versión, con la versión detectada; `agent list` lo lee sin ejecutar Docker;
  - `user/agents/<agente>/current`, un enlace relativo a la versión activa;
  - `user/agents/bin/<agente>`, el envoltorio;
  - `user/agents/runtimes/node/<n>/` y `user/agents/runtimes/node/current`.
- **Comprobaciones previas:** catálogo y `local.toml` válidos, `this_target`, agentes definidos e instalados, permisos de la raíz (`ValidateRootObservation`), Docker, imagen presente o descargada, y contrato. Después crea la raíz y `user/agents/` con `0700` si faltan.
- **Instalación (`AgentInstallStep`):** corre `docker run --rm` de la imagen de experiencia, con `--user uid:gid` y sin entrypoint, con este entorno:
  - `PATH=/usr/local/bin:/usr/bin:/bin`, sin `agents/bin`, para que el instalador de pi no confunda el envoltorio con otra instalación de pi;
  - `HOME` y `YOBY_AGENT_DIR`, en la carpeta de la versión nueva.

  Monta con escritura **solo** esa carpeta, en su ruta absoluta definitiva. Si el agente declara `node`, monta en solo lectura `runtimes/node/current` y antepone su `bin` al `PATH`; Node se instala antes, en su propio paso. Los padres que falten dentro del contenedor los crea Docker como root con `0755`, lo que basta para atravesarlos.

  Después corre `<bin> --version` en otro contenedor efímero, con el mismo entorno, para registrar la versión: el primer `X.Y.Z` de la salida, o, si no hay ninguno, la primera línea recortada a 64 caracteres, o `desconocida`.
  - Si algo falla, el plan borra la carpeta nueva.
  - Si la versión es igual a la activa, la borra y el resultado es `unchanged`.
  - Si no, cambia `current` y borra las versiones anteriores a la previa.
- **Exclusión:** un `flock` bloqueante en `<locks>/<target>-_agentes.lock` serializa `install` y `upgrade`.
- **Envoltorio:** un script `sh` que yoby escribe desde la definición, con cada valor entre comillas simples de POSIX. Hace esto:
  1. crea la carpeta de la sesión con `mkdir -p`;
  2. por cada `links`, crea el padre en `$HOME` y el destino `{identity}/<link>`, que conserva la ruta relativa para que las carpetas de un agente no choquen entre sí, y si el origen no es un directorio real, `ln -sfn`; si es un directorio real, falla con un mensaje claro;
  3. exporta `env`;
  4. ejecuta `current/<bin>` con los `args`.

  `{identity}` es `/persistent/identities/$YOBY_IDENTITY/<agente>`, y compose exporta `YOBY_IDENTITY` con el perfil del workspace. La imagen pone `~/.local/share/yoby/agents/bin` en el `PATH`.
- **Node:** si algún agente instalado declara `node`, yoby instala la última versión LTS que cumple los mínimos, con `mise install` en un contenedor efímero con `MISE_DATA_DIR=runtimes/node/<n>` y un `HOME` y una caché temporales escribibles; mise verifica las sumas de nodejs.org. mise deja los binarios en `<n>/installs/node/<versión>/bin`, y `runtimes/node/current` es un enlace relativo a `<n>/installs/node/<versión>`, así que el `PATH` usa `current/bin`. Conserva la versión anterior, igual que los agentes.
- **Catálogo e incorporados:** `internal/catalog` no conoce los agentes incorporados, para no depender de `internal/agent`. La regla "un agente del catálogo no puede llamarse como uno incorporado" la aplica `commands` en su validador común del catálogo, el que usan `catalog validate`, `init` al clonar y `loadValidCatalog`, y suma sus problemas a los de `catalog.Load` para informarlos juntos (código 3).
- **Resultado mixto:** cuando falla algún agente, el resultado por agente viaja en `error.details` del sobre de error, como pide la interfaz de comandos.
- **Definiciones incorporadas** (spike del 2026-12-03 y revisión de agy; se embeben en yoby):

| Agente | `install` (resumen) | `bin` | Envoltorio |
| :--- | :--- | :--- | :--- |
| claude | `curl -fsSL https://claude.ai/install.sh \| bash` | `.local/bin/claude` | `env`: `CLAUDE_CONFIG_DIR={identity}`, `DISABLE_UPDATES=1`, `DISABLE_AUTOUPDATER=1`, `DISABLE_INSTALLATION_CHECKS=1` |
| codex | instalador oficial con `CODEX_HOME=$YOBY_AGENT_DIR/home`, `CODEX_INSTALL_DIR=$YOBY_AGENT_DIR/bin`, `CODEX_NON_INTERACTIVE=1` | `bin/codex` | `env`: `CODEX_HOME={identity}`; `args`: `-c check_for_update_on_startup=false` |
| agy | `curl -fsSL https://antigravity.google/cli/install.sh \| bash -s -- -d $YOBY_AGENT_DIR/bin` | `bin/agy` | `env`: `AGY_CLI_DISABLE_AUTO_UPDATE=true`; `links`: `.gemini`, `.config/antigravity` |
| opencode | `curl -fsSL https://opencode.ai/v2/install \| bash -s -- --no-modify-path` | `.opencode/bin/opencode` | `env`: `OPENCODE_DISABLE_AUTOUPDATE=1`; `links`: `.config/opencode`, `.local/share/opencode`, `.local/state/opencode`, `.cache/opencode` |
| pi | `curl -fsSL https://pi.dev/install.sh \| sh` con `PI_CODING_AGENT_DIR=$YOBY_AGENT_DIR` | `bin/pi` | `env`: `PI_CODING_AGENT_DIR={identity}`, `PI_SKIP_VERSION_CHECK=1`; `node = ">=22.19"` |

OpenCode usa `links` y no `XDG_*`: exportar esas variables las heredan los comandos que lanza el agente, y mise, git, gh y otros dejan de encontrar su configuración (verificado por agy). La URL de Codex (`chatgpt.com/codex/install.sh`) devolvió 403 a un `curl` en la investigación, y en el spike instaló bien. Si vuelve a fallar, la alternativa es el mismo script en `raw.githubusercontent.com/openai/codex`.

### Publicación

- `.github/workflows/experience.yml` corre en `push` a `main` con `paths: experience/**`, y en etiquetas `experience-v*`. En las etiquetas, GitHub ignora `paths`; el workflow lo deja explícito.
  - Construye cada arquitectura en su runner nativo (`ubuntu-24.04` y `ubuntu-24.04-arm`, gratis en repositorios públicos según agy) y une el manifiesto multiplataforma.
  - Genera la procedencia con `actions/attest-build-provenance`.
  - Permisos del job de publicación: `packages: write`, `id-token: write` y `attestations: write`.
- En una etiqueta, otro job escribe el digest en `internal/experience/published.go` y abre un PR con `gh pr create`. Ese job necesita `contents: write` y `pull-requests: write`.
- **Pasos manuales del usuario en GitHub** (tarea 8.3):
  - habilitar "Allow GitHub Actions to create and approve pull requests";
  - después del primer push, cambiar a **público** el paquete de GHCR, que nace privado aunque el repositorio sea público.

## Risks / Trade-offs

- **[Tamaño de la imagen]** → se mide al construirla en el bloque 1 y se anota en el handoff. Si pasa de lo razonable, se revisan las aplicaciones de Python, que son las más pesadas por sus dependencias.
- **[Instaladores de terceros que cambian]** → cada definición incorporada tiene un test de integración que instala y corre `--version` (con `YOBY_INTEGRATION=1` y red), también con un UID distinto de 1000. Un cambio del proveedor se detecta ahí.
- **[Node de los agentes en los subprocesos de pi]** → el envoltorio antepone el Node de los agentes, y los comandos que pi lanza sin una shell interactiva lo heredan antes que el del proyecto. Se acepta y se documenta; con una shell interactiva, mise vuelve a poner el del proyecto.
- **[El sandbox de Codex dentro del contenedor]** → bwrap puede no tener user namespaces. Se verifica en vivo, y si falla se documenta el ajuste de Codex en el perfil.
- **[Agentes que escriben en su instalación al arrancar]** → el spike solo vio a Kimi escribir en `~/.cache`. Los tests de integración corren cada agente con la carpeta en solo lectura.
- **[Límite de la API de GitHub al regenerar el lockfile]** → `experience/lock.sh` usa `GITHUB_TOKEN` si existe.
- **[El workflow no se puede probar localmente del todo]** → se valida su sintaxis, y la primera publicación es una verificación en vivo del usuario después de hacer push.
