## ADDED Requirements

### Requirement: Importación de mise versionada por proyecto
El catálogo SHALL aceptar un registro opcional `projects/<proyecto>/mise-imports.toml` con las herramientas y tareas aprobadas, su procedencia y las huellas de los scripts que se referencian. La configuración manual sigue en `projects/<proyecto>/mise.toml`. El registro SHALL poder usarse sin conocer las rutas absolutas de un workspace del host ni abrir el checkout que sirvió de origen.

#### Scenario: Importación de otro workspace
- **WHEN** el catálogo contiene una importación aprobada desde un workspace que no existe en esta máquina
- **THEN** `yoby catalog validate` acepta el registro válido y sus entradas se pueden combinar con la configuración del proyecto

### Requirement: Validación de la importación de mise
`yoby catalog validate` MUST rechazar con código 3 y la ruta del registro las versiones de formato desconocidas, registros mal formados o sin entradas, rutas inválidas, herramientas o tareas fuera del subconjunto importable, huellas y metadatos de origen inválidos, ciclos y duplicados. MUST aceptar un registro bien formado aunque haya cambiado el repo principal configurado.

#### Scenario: Registro inválido
- **WHEN** el registro tiene una versión de formato desconocida, una tarea con `run` y `file`, una interpolación de mise, una huella ausente o inválida, un ciclo o una referencia absoluta a un script
- **THEN** `yoby catalog validate` falla con código 3 e indica `projects/<proyecto>/mise-imports.toml`

#### Scenario: El origen registrado ya no coincide con el proyecto
- **WHEN** el catálogo cambia la URL del repositorio principal y conserva una importación bien formada del anterior
- **THEN** `yoby catalog validate` acepta el catálogo y sigue siendo posible abrir un workspace o retirar el registro con `--clear`
