# Design: entorno-propio

## Context

Las decisiones duraderas están en dos ADR, que este diseño solo enlaza:

- [ADR-0026](../../../docs/adr/0026-carpetas-del-home-persistentes.md): carpetas del home persistentes declaradas por el perfil.
- [ADR-0027](../../../docs/adr/0027-identidad-de-git-del-workspace.md): identidad de git del workspace.

Lo que sigue son las decisiones tácticas de la implementación.

El cambio cruza el catálogo, el plan de `open`, la configuración de Compose, la revisión de `experience upgrade|rollback` y la imagen. En el código actual:

- **Catálogo:** `internal/catalog/load.go` decodifica cada entidad con `decodeStrictTOML`, y `loadProfile` (`internal/catalog/mise.go`) interpreta el perfil.
- **Plan de `open`:** se arma en el host y se aplica en el target, local o remoto, con `port.Apply`. Cualquier paso nuevo (`MkdirStep`, `WriteFileStep`) funciona igual en los dos.
  - Tiene dos fases. `workspace.PlanOpen` da la estructura, el clonado y el hash con el que se decide si el contenedor está desactualizado.
  - Después del clonado, `workspace.PlanOpenPublish` genera de nuevo Compose y lo publica (`internal/commands/open.go`).
  - El arranque de `lane open` repite las dos fases (`internal/commands/lane.go`).
- **Montajes:** van en `RenderComposeJSON` (`internal/workspace/compose.go`). Su hash ya alimenta el aviso de contenedor desactualizado (`workspace.IsStale`).
- **Choques con el perfil:** `detectProfileExperienceConflicts` (`internal/commands/open.go`) los usa `open` y también la revisión de `experience`.
- **Etiquetas de la imagen:** se leen en `internal/experience/experience.go`.
- **Identidad global de git:** ya se lee con `git.ReadGlobalIdentity` (`internal/sys/git/git.go`).

## Goals / Non-Goals

**Goals:**
- Ninguna lógica nueva fuera de las capas que ya tiene cada parte: el núcleo produce el plan y la configuración, y `internal/sys` lee git.

**Non-Goals:**
- Migrar los datos que un contenedor ya tenía en su home a las carpetas nuevas. La primera apertura con la carpeta declarada empieza vacía.

## Decisions

1. **Tipos de dominio en el borde.**
   - `Profile` gana `Persist() []PersistDir` (carpeta del home y nivel, válidos por construcción).
   - `Identity` gana `Git() (GitIdentity, bool)`.
   - `profile/yoby.toml` se decodifica con `decodeStrictTOML`. `[persist]` es un mapa de carpeta a nivel; el decodificador estricto no ve sus claves como campos, así que su validación la hace un parser propio.
2. **`home` y `git` entran en `WorkspaceSubdirs`.** Así los crean `workspace create` y la estructura de `open`, y `CheckWorkspacePaths` comprueba que no sean enlaces antes de escribir por ruta en ellas. `user/home/` entra en `addUserDirs`, con `0700`.
3. **Mismas entradas en todas las fases.**
   - `OpenPlanInput` gana `Persist` (las carpetas del perfil) y `GitIdentity`.
   - Una sola función de `internal/commands` arma esas dos entradas a partir del catálogo y del host, y la usan las cinco llamadas:
     - en `open`, `PlanOpen` y `PlanOpenPublish`;
     - en `lane open`, el `PlanOpen` de la preparación cuando faltan clones, el `PlanOpen` del arranque cuando no faltan, y `PlanOpenPublish`.
   - Los tests no se apoyan solo en el hash, que no ve una identidad omitida (decisión 5). En `open` local y remoto, y en `lane open` con y sin clones faltantes, comprueban:
     - que se crean las carpetas persistentes;
     - que el hash de `PlanOpen` es igual al de la configuración publicada;
     - el contenido de `git/config`.
4. **Carpetas persistentes en el plan.**
   - `PlanOpen` agrega un `MkdirStep` por carpeta, en la fase de estructura, creando sus padres (`user/home/.local/share/`, etc.).
   - `RenderComposeJSON` agrega un montaje con escritura por carpeta, ordenado por ruta para que el hash sea estable.
   - El test de montajes anidados (`mount_rule_test.go`) se extiende con carpetas de los dos niveles.
5. **Identidad de git en el plan.**
   - `open` resuelve la identidad en el host: primero el `[git]` del perfil de identidad, y si no está, `local.ReadHostGitIdentity`, una función nueva sobre `git.ReadGlobalIdentity`.
   - `PlanOpenPublish` agrega un `WriteFileStep` atómico a `git/config`, siempre, también vacío, para que una identidad quitada deje de aplicarse. Va en esa fase para que también lo escriba el arranque de `lane open`, y antes de levantar Compose.
   - El montaje de `git/` en `/etc/yoby/git` es fijo y no depende del contenido, así que cambiar la identidad no cambia el hash.
   - El render del archivo (comillas y escapes) es una función pura con tests propios.
6. **Comprobaciones de la imagen.**
   - `internal/experience` gana `PersistBases(labels)` y `IncludesGitIdentity(labels)`, con las constantes de las dos etiquetas nuevas.
   - `detectProfileExperienceConflicts` agrega `PersistUnsupported` y `PersistConflicts`.
     - Un conflicto es una carpeta igual a un archivo con defaults de la experiencia, o que lo contiene, comparando por componentes: `~/.config/lazy` no contiene `~/.config/lazygit/config.yml`.
     - `open` los convierte en `profile.persist_unsupported` o `profile.persist_conflict` después de `profile.dotfile_conflict`.
     - La revisión de `experience` los informa con los demás choques.
     - `experienceConflictError` los suma, para que `upgrade --yes` y `rollback --yes` no apliquen nada. El código es el del primer tipo presente (herramientas, dotfiles, sin soporte, con defaults) y el mensaje nombra todos.
   - La sugerencia de `experience upgrade` usa el mismo `upgradeTarget` que ya agrega `--target <id>` en un target remoto.
   - El aviso de identidad no aplicada se agrega a `warnings` y, con `--here`, se escribe en `Progress` antes de conectar, como los avisos de la importación de mise.
7. **Imagen.**
   - Agrega `gcc` y `libc6-dev` al primer `apt-get install`.
   - Agrega `~/.local/state` y `~/.cache` al `mkdir -p` del home, con su `chown`. Quedan bajo `/home/yoby`, que el `entrypoint.sh` ya ajusta al UID del target, podando los puntos de montaje.
   - Crea `/etc/yoby/git` como punto de montaje. Se monta en solo lectura, así que su dueño dentro del contenedor es el de la carpeta del target, y el `entrypoint.sh` no lo toca.
   - Agrega un `/etc/gitconfig` con el include.
   - Agrega las etiquetas `dev.yoby.experience.persist-bases` y `dev.yoby.experience.git-identity`.
   - No cambia el contrato: una imagen sin las etiquetas sigue siendo compatible.
8. **Orden de implementación.**
   1. Catálogo.
   2. Etiquetas y choques.
   3. Estructura y Compose.
   4. Identidad.
   5. Imagen.
   6. Pruebas de integración con el canal `local`.

   La publicación de `experience-v3` y su PR de digest van después de integrar en `main`, con autorización del usuario, como en `perfil-propio`.

## Risks / Trade-offs

- **[Todo contenedor existente queda desactualizado una vez]** porque cambia el hash de la configuración con el montaje fijo de `git/`. → Antes del MVP no hay workspaces que migrar. El aviso ya sugiere `--recreate`.
- **[Un workspace con la experiencia v2 y carpetas persistentes no abre]** (`profile.persist_unsupported`). → El mensaje sugiere `yoby experience upgrade`. Para probar antes de publicar v3 se usa el canal `local`.
- **[Una carpeta del home que ya tenía datos en el contenedor queda tapada por el montaje vacío]** al recrear. → Es el comportamiento esperado: el contenedor se recrea desde cero. Queda dicho en los Non-Goals.
- **[`gcc` agranda la imagen]** unas decenas de MB. → Se acepta: nvim-treesitter y otras herramientas lo necesitan.
