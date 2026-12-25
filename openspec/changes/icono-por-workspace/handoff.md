# Handoff: icono-por-workspace

## Estado

Planificación terminada (2026-12-25): propuesta, specs (catalogo, workspaces, terminal, manager), diseño, tareas y [ADR-0042](../../../docs/adr/0042-icono-de-cada-workspace.md) en estado Propuesto. `openspec validate icono-por-workspace --strict` pasa. Nada implementado.

## Roles

- Planificador: Claude Code (Opus 5.5), en la rama base `main`.
- Implementador: por asignar; según el usuario, en una sesión nueva y solo cuando lo pida.
- Revisor: por asignar.

## Decisiones del usuario (2026-12-25)

- Cada workspace tiene su propio ícono; la ventana usa ese, y el del proyecto queda para agruparlos en el manager.
- Valor por defecto: la familia del proyecto con el nombre del workspace como semilla; los workspaces existentes pasan a ese valor.
- La familia sale siempre del proyecto, también si en el futuro el proyecto usa una imagen propia. No hay familia de reserva fija.
- En el formulario de workspace se cambian la familia y la semilla.
- Descartados: marco, bolita y rombo de color.

## Supuestos del planificador (confirmados por el usuario, 2026-12-25)

- La fila de la lista lleva dos íconos: el del workspace delante de su nombre y el del proyecto donde está hoy, junto al nombre del proyecto (corrección del usuario). En la vista previa, el del proyecto va chico junto a su nombre.
- Cambiar el ícono después de crear: por CLI (`workspace edit`), no desde el manager.

## Revisión de la propuesta

### Ronda 1 (2026-12-25): cambios necesarios en las dos

- Revisores: OpenCode · GPT-6.3 Astra (medio), sesión ses_d50f52c1affe361SxLJEYeWXSW, y Agy · Gemini Neon (medio), sesión 34045d40-93c0-4185-8e85-9f1f62258775.

| Hallazgo | Respuesta |
|---|---|
| Semilla por defecto de más de 64 caracteres, rechazada al dibujar (OpenCode, alto) | Decisión del usuario: se quita el límite de 64 de la semilla, en proyectos y workspaces (MODIFIED «Ícono de un proyecto», tarea 1.3, ADR-0042). Se descartó un hash. |
| `workspace edit` cortado antes del commit (OpenCode, alto) | Escenario «Edición cortada antes del commit» y «sin cambios» solo si el archivo está registrado, como `project edit`. |
| «MUST NOT declararlo» leído como regla de validación (OpenCode, medio) | Solo al escribir; al leer se acepta y sigue siendo propio (escenario nuevo). |
| Códigos de salida y errores de `edit` y `create --icon` (las dos, medio) | Alineados con `project edit`: código 2 de uso, código 1 con `workspace.not_found`, ícono inválido y `workspace.edit_unsupported`. Requisito nuevo «Edición de un workspace rechazada». |
| `--icon` igual al de por defecto (las dos, medio) | Quita la declaración; escenario «Elegir el de por defecto». |
| Filas que se crean o fallaron, sin ícono en `list` (OpenCode, medio) | design.md: la fila pendiente guarda el ícono resuelto; el reintento conserva familia y semilla tocadas (tarea 3.3). |
| «Íconos distintos» no está garantizado (OpenCode, medio) | Los escenarios prometen `estilo:semilla`; el ADR lo aclara. |
| Ícono en el texto de `workspace list` (las dos) | Solo en `--json`, como `project list`. |
| `Lista del día a día` sin MODIFIED; propuesta incompleta (Agy, bajo) | MODIFIED agregado; propuesta corregida. |
| Semilla inválida en el formulario (Agy, bajo) | Escenario «Semilla inválida»; design.md dice «al aceptar, antes de crear». |
| El ADR-0041 no nombra el ícono del proyecto (Agy, bajo) | El ADR-0042 reemplaza en parte solo el ADR-0037; el ADR-0041 no cambia (tarea 4.3). |
| Impacto en `internal/workspace`; clave `raw:raw:` (OpenCode, bajo) | Agregados a la propuesta, el diseño y las tareas 2.1 y 3.1. |

### Ronda 2 (2026-12-25)

- OpenCode · GPT-6.3 Astra (medio), sesión ses_d50ed99fcffe36os6O8QKvwKit: cambios necesarios. Los 12 de la ronda 1, resueltos.
- Agy · Gemini Neon (medio), sesión 188b36ee-0680-4a75-9e02-c7221a4ac6b9: aprobado con observaciones. Los 12 de la ronda 1, resueltos.

| Hallazgo | Respuesta |
|---|---|
| `workspace edit` sin exclusión frente a `delete` u otra edición (OpenCode, alto) | Candado local de la ficha, sin esperar, en `edit` y en el paso de `delete` que la quita; `workspace.busy` (escenario «Mientras se borra», design.md, tarea 2.2). No se toma la exclusión del target: `edit` no se conecta, y cada host tiene su clon del catálogo. |
| El formulario decide el valor por defecto (OpenCode, bajo) | El formulario solo compone la vista previa; `WorkspaceCreate`/`Check` deciden y omiten; la fila pendiente usa el ícono de `Check`. |
| Volver atrás con semillas largas de proyecto (OpenCode, bajo) | Agregado al plan de migración. |
| Propuesta: límite de la semilla y `create --icon` en `internal/cli` (Agy, bajo) | Agregados. |
| Numeración 1.1, 1.3, 1.2 (Agy, bajo) | Renumerado. |
| `--icon ""` confundido con omitido (Agy, bajo) | Tarea 2.1: `SetIcon` como `project create`. |

### Ronda 3 (2026-12-25): cambios necesarios en las dos

- OpenCode · GPT-6.3 Astra (medio), sesión ses_d50e8bea2ffetcJHypgxdkWYVV; Agy · Gemini Neon (medio), sesión 118ff79f-fab7-4880-8132-9c4afc89c1d1. Los dos: 5 de 6 de la ronda 2 resueltos; queda el candado de la ficha.

| Hallazgo | Respuesta |
|---|---|
| `delete` toma el candado demasiado tarde, después de confirmar y borrar en el target (las dos; OpenCode alto, Agy medio) | `delete` lo toma al empezar su parte exclusiva, junto a `connectWorkspace`, y lo suelta al terminar (design.md, tarea 2.2, escenario «Borrar mientras se edita»). |
| `create` no toma el candado: `edit` puede commitear una ficha a medio crear (OpenCode, alto) | `create` lo toma antes de escribir la ficha y hasta su commit o su reversión (escenario «Mientras se crea», test en `workspace_test.go`). |

## Próximo paso

Implementar en una sesión nueva, desde la tarea 1.1, cuando el usuario lo pida.

## Hallazgos

(ninguno todavía)
