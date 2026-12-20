# ADR-0005: mise como motor de capas

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0014](./0014-aplicacion-de-las-capas-de-mise.md), [ADR-0016](./0016-publicacion-y-dotfiles-de-la-experiencia.md), [ADR-0018](./0018-experiencia-de-cada-workspace.md) y [ADR-0025](./0025-configuracion-de-zellij-del-perfil.md)
- **Fecha:** 2026-11-27

## Contexto

El [ADR-0001](./0001-proposito-y-alcance.md) establece que cada cosa tiene un solo dueño: la experiencia fija sus herramientas y versiones; el proyecto, las suyas; el perfil, la configuración personal; y el workspace, su identidad. Hace falta un mecanismo que, dentro del contenedor, combine esas capas en herramientas instaladas, variables de entorno y dotfiles, y que permita ver qué cambia al actualizar. Un spike con mise 2026.11 confirmó que mise combina su configuración por clave en capas (sistema, usuario, directorios) y que gestiona dotfiles con plantillas, bloques y combinación de claves en JSON, TOML, YAML e INI. También encontró cuatro trampas: mezclar `copy` y `merge` sobre un mismo archivo nunca se estabiliza; dos `merge = true` sobre la misma clave dan error; `merge = "missing"` deja defaults viejos si `~` persiste; y mise lee por defecto la configuración que traen los repositorios.

## Opciones Consideradas

1. **Motor propio de yoby** (plantillas e instalador propios) — Control total / reinventa lo que mise ya resuelve y hay que mantenerlo.
2. **mise para herramientas y un gestor de dotfiles aparte** (chezmoi, stow) — Herramientas maduras / dos sistemas de capas con reglas distintas, y una precedencia más difícil de razonar.
3. **mise como motor único de capas** (herramientas, entorno y dotfiles) — Un solo modelo de precedencia, con `diff` y `lock` incluidos / dependencia fuerte de mise, cuyas funciones de dotfiles son recientes.
4. **Features y dotfiles de devcontainer** (ya incluido en el motor del [ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md)) — Sin dependencias nuevas; Features versionadas con lockfile / las Features se instalan al construir la imagen, de modo que cada cambio de herramientas obliga a reconstruir y recrear el contenedor y genera una imagen derivada por combinación. Los dotfiles se aplican con un script que corre una sola vez, sin capas ni `diff`.

## Decisión

Elegimos la **opción 3**, con la versión de mise fijada por la experiencia.

### Capas

| Capa | Archivo en el contenedor | Origen | Contiene |
| :--- | :--- | :--- | :--- |
| Experiencia | `/etc/mise/config.toml` (+ `conf.d/`) | Imagen | Ajustes, `vars` por defecto y dotfiles por defecto |
| Perfil | `~/.config/mise/config.toml` (solo lectura) | `user/profile/` ([ADR-0004](./0004-persistencia-y-montaje.md)) | `vars`, dotfiles personales y herramientas personales |
| Proyecto | `/workspace/.mise/config.toml` (solo lectura) | Generado por yoby | Herramientas, entorno e identidad visual base del proyecto |
| Workspace | `/workspace/.mise/config.local.toml` (solo lectura) | Generado por yoby | Identidad visual y ajustes propios del workspace |

La configuración del proyecto y del workspace vive en `workspaces/<workspace>/mise/`, definida en el [ADR-0004](./0004-persistencia-y-montaje.md).

### Reglas

- **Herramientas de la experiencia:** se instalan al construir la imagen y su versión la fija la experiencia.
- **Herramientas del perfil:** solo como agregados. Yoby rechaza un perfil que redeclare una herramienta de la experiencia. Si el perfil y el proyecto declaran la misma herramienta, gana el proyecto y yoby avisa.
- **Dotfiles por defecto de la experiencia:**
  - `merge = "missing"` en JSON, TOML, YAML e INI.
  - `template` con `vars` en formatos que mise no combina (por ejemplo, KDL).
  - `block` en archivos de shell.
  - Nunca `merge = true`.
- **Dotfiles del perfil:** `vars` para ajustar lo que la experiencia expone, `merge = true` y `block` para agregar, y un reemplazo completo con `symlink` solo como último recurso. Yoby informa qué herramientas quedaron reemplazadas.
- **Nunca** se combinan `copy` o `template` con `merge` sobre el mismo archivo.
- **zellij** se personaliza solo a través de las `vars` que expone la experiencia y no admite reemplazo completo, porque yoby depende de su configuración (sesión, copiar al seleccionar, `write-chars`).
- **Configuración de los repositorios ignorada:** la experiencia define `ignored_config_paths = ["/workspace/repositories"]`.
- **Autoactualización de agentes:** la experiencia la desactiva con `merge = "missing"` en sus archivos de configuración ([ADR-0001](./0001-proposito-y-alcance.md), principio 2). El perfil puede reactivarla. Como cada agente lee su configuración de la carpeta de su perfil de identidad (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, etc.), esas entradas apuntan a `/persistent/identities/<perfil>/...`, no a `~`.
- **Arranque:** como `~` no persiste, cada inicio del contenedor aplica las capas desde cero: `mise install --locked` y `mise dot apply`, ejecutados desde `/workspace` para que mise lea `/workspace/.mise/`. Los archivos generados por yoby se marcan como confiables con `MISE_TRUSTED_CONFIG_PATHS=/workspace/.mise`.
- **Directorio de trabajo:** las herramientas del proyecto solo están activas debajo de `/workspace`. Por eso las shells de zellij abren en el repositorio principal del workspace, no en `~`.
- **Actualizar la experiencia:** antes de cambiar de versión, yoby levanta la nueva experiencia con el perfil del usuario, ejecuta `mise dot diff` y `mise upgrade --dry-run`, y muestra qué cambia y qué personalizaciones chocan.
- **Lockfiles:** `mise install --locked` falla si una herramienta no tiene entrada en el lockfile, así que hay uno por cada capa que declara herramientas. Las del proyecto se guardan con la definición del proyecto en el catálogo, y las herramientas personales del perfil, en `profile/` del catálogo ([ADR-0007](./0007-formato-del-catalogo.md)). Yoby solo los cambia cuando el usuario actualiza.
- **Funciones de mise que no se usan:** el historial con captura automática de dotfiles y su sincronización entre máquinas, porque publican cambios sin acción del usuario.
- **Construcción de la experiencia:** usar Features de devcontainer para construir la imagen de la experiencia queda abierto. Es una decisión de cómo se construye la imagen, no de las capas.

## Consecuencias

- **Positivas:** Un único modelo de capas y precedencia. Las personalizaciones no copian la experiencia y siguen recibiendo sus mejoras. Las actualizaciones se pueden revisar antes de aplicarlas. Los repositorios no pueden alterar el entorno.
- **Negativas / Trade-offs:** Yoby depende de mise, y en particular de funciones de dotfiles recientes. Algunas reglas (perfil sin redeclarar herramientas, zellij sin reemplazo) las tiene que validar yoby, porque mise no las impone. KDL y otros formatos que mise no combina solo se personalizan con lo que la experiencia expone como `vars`.
