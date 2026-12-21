# Handoff: clientes-de-plataformas

## Estado
- **Tarea:** planificación cerrada — proposal, specs (experiencia, catalogo, workspaces), design, tasks y `docs/adr/0032-clientes-de-plataformas-y-sesion-por-identidad.md` (Propuesto). Todo en `main`, sin commitear. Plan aprobado por el revisor en la ronda 2; listo para implementar.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-21

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** Claude Code/Opus 5.5, en una sesión nueva, en `main` (asignado por el usuario el 2026-12-21)
- **Revisor:** Codex (asignado por el usuario el 2026-12-21)

## Próximo paso
El implementador empieza por la tarea 1.1 de `tasks.md`.

## Hallazgos
Verificados el 2026-12-21 en fuentes primarias (docs oficiales y código fuente) y con mise 2026.12.12.
- `mise lock` vuelve a resolver lo pedido en cada corrida: con `"latest"` pasó de 1.7.1 a 1.8.2 y borró la entrada vieja. `yoby profile lock` ya sirve para actualizar. → pendiente (ADR)
- `gh` (`aqua:cli/cli`), `glab` (`gitlab:gitlab-org/cli`), `github:ankitpokhrel/jira-cli` y `twg` (`http:twg`) se fijan con checksum para linux-x64 y linux-arm64. → pendiente
- `gh`: guarda el token en el llavero y, si no hay, en texto plano en `$GH_CONFIG_DIR/hosts.yml` (por defecto `~/.config/gh`). `GH_NO_UPDATE_NOTIFIER` apaga el aviso. → pendiente
- `glab`: llavero si existe; si no, texto plano en `~/.config/glab-cli/config.yml` (`GLAB_CONFIG_DIR`). `GLAB_CHECK_UPDATE` controla el aviso. → pendiente
- `gh-dash` usa go-gh: toma el token de `GH_TOKEN`, de `hosts.yml` o ejecutando `gh auth token`, y sus acciones llaman a `gh`. Se declara junto a `gh`. → pendiente
- jira-cli: config en `~/.config/.jira/.config.yml` (`JIRA_CONFIG_FILE`). `jira init` no guarda el token: lo lee de `JIRA_API_TOKEN`, de `$NETRC` (o `~/.netrc`) o del llavero. Con `NETRC` apuntando a un archivo dentro de `~/.config/.jira`, el token queda en la carpeta de la identidad. Lee y escribe (crear, editar, transicionar, asignar, comentar, worklogs, épicas, sprints). Cloud y Server. Última versión v1.7.0 (2025-08-31), ya con el endpoint nuevo de búsqueda. → pendiente
- `twg` (Teamwork Graph CLI): el CLI que Atlassian recomienda (`acli` se va a deprecar, sin fecha). Lee y escribe en Jira, solo Cloud. Credenciales en `~/.config/twg/` (documentado; sin variable para moverla). El login muestra una URL y un código corto que se abren a mano en el navegador; no se documenta un callback a localhost. El refresco del token reescribe esa carpeta, así que necesita escritura. No hay token no interactivo documentado para Jira. Sin probar en el contenedor. → pendiente
- Orden de migración: con la experiencia vieja (que trae `gh`), un perfil que declara `gh` hace fallar `open` con `profile.experience_tool`. Primero `experience upgrade`, después declararlo en el perfil. → pendiente (design)

## Decisiones menores
- Nivel `identity` en `<raíz>/user/identity-home/<perfil>/`, no dentro de `user/identities/<perfil>/`: esa carpeta se monta entera con escritura (`internal/workspace/compose.go`), y anidar montajes ahí rompe la regla de `internal/workspace/mount_rule_test.go`.
- yoby no conoce a ningún cliente: no hay envoltorios ni variables por herramienta. Lo que haga falta (`NETRC`, `DOCKER_CONFIG`…) va en el `[env]` del perfil.
- Los tokens en el disco del target son un riesgo aceptado por el usuario, igual que las sesiones de los agentes.
- El Jira del usuario es Cloud (subdominio de atlassian.net): sirven `twg` y jira-cli. Elegir uno es cosa del perfil, no de yoby; el cambio no depende de esa elección.


## Descartado
- Versión `latest` al abrir: rompe la reproducibilidad y obliga a tener red al abrir.
- Instalarlos como agentes de código: no necesitan estar siempre en la última versión, solo poder actualizarse, y mise ya lo da.
- Llavero compartido (Secret Service): reenviar el del host le da al contenedor todos los secretos de la sesión; uno propio por perfil es un mecanismo grande para un beneficio que la carpeta `identity` ya cubre.
- `GH_CONFIG_DIR` hacia `/persistent/identities/<perfil>` desde el `[env]` del perfil: usa una carpeta de los agentes que no es contrato y no sirve para herramientas sin variable.

## Revisión
- **Plan, ronda 1 (Codex):** CAMBIOS REQUERIDOS, 1 medio y 5 bajos, todos aplicados por el planificador: 1) orden de migración: upgrade con `--yes` antes de declarar los clientes (design y tarea 5.3); 2) escenarios de `gh` con la experiencia nueva y sin `gh` en el proyecto; 3) ausencia de los tres clientes en el `PATH` y en la etiqueta; 4) `checkmounts` con nivel `identity` (tarea 3.2); 5) design.md ya no repite la ubicación del ADR; 6) el login de `twg` es complementario y no bloquea el cierre.
- **Plan, ronda 2 (Codex):** APROBADO. Ronda 1: resueltos 1 (orden de migración), 2 (precondiciones de `gh`), 3 (cobertura negativa), 4 (`checkmounts`), 5 (referencia al ADR-0032) y 6 (login opcional de `twg`). Hallazgos nuevos: ninguno. Verificado: plan y ADR-0032 revisados; `internal/commands/experience.go:372-383` confirma que solo `--yes` aplica la actualización; `mise exec -- openspec validate clientes-de-plataformas --strict` pasó.

## Preguntas para el usuario
- Ninguna por ahora.
