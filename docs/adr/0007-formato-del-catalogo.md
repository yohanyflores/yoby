# ADR-0007: Formato del catálogo

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0014](./0014-aplicacion-de-las-capas-de-mise.md)
- **Fecha:** 2026-11-28

## Contexto

El [ADR-0001](./0001-proposito-y-alcance.md) establece que las definiciones viven en un catálogo versionado en git, sin secretos, y que el estado de los workspaces se consulta en los targets. El [ADR-0005](./0005-mise-como-motor-de-capas.md) guarda en el catálogo las versiones resueltas de las herramientas de cada proyecto. Falta definir el formato, la estructura, dónde vive el catálogo, cómo se separa lo portable de lo propio de cada máquina y cómo se sincroniza entre varias PCs.

## Opciones Consideradas

1. **YAML con estilo de manifiestos** (`apiVersion`, `kind`) — Familiar / conversiones de tipo sorpresivas (`no` → `false`, `1.10` → `1.1`) y un formato distinto al de mise.
2. **Base de datos local** (SQLite) — Consultas y concurrencia / no se versiona ni se sincroniza bien con git, y los cambios no se pueden revisar como diff.
3. **TOML, un archivo por entidad, en un repositorio git, con un archivo local no versionado** — Diffs legibles, pocos conflictos y el mismo formato que mise / la consistencia entre archivos la tiene que validar yoby.

## Decisión

Elegimos la **opción 3**.

### Ubicación

- El catálogo es un repositorio git en `~/.config/yoby/catalog/` del host personal. `yoby init` lo crea o lo clona.
- La configuración local de la máquina vive **fuera** del repositorio, en `~/.config/yoby/local.toml`, para que no se pueda commitear por error.

### Estructura

| Ruta | Contiene |
| :--- | :--- |
| `yoby.toml` | Versión del formato del catálogo, para validarlo y migrarlo |
| `profile/` | El perfil del usuario: `config.toml` en formato mise ([ADR-0005](./0005-mise-como-motor-de-capas.md)), el lockfile de sus herramientas personales y sus archivos fuente (por ejemplo, la config de nvim) |
| `identities/<id>.toml` | Un perfil de identidad: qué cuenta usa cada agente y en qué modo se guardan sus credenciales (`disk` o `memory`) |
| `targets/<id>.toml` | Un target: alias de SSH, raíz de yoby y tipo de runtime |
| `projects/<id>/` | Un directorio por proyecto: `project.toml` (repos, herramientas, identidades permitidas, identidad visual, túneles), el lockfile de herramientas y los fragmentos de compose de sus servicios |
| `workspaces/<id>.toml` | Un workspace: proyecto, target, rama inicial, identidad elegida y ajustes visuales propios |

Los identificadores son *slugs* en kebab-case, únicos por tipo de entidad. El esquema exacto de cada archivo se define en la especificación del catálogo; este ADR fija la estructura, no los campos.

### Reglas

- **Estado deseado frente a observado:** el catálogo guarda solo lo que el usuario quiere. Si un workspace existe o está corriendo se consulta en su target por etiquetas ([ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md)). Un target inalcanzable se reporta como *desconocido*; no se asume que sus workspaces estén detenidos.
- **Secretos:** nunca en el catálogo. Los targets se referencian por alias de `~/.ssh/config`, y las identidades por nombre.
- **`local.toml`:** guarda lo que cambia por máquina o no debe ir a git: las rutas de las llaves de cada identidad, la terminal preferida y los ajustes del host personal.
- **Workspaces en el catálogo:** su definición es portable, de modo que se pueden recrear desde otra PC o en otro target. Borrar un workspace con yoby elimina también su archivo, sujeto a las reglas de borrado del [ADR-0004](./0004-persistencia-y-montaje.md).
- **Commits:** cada cambio que yoby hace en el catálogo queda en un commit local con un mensaje descriptivo. Yoby **nunca** hace push ni pull por su cuenta.
- **Sincronización entre PCs:** explícita, con `git pull` y `git push` (o los comandos de yoby que los envuelven). Los conflictos los resuelve el usuario.
- **Validación:** yoby valida el catálogo completo antes de usarlo: referencias entre entidades, reglas del perfil ([ADR-0005](./0005-mise-como-motor-de-capas.md)) e identidades permitidas por cada proyecto.

## Consecuencias

- **Positivas:** Una PC nueva queda lista clonando el catálogo y creando su `local.toml`. Cada cambio se puede revisar y revertir con git. Dos PCs rara vez entran en conflicto, porque cada entidad es un archivo. El formato es el mismo que el de mise.
- **Negativas / Trade-offs:** Yoby tiene que validar la consistencia entre archivos, porque git no lo hace. Los workspaces de vida corta agregan commits al historial. `local.toml` hay que crearlo a mano o con yoby en cada máquina.
