# Handoff: lanes

## Estado

- **Tarea:** revisión de la planificación aprobada por Agy en `main`. H1–H8 resueltos, incluida la verificación final de H4 y H5. Tarea 0.1 completada. `mise exec -- openspec validate lanes --strict` pasó.
- **Agente y fecha:** Codex, planificador, 2026-12-10.

## Roles

- **Planificador:** Codex.
- **Implementador:** pendiente de asignar.
- **Revisor de la planificación:** Agy, indicado por el usuario. Revisión del código pendiente de asignación.

## Próximo paso

El implementador, una vez asignado, verifica el punto de partida y ejecuta la tarea 1.1: preparar la experiencia con Git compatible y comprobarla en ambas arquitecturas.

## Hallazgos

- **H1–H2 · Bloqueantes.** Bloquear destinos de experiencia incompatibles aunque se hayan cerrado todas las lanes. Verificar imagen real, montaje y referencias antes del arranque → deltas de `experiencia` y `workspaces`, diseño y tareas 1.1–1.3 y 3.1.
- **H3 · Bloqueante.** Git borra ignorados incluso sin `--force`. Proteger archivos ocultos por configuración, operaciones Git, metadatos y rutas ajenas. Revalidar tras detener la sesión → delta de `lanes`, diseño y tarea 3.3.
- **H4–H5 · Resueltos.** Agy comprobó con zellij 0.46.1 y directorios temporales que `--index 0` en el socket de la instancia anterior falla ante un cierre con caché, una reapertura en otro directorio y un nombre parecido. Verificó también el layout al abrir sin cliente y la limpieza del registro tras detener la sesión → ADR-0017, diseño y tareas 3.2–3.3.
- **H6 · Importante.** Validar `--from`, `--resume`, conflictos de refs y reversión con ramas conservadas → delta de `lanes`, diseño y tarea 2.2.
- **H7–H8 · Importante y menor.** Origen y escritura del bind, Git fijado con CI, worktree manual relativo, JSON y mise → diseño y tareas 1.1, 1.2, 3.4 y 4.1.
- Agy comprobó que Git 2.56.1 conserva worktrees externos previos. Codex reprodujo que el cierre de la última lane deja `extensions.relativeWorktrees` y que Git retira los ignorados.
- Zellij busca la caché a través del `ZELLIJ_SOCKET_DIR` original. Guardar esa referencia en el contenedor para sobrevivir a `stop`/`start` y descartarla al recrear. Esperar el cierre efectivo antes de limpiar. Las pruebas dentro de la experiencia quedan en 3.2–3.3 y 4.1.

## Decisiones menores

- Planificación en la rama actual `main`, sin commit, por decisión del usuario.
- El delta de `lanes` contiene el contrato de ventana y modo interactivo. `workspaces` amplía `attach` y `experiencia` protege `upgrade` y `rollback`.
- El flujo de archivado de este repo reconoce `change/*`. Antes de usar lanes para archivar cambios de yoby, ajustar esa convención en un trabajo del propio repo. La rama del producto sigue siendo `lane/<nombre>`.

## Descartado

- Layout generado y arranque de agentes en L1. Dejar la configuración a zellij y el diseñador de layouts para otro cambio.
- Docker dentro de las lanes y ambientes por lane. El usuario eligió un ambiente por workspace y pospuso el Docker de pruebas.

## Preguntas para el usuario

- Asignar el rol de implementación después de revisar la planificación.
