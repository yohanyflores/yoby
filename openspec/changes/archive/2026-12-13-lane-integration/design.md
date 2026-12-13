# Diseño

## Contexto

Las reglas durables están en el [ADR-0020](../../../docs/adr/0020-integracion-de-lanes.md): base de origen, merge de tres vías según de dónde partió la lane, marca, destino, avance verificado, `--strict`, historia ambigua y el riesgo conocido de la configuración de Git. Aquí solo va cómo se construye este cambio. Lo que ya existe:

- `internal/sys/git/worktree.go` ejecuta Git en el target con `runGitSafe`. Esa función bloquea hooks, `fsmonitor`, editor y `sshCommand`, pero **no** los filtros, drivers ni programas definidos en la configuración local del repo. Se trata en el hito H9, para todo el Git en el target; L2 usa `runGitSafe` como está (tarea 0.2).
- `WorktreeAdd` crea las ramas con `--no-track`. `InspectWorktreeStatus` detecta archivos ocultos por la configuración y operaciones en curso; su `Clean()` también rechaza cualquier ignorado, lo que sirve para cerrar una lane pero no para el destino.
- `lane list` no invoca Docker. `lane diff` y `lane apply` siguen ese camino: no consultan Docker, con la lane abierta o cerrada.

## Objetivos y límites del diseño

- Las marcas pendientes y la linealidad se deciden con lecturas simples de Git **antes** del `merge-tree`. La base del merge la calcula Git.
- La consulta y el preflight no crean commits de integración, refs ni cambios en el índice, el checkout o la configuración. Sí pueden escribir objetos sin ref: los de `merge-tree --write-tree` y el destino virtual, que no depende de la identidad del usuario. Eso es compatible con "consulta sin efectos".
- Los efectos de `apply` son pasos del plan con contratos propios, definidos y probados antes que los planes que los usan.
- Todas las lecturas usan OIDs y refs completas (`refs/heads/…`, `refs/remotes/…`), para no confundirse con tags del mismo nombre.

## Decisiones

### Flujo de `lane apply`

```mermaid
sequenceDiagram
  participant C as commands
  participant G as sys/git
  participant W as workspace
  participant X as sys/local
  C->>G: observar ramas, base, reflog, marcas, origin/HEAD, identidades, estado y merges del tramo
  C->>W: elegir caso, marcas pendientes, ambigüedad y linealidad por repo (puro)
  W-->>C: padres del destino virtual, lane.ambiguous o lane.unsupported
  C->>G: destino virtual (si hace falta) y merge-tree final
  C->>W: PlanLaneApply(observaciones, arboles y conflictos)
  W-->>C: plan, o error con precedencia y todos los repos
  loop por repo pendiente
    C->>X: paso de integracion: revalidar, commit-tree, avanzar, verificar
    X-->>C: commit, rechazo previo o fallo de publicacion
  end
  C-->>C: integrados, omitidos, avisos, partial_apply o publish_failed
```

- **Caso del repo:** `merge-base --is-ancestor <base de origen> <destino>` decide si el destino contiene la base (caso A) o no (caso B).
- **Marcas pendientes:** las marcas válidas cuyo commit integrado `S` no es ancestro de la lane. Las marcas cuyo `S` la lane ya incorporó quedan cubiertas por el propio destino.
- **Ambigüedad:** con marcas pendientes, cada commit de `merge-base --all <destino> <lane>` debe ser ancestro de la base de origen o de **todos** los commits marcados pendientes más recientes (los que no son ancestros de otro pendiente). Si no, el repo queda `bloqueada` con `lane.ambiguous` y la sugerencia de incorporar el destino actual en la lane, que deja sin marcas pendientes. El predicado es del revisor, que lo probó con su matriz en Git 2.48 y 2.56; el planificador reprodujo con Git 2.56.1 el caso de la rama lateral `X` (la regla anterior lo dejaba pasar y daba `f=0`; esta lo bloquea). **Guarda de bases cruzadas:** también es `lane.ambiguous` si `merge-base --all <destino> <lane>` da más de una base y hay alguna marca incorporada (una marca válida cuyo `S` es ancestro de la lane). Cuenta el número de bases que devuelve `merge-base --all`, no el de ancestros comunes: después de incorporar el destino puede haber varios ancestros comunes y una sola base. Con varias bases, Git construye una base virtual que no sabe que cada `S` equivale a su `L`, y puede deshacer un cambio del destino sin conflicto: el revisor lo reprodujo en la ronda 7 con una rama nacida en `L1` y unida al destino, y el planificador lo confirmó con Git 2.56.1 (`f=0` con `merge-tree` y con `git merge`). La guarda no mira las marcas pendientes, que ya cubre el predicado anterior, para no bloquear los hotfix incrementales del caso B en repos con bases cruzadas entre la rama de release y el destino. Bloquea de más una lane ya integrada que incorpora el destino y además une una rama compartida nacida antes de esa integración; incorporar el destino actual la desbloquea. **Sugerencia:** incorporar el destino actual y revisar el resultado de ese merge aunque no tenga conflictos; con la rama nacida en `L1`, `git merge` del destino en la lane también deja `f=0` sin conflicto, y el usuario debe corregirlo antes de reintegrar. **Contrato:** ante una historia que no sabe interpretar, yoby bloquea; un bloqueo de más no es un error, un resultado incorrecto sin bloqueo sí. Sin marcas válidas, el resultado con bases cruzadas es el mismo que daría `git merge`, y eso es un límite declarado.
- **Destino virtual:** en el caso A sin marcas pendientes, es el destino. Si no, es un commit temporal sin ref, creado con `commit-tree <árbol del destino> -p <destino> [-p <base de origen>] -p <L>…`: la base de origen va como padre en el caso B, y hay un padre por cada commit marcado pendiente. Se crea con identidad y fecha fijas de yoby (`GIT_AUTHOR_*` y `GIT_COMMITTER_*` en el entorno). Así declara que lo que la lane recibió de su origen y lo integrado por esas marcas ya está en el destino, y **Git calcula la base** con su propio algoritmo, que resuelve merges cruzados, varias bases y candidatos no ordenables. La consulta solo escribe objetos y no depende de la identidad del usuario.
- **Caso B, linealidad:** el tramo empieza en el commit marcado más reciente o en la base de origen. Si `rev-list --merges <lane> ^<destino> ^<base de origen> ^<L>…` (con todos los padres del destino virtual excluidos) no está vacío, el resultado es `lane.unsupported` con la sugerencia de rehacer la lane sobre el destino. Si está vacío, Git elige como base el inicio del tramo, sin depender del orden de `git log`; el revisor lo verificó con `H1` y `H2` en los dos órdenes.
- **Merge final:** `merge-tree --write-tree -z --name-only --messages <destino virtual> <lane>`, con `-c merge.renames=true -c merge.directoryRenames=conflict` (los valores por defecto de Git) para que la configuración del repo no oculte un renombre contra un borrado. El árbol resultante se aplica sobre el destino real. El planificador validó con Git 2.56.1, en repos temporales, el incremental con el destino cambiando lo mismo, tres marcas no ordenables, el hotfix con `H2` y el renombre con `merge.renames=false`.
- **Commits que trae:** `rev-list <lane> ^<destino> ^<base de origen> ^<L>…`, excluyendo el commit de **todas** las marcas válidas (no solo las pendientes), con los merges marcados como tales, para mostrarlos y para el mensaje. Una lane que solo trae la resolución de un merge muestra ese merge. Esto no decide el resultado.
- **Estado del repo en `diff`:** en este orden, `sin_rama`; `bloqueada` si la base es desconocida o inválida (antes de mirar la contención); `sin_cambios` si la punta es la base de origen; `integrada` si la punta es el commit de una marca válida o es ancestro del destino; `bloqueada` o `conflicto` según el resto del preflight; `sin_cambios` si el árbol final es igual al del destino; si no, `pendiente`.
- **Marcas:** `git log <destino> ^<merge-base(destino, base de origen)> --fixed-strings --grep "Yoby-Lane: <nombre> " -z --format=%H%x00%B`, con el trailer parseado del último párrafo. Si no hay ancestro común, se omite el `^`. Una marca es válida si coinciden el nombre y la base, y si su commit es ancestro de la lane.
- **Archivos y renombres:** `diff -z --name-status -M <destino> <árbol final>`.
- **Gitlinks:** `diff-tree -r -z --raw <destino> <árbol final>`. Si el modo anterior o el nuevo es `160000`, el resultado es `lane.unsupported`. Un submódulo agregado y quitado dentro de la lane no aparece.
- **Colisiones en el destino:** por cada ruta que el árbol final agrega o convierte en otro tipo respecto del destino, se comprueba en disco la ruta y cada directorio padre. Un padre que ya existe como directorio es compatible. Una entrada que el destino no rastrea, en la ruta o en un padre que no es directorio, es `lane.target_dirty`. La limpieza general usa `InspectWorktreeStatus` sin tener en cuenta `IgnoredFiles`: los ignorados ajenos no bloquean.
- **Identidad:** `git var GIT_AUTHOR_IDENT` y `git var GIT_COMMITTER_IDENT`, en cada repo pendiente. Solo `apply` la exige.
- **Precedencia de errores:** el núcleo produce todos los problemas por repo y elige el código por nivel (el orden está en la spec) y por orden del proyecto. El resultado JSON lleva la lista completa.
- **Paso de integración por repo:**
  1. **Antes:** `symbolic-ref -q HEAD` es `refs/heads/<rama>`; `rev-parse refs/heads/<rama>` es el commit observado; `write-tree` es el árbol observado; `InspectWorktreeStatus` (sin ignorados) está limpio, y la comprobación de colisiones se repite. Si algo falla, es un rechazo previo, sin efectos.
  2. **Integración:** `commit-tree <árbol final> -p <observado>` con el mensaje en un archivo temporal, y luego `merge --ff-only --no-overwrite-ignore --no-autostash <nuevo>` con `runGitSafe`.
  3. **Después:** `symbolic-ref -q HEAD` sigue en la rama esperada; la rama es el nuevo commit; `write-tree` es su árbol, y el estado está limpio.
  4. **Recuperación de un *lock*:** solo si HEAD sigue en la rama esperada, la rama sigue en el commit observado y el índice ya está en el árbol nuevo. En ese caso, `update-ref refs/heads/<rama> <nuevo> <observado>`, una vez, y se repite el punto 3.
  5. **Cualquier otra divergencia** (por ejemplo, que HEAD apunte a otra rama, avanzada o bloqueada) es `lane.publish_failed`, con la rama esperada y su OID, la rama actual y su OID, el árbol del índice y el commit creado. No se restaura nada.
  6. *Descartado:* actualizar la ref y después hacer `read-tree -m -u`. El planificador comprobó que `read-tree` sobrescribe un archivo ignorado.
- **Mensaje:** `-m`, o `Integra la lane <nombre>`, una línea en blanco y `- <asunto>` por cada commit que trae. Después, una línea en blanco y la marca. Una línea `Yoby-Lane:` en `-m` → `cli.usage`.
- **Checkout previsto:** antes de correr Git en `repositories/<repo>` o en `lanes/<nombre>/<repo>`, se reutiliza la comprobación de rutas de `open` y `lane` (`checkTargetRootAndPaths` y la lectura anclada). Además se compara `rev-parse --show-toplevel` con la ruta esperada.
- **Registro de la base en `lane open`:** después de cada `worktree add -b` exitoso, `git config branch.lane/<nombre>.yobyBase <oid>`, en el mismo paso. La reversión borra la rama y quita esa clave (`config --unset`). `git branch -d` y `-D` quitan la sección de configuración de la rama, así que el registro desaparece si el usuario borra la rama con Git (comprobado con Git 2.56.1).

### Estructura de código

- `internal/plan`: el paso de integración y el registro de la base dentro del paso de creación de worktrees.
- `internal/sys/git/integrate.go`: lecturas (base, reflog, ancestros, merges del tramo, marcas, `origin/HEAD`, identidades, colisiones y gitlinks), el destino virtual, el `merge-tree` y los efectos que usa el ejecutor.
- `internal/workspace/lane_integration.go`: base de origen, caso A o B, marcas pendientes, ambigüedad, linealidad, estados, precedencia, `PlanLaneApply` y la integración para `lane list`.
- `internal/commands/lane_integration.go`: `LaneDiff` y `LaneApply`, y la ampliación de `LaneList`.

## Riesgos y trade-offs

- [Lanes de L1 sin base registrada y con el reflog expirado] → Base desconocida. `diff` y `apply` aceptan `--base`.
- [Otro proceso escribe en el repo entre la revalidación y el avance] → Se detecta antes (rechazo previo) o después (`publish_failed` con el estado completo). Solo el caso del *lock* se completa solo.
- [Marcas pendientes cuya combinación da conflicto, en el caso A] → Es un conflicto con salida: incorporar el destino en la lane, que deja todas las marcas cubiertas.
- [Historia que no cumple el predicado de ambigüedad o la guarda de bases cruzadas] → `lane.ambiguous`, con la misma salida: incorporar el destino actual y revisar ese merge, aunque sea limpio.
- [Las ramas de las lanes integradas se acumulan] → `lane close --prune` quedó fuera de L2. El usuario las borra con Git (`git branch -D lane/<nombre>`), que también quita su registro de base; una lane recreada con el mismo nombre registra una base nueva y no hereda marcas.
- [Lane del caso B con merges en su tramo nuevo, o con un conflicto] → `lane.unsupported` o `lane.conflict`, con la sugerencia de rehacer la lane sobre el destino y repetir con `--base`. Las marcas anteriores, de la otra base, dejan de contar.
- [Filtros y *merge drivers* definidos en la configuración del repo] → Git los ejecuta en el target. El riesgo es conocido y su política es el hito H9 (tarea 0.2). Un *smudge* de LFS, además, puede necesitar red: si falla, el resultado es `lane.publish_failed` con el estado del repo.

## Migración

No hay datos que migrar. Las lanes abiertas antes de este cambio usan el reflog como respaldo, o `--base`. Una vez creado, el registro de la base no se modifica.
