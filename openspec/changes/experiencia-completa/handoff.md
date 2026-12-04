# Handoff: experiencia-completa

## Estado
- **Tarea:** planificación aprobada tras la ronda 3 de revisión (0 P1, 0 P2, 0 P3). `openspec validate --strict` válido. En `main`, sin commitear.
- **Agente y fecha:** agy:revisor, 2026-12-04.

## Roles
- **Planificador:** claude-code/opus-5.5.
- **Implementador:** claude-code/opus-5.5, **en una sesión nueva** (decisión del usuario, 2026-12-03).
- **Revisor:** agy, asignado por el usuario el 2026-12-04. **Cada revisión, de la planificación o del código, va en una sesión nueva.**

## Próximo paso
El usuario revisa y commitea la planificación en `main`, y el implementador empieza por la tarea 1.1 en una sesión nueva.

## Hallazgos
Spikes del 2026-12-03, con mise 2026.12.1 sobre `localhost/yoby/experience:dev`:
- **Herramientas de la experiencia:** `mise lock` en un contenedor efímero fija URL y checksum para amd64 y arm64; para aqua y github el checksum viene de `mise-versions`. `mise install --system --locked` instala al construir en `/usr/local/share/mise/installs`. Con `user/mise/` vacío montado, las herramientas se activan, `install --locked` no las reinstala y un proyecto puede fijar otra versión, que se instala en `user/mise/`. El usuario no puede escribir en la carpeta del sistema. → ADR-0016.
- **Bug de H3a corregido aparte** (fast-track `e844fc2`): `COPY --chmod=0644` creaba `/etc/mise` sin el bit de ejecución, y mise ignoraba la capa de la experiencia. → test `TestDockerfileCopyChmodTargetsExistingDirs` y `capas.txtar`.
- **Dotfiles:** `block` no es un modo de mise sino una entrada de edición (`"<archivo>/<id>" = { block = … }`), idempotente. Una edición y un reemplazo completo (symlink) del mismo archivo dan `target is a symlink; edit the real file instead`, y el segundo `apply` falla. → ADR-0016 y AGENTS.md §4 (tarea 7.2).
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
- **Trampa de zsh:** en `"$S/A:$A:ro"`, zsh aplica el modificador `:r` y el montaje terminó en `…/agentso` y con escritura. Hay que usar `${A}`. → AGENTS.md §4 (tarea 7.2).
- **Evaluación de agentes** (investigación del 2026-12-03, fuentes primarias, sin instalar):
  - Ningún candidato nuevo tiene evidencia independiente de igualar a Claude Code con menos tokens. La fuente es Artificial Analysis Coding Agent Index v2.1, con Terminal-Bench 4.1, HarnessTax y arXiv 2610.04433.
  - Kimi Code con K3.1 Pro gasta unas 4,7 veces más tokens que Claude Code con Fable 5.2 Medium, por el mismo costo.
  - Pi es el arnés más liviano a igual modelo.
  - Kimi CLI (el viejo) está archivado desde el 2026-09-22.
  - Cursor pasó a llamarse Grok Build el 2026-11-30.

## Decisiones menores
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
- (ninguna)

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
