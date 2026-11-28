# Tasks

## 1. Módulo y estructura de paquetes

- [ ] 1.1 Crear `go.mod` (módulo `github.com/yohanyflores/yoby`) con `spf13/cobra`, `pelletier/go-toml/v2` y `rogpeppe/go-internal` (para `testscript`), según el ADR-0009; verificar que `CGO_ENABLED=0 go build ./...` termina sin errores.
- [ ] 1.2 Crear los paquetes de la tabla de `design.md` (`cmd/yoby`, `internal/cli`, `internal/tui` con solo `doc.go`, `internal/commands`, `internal/catalog`, `internal/config`, `internal/plan`, `internal/sys/local` e `internal/sys/git`); verificar que `go vet ./...` pasa y `gofmt -l .` no lista archivos.
- [ ] 1.3 Implementar el test de fronteras en `internal/archtest`: importaciones internas según la tabla de `design.md`, `os/exec` importado directamente solo por `internal/sys/*` en código de producción (los `_test.go` quedan fuera), ejecutores importados solo por `internal/commands`, y prohibición de `github.com/docker/docker` y `golang.org/x/crypto/ssh`; verificar que pasa, que falla si `internal/tui` importa temporalmente `internal/catalog`, si `internal/catalog` importa temporalmente `os/exec` o si `internal/catalog` importa temporalmente `internal/sys/local`.
- [ ] Tests: internal/archtest/archtest_test.go

## 2. Interfaz de comandos

- [ ] 2.1 Definir en `internal/commands` el contrato de resultados (structs serializables con presentación en texto) y de errores tipados (`Code` y categoría); verificar con tests que un error de cada categoría se reconoce como tal.
- [ ] 2.2 Implementar en `internal/cli` el comando raíz, la opción global `--json`, la presentación en texto o JSON, los errores en JSON o por la salida de error estándar, y los códigos de salida 0, 1, 2 y 3; verificar los escenarios de `specs/interfaz-de-comandos/spec.md`, incluido el de comando inexistente con código 2.
- [ ] 2.3 Implementar `yoby version` (versión inyectada al compilar, `dev` por defecto); verificar que con `--json` produce un único objeto con `version` y nada más en la salida estándar.
- [ ] Tests: internal/commands/result_test.go
- [ ] Tests: internal/cli/cli_test.go

## 3. Configuración de la máquina

- [ ] 3.1 Implementar en `internal/config` las rutas del catálogo y de `local.toml` según `XDG_CONFIG_HOME`; verificar los dos escenarios de ubicación de la spec.
- [ ] 3.2 Implementar la carga opcional de `local.toml`, con error que indique el archivo y la línea si el TOML es inválido; verificar los escenarios de configuración local.
- [ ] Tests: internal/config/config_test.go

## 4. Plan, git y ejecutor local

- [ ] 4.1 Definir en `internal/plan` los pasos que necesita este cambio (crear directorio, escribir archivo, `git init`, `git clone` y commit de archivos concretos), serializables a JSON; verificar con tests que cada paso se serializa y se lee de vuelta sin pérdida.
- [ ] 4.2 Implementar en `internal/sys/git`, mediante `os/exec`, `init`, `clone` y un commit limitado a los archivos indicados (`git add` y `git commit --only`). No exponer ninguna operación de `push` ni `pull`; verificar con repositorios temporales reales y una configuración global de git aislada.
- [ ] 4.3 Traducir la falta de `user.name` o `user.email` a un error que explique cómo configurarlos; verificar con un test que no muestra el error crudo de git.
- [ ] 4.4 Implementar en `internal/sys/local` el ejecutor local del plan, que aplica cada paso en orden y se detiene en el primer error indicando qué paso falló; verificar con un plan de prueba en un directorio temporal.
- [ ] Tests: internal/plan/plan_test.go
- [ ] Tests: internal/sys/git/git_test.go
- [ ] Tests: internal/sys/local/executor_test.go

## 5. Catálogo

- [ ] 5.1 Cargar el catálogo a tipos de dominio válidos por construcción (*parse, don't validate*), con decodificación estricta: errores de sintaxis con archivo y línea, campos desconocidos rechazados y verificación de `format` en `yoby.toml`. Un directorio de entidades ausente equivale a uno vacío, los archivos ocultos se ignoran y cualquier otro archivo que no sea `.toml` es un error; verificar los escenarios de formato, campos desconocidos, versión no soportada, directorio ausente, archivo oculto y archivo inesperado.
- [ ] 5.2 Validar identificadores en kebab-case y su coincidencia con el nombre del archivo o directorio; verificar el escenario de identificador inválido.
- [ ] 5.3 Validar las referencias de los workspaces (`project`, `target`, `identity`) y de los proyectos (`identities`), y que la identidad del workspace esté permitida por su proyecto, reportando todos los errores; verificar los escenarios de referencias rotas, de varias referencias y de identidad no permitida.
- [ ] 5.4 Implementar en el núcleo el plan de creación de un catálogo nuevo (estructura con un `.gitkeep` por directorio, `yoby.toml` y primer commit), sin efectos; verificar con un test que el plan contiene los pasos esperados sin tocar el disco.
- [ ] 5.5 Aplicar ese plan con el ejecutor local y rechazar una ubicación existente no vacía sin modificarla; verificar los escenarios de catálogo nuevo y de catálogo ya existente.
- [ ] 5.6 Implementar el clonado desde una URL con validación posterior; verificar con un repositorio local como origen los escenarios de clonado válido, sin entidades e inválido.
- [ ] 5.7 Implementar la escritura de archivos del catálogo con commit local que incluya solo los archivos de yoby; verificar el escenario de cambios del usuario sin commitear y que no se ejecuta `push` ni `pull`.
- [ ] 5.8 Conectar `yoby init [url]` y `yoby catalog validate` al CLI, con salida en texto y `--json`; verificar que la validación con errores termina con código 3 y lista todos los problemas.
- [ ] Tests: internal/catalog/validate_test.go
- [ ] Tests: internal/catalog/init_test.go
- [ ] Tests: internal/catalog/commit_test.go
- [ ] Tests: internal/commands/catalog_test.go

## 6. Integración

- [ ] 6.1 Probar el binario compilado de punta a punta con `testscript`, en un `XDG_CONFIG_HOME` temporal, con un script por escenario de las specs (`yoby version`, comando inexistente, `yoby init`, `yoby init` repetido, `yoby init <url>` sobre un catálogo recién creado, y `yoby catalog validate` sobre un catálogo válido y uno roto) y sus códigos de salida; verificar que cada script pasa.
- [ ] Tests: internal/cli/e2e_test.go
- [ ] Tests: internal/cli/testdata/script/version.txtar
- [ ] Tests: internal/cli/testdata/script/comando-inexistente.txtar
- [ ] Tests: internal/cli/testdata/script/init.txtar
- [ ] Tests: internal/cli/testdata/script/init-existente.txtar
- [ ] Tests: internal/cli/testdata/script/init-clonado.txtar
- [ ] Tests: internal/cli/testdata/script/validate-valido.txtar
- [ ] Tests: internal/cli/testdata/script/validate-roto.txtar
- [ ] 6.2 Quitar de `AGENTS.md` la nota "aplican cuando exista el módulo `go.mod`" y verificar que los comandos de build, test y lint documentados ahí corren tal como están escritos.
- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar

## Workflow follow-up

- Reflejar la tabla de paquetes de `design.md` en `docs/ARCHITECTURE.md` §3 como parte del chequeo de arquitectura.
- Archivar el cambio con `/openspec-archive-change` una vez revisado; desde ese momento los ADRs quedan inmutables (`AGENTS.md` §2).
