# Design

## Context

El repositorio no tiene código. El [ADR-0002](../../../docs/adr/0002-lenguaje-y-runtime-del-launcher.md) fija Go, el binario estático y la TUI sobre la capa de comandos. El [ADR-0009](../../../docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md) fija la organización del código (slices, núcleo funcional con planes, adaptadores en `internal/sys`, *parse, don't validate*) y las dependencias base (cobra, go-toml/v2, `testscript`). El [ADR-0007](../../../docs/adr/0007-formato-del-catalogo.md) fija la estructura del catálogo. Los requisitos están en `specs/`. Este diseño solo resuelve lo táctico de este cambio.

## Goals / Non-Goals

**Goals:**
- Dejar en el primer commit la estructura del ADR-0009, con el test de fronteras activo.
- Validación del catálogo que reporte todos los errores con archivo y línea.

**Non-Goals:**
- Esquemas completos de las entidades: solo los campos que la validación de este cambio necesita.
- El ejecutor SSH: en este cambio solo hay ejecutor local.

## Decisions

### Paquetes de este cambio

| Paquete | Tipo (ADR-0009) | Responsabilidad | Puede importar |
| :--- | :--- | :--- | :--- |
| `cmd/yoby` | Entrada | Arma y ejecuta el CLI | `internal/cli` |
| `internal/cli` | Driver | Flags, subcomandos, presentación en texto o JSON y códigos de salida | `internal/commands` |
| `internal/tui` | Driver | Reservado: solo `doc.go`, para que la regla de fronteras aplique desde el primer día | `internal/commands` |
| `internal/commands` | Fachada | Un caso de uso por comando, con resultado o error tipado | `internal/catalog`, `internal/config`, `internal/plan`, `internal/sys/local` |
| `internal/catalog` | Slice | Núcleo: tipos de dominio, validación y plan de creación. Borde: lectura del disco | `internal/config`, `internal/plan` |
| `internal/config` | Base compartida | Rutas XDG y `local.toml` | — |
| `internal/plan` | Base compartida | Tipos de paso del plan y su serialización | — |
| `internal/sys/local` | Adaptador | Ejecutor local del plan | `internal/plan`, `internal/sys/git` |
| `internal/sys/git` | Adaptador | Invocación de `git` por `os/exec` | — |

### Plan mínimo

Este cambio define solo los pasos que necesita: crear directorio, escribir archivo, `git init`, `git clone` y commit de archivos concretos. `yoby init` arma el plan en `internal/catalog` (núcleo puro), e `internal/commands` lo aplica con `internal/sys/local`, como exige el ADR-0009. El ejecutor SSH llega con el hito de targets remotos.

### Test de fronteras

`internal/archtest` ejecuta `go list -deps -json` una vez y verifica:
- las importaciones internas de cada paquete contra la tabla anterior;
- que, en código de producción (sin contar los `_test.go`), solo `internal/sys/*` importe directamente `os/exec`, mirando las importaciones directas de cada paquete y no las transitivas;
- que solo `internal/commands` importe los ejecutores del plan (`internal/sys/local`);
- que nadie importe `github.com/docker/docker` ni `golang.org/x/crypto/ssh`.

**Alternativa descartada:** `golang.org/x/tools/go/packages`. Suma una dependencia para algo que `go list` ya resuelve.

### Resultados, errores y tipos de dominio

Cada resultado de `internal/commands` es un struct serializable con `encoding/json` que además sabe presentarse como texto. Los errores tipados llevan `Code` (estable, por ejemplo `catalog.invalid`) y una categoría que `internal/cli` traduce al código de salida de la spec. La carga del catálogo devuelve tipos de dominio válidos por construcción, o la lista completa de problemas (archivo, línea, campo y mensaje), no solo el primero.

### Commits locales

`internal/sys/git` hace `git add -- <archivos>` y después `git commit --only -m <mensaje> -- <archivos>`. `--only` deja fuera los cambios del usuario, estén o no en el stage. Se usa la identidad git del usuario y se respetan los hooks del repositorio.

### Formato mínimo de este cambio

- `yoby.toml`: `format = 1`.
- `workspaces/<id>.toml`: `project`, `target`, `identity` y `branch`.
- `projects/<id>/project.toml`: `identities` (lista de identidades permitidas).
- `identities/<id>.toml` y `targets/<id>.toml`: pueden estar vacíos en este cambio.

## Risks / Trade-offs

- [El usuario no tiene `user.name` ni `user.email` en git] → `yoby init` falla con un mensaje que explica cómo configurarlos, en lugar de mostrar el error crudo de git.
- [El modo estricto rechaza campos de una versión futura de yoby] → es intencional: `format` en `yoby.toml` es el mecanismo de compatibilidad, y una versión nueva del formato llega con su migración.
- [`go list` dentro de un test es lento] → se ejecuta una sola vez para todos los paquetes.
- [El mapa de `docs/ARCHITECTURE.md` todavía no muestra paquetes] → al archivar, la tabla de paquetes se refleja en su §3 (gate de arquitectura).
