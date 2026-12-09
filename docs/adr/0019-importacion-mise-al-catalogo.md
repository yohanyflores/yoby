# ADR-0019: Importación de herramientas y tareas de mise al catálogo

- **Estado:** Aceptado
- **Fecha:** 2026-12-05

## Contexto

El [ADR-0014](./0014-aplicacion-de-las-capas-de-mise.md) deja al catálogo a cargo de las capas de mise e ignora la configuración de los checkouts. H3d permite reutilizar herramientas y tareas concretas. Debe funcionar con varios workspaces del mismo proyecto, conservar la configuración manual y dar a la fijación y a la ejecución una sola definición efectiva.

## Opciones Consideradas

1. **Editar el `mise.toml` manual.** La ejecución conserva un solo origen. Reimportar exige distinguir qué editó el usuario y qué copió yoby dentro del mismo documento.
2. **Guardar lo aprobado aparte y generar un TOML efectivo.** Cada entrada tiene un dueño, las colisiones se resuelven antes de usar mise y ambos flujos ven las mismas herramientas. yoby construye la capa efectiva.
3. **Guardar lo aprobado aparte y materializar fragmentos de mise.** Hace visible el origen en mise. `conf.d` puede fijar versiones duplicadas y los includes explícitos requieren distintas formas para herramientas y tareas.

## Decisión

Elegimos la opción 2. La importación es una acción explícita sobre un checkout del repositorio principal de un workspace local del proyecto. La configuración aprobada se comparte como configuración del proyecto. El aviso de desincronización describe lo observado en el checkout de cada workspace.

- El archivo `projects/<id>/mise-imports.toml` es propiedad de yoby. Tiene una versión de formato, el nombre del repositorio principal y una huella SHA-256 de la URL validada que declara el catálogo, la ruta relativa del archivo fuente, y las entradas normalizadas aprobadas. Cada referencia `file` guarda la ruta relativa dentro del repo y el SHA-256 observado del script. Se almacenan valores aprobados y referencias del catálogo. Las rutas absolutas del host y el estado de un workspace quedan en su target.
- `open` y `project lock` consumen la misma combinación de la configuración manual y la importación. La capa del proyecto conserva un solo TOML para mise y un solo `mise.lock`. La configuración manual conserva prioridad por nombre o alias de tarea y nombre normalizado de herramienta. La revisión informa las colisiones y la aplicación rechaza una selección que pisa una entrada manual. Si aparece una colisión por una edición manual posterior, tiene efecto solo la entrada manual y el aviso describe qué quedó desplazado.
- Mise sigue ignorando la configuración y el descubrimiento de tareas de los repositorios. La importación y la apertura observan las rutas aprobadas dentro del checkout con la misma regla de archivos regulares y sin seguir enlaces simbólicos. Al abrir, yoby lee el script seleccionado dentro del checkout, compara sus bytes con la huella aprobada y prepara una copia ejecutable en la capa de gestión de solo lectura del workspace. La tarea ejecuta esa copia. Las tareas importadas, ya sean `run` o `file`, verifican su directorio de trabajo al invocarse y conservan sus argumentos. Un script ausente, distinto o fuera del checkout deja la tarea sin activar y produce un aviso. La configuración y los archivos materializados anteriores se retiran cuando dejan de corresponder a la selección efectiva.

## Consecuencias

- **Positivas** — cada importación y su retiro son cambios revisables del catálogo. El perfil y los proyectos sin importaciones conservan su flujo actual. Fijación e instalación reciben el mismo conjunto de herramientas.
- **Costos** — yoby representa el subconjunto de mise que admite, registra su procedencia y compara sus entradas con el origen. El usuario fija de nuevo una versión que cambie las solicitudes activas. Las tareas de archivo requieren que el checkout tenga la revisión aprobada al abrir. Se ejecutan desde el directorio aprobado. Su ruta de ejecución queda en la capa de gestión, por lo que los scripts que ubican archivos a partir de `$0` pueden requerir ajustes.
