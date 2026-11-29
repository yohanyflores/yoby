---
name: handoff
description: Mantiene y retoma la bitácora de traspaso (handoff.md) del cambio de OpenSpec en curso, para que cualquier agente pueda continuar el trabajo si la sesión se corta o el usuario cambia de agente. Úsalo al terminar de planificar un cambio, al empezar o retomar su implementación, en cada subpaso, al terminar cada tarea y al descubrir algo.
---

# handoff

El estado del trabajo en curso vive en `openspec/changes/<cambio>/handoff.md`, no en la sesión. Una sesión puede cortarse en cualquier momento, así que el handoff se mantiene al día **mientras** se trabaja, no al final. Un fast-track que se corta a la mitad usa un `HANDOFF.md` temporal en la raíz, que se borra al terminar.

El handoff es memoria: no depende de dónde se trabaja el cambio. Funciona igual en la rama base que en un worktree (skill `worktree`).

## Al terminar de planificar

El agente que planifica (por ejemplo, con `openspec-propose`) crea `handoff.md` con la plantilla de abajo. En **Decisiones menores** deja lo que decidió y no quedó en los artefactos, y en **Próximo paso**, la primera tarea. En `change/<cambio>`, commitea la planificación (ver **Commits**).

## Roles

Un cambio tiene **roles**: planificador, implementador y revisor. El handoff y `tasks.md` nombran los pasos **por rol** ("el revisor"), nunca por herramienta ni por modelo, porque puede haber varios agentes de la misma marca. La sección **Roles** registra qué agente asignó el usuario a cada uno. Si un paso es de otro rol, o no sabes cuál es el tuyo, **no lo asumas**: déjalo constar y detente.

## Al retomar

Antes de tocar nada:

1. Lee `AGENTS.md`, el `handoff.md` y el `tasks.md` del cambio.
2. Mira `git branch --show-current` y `git status`:
   - **En `change/<cambio>`:** lo commiteado es confiable. Si hay cambios sin commitear, la sesión anterior se cortó a mitad de **Próximo paso**: revisa `git diff` y decide si terminar ese trabajo o descartarlo.
   - **En la rama base:** todo el cambio está sin commitear, incluida la planificación y las tareas `[x]`. El handoff y `tasks.md` dicen qué está hecho. Revisa `git diff` solo para entender el subpaso que quedó a medias.
3. **Corre los tests** (`go test ./...`) para confirmar el punto de partida real. No confíes solo en lo escrito.
4. Sigue desde **Próximo paso** y actualiza **Estado**. No rehagas una tarea marcada `[x]` sin leer antes **Decisiones menores** y **Descartado**.

Si no hay nada que retomar (tareas cerradas y el siguiente paso es de otro rol o del usuario), deja constancia en **Estado** de lo que verificaste y detente.

## Durante el trabajo

- **En cada subpaso:** actualiza **Estado** y **Próximo paso** en disco. Es barato y es lo que sobrevive a un corte.
- **Al descubrir algo** (una trampa, un límite, un comportamiento inesperado): anótalo en **Hallazgos** en ese momento.
- **Al decidir algo menor** que el resto da por hecho: anótalo en **Decisiones menores** con su razón. Si sigue vigente después de archivar, va en un ADR (`AGENTS.md` §3.2).
- **Al abandonar un camino:** anótalo en **Descartado** con el motivo.
- **Si escribes un test que `tasks.md` no lista**, agrega su línea `- [ ] Tests: <ruta>`.

## Commits

Mira la rama con `git branch --show-current`.

- **En la rama de un cambio** (`change/<cambio>`): haz un commit al cerrar la planificación (artefactos y `handoff.md`) y después uno simple cada vez que una tarea o un bloque queda en verde, con el código y el handoff juntos y un mensaje libre (por ejemplo, `wip(<cambio>): 3.2 parser del catálogo`). El último commit es el punto desde el que se puede confiar. Después de archivar, haz el commit final con `git add -A`: el archivado mueve archivos y no hace commit.
- **En la rama base** (`main`): **no commitees**. Deja los cambios en el árbol; el usuario los revisa y commitea.

Descartar:
- **En `change/<cambio>`**, el agente puede descartar lo que quedó sin commitear tras un corte, **conservando el `handoff.md`** y anotándolo en **Descartado**.
- **En la rama base**, nunca descartes en bloque (`git restore`, `git clean`, `git stash`): borraría todo el cambio. Repara hacia adelante, o revierte a mano solo lo del subpaso roto, sin tocar las tareas `[x]` ni los artefactos.
- Descartar trabajo commiteado (`git reset --hard`, borrar la rama) requiere **confirmación explícita del usuario**.

## Al archivar

Promueve los hallazgos durables y marca en el handoff a dónde fue cada uno:
- **Trampas transversales de entorno o herramientas** → `AGENTS.md` §4, respetando su tope.
- **Trampas propias de un módulo** → un test que las reproduzca.
- **Decisiones durables** → un ADR. **Cambios de estructura** → `docs/ARCHITECTURE.md`.

## Reglas

- **Máximo una página.** **Estado** y **Próximo paso** se reescriben; las demás secciones se compactan: una pregunta respondida pasa en una línea a **Decisiones menores**, un hallazgo promovido queda en una línea con su destino.
- **Próximo paso** es una acción concreta y verificable, no "seguir con la tarea".
- **No guardes datos que caducan** (cantidad de líneas, conteos): anota cómo medirlos.
- **Sin un humano disponible:** si un paso requiere confirmación del usuario y no hay nadie que la dé, déjalo constar y detente.

## Plantilla

```markdown
# Handoff: <cambio>

## Estado
- **Tarea:** <id de tasks.md> — <subpaso>
- **Agente y fecha:** <herramienta>/<modelo>:<rol>, <AAAA-MM-DD>

## Roles
- **Planificador:** <herramienta>/<modelo>
- **Implementador:** <herramienta>/<modelo, o "pendiente de asignar">
- **Revisor:** <herramienta>/<modelo, o "pendiente de asignar">

## Próximo paso
<una acción concreta y verificable>

## Hallazgos
- <hallazgo> → <promovido a: AGENTS.md §4 / test <ruta> / ADR-XXXX / ARCHITECTURE.md / pendiente>

## Decisiones menores
- <decisión> — <razón>

## Descartado
- <qué se probó o se descartó> — <por qué>

## Preguntas para el usuario
- <pregunta abierta>
```
