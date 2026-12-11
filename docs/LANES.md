# Lanes en `yoby`

Las lanes permiten trabajar en paralelo sobre varios frentes dentro de un mismo workspace local, con worktrees independientes de Git bajo `workspaces/<ws>/lanes/<nombre>/<repo>` y una sesión propia de zellij por lane ([ADR-0017](adr/0017-lanes.md)).

## Migración de un workspace existente

Los workspaces creados antes de L1 pueden seguir abriéndose normalmente mientras ninguno de sus repositorios use worktrees relativos. Para habilitar lanes en un workspace existente:

1. **Actualizar la experiencia** a una imagen con Git 2.48 o posterior (`dev.yoby.experience.relative-worktrees=true`):
   ```bash
   yoby experience upgrade <ws>
   yoby experience upgrade <ws> --yes
   ```
2. **Recrear el contenedor una vez** si ya existía un contenedor previo sin el montaje escribible `/workspace/lanes`:
   ```bash
   yoby open <ws> --recreate
   ```
   Las carpetas persistentes (`repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`) y los worktrees existentes se conservan.

> **Compatibilidad tras usar lanes:** al abrir una lane, Git activa `worktree.useRelativePaths` y `extensions.relativeWorktrees` en cada repositorio. Aunque más adelante se cierre la última lane, esa extensión permanece activa en `.git/config`, por lo que `yoby experience rollback <ws>` rechazará volver a una experiencia anterior incompatible.

## Uso con tareas importadas de mise

Por seguridad ([ADR-0014](adr/0014-aplicacion-de-las-capas-de-mise.md) y [ADR-0019](adr/0019-importacion-mise-al-catalogo.md)):

- Dentro del contenedor, mise ignora cualquier `mise.toml` y `mise-tasks/` dentro de `/workspace/repositories` y `/workspace/lanes`.
- Las tareas importadas en el catálogo conservan su directorio aprobado bajo `/workspace/repositories/<repo>`. Si invocas una tarea importada desde una lane, se ejecutará sobre el checkout principal aprobado (no sobre la lane).
- Para ejecutar pruebas o comandos sobre el checkout de una lane, ejecútalos directamente dentro de `/workspace/lanes/<nombre>/<repo>` (por ejemplo, `go test ./...`, `just`, o invocando el binario/script de la lane desde ese directorio).

## Cierre seguro y escritores externos

`yoby lane close <ws> <nombre>` coordina con el resto de los comandos de `yoby` mediante el candado compartido del workspace, comprueba cambios sin commit, archivos ignorados, marcas del índice y operaciones de Git en curso, detiene la sesión de zellij de la lane y revalida los worktrees antes de retirarlos.

Los procesos externos a `yoby` (editores del host, watchers o agentes fuera de la sesión de la lane) pueden escribir archivos después de la última comprobación: detenlos antes de ejecutar `yoby lane close`. Las ramas `lane/<nombre>` y sus commits se conservan siempre; puedes reabrir la lane más adelante con `yoby lane open <ws> <nombre> --resume`.
