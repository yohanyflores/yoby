# Tasks

> **Reglas para todo el cambio:**
> - Se implementa en una **sesión nueva**, y cada revisión también va en una sesión nueva (decisión del usuario, 2026-12-03).
> - Ningún agente ejecuta `kitty` ni `ghostty` reales. Todo test que pueda lanzar una terminal usa el `PATH` aislado de `internal/cli/isolatedpath_test.go` (AGENTS.md §4).
> - Ningún test borra contenedores, imágenes ni carpetas que no haya creado él mismo. Los de integración usan nombres únicos, limpian por etiqueta y usan una raíz de yoby temporal: nunca tocan `user/agents/` ni `user/identities/` del usuario.
> - La integración reconstruye `localhost/yoby/experience:dev`: no correrla mientras el usuario hace una verificación en vivo.
> - Ningún test inicia sesión en una cuenta. Los logins reales son parte de la verificación en vivo (8.3) y los hace el usuario.
> - En zsh, `"$X:ro"` aplica el modificador `:r` a `$X`: en los comandos, usar `${X}`.

## 1. Documentos

- [x] 1.1 Sumar el ADR-0015 y el ADR-0016 a la tabla de `docs/ARCHITECTURE.md` §6 con "(propuesto)" y a la lista de `AGENTS.md` §1. En `docs/ROADMAP.md`:
  - pasar las referencias al ADR de las lanes de 0015 a 0017;
  - poner los ADRs 0015 y 0016 en la fila de H3b, y el enlace al cambio;
  - mover a H3b las notas que este cambio resuelve.

  Verificar que los enlaces de `proposal.md` y `design.md` apuntan a archivos existentes.

## 2. Imagen de experiencia

- [x] 2.1 `experience/mise/config.toml` con `[tools]` y `[tool_alias]` (backends del diseño), `experience/lock.sh` y el `experience/mise/mise.lock` que genera. Para cada herramienta, comprobar dos cosas:
  - tiene URL y checksum para `linux-x64` y `linux-arm64`;
  - cumple el criterio de confianza del ADR-0016: checksums o firmas del proyecto, o el `digest` del binario en la API de releases de GitHub.

  Anotar en **Hallazgos** lo comprobado de cada una. Una herramienta que no cumple se consulta con el usuario antes de sacarla.
- [x] 2.2 En `experience/Dockerfile`:
  - los paquetes de apt del diseño (con `kitty-terminfo`), `xterm-ghostty` compilado con `tic`, `LANG=C.UTF-8`, y dejar de purgar `curl`;
  - `/home/yoby` y los padres hasta `~/.local/share/yoby` en `0755`;
  - `mise install --system --locked`;
  - Posting y Harlequin (con PostgreSQL y MySQL), desde `experience/python/*.txt` generados con `--universal` y verificados para las dos arquitecturas con `--only-binary :all:`, con `uv` solo en una etapa de construcción.
- [x] 2.3 Shell y defaults:
  - la inicialización de mise, starship, zoxide, atuin, direnv y fzf en `/etc/bash.bashrc` y en `/etc/fish/conf.d/yoby.fish`;
  - los defaults con `merge = "missing"`, con sus fuentes en `/etc/mise/dotfiles/` y el identificador `/yoby-experience`, incluido atuin con su base de datos en `/persistent/state/atuin/`;
  - `~/.local/share/yoby/agents/bin` en el `PATH` de la imagen, y los padres de los montajes de los agentes;
  - las etiquetas `dev.yoby.experience.tools` (completa, con `posting` y `harlequin`) y `dev.yoby.experience.dotfiles`, y el contrato `3`.
- [x] 2.4 `internal/experience`: `ContractVersion = "3"` y `DotfilesLabel` con su lectura. Tests que comparan el `Dockerfile` con `experience/mise/config.toml` (que se copia a `/etc/mise/config.toml`):
  - la etiqueta de herramientas, que es `[tools]` más `git`, `zellij`, `mise`, `posting` y `harlequin`;
  - la etiqueta de dotfiles;
  - el contrato.

  Construir con `experience/build.sh` y anotar en **Hallazgos** el tamaño de la imagen y lo que tardó.
- [x] Tests: internal/experience/experience_test.go
- [x] 2.5 Integración de la imagen:
  - todas las herramientas de la spec en el `PATH` de un panel;
  - los básicos: `python3`, `curl`, `sqlite3`, `ps`, `infocmp xterm-kitty` e `infocmp xterm-ghostty`, y UTF-8;
  - la shell activa en bash con un `~/.bashrc` reemplazado por el perfil, y en fish;
  - un default que no pisa una clave fijada por el perfil;
  - el historial de atuin que sobrevive a `--recreate`.
- [x] Tests: internal/cli/testdata/integration-open/experiencia.txtar
- [x] 2.6 `capas.txtar`: la aserción de la etiqueta (contrato `3` y la lista nueva), y `jq` y `yq` en el perfil, que ahora son herramientas de la experiencia: usar herramientas que no lo sean y mantener el escenario "Misma herramienta en las dos capas" con una de ellas.
- [x] Tests: internal/cli/testdata/integration-open/capas.txtar

## 3. Imagen elegida y descarga

- [x] 3.1 `local.toml` acepta `experience = "main" | "local"` y rechaza otros valores con `config.local_invalid`. En el mismo bloque, `experience = "local"` en el `local.toml` de los `.txtar` de integración y de `e2e_test.go`, para que no dependan de `PublishedImage`.
- [x] Tests: internal/config/config_test.go
- [x] Tests: internal/cli/e2e_test.go
- [x] 3.2 Resolución pura en `internal/experience`: canal → referencia y política de descarga. `PublishedImage` vacía equivale a `local`.
- [x] Tests: internal/experience/resolve_test.go
- [x] 3.3 `ImagePullStep` en `internal/plan`, `docker pull` en `internal/sys/docker` y su ejecución en `internal/sys/local`. Un error de red da `experience.pull_failed`; un daemon caído, `docker.unavailable` (AGENTS.md §4: preguntar al daemon ante un error ambiguo).
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] 3.4 `open`, `project lock` y `profile lock`:
  - validan `local.toml`;
  - resuelven la imagen y la descargan según su política antes de comprobar el contrato;
  - exigen la etiqueta de dotfiles;
  - dan el mensaje de `experience.image_incompatible` según el canal;
  - no crean nada si falla.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lock_test.go
- [x] 3.5 Errores sin Docker real: canal `local` con la imagen ausente (`experience.image_missing`, que sugiere `experience/build.sh`) y canal desconocido en `local.toml`, en `open` y en `project lock`.
- [x] Tests: internal/cli/testdata/script/open-errores.txtar
- [x] Tests: internal/cli/testdata/script/lock-errores.txtar

## 4. Dotfiles del perfil

- [x] 4.1 `internal/catalog` interpreta el `[dotfiles]` de `profile/config.toml` con las reglas del diseño (forma abreviada, `absent`, `track` y `permissions`), y `yoby catalog validate` rechaza una edición y un reemplazo del mismo destino.
- [x] Tests: internal/catalog/validate_test.go
- [x] Tests: internal/cli/testdata/script/validate-dotfiles.txtar
- [x] 4.2 `open` falla con `profile.dotfile_conflict` si el perfil reemplaza un destino de la etiqueta de dotfiles, después de `profile.experience_tool`, antes de `mise.lock_missing` y antes de modificar nada.
- [x] Tests: internal/commands/open_test.go

## 5. Agentes

- [x] 5.1 Catálogo: `agents/<id>.toml` con los campos y las validaciones del ADR-0015 (`install` no vacío, `bin` y `links` relativos, no vacíos, ni `.` ni con `..`, nombres de `env`, `node` e `id` opcional), y `agents/` en las reglas de directorios y archivos. La regla del identificador reservado la aplica `commands` en su validador común: `catalog validate`, `init` al clonar y `loadValidCatalog`.
- [x] Tests: internal/catalog/validate_test.go
- [x] Tests: internal/commands/catalog_test.go
- [x] Tests: internal/cli/testdata/script/validate-agentes.txtar
- [x] 5.2 Slice nuevo `internal/agent`, que es núcleo puro. Contiene:
  - las definiciones incorporadas del diseño;
  - la unión con las del catálogo;
  - el plan de instalación y actualización: carpeta `<n>`, `.yoby-version`, `current`, poda de lo anterior a la previa y deshacer;
  - el plan de Node, que va antes de los agentes que lo requieren;
  - el render de los envoltorios: comillas simples de POSIX, `links` idempotentes, y error si el origen es un directorio real.

  Sumarlo a `internal/archtest` y a la tabla de paquetes.
- [x] Tests: internal/agent/agent_test.go
- [x] 5.3 `AgentInstallStep` y la lectura de la versión, en `internal/plan`, `internal/sys/docker` e `internal/sys/local`:
  - `PATH` limpio;
  - solo la carpeta de la versión nueva con escritura, en su ruta absoluta;
  - Node en solo lectura y antepuesto cuando el agente lo declara.
- [x] Tests: internal/plan/plan_test.go
- [x] Tests: internal/sys/docker/docker_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] 5.4 `internal/commands`:
  - `AgentInstall`, `AgentUpgrade` y `AgentList`, con el orden de comprobaciones de la spec y la raíz y `user/agents/` creadas en `0700`;
  - el `flock` de agentes;
  - los errores `agent.not_found`, `agent.not_installed`, `agent.install_failed` y `target.not_declared`;
  - `upgrade` sin agentes instalados, que termina con código 0;
  - el resultado por agente, que viaja en `error.details` cuando falla alguno;
  - `list` sin Docker.
- [x] Tests: internal/commands/agent_test.go
- [x] 5.5 CLI `yoby agent install|upgrade|list`, con `--json`.
- [x] Tests: internal/cli/testdata/script/agent-errores.txtar
- [x] 5.6 Workspace:
  - `user/agents/` en la estructura;
  - los montajes de `user/agents/` (solo lectura) y de `user/identities/<perfil>/`;
  - `YOBY_IDENTITY` en el entorno de compose;
  - los goldens de `compose.json` actualizados;
  - `open.txtar` y `checkmounts` con los diez montajes.
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/cli/testdata/integration-open/open.txtar
- [x] 5.7 Integración con Docker real y red:
  - instalar cada agente incorporado, también con un UID distinto de 1000;
  - correr `--version` desde un workspace con la carpeta en solo lectura;
  - `upgrade` que conserva la versión anterior;
  - un agente instalado con el contenedor en marcha;
  - `claude update` dentro del workspace sin efecto;
  - la carpeta de la sesión en `user/identities/<perfil>/<agente>/`;
  - `pi` con un proyecto que fija otro Node;
  - un agente del catálogo cuyo instalador intenta escribir fuera de su carpeta y no lo logra.

  El sandbox de Codex dentro del contenedor se anota en **Hallazgos**.
- [x] Tests: internal/cli/testdata/integration-open/agentes.txtar

## 6. Publicación

- [x] 6.1 `.github/workflows/experience.yml` según el diseño: canal `main` con `paths` explícito, `sha-<commit>`, versiones `experience-vN`, runners nativos, procedencia y los permisos de cada job. Validar su sintaxis con `actionlint`, desde su imagen oficial fijada por digest.
- [x] 6.2 `internal/experience/published.go`, que contiene `PublishedImage`, y el job que lo actualiza con un PR al crear una etiqueta (`contents: write`, `pull-requests: write`). El test comprueba que `PublishedImage`, si no está vacía, es una referencia con digest.
- [x] Tests: internal/experience/experience_test.go

## 7. Documentación

- [x] 7.1 `docs/ARCHITECTURE.md`, sin pasar de 2 páginas:
  - el paquete `internal/agent`;
  - la imagen publicada y sus canales;
  - los montajes de los agentes;
  - el flujo de `yoby agent install`;
  - el `open` con la descarga.

  `docs/GLOSARIO.md`: "agente de código" y "canal de la experiencia".
- [x] 7.2 `AGENTS.md` §4, sin pasar de unas 20 líneas:
  - la trampa de zsh con `"$X:ro"`;
  - en la línea de mise: una edición y un reemplazo completo del mismo archivo hacen fallar `mise dot apply`;
  - `useradd -m` deja el home en `0700`: un contenedor con otro UID no lo atraviesa.

## 8. Verificación

- [x] 8.1 Correr `gofmt -l $(git ls-files -co --exclude-standard '*.go')` (vacío), `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`, `YOBY_INTEGRATION=1 go test -count=1 ./...` y `mise exec -- openspec validate experiencia-completa --strict`; anotar los resultados en `handoff.md`.
- [x] 8.2 Revisión independiente del código, en una sesión nueva, por el revisor asignado.
- [x] 8.3 Verificación en vivo, **a cargo del usuario** (hecha el 2026-12-04, con inicio de sesión en los cinco agentes; ver `handoff.md`):
  - con el canal `local`: `yoby open <ws> --recreate` y las herramientas en la ventana de kitty;
  - `yoby agent install claude codex agy opencode pi` e inicio de sesión en cada uno dentro del workspace (agy con la cuenta Gemini Pro, por navegador);
  - la sesión sigue después de `--recreate`;
  - en GitHub: habilitar "Allow GitHub Actions to create and approve pull requests";
  - después del push a `main`, cambiar a público el paquete de GHCR y probar `experience = "main"`;
  - crear la etiqueta `experience-v1`, comprobar la imagen de las dos arquitecturas con `gh attestation verify` y revisar el PR que fija su digest.

  El implementador deja los pasos en `handoff.md` y en el chat, y se detiene hasta que el usuario lo confirme.
- [x] 8.4 Correcciones pedidas por el usuario tras la 8.3 (2026-12-04), sin cambio de requisitos: `profile.experience_tool` dice «quítala» con una herramienta y «quítalas» con varias, y `open`, `agent install|upgrade` y `project|profile lock` avisan «Descargando la imagen de la experiencia <ref>…» en la salida de error estándar antes de descargarla (no con `--json`).
- [x] Tests: internal/commands/open_test.go
- [x] 8.5 Revisión independiente de 8.4, en una sesión nueva, por el revisor asignado.

## 9. Cierre

- [x] 9.1 Estados de los ADRs al archivar (solo con la autorización del usuario):
  - ADR-0015 y ADR-0016 → `Aceptado`;
  - ADR-0005 → `Aceptado · Reemplazado en parte por ADR-0014 y ADR-0016`;
  - ADR-0013 sin cambio de estado, porque el contrato `3` lo amplía el ADR-0016.

  Quitar "(propuesto)" en `docs/ARCHITECTURE.md` §6 y en `AGENTS.md` §1.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
