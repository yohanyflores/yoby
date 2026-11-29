---
name: worktree
description: Crea y cierra el git worktree donde se trabaja un cambio, fuera del flujo de OpenSpec. Úsalo cuando el usuario pida abrir un cambio en un worktree, cerrarlo, integrarlo en la rama base o limpiar su worktree.
---

# worktree

Un cambio se puede trabajar en la rama base o en su propio worktree: `../<repo>.worktrees/<cambio>`, en la rama `change/<cambio>`. **Lo decide el usuario en cada cambio.** OpenSpec y el skill `handoff` no saben de worktrees: dentro de uno, el repositorio se ve como cualquier otro.

## El ciclo

1. **`new`**, desde la copia principal: crea el worktree y la rama a partir de la rama base, que es la que está abierta en la copia principal.
2. **El usuario abre la sesión del agente dentro del worktree** y ahí se hace todo el ciclo: proponer, implementar, revisar y archivar. La sesión que corrió `new` no se muda al worktree.
3. **Commit final en el worktree**, después de archivar: `git add -A && git commit`. El archivado de OpenSpec no hace commit y mueve archivos, y el cierre solo integra lo commiteado.
4. **`close`**, desde la copia principal: integra la rama en la base con un solo commit (*squash*) y después quita el worktree y la rama.

## Uso

El script está en `scripts/change.sh`, dentro del directorio de este skill:

```bash
.agents/skills/worktree/scripts/change.sh new <cambio>
.agents/skills/worktree/scripts/change.sh close <cambio> -m "<tipo>(<cambio>): <resumen>"
```

- **`close` commitea en la rama base.** Lo corre el usuario o, solo con su autorización explícita, un agente que trabaja en la copia principal.
- Antes de tocar nada, `close` comprueba: que la copia principal esté limpia (si no, el squash absorbería lo que haya en el stage), que el worktree no tenga cambios sin commitear, que la rama tenga cambios netos respecto de la base y que la base no haya avanzado. Si alguna falla, se detiene sin cambiar nada y dice qué hacer.
- **Si la base avanzó** (por ejemplo, por un fast-track): en el worktree, `git merge <base>` (sin conflictos, el merge ya hace su commit; con conflictos, se resuelven y se commitea), se corren los tests y se vuelve a correr `close`.
- Después del squash, `close` solo borra el worktree y la rama si la base quedó idéntica a la rama.

## Reglas

- **Nunca cambies de rama en la copia principal.** Git no deja abrir la misma rama en dos lugares, y la copia principal es donde trabaja el usuario.
- **No ejecutes el script desde dentro del worktree**: se niega, porque `close` borraría el directorio en el que estás parado.
- **Abandonar un cambio** (`git worktree remove --force` y `git branch -D` sin integrar) borra trabajo: **solo con confirmación explícita del usuario**.
- Tests del script: `bash .agents/skills/worktree/scripts/test_change.sh`.
