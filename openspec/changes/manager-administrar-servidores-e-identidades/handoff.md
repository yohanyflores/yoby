# Handoff: manager-administrar-servidores-e-identidades

## Estado
- **Tarea:** planificación terminada (proposal, specs, design, tasks); sin implementar.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-26, en `main` (sin commits del agente).

## Roles
- **Planificador:** Claude Code (Opus 5.5)
- **Implementador:** pendiente de asignar (sesión nueva y limpia)
- **Revisores de la propuesta:** Agy · gemini-4-neon (medium) y OpenCode · openai/gpt-6.3-astra (medium), asignados por el usuario el 2026-12-26
- **Revisor del código:** pendiente de asignar

## Próximo paso
Revisión de la propuesta cerrada en dos rondas (ronda 2 corregida). Siguiente: que el usuario la revise; después, en una sesión nueva, el implementador empieza por 1.1 (`notices` en los resultados de identity edit y delete).

## Decisiones menores
- La cuarta entrega del manager se parte en tres cambios (decisión del usuario, 2026-12-26): este (servidores e identidades), proyectos (con `project edit` de repos e identidades y `project delete` antes) y agentes. Se trabaja en `main`.
- Decisiones del usuario: probar la conexión entra en este cambio (`yoby target check`); crear con `n` también; el alias SSH se escribe con sugerencias de `~/.ssh/config`.
- El panel muestra solo las entidades que funcionan (workspaces, servidores, identidades), sin lugares vacíos para las que vienen.
- `git` es parte de la prueba porque la spec de targets lo exige como dependencia del target.
- Abrir la ficha de un servidor no conecta: la prueba corre solo con `r` o al crear un servidor con alias.
- Borrar solo se ofrece si nada usa al servidor o la identidad, contando lo oculto; la ficha dice quién lo usa.
- Queda fuera el origen de las referencias huérfanas en `catalog validate --json` (pendiente del roadmap), porque ninguna pantalla de este cambio lo muestra.
- `openspec validate --strict` solo avisa por requisitos largos; la validación normal pasa.

## Hallazgos

## Descartado

## Revisión de la propuesta

### Ronda 1 (2026-12-26): cambios necesarios en las dos
OpenCode · openai/gpt-6.3-astra (sesión ses_d4a715cd0ffeeEg7AnLGucdOXq): 5 altos, 7 medios, 2 bajos. Agy · gemini-4-neon (sesión b6d1ff6a-8a90-4ac7-8a1c-3df16f6740c1): 2 altos, 4 medios, 3 bajos. Verificado contra el código y corregido:
- Probar al crear un servidor oculto por el filtro → solo si queda a la vista («Probar al crear un servidor»).
- Sugerencias de `~/.ssh/config` con filtro podían nombrar otro cliente → con filtro no se sugiere nada («Sugerencias del alias SSH»).
- Corte de SSH después de un fallo de Docker → `target.ssh_failed` prevalece y detiene lo que falta; `git.unavailable`; resumen de las cuatro en el mensaje legible; plazo de `workspace list` (targets: tres requisitos).
- `fieldOf` no distingue campos con `target.invalid`/`identity.invalid` → `details.field` en catálogo (requisito nuevo, tarea 1.2).
- `m.private` usa la visibilidad de formularios → visibilidad propia de administrar (design.md, decisión 8), con `Remains` y respuestas tardías.
- `m.rows()` arrastra la búsqueda del día a día y la selección → `m.shown()`, búsqueda y elegido por modo; `espacio` por entidad y sin las de a varios («Teclas de administrar», «Workspaces al administrar»).
- Estado tras una prueba parcial y prueba vieja tras editar → `listo`/`incompleto`/`no responde`, y editar olvida la prueba.
- Editar sin cambios (`cli.usage`), raíz vacía al editar y desmarcar máquina actual → definidos en los formularios y en la decisión 7.
- Aviso de reutilización sin targets → solo si hay carpetas; «Salir» suma pruebas y guardados; `tab` con el catálogo vacío; `/` busca por identificador.
- Descartado del propio delta: el escenario de borrar con filtro, imposible porque lo que nada usa nunca está a la vista con un filtro.

### Ronda 2 (2026-12-26): Agy aprobada; OpenCode, cambios necesarios
Agy (sesión f3e6c577-ecc3-429a-ad68-a7ca790e7a93): los 10 puntos resueltos; 1 bajo. OpenCode (sesión ses_d4a6a1d19ffeLwtqeT167fQQp3): 8 de 10 resueltos; 1 alto, 2 medios. Verificado en el código y corregido:
- Aviso «fuera del filtro» tras cambiar el filtro → nombra solo con el mismo filtro del guardado; escenario de edición tardía.
- `m.shown()` incluye creaciones sin registrar sobre un servidor vacío (`targetShown`) → workspaces de administrar sin filas sin registrar.
- `keyConfirm` apaga solo si `e.id == m.selected` → las confirmaciones comparan con lo elegido en el modo de origen; escenario extendido hasta el apagado.
- (bajo, Agy) `home()` vuelve al modo base (`modeAdmin` si se administraba).
