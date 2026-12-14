# Handoff: git-en-contenedor

## Estado
- **Tarea:** 0.1 · Ronda 3 lista para revisar. La ronda 2 quedó RECHAZADA (6 altos, 8 medios y 4 bajos), y el planificador corrigió los artefactos.
- **Agente y fecha:** Claude Code/Opus 5.5:planificador, 2026-12-14
- **Rama:** `main`. La planificación se commitea por pedido explícito del usuario.

## Roles
- **Planificador:** Claude Code/Opus 5.5
- **Implementador:** pendiente de asignar
- **Revisor:** Antigravity/Gemini 4 Neon. Reemplazó a OpenCode/GPT-6.3 Astra.

## Próximo paso
Revisor: ronda 3 de la tarea 0.1. Verificar el cierre de R2-A1..A6, R2-M1..M8 y R2-B1..B4, y los puntos de ronda 1 que quedaron cerrados en parte.

## Hallazgos
### 0.1 · Ronda 1: RECHAZADO (2026-12-13)
A1–A9, M1–M6 y B1–B3. En la ronda 2 quedaron cerrados A3, M2, M3, M4, M6 y B1–B3. Los cerrados en parte siguieron como R2-*.

### 0.1 · Ronda 2: RECHAZADO (Antigravity/Gemini 4 Neon, 2026-12-14), con su resolución en la ronda 3
- **R2-A1 · Lo que queda en el target** → El ADR precisa qué se permite: lecturas ancladas y acotadas (incluidos los `lstat`), escrituras ancladas de la estructura, y nunca seguir una ruta que sale del contenido. Con esa regla, el Contexto del diseño clasifica cada punto:
  - quedan en el target `statCheckoutPair` y `verifyRepoCheckoutIdentity`, que son `lstat`;
  - `os.Stat` pasa a `Lstat`;
  - `ReadDir` pasa a lecturas ancladas o al relevo;
  - se quitan `openAnchoredRepo` y el `EvalSymlinks` de `allowedGitDirs`, que pasa al relevo;
  - `pinWorktreeIdentity` usa *handles* del relevo (tarea 1.3).
- **R2-A2 · Falta `repositories/`** → Se monta solo si existe. Agrega el escenario `Workspace sin repositories`, y el relevo responde "directorio ausente" en vez de `ErrRelay`.
- **R2-A3 · `proc.*` incompleto** → `proc.close_stdin`, `proc.wait` con stdout, stderr y código, y `proc.kill`. El ciclo completo se prueba en 1.2.
- **R2-A4 · `HOME` fijo** → `os.MkdirTemp("/tmp", ".yoby-relay-home-*")`, y se quita `-e HOME`.
- **R2-A5 · `ErrRelay`** → Definido en `sys/git` junto con `ExitError`, con `%w` en `ResolveCommit` y `ResolveTree`. El diseño lista todos los puntos, y `lane apply` conserva la integración parcial. Requisito nuevo, `Fallo del contenedor de Git`.
- **R2-A6 · Imagen** → La excepción queda en `lane list|diff|apply|close` y `attach --lane`, y `lane open` usa la imagen de `open`. Sin registro ni contenedor ya no se usa la experiencia de yoby: el comando falla y pide `yoby open`. Así no contradice `Descarga de la imagen` ni `Canal main`, y no hacen falta deltas de esos requisitos.
- **R2-M1 · Entorno** → Se quitan `GIT_ALLOW_PROTOCOL` y `GIT_CONFIG`. Se conservan `GIT_CONFIG_SYSTEM` y `GIT_TEMPLATE_DIR`: son del propio usuario, como `GIT_CONFIG_GLOBAL`, y el contenedor no puede fijarlas. `signal_test.go` pasa a un `ssh` falso (4.1).
- **R2-M2 · Códigos de salida** → `ExitError` (1.1). **R2-M3 · Índice** → `ReadIndexHash` y `WriteIndexTree` por separado, y `R3-A2` acotado, con el aislamiento probado en 5.1.
- **R2-M4 · Origen local** → Lo comprueba `commands` a través de `sys/local`, con el origen relativo resuelto contra la carpeta actual (3.2). **R2-M5 · `.yoby/clones/`** → `PrepareClonesStep` antes de clonar (3.1).
- **R2-M6 · `cli_test.go`** → `newLaneCmd` recibe sus manejadores (4.1). **R2-M7 · Lectura de la identidad** → `--null`, la última por clave y el código 1 como vacío (2.1).
- **R2-M8 · Orden** → El ejecutor (1.1) va antes del relevo (1.2), y `archtest` pasa a la tarea 3.4. Dos aristas reales: `commands` llega al relevo por `sys/local`.
- **R2-B1** → Sin el caso de la experiencia de yoby, y con `observeWorkspaceContainers`. **R2-B2** → CSV, `)` final, errores de `rm` ignorados, cierre después de crear los worktrees y riesgos agregados. **R2-B3** → El ADR permite las escrituras ancladas de la estructura. **R2-B4** → `Checkout.ReadFile` con tope (3.3).
- **Verificado bien en la ronda 2:**
  - workspace bajo `/tmp` con `--read-only --tmpfs /tmp`;
  - worktree relativo con las mismas rutas en ambos sentidos;
  - `git config --file` con UID 1234 y `useConfigOnly`;
  - SIGKILL con `--init` limpia en menos de 2 s;
  - `--mount` en CSV;
  - `commit-tree` por stdin con trailers.

### Antecedentes (spike 2026-12-13, compactado)
- Docker 29.1.0, `localhost/yoby/experience:dev` (Git 2.53) y Git 2.56.1: 16 llamadas en host ~20 ms, `docker run --rm` 5–9 s, `docker exec` ~80 ms c/u, relevo por stdin ~310 ms (~460 ms con 112 llamadas; arranque ~350 ms) → diseño, relevo.
- Con `runGitSafe` en el target se ejecutaron *clean*, *smudge*, `filter.<n>.process` y *merge driver* (`merge-tree`); `-c` solo cubre nombres conocidos y el contenedor desechable no ejecuta nada en el target → ADR-0021. `commit-tree` no dispara `gpg.program`.
- Copia local de `ghcr.io/yohanyflores/yoby-experience:main` (2026-12-04) trae Git 2.47.3 → pendiente fuera de H9.

## Decisiones menores
- **Clonado en el target** (carpeta privada en `.yoby/`): necesita red y agente del perfil (ADR-0008).
- **Identidad por `.gitconfig` en tmpfs (`git config --file`), no `GIT_AUTHOR_*`:** conserva prioridad local.
- **Montajes en las mismas rutas del target:** sin traducir rutas ni romper worktrees externos.
- **`update-ref --stdin` por `proc.*` del relevo** en lugar de `docker exec -i`: un solo camino, mismo usuario y entorno.
- **`HOME` del relevo con `MkdirTemp` en `/tmp`**, no con una ruta fija: no choca con una raíz de yoby bajo `/tmp`.
- **Las lanes, salvo `lane open`, nunca descargan ni usan la experiencia actual de yoby:** una consulta no baja una imagen, y no hace falta tocar `Descarga de la imagen`.
- **Se conservan `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `GIT_CONFIG_NOSYSTEM` y `GIT_TEMPLATE_DIR`:** son configuración del propio usuario y el contenedor no puede fijarlas.
- **Operaciones sobre archivos de repos expuestos en el relevo** como funciones Go con nombre, no `stat` genérico.
- **Testscripts con `docker` falso en `PATH` aislado**, sin vía de escape en el binario de producción.
- **ADR-0021 `Propuesto`** hasta tarea 6.1; **ADR-0017** ya `Reemplazado en parte`.

## Descartado
- **Lista permitida y pausa del contenedor** (opción 1): depende de listas completas; el spike mostró ejecuciones en familias no listadas.
- **`docker exec` en el contenedor del workspace:** falla apagado y el binario no es confiable.
- **`docker exec` por llamada:** ~80 ms c/u, demasiado lento para `lane apply`.
- **Montar en `/workspace/...` y traducir rutas** (ronda 1): rompía operandos, mensajes y worktrees externos.
- **Clonar en contenedor desechable:** necesita red y agente.

## Preguntas para el usuario
- ¿Qué agente hace de implementador?
