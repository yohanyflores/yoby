# Un agente en la raíz de varios repos

Fecha: 2026-12-28. Exploración: no decide nada. Compara cómo componer el arnés del usuario, el de cada repo y lo que sabe yoby cuando un agente arranca en `/workspace/repositories/` o `/workspace/worktrees/<nombre>/`, que no son repos git.

**Cómo leer la evidencia:**

- **[S*n*]**: lo vi en el caso *n* del [spike](spikes/README.md), que corre los agentes reales contra un modelo falso.
- **Enlace**: lo dice la documentación oficial o el código fuente.
- **Por comprobar**: no lo verifiqué.

## Lo esencial

1. **Desde la raíz, ningún agente ve el arnés de los repos al arrancar** [S1]. Claude Code y OpenCode cargan las instrucciones de un repo cuando leen un archivo suyo; Codex y Pi nunca [S2].
2. **Poner archivos en la raíz sale caro.** Un `CLAUDE.md` ahí, o en `/workspace`, hace que Claude deje de leer los repos que solo tienen `AGENTS.md` [S4, S8]. Además, yoby cuenta como repo todo lo que hay en `repositories/` y en cada worktree, así que borrar el workspace pediría escribir su nombre.
3. **No hace falta ponerlos.** Los cuatro agentes probados aceptan instrucciones por opción o variable, y tres también skills (Codex no) [S12].
4. **Recomiendo un lanzador** que arranca en la raíz y pasa un resumen generado por esas opciones. La capa del usuario iría en el perfil del catálogo, que ya viaja a todos sus workspaces y targets.
5. **Los hooks, los MCP y los permisos de cada repo no se componen** desde la raíz. Quien los necesite abre el agente dentro del repo, como hoy.

## Dónde arranca hoy

- La sesión del workspace arranca en el primer repo (`ContainerWorkDir`, `internal/workspace/compose.go`) y la de un worktree en su copia del primer repo (`ContainerWorktreeWorkDir`, `internal/workspace/worktree.go`). La spec de workspaces lo fija.
- La configuración de usuario de cada agente vive en la carpeta de su identidad, en `/persistent/identities/<perfil>/`. Es escribible y la comparten todos los workspaces de ese perfil en ese target ([ADR-0015](../../adr/0015-agentes-de-codigo-en-el-target.md)).
- El home se rehace en cada arranque, y los dotfiles del perfil se aplican en cada `yoby open` ([ADR-0014](../../adr/0014-aplicacion-de-las-capas-de-mise.md)).

**Un problema que ya existe y en la raíz empeora:** Claude guarda su memoria y sus conversaciones según la ruta de la carpeta inicial, y [Pi sus sesiones](https://github.com/earendil-works/pi/blob/d5c6ac060b2949b62a0ff274da7e27fb10ed0cbb/packages/coding-agent/src/core/session-manager.ts#L592) también. Todos los workspaces tienen la misma ruta `/workspace/repositories`, así que **proyectos distintos compartirían memoria**. En Claude se evita con `CLAUDE_CODE_PROJECT_DIR_NAME` (comprobado en el spike).

## Comparación de los agentes

### 1. Instrucciones

| Agente | Al arrancar | Al leer dentro de un repo | Imports | Raíz sin git |
| :--- | :--- | :--- | :--- | :--- |
| **Claude Code** | `CLAUDE.md` de la carpeta inicial y [todas las de arriba](https://code.claude.com/docs/en/memory), más el del usuario. `AGENTS.md` solo si no hay `CLAUDE.md` en ese camino | Sí [S2] | `@archivo`, hasta 4 saltos | Sube igual [S6] |
| **Codex** | [Un archivo por carpeta](https://learn.chatgpt.com/docs/agent-configuration/agents-md), de la raíz del proyecto a la inicial, más `$CODEX_HOME/AGENTS.md`. Tope de 32 KiB | No [S2] | No vi ninguno en [el cargador](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/core/src/agents_md.rs) | Solo la carpeta inicial [S6]; se cambia con `project_root_markers` [S14] |
| **OpenCode** | [`AGENTS.md`](https://opencode.ai/docs/instructions) de la carpeta inicial hasta la raíz del proyecto, más el global y los de `instructions` | Sí [S2] | Por `instructions` (rutas, globs y URLs) | Solo la carpeta inicial [S6] |
| **Pi** | [La carpeta inicial y todas las de arriba](https://github.com/earendil-works/pi/blob/d5c6ac060b2949b62a0ff274da7e27fb10ed0cbb/packages/coding-agent/src/core/resource-loader.ts#L215), más el del usuario | No [S2] | No documentado | Sube igual [S6] |
| **Agy** | `AGENTS.md`, `GEMINI.md` y `.agents/rules/` de [la carpeta inicial y de cada `--add-dir`](https://antigravity.google/docs/customization-discovery/), cada una hasta la raíz de su repo | No, dicho expresamente | [`@[texto](ruta)`](https://antigravity.google/docs/rules/) | Solo esa carpeta |
| **Gemini CLI** | [`GEMINI.md`](https://github.com/google-gemini/gemini-cli/blob/main/docs/cli/gemini-md.md) de las carpetas del workspace y las de arriba. `AGENTS.md` solo con `context.fileName` | Sí, según su documentación | `@archivo.md` | Por comprobar |

### 2. Skills, subagentes, hooks y MCP

| Agente | Skills | ¿Ve los de los repos desde la raíz? | Nombres repetidos | Subagentes, hooks y MCP |
| :--- | :--- | :--- | :--- | :--- |
| **Claude Code** | [`.claude/skills`](https://code.claude.com/docs/en/skills), usuario y plugins. **No lee `.agents/skills`** | Sí, al leer un archivo del repo [S2], pero no con su sandbox activo. Con `--add-dir`, desde el arranque [S9] | Usuario gana a proyecto; los anidados y añadidos llevan prefijo (`web:deploy`) | Subagentes con `--add-dir` [S9]. [Hooks](https://code.claude.com/docs/en/hooks) y `.mcp.json` solo de la carpeta inicial, del usuario o de un plugin |
| **Codex** | [`.agents/skills`](https://learn.chatgpt.com/docs/build-skills) hacia arriba, `~/.agents/skills`, `/etc/codex/skills` y plugins | No [S2] | Aparecen los dos | `.codex/` de la carpeta inicial hacia arriba, solo con [proyecto confiable](https://learn.chatgpt.com/docs/config-file/config-advanced) |
| **OpenCode** | [`.opencode`, `.claude` y `.agents`](https://opencode.ai/docs/skills) hacia arriba, sus equivalentes de usuario y la lista `skills` | No [S2] | Gana la fuente registrada después | [Configuración](https://opencode.ai/docs/config) de la carpeta inicial hacia arriba |
| **Pi** | [`.pi/skills` y `.agents/skills`](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/skills.md) hacia arriba, `~/.agents/skills` y `--skill` | No [S2] | Queda el primero y se avisa [S11] | `.pi/` solo de la carpeta inicial. Extensiones en vez de hooks |
| **Agy** | `.agents/skills`, `~/.agents/skills` y manifiestos `skills.json` con rutas absolutas | Solo con `--add-dir` por repo | Gana el nivel con más prioridad | `.agents/` de la carpeta inicial y de cada `--add-dir` |
| **Gemini CLI** | [`.gemini/skills` y `.agents/skills`](https://github.com/google-gemini/gemini-cli/blob/main/docs/cli/skills.md) | Por comprobar | Proyecto gana a usuario | Por comprobar |

### 3. Sumar carpetas o redirigir la configuración

| Agente | Sumar carpetas | Redirigir la configuración | Pasar arnés sin escribir archivos |
| :--- | :--- | :--- | :--- |
| **Claude Code** | [`--add-dir`](https://code.claude.com/docs/en/permissions): acceso, skills y subagentes. `CLAUDE.md` solo con una variable, y nunca `AGENTS.md` [S10] | `CLAUDE_CONFIG_DIR` | `--append-system-prompt-file`, `--plugin-dir`, `CLAUDE_CODE_PLUGIN_DIRS`, `--settings`, `--mcp-config` |
| **Codex** | `--add-dir`: solo permiso de escritura, sin arnés [S9] | `CODEX_HOME`, `-c clave=valor` | `-c developer_instructions=…` [S12]. Skills: no encontré cómo |
| **OpenCode** | Rutas en `instructions` y `skills` | `OPENCODE_CONFIG_CONTENT` [S12] | La misma variable |
| **Pi** | No tiene; `--skill` y `--extension` aceptan rutas | `PI_CODING_AGENT_DIR` | `--append-system-prompt`, `--skill` [S12] |
| **Agy** | `--add-dir`: el arnés completo de cada carpeta | No documentado; yoby enlaza `~/.gemini` | `--add-dir` de una carpeta generada (por comprobar) |
| **Gemini CLI** | `context.includeDirectories` | Por comprobar | Por comprobar |

### 4. Permisos, sandbox y confianza

- **El límite real es el contenedor.** Desde la raíz, un agente puede escribir en todos los repos. Es lo que se busca aquí, y no le da más poder que el que ya tiene cualquier proceso del workspace.
- **Claude Code:** la confianza dada a una carpeta sin git [no cubre los repos que contiene](https://code.claude.com/docs/en/permissions), y `--add-dir` de una carpeta no confiable pregunta. La primera vez puede haber una pregunta por repo (por comprobar en modo interactivo).
- **Codex:** su propio sandbox no funciona dentro del contenedor, así que hoy corre con `danger-full-access`. `codex exec` exige `--skip-git-repo-check` fuera de git.
- **OpenCode:** permite carpetas externas [por defecto](https://opencode.ai/docs/permissions).
- **Pi:** [no pide aprobación](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/security.md) para cada acción. Los skills de proyecto exigen confianza (`--approve`) [S6]; las instrucciones no.
- **Agy:** su CLI [pregunta al arrancar](https://antigravity.google/docs/workspace-trust/) y guarda las carpetas confiables. Fuera del workspace, por defecto pregunta.

### 5. Estándares

| Estándar | Estado | Límite para este caso |
| :--- | :--- | :--- |
| [AGENTS.md](https://agents.md) | El más estable: Markdown sin esquema, bajo la Agentic AI Foundation (Linux Foundation). Lo leen los seis, Gemini CLI solo si se configura | Define que gana el más cercano, pero no obliga a cargar los anidados |
| [Agent Skills](https://agentskills.io/specification) (`SKILL.md`) | El formato es común a los seis | No fija dónde viven. `.agents/skills` es una convención; Claude Code no la lee |
| Subagentes, hooks, MCP por proyecto y plugins | Sin estándar: cada agente tiene su formato | Componerlos obliga a traducir |

**Conclusión:** solo las instrucciones y los skills se pueden componer para todos. Lo demás se queda donde está.

## Seis propuestas

Costos: **bajo** es un cambio chico en una parte de yoby; **medio**, un cambio con spec nueva; **alto**, varias capacidades y un ADR que cambia decisiones.

### 1. Meta-repo del workspace

La raíz es un repo git del proyecto, con su `AGENTS.md` y sus skills. Los repos quedan dentro, ignorados por `.gitignore`. El catálogo declara el meta-repo y yoby lo clona.

```mermaid
flowchart TB
    CAT["Catálogo: proyecto + meta-repo"] --> RAIZ
    subgraph RAIZ["Raíz = checkout del meta-repo"]
        H["AGENTS.md y skills del proyecto"]
        A["api/ (ignorado)"]
        W["web/ (ignorado)"]
    end
    U["Capa del usuario (perfil)"] --> AG["Agente"]
    RAIZ --> AG
```

- **Las tres fuentes:** el usuario, por su configuración propia; los repos, según lo que cargue cada agente; yoby no aporta nada salvo que genere archivos dentro del meta-repo.
- **Por agente:** la raíz pasa a ser un repo, y todos leen su `AGENTS.md`. Codex y Pi siguen sin ver los repos de adentro. En Claude hay que evitar un `CLAUDE.md` en la raíz [S4].
- **Qué toca:** catálogo, clonado (hoy publica cada repo en una carpeta vacía), worktrees (el meta-repo también necesita uno y los demás van dentro), la revisión de trabajo en riesgo y el borrado.
- **Riesgos:** un `git clean -fdx` en la raíz puede borrar archivos de los repos o los repos mismos; un cambio en el arnés exige commit y push aparte; mezcla lo personal con lo del proyecto si se usa para las dos cosas.
- **ADRs:** choca con la forma de `repositories/` y `worktrees/` ([ADR-0046](../../adr/0046-worktrees-del-workspace.md)) y extiende el clonado ([ADR-0021](../../adr/0021-git-del-workspace-en-un-contenedor-desechable.md)) y el borrado ([ADR-0033](../../adr/0033-apagar-y-borrar-workspaces.md)).
- **Costo:** alto.
- **Variante barata:** el meta-repo es un repo más del proyecto, junto a los otros. No exige nada de yoby, y el resumen de la propuesta 3 puede apuntar a él. Sirve si un equipo comparte arnés entre repos.

### 2. La capa del usuario en su catálogo

Las instrucciones y los skills personales viven una sola vez y llegan a todos los agentes. Hay dos formas:

- **a) En `profile/agents/` del catálogo.** El catálogo ya es un repo git, se sincroniza con el target en cada `open` y se monta en solo lectura.
- **b) Un repo aparte, declarado en el catálogo.** Sirve para compartirla o usarla sin yoby, pero hay que clonarla en cada target, actualizarla y decidir qué pasa sin red.

```mermaid
flowchart LR
    CAT["Catálogo (git): profile/agents/"] -->|"cada open, local y remoto"| T["Target, solo lectura"]
    T --> S["~/.agents/skills"]
    T --> I["Instrucciones y skills de Claude"]
    S --> C1["Codex, OpenCode, Pi y Agy"]
    I --> C2["Claude Code"]
```

- **Las tres fuentes:** resuelve solo la del usuario. Los repos y yoby quedan igual.
- **Por agente:** `~/.agents/skills` la documentan Codex, OpenCode, Pi, Agy y Gemini CLI. Claude necesita un enlace en su carpeta o un plugin; con plugin, los skills se llaman `<plugin>:<skill>`. Todos los probados siguen enlaces a una carpeta de solo lectura [S15]. Las instrucciones necesitan un destino por agente, dentro de su identidad.
- **Qué toca:** el perfil y los wrappers de los agentes. No toca los repos, los worktrees ni el borrado. La forma (b) suma catálogo, clonado y una carpeta nueva por target.
- **Riesgos:** en solo lectura, un agente no puede guardar un skill nuevo: hay que editarlo en el catálogo. Si la identidad ya tiene un `CLAUDE.md` propio, yoby no debe pisarlo.
- **ADRs:** (a) extiende el [ADR-0015](../../adr/0015-agentes-de-codigo-en-el-target.md) y los dotfiles del [ADR-0014](../../adr/0014-aplicacion-de-las-capas-de-mise.md). (b) añade una fuente al [ADR-0007](../../adr/0007-formato-del-catalogo.md).
- **Costo:** (a) bajo; (b) medio.

### 3. Resumen generado por yoby

yoby genera un texto corto al lanzar el agente y se lo pasa por opciones, **sin escribir en la raíz**. Contiene:

- el proyecto, el workspace o el worktree, y la ruta de cada repo;
- la rama de cada repo al lanzar, con la nota de comprobarla con `git`;
- las tareas de mise disponibles;
- la regla «antes de tocar un repo, lee su `AGENTS.md` o `CLAUDE.md`», con las rutas que existen;
- el índice de skills de cada repo (propuesta 4).

```mermaid
flowchart TB
    CAT["Catálogo: proyecto y repos"] --> G["yoby genera el resumen"]
    GIT["Ramas y worktree"] --> G
    MISE["Tareas de mise"] --> G
    REPOS["Rutas del arnés de cada repo"] --> G
    G -->|"opción o variable"| AG["Agente en la raíz"]
    U["Capa del usuario"] --> AG
    AG -->|"lee al trabajar en un repo"| R["AGENTS.md del repo"]
```

- **Las tres fuentes:** yoby aporta el resumen, que apunta a los repos sin copiarlos. El usuario entra por su lado.
- **Por agente:** Claude, Codex, OpenCode y Pi lo reciben por opción o variable [S12]. En Agy, con `--add-dir` de una carpeta generada (por comprobar). En Claude y OpenCode la regla de leer refuerza lo que ya hacen; en Codex, Pi y Agy es lo único que hay, y depende de que el modelo la cumpla.
- **Qué toca:** un generador puro, con sus tests. El archivo puede escribirse en `/tmp` del contenedor en cada lanzamiento: sin montaje nuevo, sin recrear y sin quedar viejo.
- **Riesgos:** `developer_instructions` reemplaza las que el usuario tenga en su `config.toml` (por comprobar); un nombre o una ruta hostil de un repo entra al prompt, así que se listan rutas y no contenido.
- **ADRs:** respeta el [ADR-0022](../../adr/0022-carpetas-que-el-contenedor-puede-escribir.md), porque no escribe en carpetas montadas.
- **Costo:** bajo a medio. Necesita quien lo pase al agente: la propuesta 6.

**La alternativa, un `AGENTS.md` real en la raíz,** la leen todos sin lanzador [S3, S6]. La descarto como base porque aparece como un repo que no se puede revisar al borrar, choca con el ADR-0022 si se monta dentro de `repositories/` y queda vieja al cambiar de rama.

### 4. Puente de skills de los repos

Hace visibles arriba los skills de cada repo. También tiene dos formas:

- **a) Índice en texto:** nombre, descripción y ruta de cada `SKILL.md`, dentro del resumen. Es lo mismo que los agentes le muestran al modelo: Pi, por ejemplo, le pasa nombre, descripción y ruta.
- **b) Enlaces `<repo>--<skill>`** en una carpeta de skills generada.

```mermaid
flowchart LR
    A["api/.agents/skills/deploy"] --> X{"Puente"}
    W["web/.agents/skills/deploy"] --> X
    X -->|"a: texto"| IDX["Índice: api/deploy, web/deploy"]
    X -->|"b: enlaces"| L["api--deploy, web--deploy"]
    IDX --> T["Todos los agentes"]
    L --> P["Claude, Codex y OpenCode completos; Pi pierde uno"]
```

- **Las tres fuentes:** solo la de los repos. No cubre subagentes, hooks ni MCP.
- **Por agente:** con enlaces, Claude, Codex y OpenCode ven los dos `deploy`; Pi se queda con uno, porque compara el nombre de adentro del `SKILL.md` [S11]. Claude no necesita puente si se usa `--add-dir`. Con el índice no hay choques, pero el skill no aparece como comando `/deploy`.
- **Qué toca:** el índice, solo el generador. Los enlaces, además, una carpeta y su limpieza al cambiar de rama.
- **Riesgos:** un skill escrito para correr desde su repo puede usar rutas relativas; el índice debe decir «córrelo desde la carpeta del repo». Los que están duplicados por enlace, como los de este repo, se cuentan una vez.
- **ADRs:** el índice, ninguno. Los enlaces en la raíz, el ADR-0022 y la revisión al borrar.
- **Costo:** (a) bajo; (b) medio.

### 5. Un repo principal y los demás sumados

El agente arranca donde hoy, en el primer repo, y suma los otros con sus propias opciones.

```mermaid
flowchart LR
    AG["Agente en api/"] --> P["api: arnés completo, con hooks y MCP"]
    AG -->|"--add-dir"| W["web"]
    W --> CL["Claude: skills y subagentes"]
    W --> AY["Agy: arnés completo (documentado)"]
    W --> CX["Codex: solo escritura"]
    W --> NO["OpenCode y Pi: sin opción equivalente"]
```

- **Las tres fuentes:** el repo principal, completo; los demás, según el agente; el usuario, igual que hoy; yoby, nada.
- **Por agente:** muy desigual. Desde `api`, ninguno de los probados carga las instrucciones de `web` al leerlo [S7]. En Claude, ni siquiera con `--add-dir` y su variable si `web` solo tiene `AGENTS.md` [S10].
- **Qué toca:** casi nada. Se puede hacer a mano hoy.
- **Riesgos:** el agente trata un repo como el centro y los otros como anexos; elegir el principal es arbitrario en un cambio que cruza repos.
- **ADRs:** ninguno.
- **Costo:** bajo. Es la opción correcta cuando un repo manda y sus hooks o MCP importan.

### 6. Lanzador de agentes

Un comando y una acción del control abren el agente en un tab de zellij, en la raíz del workspace o de un worktree, con las opciones de cada agente.

```mermaid
sequenceDiagram
    actor U as Usuario
    participant Y as yoby (CLI o control)
    participant C as Contenedor
    participant Z as zellij
    participant A as Agente
    U->>Y: lanzar un agente en la raíz
    Y->>C: leer repos, ramas, tareas y rutas de arnés
    Y->>C: escribir el resumen en /tmp
    Y->>Z: abrir el tab en la raíz
    Z->>A: wrapper del agente + opciones
    A->>C: leer AGENTS.md de cada repo al trabajar
```

- **Las tres fuentes:** las une. Es el lugar donde caben la 2, la 3, la 4 y el `--add-dir` de la 5.
- **Qué pasa a cada agente:**

| Agente | Qué le pasa el lanzador |
| :--- | :--- |
| Claude Code | `--append-system-prompt-file`, `--add-dir` de cada repo y `CLAUDE_CODE_PROJECT_DIR_NAME` por workspace |
| Codex | `-c developer_instructions=…` |
| OpenCode | `OPENCODE_CONFIG_CONTENT` con el resumen y los skills |
| Pi | `--append-system-prompt` |
| Agy | `--add-dir` de cada repo y del resumen generado (por comprobar) |
| Agente del catálogo | Lo que declare su definición; si no declara nada, solo arranca en la raíz |

- **Qué toca:** un comando, el control, un campo nuevo en la definición de agentes y la reutilización de los tabs de tareas. No toca montajes, repos, worktrees ni borrado.
- **Por qué no en el wrapper:** el wrapper también recibe subcomandos, y `claude --add-dir D mcp list` o `pi --append-system-prompt F list` se rompen con las opciones delante. Además, `claude` escrito a mano debe seguir siendo el de siempre.
- **Riesgos:** las opciones cambian entre versiones de los agentes, que se actualizan fuera del ciclo de yoby. OpenCode usa un [servicio compartido en segundo plano](https://opencode.ai/docs/cli), que podría ignorar la variable de una segunda ventana (con `opencode run` no pasó).
- **ADRs:** extiende el [ADR-0015](../../adr/0015-agentes-de-codigo-en-el-target.md) (campo nuevo), el [ADR-0045](../../adr/0045-control-del-workspace.md) y el [ADR-0047](../../adr/0047-tareas-en-tabs-de-zellij.md), que dejó para después correr en un worktree.
- **Costo:** medio.

## Matriz

Sí, parcial (P) o no. La 3 y la 4 se evalúan en su forma elegida: sin archivos en la raíz y con índice en texto.

| Criterio | 1 Meta-repo | 2 Capa en el catálogo | 3 Resumen | 4 Puente | 5 Repo principal | 6 Lanzador (con 2, 3 y 4) |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| Funciona con varios agentes | P | Sí | Sí | Sí | No | Sí |
| Respeta el arnés de cada repo | P | Sí, no lo toca | P: instrucciones | P: skills | P: completo en uno | P: sin hooks ni MCP |
| La capa del usuario viaja | No | Sí | No aplica | No aplica | No | Sí |
| Local y remoto | Sí | Sí | Sí | Sí | Sí | Sí |
| No ensucia los repos | Sí | Sí | Sí | Sí | Sí | Sí |
| Simplicidad | No | Sí | Sí | Sí | Sí | P |
| Mantenimiento | P: un repo más por proyecto | Sí | Sí | Sí | Sí | P: opciones de cada agente |

## Recomendación

**El lanzador (6), con el resumen (3) y el índice de skills (4a), y la capa del usuario en su perfil del catálogo (2a).**

```mermaid
flowchart TB
    U["Usuario: profile/agents/ del catálogo"] -->|"dotfiles, en cada open"| AG
    Y["yoby: resumen + índice de skills"] -->|"opciones del agente"| L["Lanzador"]
    L --> AG["Agente en la raíz"]
    R["Repos: su arnés, sin copiar ni tocar"] -->|"el agente lo lee al trabajar ahí"| AG
```

1. **Cada fuente queda en su sitio.** No hay copias que se desactualicen ni archivos en los repos.
2. **El peor caso es aceptable.** Si un agente cambia una opción, arranca en la raíz sin resumen, pero no se rompe el workspace.
3. **La capa del usuario no necesita un repo nuevo.** El catálogo ya es un repo suyo que viaja. Un repo aparte tiene sentido solo si quiere compartirla o usarla en máquinas sin yoby.
4. **El meta-repo no lo justifica un uso personal.** Si un proyecto lo pide, la variante barata ya funciona.

**Orden sugerido:** primero la capa del usuario, que sirve también sin la raíz; después el lanzador con el resumen para los agentes ya probados; al final Agy y el control.

**Se puede probar hoy, sin código,** dentro de un workspace (sustituir los repos por los reales):

```sh
cd /workspace/repositories
CLAUDE_CODE_PROJECT_DIR_NAME="prueba-raiz" claude \
  --append-system-prompt "Aquí hay varios repos git. Antes de tocar uno, lee su AGENTS.md." \
  --add-dir ./api ./web
```

Unas sesiones así dirían si trabajar desde la raíz rinde antes de construir nada.

## Spikes que faltan

1. **¿Los modelos reales obedecen la regla de leer el `AGENTS.md` de cada repo?** Es el supuesto más débil, y sostiene a Codex, Pi y Agy. Una tarea real que cruce dos repos, con cada agente.
2. **Agy:** `--add-dir` por repo y de una carpeta generada, y sus preguntas de confianza.
3. **Diálogos de confianza** de Claude, Codex y Pi en modo interactivo, y si se recuerdan entre workspaces.
4. **OpenCode interactivo:** dos ventanas con distinto `OPENCODE_CONFIG_CONTENT` y el servicio compartido.
5. **En un contenedor de yoby:** el enlace `~/.agents/skills` desde el perfil. mise lo creó bien en el host (2026.12.12), pero no lo probé con la versión de la imagen.
6. **Codex:** si `developer_instructions` pisa las del usuario, y sus sesiones por carpeta.
7. **Borrado:** lo de los archivos en la raíz sale de leer `listCheckouts` (`internal/commands/target_review.go`) y la spec; no lo ejecuté.

## Preguntas para decidir

1. **¿La capa del usuario va en el catálogo o en un repo aparte?** Recomiendo el catálogo, salvo que quieras compartirla o usarla sin yoby.
2. **¿Está bien que esa capa sea de solo lectura en el workspace?** Un agente no podría guardar un skill nuevo; lo editarías en el catálogo.
3. **¿Aceptas que los hooks y MCP de los repos no corran desde la raíz?** Recomiendo que sí. Correrlos exige traducirlos para cada agente.
4. **¿La memoria de Claude en la raíz es por workspace, por proyecto o por worktree?** Recomiendo por proyecto: sobrevive al workspace y no mezcla proyectos.
5. **¿La sesión normal sigue arrancando en el primer repo?** Recomiendo que sí, y que la raíz sea solo para el agente lanzado.
6. **¿Con qué agentes empieza el lanzador?** Recomiendo Claude Code y Codex, que cubren los dos extremos: el que carga los repos al leer y el que no.
7. **¿Quieres probar unos días a mano antes de abrir un cambio?** Recomiendo que sí.
