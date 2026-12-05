# Handoff: experiencia-completa

## Estado
- **Tarea:** cambio **archivado** el 2026-12-04 en `openspec/changes/archive/2026-12-04-experiencia-completa/`, con autorización del usuario. Specs sincronizadas: `agentes` (nueva, 15 requisitos), `capas` (+2, 1 modificado), `catalogo` (+4, 3 modificados), `experiencia` (+10, 3 modificados, 1 quitado) y `workspaces` (+1, 4 modificados); `openspec validate --specs` 9/9. En `main`, sin commitear: lo revisa y commitea el usuario.
- **Agente y fecha:** claude-code/opus-5.5:implementador, 2026-12-04. (8.5 la aprobó agy:revisor, Ronda 3.)
- **Verificación de Ronda 3 (2026-12-04):** `gofmt -l` vacío, `go vet ./...`, `CGO_ENABLED=0 go build ./...` y `go test -count=1 ./...` en verde; `mise exec -- openspec validate experiencia-completa --strict` válido (integración opcional no re-ejecutada).
- **Verificación de Ronda 2 (2026-12-04):** `gofmt -l` vacío, `go vet ./...`, `CGO_ENABLED=0 go build ./...` y `go test -count=1 ./...` en verde; `mise exec -- openspec validate experiencia-completa --strict` válido. Sin integración (para no interferir con la verificación en vivo del usuario sobre `localhost/yoby/experience:dev`).
- **Verificación de las correcciones por el implementador (2026-12-04):** integración solo de `experiencia.txtar` (`TMPDIR=/var/tmp YOBY_INTEGRATION=1 … -run 'TestIntegrationOpen/scripts/experiencia$'`) en verde; `agentes.txtar` no se volvió a correr (las correcciones no cambian a los incorporados).
- **Verificación 8.1 (2026-12-04):** `gofmt`, `vet`, build y `go test` en verde; la integración completa con `TMPDIR=/var/tmp`, en verde salvo un fallo de red transitorio (`pi.dev`) que pasó al repetir `agentes`; `openspec validate --strict` válido.

## Roles
- **Planificador:** claude-code/opus-5.5.
- **Implementador:** claude-code/opus-5.5, **en una sesión nueva** (decisión del usuario, 2026-12-03).
- **Revisor:** agy, asignado por el usuario el 2026-12-04. **Cada revisión, de la planificación o del código, va en una sesión nueva.**

## Próximo paso
1. ~~**Usuario (8.3), verificación en vivo**~~ **hecha** (detalle abajo):
   - con `experience = "local"` en `local.toml`: `experience/build.sh`, `yoby open <ws> --recreate` y las herramientas en la ventana de kitty;
   - `yoby agent install claude codex agy opencode pi`, e iniciar sesión en cada uno dentro del workspace (agy con la cuenta Gemini Pro, por navegador);
   - ~~la sesión sigue después de `--recreate`~~ hecho: el login de Codex sobrevive (usuario, 2026-12-04);
   - ~~Codex: `sandbox_mode = "danger-full-access"`~~ hecho y funciona (ver Hallazgos);
   - en GitHub: habilitar "Allow GitHub Actions to create and approve pull requests" (no se pudo comprobar por API sin autenticación; lo confirma el usuario);
   - ~~push a `main` y paquete público~~ hecho: el usuario commiteó y empujó `f45be5d`; el run 47431875675 de `experience` quedó en verde (build amd64/arm64, merge, pin omitido) y `ghcr.io/yohanyflores/yoby-experience:main` se baja sin autenticación (índice con amd64 y arm64). Con `experience = "main"`, `yoby open mig --recreate` usa la imagen de GHCR y `lazygit` y `codex` funcionan (usuario, 2026-12-04);
   - ~~etiqueta `experience-v1` y attestation~~ hecho (2026-12-04): el usuario empujó la etiqueta; el run 47457030136 quedó en verde (build amd64/arm64, merge, pin). El índice `experience-v1` (`sha256:14976d1a…0e75e`) tiene amd64 (`sha256:3a42634a…`) y arm64 (`sha256:e937d4ca…`) y se baja sin credenciales. `gh attestation verify oci://…:experience-v1 --repo yohanyflores/yoby` sale con 0: el sujeto es el digest del índice, firmado por `experience.yml@refs/tags/experience-v1` (hay que correrlo fuera del sandbox de Claude Code, que no deja escribir `~/.sigstore`);
   - ~~PR #1~~ hecho: el workflow lo abrió (`experience/pin-experience-v1`, solo cambia `PublishedImage` al digest del índice, que coincide con el de GHCR) y el usuario lo fusionó (`3b0a8a9`). Con yoby reconstruido y sin `experience` en `local.toml`, `yoby open mig --recreate` usa `ghcr.io/yohanyflores/yoby-experience:experience-v1` (usuario, 2026-12-04). Inicio de sesión confirmado por el usuario en los cinco: Codex, Claude, agy, opencode y pi. **8.3 cerrada por el usuario (2026-12-04).**
2. ~~**Revisor (8.5), en una sesión nueva:**~~ **aprobada** (Ronda 3, 2026-12-04, 0 P1, 0 P2, 1 P3).
3. ~~**Implementador (cierre final)**~~ hecho: specs sincronizadas y cambio archivado el 2026-12-04 (el enlace de H3b en `docs/ROADMAP.md` ya tiene esa fecha). Queda que el usuario revise y commitee en `main`.

## Hallazgos
- **Verificación en vivo (8.3, 2026-12-04, usuario):** `yoby open mig --recreate` con la imagen local: `lazygit`, `yazi` y `harlequin` funcionan. `jq --version` da 1.7.1 porque el proyecto `migracion` lo fija (capa del proyecto sobre la de la experiencia, como dice la spec). El perfil del usuario fijaba `jq = "1.6"` y `open` lo rechazó con `profile.experience_tool`, como se esperaba; el usuario lo quitó y regeneró el lock. → nada que promover.
- **8.3, agentes (2026-12-04, usuario):** `yoby agent install claude codex agy opencode pi` instaló Node 26.14.0, claude 2.1.337, codex 0.174.0, agy 1.5.24, opencode 2.4.4 y pi 1.8.0, y los cinco responden `--version` dentro de `mig` sin recrear el contenedor. → nada que promover.
- **Harlequin avisa del locale** (`System Locale Not Set`) porque la imagen usa `LANG=C.UTF-8`; funciona igual. Se podría apagar con un default de la experiencia (opción `locale` de su configuración, ver `harlequin/cli.py`). → `docs/ROADMAP.md` («Próxima versión de la experiencia», decisión del usuario: `experience-v2`).
- **La descarga de la imagen no daba señal** (usuario, 2026-12-04): con `experience-v1`, `yoby open mig --recreate` pasó cerca de un minuto en silencio, porque `ensureExperienceImage` descarga con `docker pull --quiet` antes del primer mensaje de `open`. → corregido en 8.4 (decisión del usuario: antes de archivar): `imageDeps.progress` escribe «Descargando la imagen de la experiencia <ref>…» antes del pull; `open`, `agent install|upgrade` y `project|profile lock` lo reciben de `App.progress()` (stderr, nil con `--json`). `ProfileLock` pasó a recibir `ProfileLockOptions`. Test: `TestOpen…/inspecciones de la imagen` comprueba el orden aviso → pull y el texto.
- **Mensaje de `profile.experience_tool` en plural** aunque fuera una sola herramienta. → corregido en 8.4: «quítala»/«quítalas»; test `TestOpenMiseLayerChecks`.
- **Herramientas de la experiencia (tarea 2.1, 2026-12-04):** las 43 de `experience/mise/config.toml` tienen URL y checksum para `linux-x64` y `linux-arm64` en `mise.lock`. Criterio de confianza: en las 42 alojadas en GitHub, el checksum del lock coincide con el `digest` de la API de releases (comprobado con `gh api` sobre cada `url_api`); glab (GitLab) coincide con el `checksums.txt` de su release v1.135.0. `neovim` va con alias a `aqua:neovim/neovim`, porque el registro lo resuelve primero con vfox. → pendiente (nada que promover).
- **Imagen completa (tarea 2.4, 2026-12-04):** `experience/build.sh` tardó unos 2 min con la base ya descargada; la imagen ocupa 2,64 GB en disco y 660 MB comprimida (`docker image ls`). Lo más pesado son las herramientas de mise; medir de nuevo con `docker image ls localhost/yoby/experience:dev`.
- **lazygit 0.67** ya no usa `git.paging.pager`: el visor va en la lista `git.diffRenderers` (`type: stdinFilter`, `command`). Con el esquema viejo, lazygit migra y reescribe el archivo, y el `merge = "missing"` no se estabilizaría.
- **`mise lock` de un proyecto** con la imagen nueva no mete las herramientas de `/etc/mise/config.toml` en su lockfile (comprobado con `tokei`).
- **Sandbox de Codex en el contenedor (5.7, 2026-12-04):** `codex sandbox linux -- echo` falla con `bwrap: No permissions to create a new namespace`: el seccomp por defecto de Docker no permite user namespaces sin privilegios. El contenedor ya aísla; el ajuste va en el perfil (`sandbox_mode = "danger-full-access"` en la configuración de Codex). **Confirmado por el usuario en vivo (8.3, 2026-12-04)** con el mismo error; el ajuste va en `/persistent/identities/<perfil>/codex/config.toml` (línea al principio del archivo), como prevé `design.md`. **El ajuste funciona:** con esa línea, `/status` de Codex muestra `Permissions: Custom (danger-full-access, Ask for approval)` (usuario, perfil `prueba`). → promovido a ADR-0015 (Consecuencias).
- **La integración de agentes ocupa unos 4 GB en `TMPDIR`** (cinco agentes, Node, el Node 18 del proyecto, una actualización y la instalación con UID 1234). Con `/tmp` en tmpfs de 7,7 GB se llenó (`No space left on device`); se corre con `TMPDIR=/var/tmp`, que es una ruta corta en disco (los sockets necesitan ≤ 108 bytes). → test: `requireIntegrationTempSpace` en `internal/cli/open_integration_test.go` falla antes de construir si TMPDIR tiene menos de 5 GB libres y sugiere `TMPDIR=/var/tmp` (es propio de la integración, no va a §4, que está en su tope).
- **Node 26 necesita `libatomic1`** (5.7, 2026-12-04): `mise install node@lts` instaló 26.14.0 y su `node` no arrancó (`libatomic.so.1: cannot open shared object file`). Se agregó `libatomic1` a los paquetes de apt de la imagen y a `design.md`. Afecta también al Node que fije un proyecto. → promovido: comentario en `experience/Dockerfile` y test `agentes.txtar` (los agentes de Node arrancan).
- **`useradd -m` deja el home en 0700** (verificado por agy en la planificación) → promovido a AGENTS.md §4 (tarea 7.2).
- **Workflow (6.1):** acciones fijadas por SHA (resueltas con `gh api` el 2026-12-04); validado con `rhysd/actionlint:1.7.12@sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667` (`-no-color`, sin errores). No se puede probar del todo en local: la primera publicación es parte de la 8.3.
- **ARCHITECTURE.md** pasó de unas 1900 a unas 2300 palabras (`wc -w`); el revisor decide si sigue en 2 páginas.
- **Test de PTY y starship:** `pty_here_and_attach_detach` esperaba `yoby@` (el prompt de bash por defecto); con starship el prompt cambia. Ahora espera la carpeta del panel (`/workspace/repositories`). → test `internal/cli/open_integration_test.go`.
- **La imagen de uv es distroless:** no corre `uv pip compile` sola; `lock.sh` la monta (`--mount type=image`) sobre la base de Debian.
Spikes del 2026-12-03, con mise 2026.12.1 sobre `localhost/yoby/experience:dev`:
- **Herramientas de la experiencia:** `mise lock` en un contenedor efímero fija URL y checksum para amd64 y arm64; para aqua y github el checksum viene de `mise-versions`. `mise install --system --locked` instala al construir en `/usr/local/share/mise/installs`. Con `user/mise/` vacío montado, las herramientas se activan, `install --locked` no las reinstala y un proyecto puede fijar otra versión, que se instala en `user/mise/`. El usuario no puede escribir en la carpeta del sistema. → ADR-0016.
- **Bug de H3a corregido aparte** (fast-track `e844fc2`): `COPY --chmod=0644` creaba `/etc/mise` sin el bit de ejecución, y mise ignoraba la capa de la experiencia. → test `TestDockerfileCopyChmodTargetsExistingDirs` y `capas.txtar`.
- **Dotfiles:** `block` no es un modo de mise sino una entrada de edición (`"<archivo>/<id>" = { block = … }`), idempotente. Una edición y un reemplazo completo (symlink) del mismo archivo dan `target is a symlink; edit the real file instead`, y el segundo `apply` falla. → ADR-0016 y promovido a AGENTS.md §4 (tarea 7.2).
- **Agentes:** los instaladores oficiales de claude 2.1.336, codex 0.174.0, agy 1.5.23, opencode v2.4.4, pi 1.8.0 (con Node 24) y kimi 2.9.0 funcionan en un contenedor efímero con un home desechable, y sus binarios corren desde un montaje de solo lectura. Ocupan unos 1,95 GB en total.
  - Claude y Codex dejan enlaces absolutos, así que el montaje va en la misma ruta.
  - Kimi extrae módulos nativos en `~/.cache/kimi-code`, que es efímero.
  - **agy:** el login es una URL más un código pegado, y funciona en el contenedor. Sin keyring, guarda la sesión en `~/.gemini/antigravity-cli/antigravity-oauth-token` (0600). Sobrevive a recrear el contenedor; el usuario lo verificó con su cuenta y `agy usage`.
  - → ADR-0015 y la tabla del diseño.
- **Investigación de instaladores** (lectura de fuentes primarias):
  - Codex ata su instalación a `CODEX_HOME` y su autoactualización solo se apaga por config (`-c check_for_update_on_startup=false`).
  - OpenCode v2 no verifica integridad y usa una ruta fija `$HOME/.opencode/bin`.
  - Pi no permite fijar versión con su instalador y su `pi update` poda versiones.
  - agy no permite fijar versión.
  - Los updaters oficiales podan versiones sin ver los procesos de otros contenedores. Por eso yoby reinstala al lado y conserva la anterior. → ADR-0015.
- **Trampa de zsh:** en `"$S/A:$A:ro"`, zsh aplica el modificador `:r` y el montaje terminó en `…/agentso` y con escritura. Hay que usar `${A}`. → promovido a AGENTS.md §4 (tarea 7.2).
- **Evaluación de agentes** (investigación del 2026-12-03, fuentes primarias, sin instalar):
  - Ningún candidato nuevo tiene evidencia independiente de igualar a Claude Code con menos tokens. La fuente es Artificial Analysis Coding Agent Index v2.1, con Terminal-Bench 4.1, HarnessTax y arXiv 2610.04433.
  - Kimi Code con K3.1 Pro gasta unas 4,7 veces más tokens que Claude Code con Fable 5.2 Medium, por el mismo costo.
  - Pi es el arnés más liviano a igual modelo.
  - Kimi CLI (el viejo) está archivado desde el 2026-09-22.
  - Cursor pasó a llamarse Grok Build el 2026-11-30.

## Decisiones menores
- **ROADMAP (tarea 1.1, implementador):** las notas de H3b resueltas por este cambio (regla de `block`, sesión de los agentes y `apt` sin versiones) se quitaron de "Notas", porque la fila de H3b ya enlaza el cambio y los ADRs que las deciden.
- **uv en la construcción (implementador):** se monta con `RUN --mount=type=bind,from=uv` desde una etapa `FROM …uv… AS uv`; nunca queda en la imagen. Las versiones de primer nivel de Python se fijan en `experience/python/<app>.in`, y `lock.sh` también regenera los `.txt`.
- **Canal en los tests (tarea 3.1):** los arneses de `e2e_test.go` y de integración escriben `local.toml` con `experience = "local"` antes de cada script; `target add` e `identity add` conservan el resto. `identity-add.txtar` pasó de `! exists local.toml` a `! grep identities`.
- **`DefaultImageRef` → `LocalImageRef`** (tarea 3.2): ya no es la imagen por defecto. `experience.Resolve(canal, publicada)` recibe la imagen publicada para que los tests la cambien; `commands` la toma de `experience.PublishedImage`.
- **Imagen común a los comandos (tarea 3.4):** `internal/commands/image.go` (`ensureExperienceImage`) resuelve, descarga como plan con `ImagePullStep` y comprueba contrato, herramientas y etiqueta de dotfiles; lo usan `open` y `lock`, y lo usará `agent`. `lock` ahora carga y valida `local.toml`.
- **Dotfiles del perfil (bloque 4):** `internal/catalog/dotfiles.go` clasifica cada entrada; `~` se expande a `/home/yoby` (`catalog.DotfilesHome`) para comparar. Una edición sin `/<id>` en la clave es un problema de validación. `merge = false` no cuenta como edición.
- **Diseño de los agentes (5.1–5.2, implementador):**
  - `catalog.LoadReservingAgents(dir, reservados)`: el catálogo rechaza los identificadores incorporados sin conocerlos; `commands.loadCatalog` es el validador común (validate, init al clonar, `loadValidCatalog`).
  - `internal/agent` tiene borde de solo lectura (`observe.go`) y núcleo puro. Pasos nuevos: `AgentInstallStep` (también instala Node con `mise install node@lts` y `MISE_DATA_DIR`) y `AgentVersionStep`, que guarda la salida de `--version` en `<versión>/.yoby-version-output`; `commands` la interpreta con `agent.ParseVersion` y el plan de activación la borra. `SymlinkStep.Replace` cambia `current` de forma atómica.
  - El `--version` corre con `HOME=/tmp` (la carpeta de la versión va en solo lectura), para que un agente que escribe en su home al arrancar no falle por eso.
  - El envoltorio exige `YOBY_IDENTITY` y falla con un mensaje claro si falta.
  - Bajo el candado de los agentes se vuelve a observar cada agente, también en `upgrade`: si otro proceso actualizó mientras tanto, la versión nueva se numera después de la suya (`TestAgentUpgradeReobservesUnderLock`).
  - `agent install` de un agente ya instalado informa `unchanged` y sugiere `yoby agent upgrade`; Node aparece en el resultado (`node`) solo si se instaló o actualizó.
- **Versiones de `[tools]` fijadas** en `config.toml` (no `latest`), para que `lock.sh` sea idempotente y un cambio de versión se vea en el diff.
Todas las tomó el usuario en la conversación del 2026-12-03, salvo que diga otra cosa:
- **Un solo cambio** para H3b, aunque se le propuso partirlo.
- **Herramientas:** todas las de yobydev, más ast-grep, gitleaks, difftastic, watchexec, btop, hyperfine, gh, glab, curl y sqlite3.
  - TUIs: atuin, lazysql, gh-dash, csvlens, jnv, Hurl, Slumber, Posting y Harlequin (con PostgreSQL y MySQL).
  - SQL Server se cubre con lazysql; Oracle queda para la capa de su proyecto.
  - Quedan fuera, por no tener checksums: mergiraf y jless.
- **Criterio de confianza** (ajustado el 2026-12-04, después de la revisión): entra una herramienta si su proyecto publica checksums o firmas, o si su binario está en una release oficial de GitHub con el sha256 que GitHub publica (`digest` de la API, comprobado para yazi, btop, difftastic, resvg y fish). Siguen fuera mergiraf (Codeberg, sin hash) y jless (release de 2023, sin hash).
- **Rescatadas con el criterio nuevo** (2026-12-04): fx, lnav, dua y ATAC.
- **`python3` de Debian** como lenguaje de script general, sin pip ni venv.
- **gh y glab:** el binario va en la experiencia, y la sesión por identidad.
- **Agentes:**
  - Se instalan siempre con su método oficial, nunca vía mise ni aqua, y estar en el registro de mise no es una ventaja.
  - La primera instalación trae la última versión, y después actualizar es decisión del usuario, por máquina.
  - `upgrade` no recibe versión: actualiza todos o uno.
  - La sesión básica por (perfil, agente) entra en H3b.
  - agy solo con la cuenta Gemini Pro del usuario, por navegador, sin API key.
  - Node, solo si un agente lo requiere, junto a los agentes.
- **Sexto agente:** queda abierto. H3b deja el mecanismo para definir agentes propios, y la medición (el mismo modelo en varios arneses, sobre los repos del usuario) va después de H3b.
- **Publicación:** GHCR público.
  - El canal `main` sale con cada merge que toque `experience/`.
  - Las versiones salen con cada tag `experience-vN` y yoby las fija por digest.
  - `local.toml` tiene `experience = "main" | "local"`.
- **Dotfiles:** la experiencia configura la shell en `/etc` y aplica sus defaults con `merge = "missing"`. El perfil usa `block`/`line`, después `merge`, y el reemplazo completo como último recurso; yoby valida los choques.
- **Numeración de ADRs** (decisión del planificador): ADR-0015 para los agentes y ADR-0016 para la publicación y los dotfiles. Las lanes pasan al ADR-0017 (tarea 1.1).
- **Contrato de la imagen:** sube a `3`, porque yoby pasa a depender de la etiqueta de dotfiles, de los envoltorios en el `PATH` y de los padres de los montajes de los agentes. Decisión del planificador.
- **Imagen sin publicar todavía** (decisión del planificador): mientras `PublishedImage` esté vacía, el canal por defecto se comporta como `local`.

## Descartado
- **Agentes en la imagen o vía mise/aqua:** contradice el ADR-0001 y la decisión del usuario.
- **Cambiar `HOME` para agy:** git y ssh leerían otra configuración. Se enlazan `~/.gemini` y `~/.config/antigravity` a la identidad.
- **Usar `claude update` o `pi update` para actualizar:** podan versiones en uso en otros contenedores.
- **Una sola etiqueta móvil en GHCR:** actualizaría sin decisión del usuario.
- **Verificar la attestation desde yoby:** queda fuera de H3b.

## Preguntas para el usuario
- (ninguna) El CLI de Rundeck lo decidió el usuario: va en `experience-v2` (`docs/ROADMAP.md`, «Próxima versión de la experiencia»); necesita Java 17 o superior.

## Revisiones de la planificación
- **Ronda 1** (agy, 2026-12-04, en una sesión nueva): cambios requeridos (6 P1, 5 P2, 4 P3), verificados en contenedores efímeros.
  - Temas: `/home/yoby` en `0700` con otro UID; el `PATH` del instalador de pi y Node; las `XDG_*` de OpenCode; el terminfo de kitty y ghostty; resvg, fish y la etiqueta de herramientas; la seguridad de los agentes; el criterio de confianza; las specs vigentes de canales y descarga; los permisos de GitHub y el GHCR privado; los huecos de `yoby agent` y los tests rotos; las wheels de Python; el Node de pi en los subprocesos; los casos borde de dotfiles; el esquema de los agentes; el historial de atuin.
  - El planificador corrigió todos. El usuario decidió el criterio de confianza.
- **Ronda 2** (agy, 2026-12-04, en una sesión nueva): confirmó resueltos los 15 de la ronda 1. Dejó 1 P1, 3 P2 y 1 P3, casi todos contradicciones introducidas por las correcciones. Cambios requeridos.
- **Ronda 3** (agy, 2026-12-04, en una sesión nueva): **aprobado** (0 P1, 0 P2, 0 P3). Verificadas las 5 correcciones de la ronda 2 en `specs/agentes/spec.md`, `specs/catalogo/spec.md`, `design.md`, `tasks.md`, ADR-0015 y ADR-0016, sin contradicciones nuevas; `openspec validate experiencia-completa --strict` válido. Listo para commitear la planificación y empezar la implementación (tarea 1.1).

## Respuesta del planificador a la ronda 2
claude-code/opus-5.5:planificador, 2026-12-04. Los cinco eran reales; se corrigieron así:
- **P1 (Docker en `agent upgrade` sin agentes):** se separa el requisito «Docker solo cuando hace falta». Docker y la imagen se comprueban solo si queda algún agente por instalar o actualizar. → spec `agentes`, con escenarios «Todo ya instalado» y «Agente ya instalado» sin Docker.
- **P2 (`sed` de `xterm-ghostty`):** sin el `1`, como verificó agy. → `design.md`.
- **P2 (identificador reservado):** la regla va en el validador común de `commands`, que usan `catalog validate`, `init` al clonar y `loadValidCatalog`, y suma sus problemas a los de `catalog.Load`. → `design.md`, tarea 5.1.
- **P2 (tarea 2.6 adelantada):** la 2.6 queda solo con `capas.txtar`. `experience = "local"` en los tests pasa a la 3.1, y los diez montajes, a la 5.6. → `tasks.md`, `design.md`.
- **P3 (precisiones):**
  - Node, con `MISE_DATA_DIR`, una caché temporal y `current` → `<n>/installs/node/<versión>`;
  - `links` conserva la ruta relativa dentro de `{identity}`;
  - `bin` y `links` rechazan la cadena vacía y `.`;
  - la redacción de la tarea 2.4 y la del ADR-0016.
  - → `design.md`, spec `catalogo`, ADR-0015 y ADR-0016.

## Revisión del código — Ronda 1
- **Revisor y fecha:** agy:revisor, 2026-12-04.
- **Veredicto:** **cambios requeridos** (0 P1, 4 P2, 3 P3).
- **Verificación ejecutada:**
  - `gofmt -l $(git ls-files -co --exclude-standard '*.go')`: vacío.
  - `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`: todo en verde (incluye `archtest`).
  - `mise exec -- openspec validate experiencia-completa --strict`: válido.
  - `TMPDIR=/var/tmp YOBY_INTEGRATION=1 go test -count=1 -run 'TestIntegrationOpen/scripts/(experiencia|open|capas)$' ./internal/cli` y `TestIntegrationOpen/pty_here_and_attach_detach`: todo en verde (no se re-corrió `agentes.txtar` de ~4 GB; se verificaron también en vivo `harlequin` con adaptadores `postgres`/`mysql`, `posting`, `mise dot apply` y `docker buildx imagetools inspect`).
- **P1:** ninguno.
- **P2:**
  1. `internal/commands/agent.go:381-395`, `internal/commands/agent.go:443-449`: si falla la actualización de Node en `yoby agent upgrade` pero el Node previo aún satisface el mínimo y los agentes terminan bien, `failed` solo revisa `result.Agents` y el comando sale con código 0 (`ok: true` en `--json`) aunque `result.Node.Status == "failed"` e imprime `node: falló: …`.
  2. `internal/agent/wrapper.go:41-51`, `internal/catalog/agents.go:71-83`, `internal/catalog/agents.go:142-151`: `ValidateAgentPath` acepta `links` con `/` final (p. ej. `links = [".mi-agente/"]`), pero `RenderWrapper` no limpia `l`: `path.Dir(".mi-agente/")` da `".mi-agente"`, crea el directorio real con `mkdir -p` y acto seguido falla en `[ -d … ] && [ ! -L … ]` (y en POSIX `test -L ruta/` con `/` final siempre devuelve falso). Limpiar con `path.Clean` al parsear (y/o en `RenderWrapper`) o rechazar `/` final.
  3. `internal/agent/layout.go:51,65,71`, `internal/agent/builtin.go:5`, `internal/commands/entities.go:426-428`: `agents/bin.toml` y `agents/runtimes.toml` pasan la validación (`LoadReservingAgents` solo reserva `BuiltinIDs`), pero sus carpetas `user/agents/<id>` colisionan con `user/agents/bin/` (en el `PATH`) y `user/agents/runtimes/` (Node). Reservar también `bin` y `runtimes` (o aislar los agentes en su propia subcarpeta).
  4. `internal/catalog/dotfiles.go:83-90`: `parseDotfiles` solo rechaza una edición sin `/<id>` cuando `i <= 0`; `"~/.bashrc" = { block = … }` tiene `i == 1` (deja `target = "~"` → `/home/yoby`) y `"~/.bashrc/" = { block = … }` tiene identificador vacío (`i == len(key)-1`). Además, el `return` temprano en la línea 86 corta la acumulación de problemas.
- **P3:**
  1. `internal/commands/image.go:45-66`: `ensureExperienceImage` descarta el `id` de la línea 46 y vuelve a llamar `deps.inspect` en la línea 63 aunque no haya habido `pull` (y con `PullAlways` inspecciona antes del `pull` sin necesitarlo).
  2. `internal/commands/open.go:580-582`: el mensaje de `profile.dotfile_conflict` sugiere `merge = true` sin mencionar el sufijo `/<id>`; verificado con mise 2026.12.1 que `merge = true` sin `/<id>` se ignora con aviso.
  3. `internal/cli/testdata/integration-open/experiencia.txtar:31-44`: comprueba `command -v harlequin` sin verificar sus adaptadores `postgres`/`mysql` ni `less` (verificados en vivo: ambos presentes).
- **`docs/ARCHITECTURE.md` (consulta de `handoff.md:38`):** 2295 palabras (159 líneas), sigue siendo un mapa estructural sin deriva a tutorial y encaja en el límite de 2 páginas densas; solo evitar engordar más las celdas de las tablas en cambios futuros.

## Respuesta del implementador a la Ronda 1
claude-code/opus-5.5:implementador, 2026-12-04. Los siete eran reales; cada corrección tiene su test:
- **P2.1 (Node que falla en `upgrade`):** un Node con estado `failed` entra en la lista de fallos, así que el comando sale con `agent.install_failed` aunque los agentes se actualicen con el Node anterior. → `internal/commands/agent.go`; test «Node que falla al actualizar» en `TestAgentUpgrade`.
- **P2.2 (`links` con `/` final):** el catálogo guarda `bin` y `links` limpios (`path.Clean`), y el envoltorio limpia cada enlace como defensa. Se comprobó que el test nuevo del envoltorio falla sin la corrección. → `internal/catalog/agents.go`, `internal/agent/wrapper.go`; tests en `validate_test.go` y en `TestRenderWrapper`. La spec `catalogo` dice que quedan normalizados.
- **P2.3 (identificadores `bin` y `runtimes`):** se reservan, y también **`agent`**, que agy no nombró: `user/identities/<perfil>/agent/` es la carpeta del agente SSH (`target.IdentityAgentDir`), y un agente con ese nombre guardaría su sesión ahí. `agent.ReservedIDs()` devuelve cada identificador con su motivo, y `catalog.LoadReservingAgents` recibe ese mapa. → `internal/agent/builtin.go` y `layout.go`; test en `TestCatalogReservedAgentIDs`, que también comprueba que los nombres coinciden con las rutas reales. **Spec `catalogo`:** requisito nuevo, «Identificadores reservados de los agentes», con el escenario `agents/bin.toml`.
- **P2.4 (clave de una edición):** se rechaza una edición sin identificador (`/` final) o cuyo archivo sea el home o la raíz (`"~/.bashrc"`, `"./x"`, `"/home/yoby/m"`), y se acumulan todos los problemas. → `internal/catalog/dotfiles.go`; test en `TestValidateProfileDotfiles`.
- **P3.1:** `ensureExperienceImage` inspecciona una vez si la imagen está presente, una vez después de descargarla, y nunca antes de descargar en el canal `main`. → `internal/commands/image.go`; test «inspecciones de la imagen» en `TestOpenExperienceChannels`.
- **P3.2:** el mensaje de `profile.dotfile_conflict` muestra la forma `"<archivo>/<id>" = { source = …, merge = true }`. → `internal/commands/open.go`.
- **P3.3:** `experiencia.txtar` comprueba `less` y los adaptadores `postgres` y `mysql` de Harlequin, a partir de los entry points de su entorno.

## Revisión del código — Ronda 2
- **Revisor y fecha:** agy:revisor, 2026-12-04.
- **Veredicto:** **aprobado** (0 P1, 0 P2, 0 P3).
- **Verificación ejecutada:**
  - `gofmt -l $(git ls-files -co --exclude-standard '*.go')`: vacío.
  - `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`: todo en verde (sin correr integración, para no pisar la imagen local del usuario).
  - `mise exec -- openspec validate experiencia-completa --strict`: válido.
- **Correcciones verificadas (todas resueltas con sus tests):**
  - **P2.1 (`internal/commands/agent.go:381-399`):** un `result.Node` con `agent.StatusFailed` entra en `failed` y hace salir al comando con `agent.install_failed` y `result` en `details`, aunque los agentes se actualicen con el Node previo (`TestAgentUpgrade/Node_que_falla_al_actualizar`).
  - **P2.2 (`internal/catalog/agents.go:144-157`, `internal/agent/wrapper.go:44,63`):** `parseAgent` limpia `bin` y `links` con `path.Clean` y `RenderWrapper` vuelve a limpiar cada enlace (y usa `path.Join` para `bin`); cubierto por `validate_test.go:974-983` y `TestRenderWrapper/enlace_con_barra_final`.
  - **P2.3 (`internal/agent/builtin.go:11-21`, `internal/agent/layout.go:36-45`, `internal/catalog/load.go:86`, `internal/catalog/agents.go:163-177`, `internal/commands/entities.go:426-428`):** `agent.ReservedIDs()` reserva los 5 incorporados más `bin`, `runtimes` y `agent` (carpeta del agente SSH en `user/identities/<perfil>/agent/`); todo comando carga el catálogo mediante `loadCatalog` → `LoadReservingAgents`. Cubierto por `TestCatalogReservedAgentIDs`, que además cruza los nombres reservados contra las rutas reales de `Layout` y `target.Resolved.IdentityAgentDir`.
  - **P2.4 (`internal/catalog/dotfiles.go:84-109`):** `parseDotfiles` rechaza ediciones sin identificador (`/` final) o cuyo destino normalizado sea el home, `/` o `.` (`isDotfileDir`), y acumula todos los problemas con `continue`; cubierto por `TestValidateProfileDotfiles/ediciones_sin_archivo_o_sin_identificador`.
  - **P3.1 (`internal/commands/image.go:45-70`):** `ensureExperienceImage` inspecciona una sola vez cuando la imagen ya existe, una sola vez después de descargarla, y omite la inspección previa con `PullAlways`; cubierto por `TestOpenExperienceChannels/inspecciones_de_la_imagen`.
  - **P3.2 (`internal/commands/open.go:579-583`):** el error `profile.dotfile_conflict` indica la sintaxis completa `"<archivo>/<id>" = { source = …, merge = true }`; cubierto por `open_test.go:1102-1108`.
  - **P3.3 (`internal/cli/testdata/integration-open/experiencia.txtar:39-43`):** verifica `less --version` y los entry points `postgres` y `mysql` en `/opt/yoby/python/harlequin/bin/python` (coincide con `experience/Dockerfile:126-128`).
- **Spec `catalogo` («Identificadores reservados de los agentes» y normalización en «Definiciones de agentes»):** coherente con el código, `openspec/specs/catalogo/spec.md`, `specs/agentes/spec.md`, `design.md`, ADR-0004 y ADR-0015, sin contradicciones nuevas.
- **P1 / P2 / P3:** ninguno. Tarea 8.2 aprobada.

## Revisión del código — Ronda 3
- **Revisor y fecha:** agy:revisor, 2026-12-04.
- **Veredicto:** **aprobado** (0 P1, 0 P2, 1 P3).
- **Verificación ejecutada:**
  - `gofmt -l $(git ls-files -co --exclude-standard '*.go')`: vacío.
  - `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `go test -count=1 ./...`: todo en verde (incluye `archtest`).
  - `mise exec -- openspec validate experiencia-completa --strict`: válido.
  - Integración (`YOBY_INTEGRATION=1`): opcional, no re-ejecutada.
- **Código de la 8.4 y guarda de `TMPDIR` verificados:**
  - `internal/commands/open.go:571-578` y `internal/commands/open_test.go:1096-1109`: `profile.experience_tool` usa «quítala» (1 herramienta) y «quítalas» (2+), cubierto por tests.
  - `internal/commands/image.go:25-28,66-68`, `open.go:296`, `agent.go:30-31,38-39,127,148-150,160-162,329`, `lock.go:21-22,27-28,62,84-86,95-97,180` y `internal/cli/{cli.go:103-110,open.go:28,agent.go:22,32,entities.go:102,122}`: los 5 comandos que usan la imagen pasan `App.progress()` (`stderr`, `nil` con `--json`); `ensureExperienceImage` imprime «Descargando la imagen de la experiencia <ref>…» solo cuando `pull == true` y `deps.progress != nil`, antes de `ImagePullStep`, sin escribir nada en `stderr` con `--json` y cumpliendo `AGENTS.md` §3.5. Cubierto en `internal/commands/open_test.go:1438-1495`.
  - `internal/cli/open_integration_test.go:34-54,78`: `requireIntegrationTempSpace` comprueba ≥ 5 GiB libres en `os.TempDir()` mediante `syscall.Statfs` antes de reconstruir la imagen y sugiere `TMPDIR=/var/tmp`.
- **Ediciones de cierre (bloque 9) verificadas:**
  - `docs/adr/0005-mise-como-motor-de-capas.md:3`: solo cambia `Estado` a `Aceptado · Reemplazado en parte por [ADR-0014] y [ADR-0016]` (respeta inmutabilidad de ADRs ya archivados, `AGENTS.md` §2).
  - `docs/adr/0015-agentes-de-codigo-en-el-target.md:3,57`: pasa a `Aceptado` y promueve en `Consecuencias` el hallazgo verificado en vivo del sandbox de Codex (`sandbox_mode = "danger-full-access"`). Válido porque `experiencia-completa` aún no se ha archivado (`AGENTS.md` §2).
  - `docs/adr/0016-publicacion-y-dotfiles-de-la-experiencia.md:3`: pasa a `Aceptado`. `docs/adr/0013` sin cambios, como indica `tasks.md` 9.1.
  - `docs/ARCHITECTURE.md:158-159` y `AGENTS.md:7`: quitado `(propuesto)` de los ADRs 0015 y 0016.
  - `docs/ROADMAP.md:41,53-66`: H3b marcado archivado (enlace con fecha `2026-12-04`, a ajustar si se archiva otro día), nota del bot de la base movida a `experience-v2` junto con `rd` (Rundeck) y el locale de Harlequin.
- **P1:** ninguno.
- **P2:** ninguno.
- **P3:**
  1. `internal/commands/open_test.go:1482-1486`, `internal/cli/cli.go:105-110`, `internal/commands/agent.go:148-150,160-162,329`, `internal/commands/lock.go:84-86,95-97,180`: el aviso de descarga solo se afirma a través de `openAt` (y en `open_test.go:1483`, `pulledImages(applier.plans)[0]` haría panic si una regresión emitiera aviso sin hacer `pull`), sin aserción unitaria directa del cableado de `Progress` en `AgentInstall`/`AgentUpgrade`/`ProjectLock`/`ProfileLock` ni de `App.progress()` con `--json` (riesgo bajo porque comparten `ensureExperienceImage` y `App.progress()` es trivial).
- Tareas `8.5` y «Revisión independiente» del bloque 9 marcadas `[x]` en `tasks.md`. Listo para archivar por el implementador.
- **Respuesta del implementador al P3 (2026-12-04):** corregido el riesgo de pánico: el test ahora informa «avisó … sin descargar ninguna imagen» en vez de indexar `pulledImages(...)[0]` sin comprobar. El resto del P3 (sin test directo del cableado de `Progress` en `agent` y `lock`, ni de `App.progress()` con `--json`) se acepta: los cuatro solo pasan `opts.Progress` a `ensureExperienceImage`, ya cubierta, y `App.progress()` es la misma condición que `open` tenía antes. `go test ./internal/commands` en verde.
