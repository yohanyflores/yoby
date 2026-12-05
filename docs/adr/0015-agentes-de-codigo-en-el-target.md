# ADR-0015: Agentes de código en el target

- **Estado:** Aceptado
- **Fecha:** 2026-12-03

## Contexto

El [ADR-0001](./0001-proposito-y-alcance.md) (principio 2) pide instalar los agentes desde su distribución oficial, sin esperar a otros catálogos, con la autoactualización apagada y una actualización explícita y rápida. El [ADR-0004](./0004-persistencia-y-montaje.md) los ubica en `user/agents/`, compartidos por los workspaces del usuario en el target, y su sesión en `user/identities/<perfil>/`. Falta definir cómo se instalan y actualizan, cómo llegan al workspace y cómo se definen.

Un spike del 2026-12-03 instaló Claude Code, Codex, Antigravity (agy), OpenCode, Pi y Kimi Code con sus instaladores oficiales y los corrió desde una carpeta montada en solo lectura. Mostró que varios instaladores dejan enlaces simbólicos con ruta absoluta, que los comandos de actualización de cada agente borran versiones viejas sin ver los procesos de otros contenedores, y que agy, sin keyring, guarda su sesión en un archivo de su home.

## Opciones Consideradas

1. **Agentes dentro de la imagen** — Una sola pieza versionada / un agente nuevo espera a una imagen nueva, en contra del ADR-0001.
2. **Agentes desde un registro de herramientas (mise, aqua)** — Versiones fijadas con checksum / el registro homologa cada versión con demora.
3. **Instalador oficial en `user/agents/`, gestionado por yoby** — La versión oficial llega en cuanto sale / cada instalador es distinto, y yoby tiene que encapsularlo.

## Decisión

Elegimos la **opción 3**.

- **Instalación:** `yoby agent install <agente>` ejecuta el comando de instalación oficial del agente en un contenedor efímero de la imagen de experiencia, con el UID del usuario y un `PATH` limpio, y siempre trae la última versión.
  - Cada instalación va a una carpeta nueva, `user/agents/<agente>/releases/<n>/`, y es la única que el contenedor monta con escritura. La monta en la misma ruta absoluta en la que quedará en los workspaces (bajo `~/.local/share/yoby/agents`), para que sus enlaces absolutos sigan siendo válidos.
  - El runtime, si el agente lo necesita, se monta en solo lectura. El instalador no puede tocar los envoltorios, otros agentes ni el home del target.
  - `yoby agent install` crea la raíz de yoby y `user/agents/` con permisos `700`, y rechaza una raíz accesible por otros, como `workspace create`.
- **Actualización:** `yoby agent upgrade [agente…]`, sin versión, vuelve a ejecutar el instalador oficial en una carpeta nueva y después cambia la versión activa. No usa el comando de actualización del agente. Se conservan la versión activa y la anterior inmediata, para que un agente que corre en un workspace siga funcionando.
- **En el workspace:** `user/agents/` se monta en solo lectura. yoby pone en el `PATH` sus propios envoltorios, uno por agente, en `user/agents/bin/`. Cada envoltorio fija el entorno que apaga la autoactualización del agente, apunta su configuración a `/persistent/identities/<perfil>/<agente>/` y, si el agente lo necesita, antepone el Node de los agentes. Si el agente no tiene una variable para reubicar su configuración, o si la única que tiene afectaría a los procesos que lanza (como las `XDG_*`), el envoltorio enlaza sus carpetas del home a la de la identidad. Los valores de la definición se escriben en el script con comillas simples de POSIX.
- **Sesión:** el inicio de sesión lo hace cada agente dentro del workspace, con su propio método. Queda en `user/identities/<perfil>/<agente>/`, montado con escritura, y sobrevive a recrear el contenedor.
- **Runtime:** Node se instala, solo si algún agente instalado lo requiere y antes que él, en `user/agents/runtimes/`, en la última versión que cumple los requisitos de todos. Se actualiza con los agentes y conserva la versión anterior, igual que ellos.
- **Definiciones:** yoby trae las de `claude`, `codex`, `agy`, `opencode` y `pi`. El catálogo acepta agentes propios en `agents/<id>.toml`, con estos campos:

| Campo | Obligatorio | Contenido |
| :--- | :--- | :--- |
| `id` | no | Igual al nombre del archivo, como en las demás entidades |
| `name` | no | Nombre legible |
| `install` | sí | Comando de instalación oficial, no vacío; corre con `HOME` y `YOBY_AGENT_DIR` apuntando a la carpeta de la versión nueva |
| `bin` | sí | Ruta del ejecutable relativa a esa carpeta: no vacía, ni `.`, ni con `..` |
| `env` | no | Variables del envoltorio (nombres `[A-Za-z_][A-Za-z0-9_]*`); `{identity}` se reemplaza por la carpeta de la sesión |
| `links` | no | Rutas relativas al home (no vacías, ni `.`, ni con `..`) que el envoltorio enlaza a la misma ruta dentro de la carpeta de la sesión |
| `args` | no | Argumentos fijos que el envoltorio antepone |
| `node` | no | Versión mínima de Node: `>=X.Y` o `>=X.Y.Z` |

- **Estado:** qué agentes están instalados, y en qué versión, se observa en el target y no se guarda en el catálogo. Cada máquina se actualiza cuando el usuario lo decide.

## Consecuencias

- **Positivas:**
  - Una versión nueva de un agente se instala en cuanto el proveedor la publica.
  - Ningún agente se actualiza solo, ni puede modificar su instalación desde el workspace.
  - Un agente instalado o actualizado está disponible en los workspaces en marcha, sin recrearlos.
  - La sesión de cada cuenta queda separada por perfil y sobrevive al contenedor.
- **Negativas / Trade-offs:**
  - yoby ejecuta scripts de terceros, aunque dentro de un contenedor efímero. Solo algunos verifican la integridad de lo que bajan.
  - Cada definición incorporada depende de cómo instala, actualiza y configura su agente, y hay que revisarla cuando el proveedor lo cambia.
  - Las versiones de los agentes pueden diferir entre máquinas.
  - Ocupan espacio por usuario y por target: unos 2 GB los cinco incorporados, más Node.
  - El sandbox propio de un agente puede no funcionar dentro del contenedor: el de Codex usa bubblewrap, y el seccomp por defecto de Docker no le deja crear user namespaces. El contenedor es el aislamiento, y el usuario lo indica en la configuración del agente en su perfil; para Codex, `sandbox_mode = "danger-full-access"` al principio de `/persistent/identities/<perfil>/codex/config.toml`, con el que sigue pidiendo aprobación (verificado en vivo el 2026-12-04).
