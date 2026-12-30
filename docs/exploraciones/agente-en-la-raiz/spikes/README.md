# Spike: qué contexto arma cada agente desde la raíz

Fecha: 2026-12-28. Desechable. No usa cuentas, credenciales ni el home real: cada agente corre con un `HOME` temporal contra un modelo falso en `127.0.0.1` que guarda lo que recibe.

- **Versiones:** Claude Code 2.1.353, Codex 0.172.0, Pi 1.12.0 y OpenCode 2.5.1, las instaladas en el host.
- **Quedan fuera:** Agy (cerrado, exige iniciar sesión) y Gemini CLI (no está instalado).
- **Límite:** todo corrió sin interfaz (`claude -p`, `codex exec`, `pi -p`, `opencode run`), en el host y no en un contenedor de yoby. Los diálogos de confianza no aparecen así. El modelo falso tampoco dice si un modelo real *obedece* lo que recibe.

| Archivo | Qué hace |
| :--- | :--- |
| `arbol.sh` | Crea una raíz sin git con los repos `api` y `web`, cada uno con su arnés, y la capa del usuario. `api` tiene `CLAUDE.md` con `@AGENTS.md`; `web` solo `AGENTS.md` |
| `modelo_falso.py` | Contesta en los tres formatos de API y pide leer las rutas que se le indiquen |
| `marcas.py` | Lista las marcas nuevas que el modelo vio en cada petición |
| `correr.sh` | Une todo: `correr.sh <agente> <árbol> <carpeta inicial> <rutas a leer> [opciones del agente]` |

```sh
bash correr.sh claude nada repositories "repositories/api/README.md:repositories/web/README.md"
bash correr.sh codex raiz repositories ""
bash correr.sh pi nada repositories "" --append-system-prompt @W/.arnes/AGENTS.md --skill @W/.arnes/skills
```

## Resultados

«Instr.» son las instrucciones. La capa del usuario se cargó en todos los casos, así que no se repite.

| # | Caso | Claude Code | Codex | OpenCode | Pi |
| :-- | :--- | :--- | :--- | :--- | :--- |
| 1 | Raíz sin arnés, sin leer nada | Nada de los repos | Nada | Nada | Nada |
| 2 | Raíz; lee un archivo de `api` y uno de `web` | Instr. y skills de cada repo al leerlo; **no** sus subagentes | Nada | Instr. de cada repo al leerlo; **no** sus skills | Nada |
| 3 | Igual, con `AGENTS.md` en la raíz | Raíz + lo del caso 2 | Solo la raíz | Raíz + lo del caso 2 | Solo la raíz |
| 4 | Igual, con **`CLAUDE.md`** en la raíz | El `AGENTS.md` de `web` **deja de cargarse** | — | — | — |
| 5 | Caso 4 con `instructionFiles: claude-md-and-agents-md` | Vuelve a cargarse | — | — | — |
| 6 | Arnés en `/workspace` y en la raíz | Instr. y skills de las dos | Solo la raíz | Instr. de la raíz; skills de las dos | Instr. de las dos; skills solo con `--approve` |
| 7 | Desde `api`; lee un archivo de `web` | Nada de `web` | Nada de `web` | Nada de `web` | Nada de `web` |
| 8 | Desde `web`, con `CLAUDE.md` en `/workspace` | El `AGENTS.md` de `web` **no se carga** | — | — | — |
| 9 | Raíz + `--add-dir` de los dos repos | Skills y subagentes de los dos al arrancar; instr. al leer; **no** los hooks | Nada | — | — |
| 10 | Caso 9 + `CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD=1` | Suma `api` (tiene `CLAUDE.md`), **no** `web` (solo `AGENTS.md`) | — | — | — |
| 11 | Enlaces `<repo>--deploy` en la raíz | Los dos skills | Los dos | Los dos | Solo **uno**, y con `--approve` |
| 12 | Arnés generado, pasado por opciones y sin archivos en la raíz | `--append-system-prompt-file` y `--plugin-dir`: sí | `developer_instructions`: sí | `OPENCODE_CONFIG_CONTENT`: sí | `--append-system-prompt` y `--skill`: sí, pero solo uno de los `deploy` |
| 13 | Raíz de un worktree con `AGENTS.md`; lee `api` y `web` | Como el 3 | Como el 3 | Como el 3 | Como el 3 |
| 14 | `api` con `project_root_markers` apuntando a `/workspace` | — | Instr. y skills de `/workspace`, la raíz y `api` | — | — |
| 15 | Skills del usuario por enlace a una carpeta de solo lectura | Sí | Sí | Sí | Sí |

Otros resultados:

- **Colisión de nombres en Claude con `--add-dir`:** el primer repo queda como `deploy` y el segundo como `web:deploy`. Depende del orden.
- **Pi descarta duplicados** por el `name` del `SKILL.md`, no por el nombre de la carpeta enlazada.
- **Hooks:** desde `api` corre su hook `UserPromptSubmit`; desde la raíz con `--add-dir`, no.
- **Memoria de Claude:** se guarda en `projects/<ruta de la carpeta inicial>/memory/`. Desde la raíz sería `-workspace-repositories`. Con `CLAUDE_CODE_PROJECT_DIR_NAME=yoby-api-fix` pasa a `projects/yoby-api-fix/memory/`.
- **`CLAUDE_CODE_PLUGIN_DIRS`** equivale a `--plugin-dir`, y los skills quedan como `yoby:<skill>`.
- **Opciones antepuestas a un subcomando:** `claude --append-system-prompt-file F mcp list` y `codex -c … mcp list` funcionan. `claude --add-dir D mcp list` toma `mcp` como carpeta, y `pi --append-system-prompt F list` deja de ser un subcomando.
- **Sin aclarar:** marqué la raíz como `untrusted` en Codex con `-c` y sus instrucciones se cargaron igual. No sé si la clave se aplicó.
