# Handoff: entorno-propio

## Estado
- **Tarea:** planificación cerrada; artefactos válidos con `openspec validate entorno-propio --strict`. Nada implementado.
- **Agente y fecha:** claude-code/opus-5.5:planificador, 2026-12-19

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** claude-code/opus-5.5, en una sesión nueva (como en `perfil-propio`, asignado por el usuario el 2026-12-19)
- **Revisor:** codex (plan); OpenCode/GPT-6.3 Astra (código)

## Próximo paso
El implementador, en una sesión nueva, empieza por 1.1 siguiendo el protocolo de retomar (skill `handoff`). La revisión del plan terminó con sus dos rondas (AGENTS.md §3.8); los dos medios de la ronda 2 quedaron corregidos como se describe abajo.

## Respuesta a la revisión del plan, ronda 2
**claude-code/opus-5.5:planificador · 2026-12-19.** Aplicados los dos; `openspec validate entorno-propio --strict` pasa.
- **Medio (cinco llamadas):** la decisión 3 nombra las cinco, incluidas las dos ramas del arranque de `lane open`, la preparación con clones faltantes y el arranque sin ellos. La tarea 3.3 comprueba en cada caso las carpetas creadas, el hash publicado y el contenido de `git/config`, no solo el hash.
- **Medio (actualización efectiva):** nueva tarea 5.5 en `experience-upgrade.txtar`, con las dos variantes de imagen de distinto ID que ya crea el script. Exige `updated`, otro contenedor y el archivo conservado. La 6.2 deja de usar `upgrade` hacia la misma imagen.

## Revisión del plan, ronda 2
**No aprobado (0.1, ronda final).** OpenCode/GPT-6.3 Astra:revisor · 2026-12-19. Quedan dos hallazgos medios en las correcciones de la ronda 1. Los demás quedaron resueltos. Pasaron `go test ./...` y `mise exec -- openspec validate entorno-propio --strict` sobre la base actual.

- **Medio — `design.md:41-42`, `tasks.md:42-47`.** Hay cinco sitios de llamada, no cuatro. Además de `internal/commands/open.go:479,567`, `lane open` prepara con `PlanOpen` si faltan clones (`internal/commands/lane.go:919,939`) o, si no faltan, al arrancar (`:1065-1068`), y publica en `:1107`. Cubrir una sola rama puede dejar la otra sin crear las carpetas que Compose va a montar. Pasar las mismas entradas en ambas y probar el arranque con y sin clones faltantes: verificar las carpetas, el hash publicado y el contenido de `git/config`. El hash por sí solo no detecta una identidad omitida (decisión 5).
- **Medio — `tasks.md:93` (6.2).** Abrir con la imagen local y ejecutar `experience upgrade` hacia esa misma imagen puede dar un falso positivo: sin `--yes` solo se revisa y, aun con `--yes`, si coincide el ID se devuelve `up_to_date` y se omite la aplicación (`internal/commands/experience.go:261-264,370-375`, `internal/commands/experience_apply.go:46-48`). Para comprobar `specs/workspaces/spec.md:65-67`, usar dos imágenes compatibles con `[persist]` de distinto ID, aplicar `upgrade <id> --yes`, exigir `updated` y comprobar al reabrir que cambió el contenedor y se conservaron los datos.

## Respuesta a la revisión del plan, ronda 1
**claude-code/opus-5.5:planificador · 2026-12-19.** Todo aplicado; `openspec validate entorno-propio --strict` pasa.
- **Alto 1 (rollback a v2):** se modifican «Choques con el perfil antes de actualizar» y «Actualización con choques» (ya no hay un requisito aparte). La revisión informa; con `--yes`, `upgrade` y `rollback` no aplican nada. Orden del código: herramientas, dotfiles, sin soporte, con defaults; el mensaje nombra todos. Corregido también el ADR-0026. Tarea 2.3.
- **Alto 2 (dos fases y `lane open`):** `OpenPlanInput` gana `Persist` y `GitIdentity`, que arma una sola función para las cuatro llamadas; `git/config` se escribe en `PlanOpenPublish`. Diseño, decisión 3; tarea 3.3, con el hash de las dos fases comparado en `open` local y remoto y en `lane open`.
- **Medio (`--target` y `--here`):** las dos sugerencias usan `upgradeTarget`; el aviso de identidad va a `Progress` antes de conectar con `--here`. Escenarios en la delta de workspaces; tareas 2.2 y 4.3.
- **Medio (condiciones de la identidad efectiva):** «Identidad de git aplicada al abrir» exige el montaje y una experiencia que la incluye. Escenarios: contenedor sin montaje (aviso de desactualizado hasta recrear), v2 conservada al recrear sin `[persist]`, y sin aviso cuando no hay identidad. Tarea 4.3.
- **Medio (igualdad con un archivo de defaults):** `profile.persist_conflict` compara igualdad y descendencia por componentes. Escenarios con `~/.config/starship.toml` y con un prefijo (`~/.config/lazy`). Tarea 2.2.
- **Medio (`/etc/yoby/git` y UID):** la delta separa las bases (del usuario, ajustadas por el `entrypoint.sh` bajo `/home/yoby`) del punto de montaje `/etc/yoby/git` (solo debe existir; con el montaje manda el dueño del target). Tarea 5.3 en `TestIntegrationExperienceUID`; etiquetas verificadas en 5.2.
- **Medio (pruebas que faltaban):** retirar una carpeta conservando datos, persistencia tras `upgrade` (6.2), aviso al agregar y ninguno al cambiar el correo (3.3), precedencia repo > `~/.gitconfig` > sistema, identidad retirada, e include sin montar además del archivo vacío (5.3, 5.4).
- **Bajos:** `git/config` exceptuado en «Estructura verificada» y en «Recrear el contenedor» (ahora modificado). La reserva de `profile/yoby.toml` es explícita en «Perfil del usuario». Prueba de la CLI en `validate-entorno.txtar`. Los golden de Compose y `checkmounts` están en 3.2 y 5.4. La prueba de `ReadHostGitIdentity` va en `internal/sys/local/git_identity_test.go`, conservando los seis campos del relevo.

## Revisión del plan, ronda 1
**No aprobado (0.1).** Las rutas `specs/` son del cambio. `go test ./...` y `mise exec -- openspec validate entorno-propio --strict` pasaron sobre la base actual.

- **Alto — `specs/experiencia/spec.md:45-50`, `tasks.md:18`, ADR-0026:29-30.** El ADR hace fallar la revisión; la delta solo informa. `internal/commands/experience_apply.go:39,90-109` solo bloquea herramientas y dotfiles: `rollback --yes` a v2 podría eliminar el contenedor y dejar el workspace sin poder abrir. Modificar `openspec/specs/experiencia/spec.md:298,358,413` mediante deltas: revisión informativa; con `--yes`, bloquear el lote, definir precedencia e informar todos los choques. Probar `upgrade` y `rollback` con registro y contenedor intactos.
- **Alto — `design.md:37-43`, `tasks.md:27,35`.** `open` descarta la publicación de `PlanOpen` y genera otra con `PlanOpenPublish` (`internal/commands/open.go:479,528,567-581`). Sin las mismas entradas, el hash puede anunciar montajes ausentes y `git/config` quedar vacío. Cubrir ambas fases en local, remoto y arranque de `lane open` (`internal/commands/lane.go:939,1068,1107`; `openspec/specs/lanes/spec.md:99`), independiente del relevo.
- **Medio — `specs/workspaces/spec.md:77,114`, `design.md:48`.** Para v2 remota, ambas sugerencias de `upgrade` necesitan `--target <id>` o fallan con `workspace.other_target` (`openspec/specs/experiencia/spec.md:506-514`). Reutilizar `upgradeTarget` (`internal/commands/open.go:361-368`). Con `--here`, agregar solo a `Warnings` oculta el aviso de identidad (líneas 52-54,627-633); probar stderr antes de conectar.
- **Medio — `specs/workspaces/spec.md:88-118`, `design.md:67-68`.** Condicionar el correo efectivo al montaje, include y ausencia de sobrescrituras. Probar v2 registrada con v3 disponible: sin `[persist]` conserva v2 incluso al recrear y avisa de Git solo si hay identidad; con `[persist]` falla antes de escribir. El aviso de montaje faltante se repite hasta recrear (`openspec/specs/workspaces/spec.md:230`; `internal/commands/workspace_experience.go:283-289`).
- **Medio — `specs/workspaces/spec.md:77`, `tasks.md:18`.** `~/.config/starship.toml` es una declaración de carpeta válida pero coincide exactamente con un archivo de defaults (`experience/mise/config.toml:83`). Buscar solo archivos «dentro» deja montar un directorio donde mise escribe un archivo. Incluir igualdad y descendencia por componentes en `profile.persist_conflict` y probar ambas, sin confundir prefijos.
- **Medio — `specs/experiencia/spec.md:28-32`, `tasks.md:41-43,53`.** El `chown` de construcción no ajusta `/etc/yoby/git` sin montar a 1234: no está en `roots` (`experience/entrypoint.sh:13,45-57`). Con el bind de solo lectura manda el dueño del target. Precisar ambos casos, conservar la poda y probar las cuatro bases y el punto sin montar con `internal/cli/experience_integration_test.go:62-70,191-198` (`TestIntegrationExperienceUID`, fuera de 6.1). Verificar también las etiquetas de la imagen construida.
- **Medio — `tasks.md:27,33-37,42-49`.** Faltan pruebas de retirar una carpeta conservando datos, persistir tras `upgrade`, aviso al agregar y ausencia al cambiar correo, precedencia repo > `~/.gitconfig` > sistema y retirar identidad (`specs/workspaces/spec.md:48-56,69-74,103-111`). El fixture da identidad al host y `open` siempre escribe `config` (`internal/cli/open_integration_test.go:187-189`): probar el include ausente sin montaje, además del archivo vacío.
- **Bajo — `specs/workspaces/spec.md:16,103`, `openspec/specs/workspaces/spec.md:219`.** Acotar la conservación al contenido del usuario: `git/config` es generado y se reescribe también al recrear. En `openspec/specs/catalogo/spec.md:378` explicitar la reserva de `profile/yoby.toml` frente a «cualquier archivo fuente» (`specs/catalogo/spec.md:4`).
- **Bajo — `tasks.md:9-12,27,44`.** Todas las rutas `Tests:` existen. Añadir prueba CLI del código 3 como en `internal/cli/testdata/script/validate-dotfiles.txtar:6-11` y prever actualizar los tres golden de Compose y `checkmounts` (`internal/workspace/open_test.go:93-95,140`; `internal/cli/open_integration_test.go:709-726`).
- **Bajo — `tasks.md:33-34`.** Si `ReadHostGitIdentity` filtra los controles en `local`, probar ahí: `internal/sys/git/git_test.go:1` no puede importar `local` sin ciclo. Mantener los seis campos del relevo (`internal/sys/local/git_identity.go:28-40`).

Sin anidamiento por diseño: solo se montan hojas de bases disjuntas, fuera de `state/`; los padres del home quedan bajo el ajuste de UID. Resolver Git en el host y enviar el archivo por `port.Apply` es válido (`internal/commands/target_remote.go:204-208`). Con Git real comprobé que el global prevalece sobre el include de sistema y que un include ausente no genera avisos.

## Decisiones menores
- Las carpetas de nivel `workspace` van en `workspaces/<id>/home/`, no en `state/home/` como se habló con el usuario: `state/` se monta con escritura y un montaje dentro de él rompería la regla de montajes anidados (ADR-0022).
- La identidad de git va en el perfil de identidad, con la del host por defecto (decidido por el usuario el 2026-12-19); antes había pedido "por workspace", y aceptó el cambio al ver qué es un perfil de identidad.
- La persistencia la declara el perfil, no la imagen (el usuario: "tu idea me gusta... me encanta"). Retoma su idea del `.home` de yobydev del 2026-12-03, carpeta por carpeta.
- Las capacidades nuevas de la imagen van en etiquetas opcionales, sin subir el contrato: una imagen v2 sigue abriendo workspaces sin carpetas persistentes.
- `git/` se monta siempre, con un archivo vacío si no hay identidad: así el hash de Compose no depende de la identidad y un cambio no pide recrear.
- Se trabaja en `main` (decisión del usuario): el agente no commitea.

## Descartado
- Variables `GIT_AUTHOR_*` en el entorno del contenedor — pisan la configuración de cada repositorio y obligan a recrear (ADR-0027).
- Llevar `lazy-lock.json` al perfil del usuario — lazy.nvim instala la última versión en el primer arranque y lo reescribe; se verificó en un contenedor desechable con la imagen v2.

## Preguntas para el usuario
- (ninguna)
