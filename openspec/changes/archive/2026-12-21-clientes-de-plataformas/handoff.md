# Handoff: clientes-de-plataformas

## Estado
- **Tarea:** todas hechas. Cambio archivado el 2026-12-21 con autorización del usuario. El cierre queda en `main` sin commitear; la implementación está en 628b16f y el digest de `experience-v5` en 604d8ab.
- **Validado en vivo (5.3):** `yoby experience upgrade mig` sin `--yes` (local) descargó v5 y mostró solo la salida de `gh`, `gh-dash` y `glab`, con el contrato 3 sin cambios.
  Con `--yes` y `yoby open mig`, `gh`, `gh-dash` y `glab` no están en el `PATH` del workspace.
  Con `gh = "latest"` y `"~/.config/gh" = "identity"` en el perfil, `profile lock` y `open mig --recreate`: `gh --version` da 2.108.0 y la carpeta está montada. `gh auth login` por código (sin navegador ni llavero) inició sesión y dejó `hosts.yml` en la carpeta de la identidad.
  `gh auth status` muestra la misma sesión en `yoby` (misma identidad, sin login) y en `mig` tras `open mig --recreate`; ahí `gh api user` responde.
  `prueba-id` (identidad `personal`, montaje desde `identity-home/personal/`) no tiene sesión: `You are not logged into any GitHub hosts`. El usuario confirmó el upgrade de `mig-remoto` en `srv`; el login de `gh` en ese target no se probó.
- **Verificado (5.1):** `go build` con `CGO_ENABLED=0`, `go vet`, `gofmt`, `go test ./...` (fuera del sandbox: necesita sockets Unix) y `openspec validate --strict` en verde. Integración con Docker real: `entorno`, `capas` y `experiencia` en verde; `experiencia`, con la imagen nueva retenida por otra etiqueta (ver Hallazgos). No se corrieron los demás scripts de integración.
- **Agente y fecha:** Claude Code/Opus 5.6:implementador, 2026-12-21

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code/Opus 5.5, en una sesión nueva, en `main` (asignado por el usuario el 2026-12-21)
- **Revisor:** Codex (asignado por el usuario el 2026-12-21)

## Próximo paso
El usuario revisa y commitea el cierre.

## Hallazgos
Verificados el 2026-12-21 en fuentes primarias (docs oficiales y código fuente) y con mise 2026.12.12.
- `mise lock` vuelve a resolver lo pedido en cada corrida: con `"latest"` pasó de 1.7.1 a 1.8.2 y borró la entrada vieja. `yoby profile lock` ya sirve para actualizar. → ADR-0032
- `gh` (`aqua:cli/cli`), `glab` (`gitlab:gitlab-org/cli`), `github:ankitpokhrel/jira-cli` y `twg` (`http:twg`) se fijan con checksum para linux-x64 y linux-arm64. → ROADMAP (notas)
- `gh`: guarda el token en el llavero y, si no hay, en texto plano en `$GH_CONFIG_DIR/hosts.yml` (por defecto `~/.config/gh`). `GH_NO_UPDATE_NOTIFIER` apaga el aviso. → ADR-0032 (dónde guarda el token); el resto es configuración del cliente, documentada por él
- `glab`: llavero si existe; si no, texto plano en `~/.config/glab-cli/config.yml` (`GLAB_CONFIG_DIR`). `GLAB_CHECK_UPDATE` controla el aviso. → ADR-0032 (dónde guarda el token); el resto es configuración del cliente, documentada por él
- `gh-dash` usa go-gh: toma el token de `GH_TOKEN`, de `hosts.yml` o ejecutando `gh auth token`, y sus acciones llaman a `gh`. Se declara junto a `gh`. → ROADMAP (notas)
- jira-cli: config en `~/.config/.jira/.config.yml` (`JIRA_CONFIG_FILE`). `jira init` no guarda el token: lo lee de `JIRA_API_TOKEN`, de `$NETRC` (o `~/.netrc`) o del llavero. Con `NETRC` apuntando a un archivo dentro de `~/.config/.jira`, el token queda en la carpeta de la identidad. Lee y escribe (crear, editar, transicionar, asignar, comentar, worklogs, épicas, sprints). Cloud y Server. Última versión v1.7.0 (2025-08-31), ya con el endpoint nuevo de búsqueda. → ROADMAP (notas)
- `twg` (Teamwork Graph CLI): el CLI que Atlassian recomienda (`acli` se va a deprecar, sin fecha). Lee y escribe en Jira, solo Cloud. Credenciales en `~/.config/twg/` (documentado; sin variable para moverla). El login muestra una URL y un código corto que se abren a mano en el navegador; no se documenta un callback a localhost. El refresco del token reescribe esa carpeta, así que necesita escritura. No hay token no interactivo documentado para Jira. Sin probar en el contenedor. → ROADMAP (notas)
- Orden de migración: con la experiencia vieja (que trae `gh`), un perfil que declara `gh` hace fallar `open` con `profile.experience_tool`. Primero `experience upgrade`, después declararlo en el perfil. → ADR-0032
- Integración: `entorno` y `capas` pasaron; `experiencia` falló en `rebuildchangedimage` (paso anterior a este cambio) con `experience.image_missing`, por el bug de Docker 29 ya anotado en `docs/ROADMAP.md` ("Docker 29 con `io.containerd.snapshotter.v1`"). Aparece cuando la imagen construida difiere de la `:dev` que había. Para correrla: darle antes otra etiqueta a la imagen nueva (`docker build --provenance=false -t localhost/yoby/experience:<propia> experience`) y quitarla al final. → ya en ROADMAP
- `gh auth login` en el contenedor: con `--git-protocol ssh --skip-ssh-key --web` no ofrece crear una llave ni toca `~/.gitconfig` (del perfil, en solo lectura). `gh` 2.108.0 emite un token que vence en unas 8 horas y lo renueva solo, reescribiendo la carpeta: necesita el montaje con escritura. → ROADMAP (notas) y ADR-0032

## Decisiones menores
- Nivel `identity` en `<raíz>/user/identity-home/<perfil>/`, no dentro de `user/identities/<perfil>/`: esa carpeta se monta entera con escritura (`internal/workspace/compose.go`), y anidar montajes ahí rompe la regla de `internal/workspace/mount_rule_test.go`.
- yoby no conoce a ningún cliente: no hay envoltorios ni variables por herramienta. Lo que haga falta (`NETRC`, `DOCKER_CONFIG`…) va en el `[env]` del perfil.
- Los tokens en el disco del target son un riesgo aceptado por el usuario, igual que las sesiones de los agentes.
- El Jira del usuario es Cloud (subdominio de atlassian.net): sirven `twg` y jira-cli. Elegir uno es cosa del perfil, no de yoby; el cambio no depende de esa elección.
- (Implementador) El delta de `workspaces` suma "Estructura del workspace" en MODIFIED: `addUserDirs` crea `user/identity-home/<perfil>/` también en `workspace create`, y la spec viva enumera esas carpetas. El plan no lo listaba; la redacción se acortó para no pasar de 500 caracteres.
- (Implementador) `addUserDirs` y `addWorkspaceStructure` reciben el target resuelto y el ID del perfil, en vez de una ruta por carpeta.
- (Implementador) El escenario de `gh` en `experiencia.txtar` necesita red: `profile lock` consulta GitHub y `open` descarga `gh`.

## Descartado
- Versión `latest` al abrir: rompe la reproducibilidad y obliga a tener red al abrir.
- Instalarlos como agentes de código: no necesitan estar siempre en la última versión, solo poder actualizarse, y mise ya lo da.
- Llavero compartido (Secret Service): reenviar el del host le da al contenedor todos los secretos de la sesión; uno propio por perfil es un mecanismo grande para un beneficio que la carpeta `identity` ya cubre.
- `GH_CONFIG_DIR` hacia `/persistent/identities/<perfil>` desde el `[env]` del perfil: usa una carpeta de los agentes que no es contrato y no sirve para herramientas sin variable.

## Revisión
- **Plan, ronda 1 (Codex):** CAMBIOS REQUERIDOS, 1 medio y 5 bajos, todos aplicados por el planificador: 1) orden de migración: upgrade con `--yes` antes de declarar los clientes (design y tarea 5.3); 2) escenarios de `gh` con la experiencia nueva y sin `gh` en el proyecto; 3) ausencia de los tres clientes en el `PATH` y en la etiqueta; 4) `checkmounts` con nivel `identity` (tarea 3.2); 5) design.md ya no repite la ubicación del ADR; 6) el login de `twg` es complementario y no bloquea el cierre.
- **Plan, ronda 2 (Codex):** APROBADO. Ronda 1: resueltos 1 (orden de migración), 2 (precondiciones de `gh`), 3 (cobertura negativa), 4 (`checkmounts`), 5 (referencia al ADR-0032) y 6 (login opcional de `twg`). Hallazgos nuevos: ninguno. Verificado: plan y ADR-0032 revisados; `internal/commands/experience.go:372-383` confirma que solo `--yes` aplica la actualización; `mise exec -- openspec validate clientes-de-plataformas --strict` pasó.

- **Implementación, ronda 1 (Codex): APROBADO.** Sin hallazgos altos ni medios. Diff contra `82d653a`: `identity` comparte validación y montaje con los demás niveles; las dos madres se crean con `0700` y solo se monta cada carpeta, fuera de `user/identities/`. `workspace create` y ambas fases de `open` conservan el perfil en local y remoto; `lane open` también en local y en remoto se rechaza según `openspec/specs/targets/spec.md:72`. «Estructura del workspace» conserva permisos, diez subcarpetas y rechazo sin cambios de la raíz insegura, incluso por enlace. ADR-0026: solo cambió el estado. La experiencia solo perdió los tres clientes y sus alias, sin otras variaciones.
  - **Bajo — `internal/commands/open_test.go:4591`, `internal/commands/lane_test.go:2564`.** La prueba compartida de `open` remoto y `lane open` solo declara `user` y `workspace`. Si esas rutas omitiesen `identity` en ambas fases, el hash coincidiría y las pruebas pasarían. Conviene comprobar también la creación y la fuente publicada de `identity-home/cliente/.config/gh`.
  - **Bajo — `internal/workspace/open_test.go:1138-1159`.** El hash se compara agregando los tres niveles juntos. Si solo `identity` dejara de contar, el test pasaría aunque añadir únicamente `~/.config/gh` no avisara de que hay que recrear. Comparar dos configuraciones que difieran solo en esa carpeta.
  - **Bajo — `docs/ARCHITECTURE.md:5`.** El estado enumera implementaciones hasta ADR-0031, aunque §4 y la tabla ya incluyen el 0032. Actualizar el rango al archivar para que el resumen refleje la persistencia por identidad.
  - **Verificación:** pasaron los tests focalizados de catálogo, `validate-entorno`, planes, permisos, montajes, comandos y experiencia, y OpenSpec estricto. `TestMountRuleIdentityHome` detecta la fuente anidada. Con copias temporales de los archivos de `82d653a`, los tests rechazaron por separado configuración, etiqueta y lockfile anteriores. Revisados `entorno.txtar` y `experiencia.txtar`; la comparación de `gh --version` rechazó versiones distintas. Docker: resultados de 5.1; login real pendiente de 5.3.
  - **Bajos corregidos por el implementador:** `requireEnvironment` exige la carpeta `identity` creada y como fuente en `compose.json` (`open` local, remoto y `lane open`); el hash se comprueba agregando cada nivel por separado; `docs/ARCHITECTURE.md:5` llega al ADR-0032. Con una mutación que omite `identity` al armar los montajes, fallan los tests de `open` local, remoto y `lane open`. `go test ./...` en verde.

## Preguntas para el usuario
- Ninguna por ahora.
