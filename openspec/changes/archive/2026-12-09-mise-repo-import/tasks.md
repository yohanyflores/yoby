## 0. Revisión de la planificación

- [x] 0.1 El revisor asignado coteja propuesta, ADR-0019, deltas, tareas y los contratos vigentes. Registra el resultado en el handoff. Resolver hallazgos bloqueantes o importantes antes de implementar.

## 1. Catálogo y configuración efectiva

- [x] 1.1 Validar el registro opcional `mise-imports.toml` y sus entradas. Mover la normalización a `internal/misetools` y actualizar archtest sin duplicarla. Validar forma, versión de formato, procedencia, huellas, subconjunto de herramientas y tareas, unicidad, ciclos y rutas. Mantener compatible la carga de catálogos previos.
- [x] Tests: internal/catalog/validate_test.go
- [x] Tests: internal/misetools/name_test.go
- [x] Tests: internal/archtest/archtest_test.go
- [x] 1.2 Construir la configuración efectiva manual más aprobada y los avisos de declaraciones desplazadas. Conservar los bytes del archivo manual cuando no haya importación. Excluir únicamente las entradas importadas desplazadas. Las declaraciones manuales previas conservan su tratamiento vigente. Cubrir colisiones con alias manuales de tipo cadena y lista y exclusión en cascada cuando una dependencia ya no esté disponible.
- [x] Tests: internal/catalog/mise_import_test.go

## 2. Revisión y confirmación de la importación

- [x] 2.1 Resolver el workspace del mismo proyecto y su repositorio principal en el target local. Leer `mise.toml` y las referencias elegidas dentro del checkout. Probar selección, campos ignorados, rutas con escape y dependencias faltantes o cíclicas.
- [x] Tests: internal/commands/mise_import_test.go
- [x] Tests: internal/workspace/checkout_test.go
- [x] 2.2 Revisar y aplicar altas, cambios, bajas y conflictos. Probar el retiro, el retiro repetido, idempotencia, selección vacía con `--yes`, selectores inexistentes, identidad de git, alias manuales de tipo cadena y lista, rollback de un fallo de commit y confirmaciones concurrentes. El commit solo incluye el registro aprobado.
- [x] Tests: internal/commands/mise_import_test.go
- [x] 2.3 Añadir `project import-mise` con selección, `--clear`, `--yes`, texto y JSON, usando la fachada de comandos. Cubrir combinaciones inválidas y el detalle de error.
- [x] Tests: internal/cli/cli_test.go
- [x] Tests: internal/cli/testdata/script/mise-import.txtar

## 3. Lock, apertura y avisos

- [x] 3.1 Hacer que `project lock`, las comprobaciones y `open` vean las mismas herramientas efectivas. Cubrir herramientas que solo existen en la importación, colisiones manuales, lockfile obsoleto, publicación y retiro intercalados con una reimportación, retiro de la última herramienta, aviso por solapamiento de perfil con una herramienta importada y `mise.lock_missing` por herramienta importada. Probar que el lock funciona sin el checkout de origen.
- [x] Tests: internal/catalog/lock_test.go
- [x] Tests: internal/commands/lock_test.go
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/workspace/mise_test.go
- [x] 3.2 Separar preparación y clonado de `open` de la observación del checkout y la publicación de capas. Probar el principal clonado en la misma apertura y conservar la limpieza ante un fallo de clonado. Probar otra rama, script y directorio ausentes, escapes, origen reemplazado, colisiones por alias, cambios de formato y omisión en cascada por una dependencia manual borrada o por un script que cambió. Verificar avisos en texto, JSON y stderr antes de conectar con `--here`. Comprobar que el resultado nunca altera lo aprobado.
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/sys/local/executor_test.go
- [x] Tests: internal/plan/plan_test.go
- [x] 3.3 Integrar revisión, confirmación, `project lock`, instalación fijada y ejecución de tareas, incluida una con `file`. Probar la copia verificada en solo lectura, cambios del script antes y después de abrir, redirección del directorio de trabajo en `run` y `file`, orden de publicación de copias y limpieza al retirar la importación. Verificar que el entorno y las tareas no adoptadas del repo quedan fuera. Comprobar el TOML efectivo y el lockfile, incluyendo que se puede ejecutar `yoby project lock` con una tarea `file` cuyo script no existe en `/lock`. Probar el orden y corte al fallar de listas `run`, los argumentos `-- arg1 "arg 2"` y la ausencia de descubrimiento automático de los artefactos en `imported/`. Probar que el siguiente `open` tras reimportar y tras retirar aplica los cambios sobre el mismo contenedor.
- [x] Tests: internal/cli/testdata/integration-open/mise-import.txtar

## 4. Verificación y cierre

- [x] 4.1 Formato, `go vet ./...`, build estático, `go test -count=1 ./...`, `YOBY_INTEGRATION=1 go test -count=1 ./...` con Docker y validación estricta de OpenSpec. Registrar los resultados en el handoff.
- [x] 4.2 Actualizar arquitectura, en particular §4 y los flujos de lock y de apertura. Al archivar, aceptar el ADR-0019 y marcar el ADR-0014 como reemplazado en la parte que define la capa de proyecto como una copia exacta.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
