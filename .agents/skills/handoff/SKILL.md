---
name: handoff
description: Mantiene y retoma la bitácora de traspaso (handoff.md) del cambio de OpenSpec en curso, para que cualquier agente pueda continuar el trabajo si la sesión se corta o el usuario cambia de agente. Úsalo al terminar de planificar un cambio, al empezar o retomar su implementación, en cada subpaso, al terminar cada tarea y al descubrir algo.
---

# handoff

El estado del trabajo en curso vive en `openspec/changes/<cambio>/handoff.md`, no en la sesión. Una sesión puede cortarse en cualquier momento, así que el handoff se mantiene al día **mientras** se trabaja, no al final.

Dos herramientas, dos preguntas:
- **`handoff.md` en disco** responde *"¿dónde estábamos?"*. Se actualiza en cada subpaso.
- **Los commits de la rama del cambio** responden *"¿desde dónde se puede confiar?"*. Hay uno por tarea terminada.

## Al terminar de planificar un cambio

El agente que planifica (por ejemplo, con `openspec-propose`) crea `handoff.md` con la plantilla de abajo antes de terminar. En **Decisiones menores** deja las decisiones de la planificación que no quedaron en los artefactos, y en **Próximo paso**, la primera tarea.

## Roles

El trabajo de un cambio tiene **roles**: quien planifica, quien implementa y quien revisa. El handoff y `tasks.md` nombran los pasos **por rol** ("el revisor"), nunca por herramienta ni por modelo ("Claude"), porque puede haber varios agentes de la misma marca. La sección **Roles** del handoff registra qué agente asignó el usuario a cada rol. Si un paso le toca a un rol que no es el tuyo, o no sabes cuál es tu rol, **no lo asumas**: déjalo constar en el handoff y detente.

## Al empezar o retomar la implementación

Antes de tocar código:

1. Lee `AGENTS.md`, `openspec/changes/<cambio>/handoff.md` y `openspec/changes/<cambio>/tasks.md`. Si no existe `handoff.md`, créalo con la plantilla.
2. Trabaja en la rama `change/<cambio>`. Si no existe, créala desde `main`: `git switch -c change/<cambio> main`. Nunca implementes directamente en `main`.
3. Ejecuta `git log --oneline main..HEAD` para ver las tareas ya cerradas en la rama y qué agente cerró cada una, y después `git status`. **Si hay cambios sin commitear**, el agente anterior se cortó a mitad de **Próximo paso** (o los describió en *Dejo sin commitear*, si el cambio de agente fue voluntario). Revisa `git diff` y corre los tests para decidir si terminar ese trabajo o descartarlo (ver *Cómo deshacer*).
4. **Corre los tests** (`go test ./...`) para confirmar el punto de partida real. No confíes solo en lo escrito.
5. Continúa desde **Próximo paso**. No rehagas una tarea marcada `[x]` sin leer antes **Decisiones menores** y **Descartado**.
6. Actualiza **Estado** con tu etiqueta de agente y la fecha (`date +%F`).
7. **Si no hay nada que retomar** (todas las tareas cerradas, el árbol limpio y el próximo paso le toca a otro rol o al usuario): corre los tests, deja constancia en **Estado** de lo que verificaste y detente. No inventes trabajo.

## Durante el trabajo

- **En cada subpaso:** actualiza **Estado** y **Próximo paso** en disco. Es barato y es lo que sobrevive a un corte.
- **Al terminar una tarea de `tasks.md`** (con sus tests pasando): márcala `[x]`, actualiza **Último punto verde** (sin hash: no se puede conocer antes de crear el commit) y haz un commit en la rama con el código y el `handoff.md` juntos:
  `wip(<cambio>): <id de la tarea> <qué se hizo> [<herramienta>/<modelo>:<rol>]`
  La etiqueta (por ejemplo, `[antigravity/gemini:implementador]` o `[claude-code/opus:revisor]`) permite saber después quién hizo qué, con qué rol y hasta dónde volver. El rol hace falta porque dos agentes del mismo modelo pueden tener roles distintos; para ver solo los commits de un rol: `git log --oneline --grep=':revisor]' main..HEAD`. Un commit que no cierra una tarea (una revisión, un ajuste del handoff) usa `wip(<cambio>): revisión …` o `wip(<cambio>): handoff …`.
- **Si escribes un test que `tasks.md` no lista**, agrega su línea `- [ ] Tests: <ruta>` en la tarea correspondiente y anótalo en **Decisiones menores**.
- **Antes de un paso riesgoso** (refactor grande, experimento): escribe en **Próximo paso** qué vas a intentar.
- **Al descubrir algo** (un comportamiento inesperado, una trampa, un límite): agrégalo a **Hallazgos y trampas** en ese momento.
- **Al decidir algo menor** que el resto del trabajo da por hecho: agrégalo a **Decisiones menores** con su razón. Si la decisión sigue vigente después de archivar, va en un ADR (`AGENTS.md` §3.2).
- **Al abandonar un camino:** agrégalo a **Descartado** con el motivo.
- **Si dejas el trabajo a propósito** (cambio voluntario de agente) con algo sin commitear, descríbelo en *Dejo sin commitear*.

## Cómo deshacer

Todo esto se hace **solo en la rama del cambio, nunca en `main`**.

| Qué deshacer | Comando | ¿Quién decide? |
| :--- | :--- | :--- |
| Solo lo que quedó a medias (sin commitear) tras un corte, **conservando el `handoff.md`** | `git restore -- . ':!openspec/changes/<cambio>/handoff.md' && git clean -fd -e openspec/changes/<cambio>/handoff.md` | El agente, dejando nota en **Descartado** |
| Lo que hizo un agente, conservando lo de otro | `git log --oneline main..HEAD` para ubicar el último commit bueno, y después `git reset --hard <commit>` | **Solo con confirmación explícita del usuario** |
| Las últimas N tareas | `git reset --hard HEAD~N` | **Solo con confirmación explícita del usuario** |
| Todo el cambio | `git switch main && git branch -D change/<cambio>` | **Solo con confirmación explícita del usuario** |

El descarte sin commitear excluye el `handoff.md` a propósito: puede tener hallazgos y notas que el agente anterior escribió antes del corte, y un `git restore .` los borraría junto con el código. Borrar trabajo commiteado nunca es una decisión del agente: que el enfoque del agente anterior no se entienda a la primera no significa que esté roto. Si se descarta trabajo, anota en **Descartado** qué se descartó y por qué, y ajusta **Próximo paso**.

## Al archivar

- Promueve los hallazgos durables, y marca en el handoff a dónde fue cada uno:
  - **Trampas transversales de entorno o herramientas** → `AGENTS.md` §4 (respetando su tope).
  - **Trampas propias de un módulo** → un test que la reproduzca, más un comentario corto en el código que remita a ese test.
  - **Decisiones durables** → un ADR. **Cambios de estructura** → `docs/ARCHITECTURE.md`.
- Antes de archivar, si `main` avanzó desde que se creó la rama (por ejemplo, por un fast-track), tráelo a la rama con `git merge main` y corre `go test ./...`. Usa `merge` y no `rebase`: el rebase reescribe los commits `wip` y su etiqueta. Así la integración se prueba en la rama y la comprobación del paso 3 no muestra diferencias.
- Integra la rama en `main`, en este orden:
  1. Commit final en la rama con lo que dejó el archivado, que no hace commit por su cuenta: `git add -A && git commit -m "chore(<cambio>): archivar cambio"`. Hace falta `add -A` y no `commit -a`, porque el archivado **mueve** el cambio a una ruta nueva en `archive/` y `-a` no incluye archivos nuevos. Verifica con `git status` que no queda nada pendiente.
  2. `git switch main && git merge --squash change/<cambio> && git commit -m "<tipo>(<cambio>): <resumen>"`.
  3. Comprueba que ese commit existe en `main` (`git log -1`) y que `git diff main change/<cambio>` no muestra diferencias.
  4. Recién entonces borra la rama con `git branch -D change/<cambio>`. Después de un *squash*, git no reconoce la rama como integrada y `-d` falla. Este `-D` es la **única excepción** a la regla de confirmación: queda autorizado porque el usuario pidió archivar y las comprobaciones del paso 3 pasaron.

## Reglas

- **Máximo una página.** **Estado**, **Próximo paso** y **Último punto verde** se reescriben. Las demás secciones crecen, pero se compactan:
  - Una pregunta respondida pasa en una línea a **Decisiones menores** y se borra de **Preguntas para el usuario**.
  - Un hallazgo ya promovido se reduce a una línea con su destino.
  - Las entradas antiguas se pueden resumir, conservando la decisión o el descarte.
- **Próximo paso** es una acción concreta y verificable, no "seguir con la tarea".
- **No guardes datos que caducan** (cantidad de líneas, tamaños, conteos): anota cómo medirlos (por ejemplo, `wc -w docs/ARCHITECTURE.md`), no el valor.
- **Sin un humano disponible:** si un paso requiere confirmación del usuario y no hay nadie que la dé, no lo hagas: déjalo constar en el handoff y detente.

## Plantilla

```markdown
# Handoff: <cambio>

## Estado
- **Tarea:** <id de tasks.md, por ejemplo 5.3> — <subpaso>
- **Agente y fecha:** <herramienta>/<modelo>:<rol>, <AAAA-MM-DD>

## Roles
- **Implementador:** <herramienta>/<modelo asignado por el usuario>
- **Revisor:** <herramienta>/<modelo asignado por el usuario>

## Próximo paso
<una acción concreta y verificable>

## Último punto verde
- **Tarea cerrada:** <id> (el commit es el último de `git log --oneline main..HEAD`)
- **Dejo sin commitear (solo si el cambio de agente es voluntario):** <archivos y su estado, o "nada">

## Hallazgos y trampas
- <hallazgo> → <promovido a: AGENTS.md §4 / test <ruta> / ADR-XXXX / ARCHITECTURE.md / pendiente>

## Decisiones menores
- <decisión> — <razón>

## Descartado
- <qué se probó o se descartó> — <por qué>

## Preguntas para el usuario
- <pregunta abierta>
```
