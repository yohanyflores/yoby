# ADR-0009: Organización del código y dependencias base

- **Estado:** Aceptado
- **Fecha:** 2026-11-28

## Contexto

El [ADR-0002](./0002-lenguaje-y-runtime-del-launcher.md) fija Go, un binario único, la TUI sobre la capa de comandos y el uso de los binarios del sistema. Falta decidir cómo se organiza el código. Casi todo lo que hace yoby es **calcular y después ejecutar**: calcula qué archivos generar y qué pasos dar para abrir un workspace, y después ejecuta `git`, `ssh` o `devcontainer`. En las revisiones del diseño, la diferencia entre target local y remoto apareció tres veces como un hueco (comandos, forwarding y agente). Además, el [ADR-0007](./0007-formato-del-catalogo.md) ya separa el estado deseado (el catálogo) del observado (los targets).

## Opciones Consideradas

1. **Capas técnicas** (presentación, servicios, acceso a datos) — Familiar / cada funcionalidad queda repartida entre capas, y nada impide que la lógica ejecute procesos directamente.
2. **Clean Architecture completa** (entidades, casos de uso, adaptadores de interfaz, frameworks) — Reglas de dependencia fuertes / demasiada ceremonia para un orquestador con poca lógica de negocio.
3. **Monolito modular por *vertical slices*, con núcleo funcional que produce planes y adaptadores en el borde** — Organizado como los hitos y las capacidades de OpenSpec, la lógica se prueba sin binarios y el núcleo no sabe si el target es local o remoto / hay que mantener la disciplina de fronteras, impuesta por un test.

## Decisión

Elegimos la **opción 3**, que combina ideas conocidas: monolito modular (Simon Brown, Kamil Grzybek), *vertical slices* (Jimmy Bogard), *functional core, imperative shell* (Gary Bernhardt) y puertos y adaptadores (Alistair Cockburn). El núcleo toma la forma de *plan y después aplicar* (Terraform) sobre *estado deseado contra observado* (los controladores de Kubernetes).

```mermaid
flowchart TB
    DRV["Drivers: internal/cli, internal/tui"] --> CMD["internal/commands (fachada; único que aplica planes)"]
    CMD --> SL
    subgraph SL["Slices: internal/catalog, workspace, target, identity, interact…"]
        SHELL["Borde: lee entradas y observa el estado"] --> CORE["Núcleo: deseado + observado → plan (puro)"]
    end
    SHELL --> OBS["internal/sys: adaptadores (git, devcontainer, docker, terminal)"]
    CMD --> EXE["internal/sys: ejecutores del plan (local | ssh)"]
```

Cada flecha indica dependencia: el paquete de origen importa al de destino.

### Estructura

- **`cmd/yoby`:** solo arma y ejecuta el CLI.
- **Drivers** (`internal/cli`, `internal/tui`): presentación. Solo dependen de `internal/commands`.
- **`internal/commands`:** fachada de casos de uso. Cada comando recibe una entrada y devuelve un resultado tipado o un error tipado, sin presentación. Es el **único** que aplica planes: coordina las slices que intervienen, elige el ejecutor del target y aplica el plan.
- **Slices** (`internal/<capacidad>`): una por capacidad (catálogo, workspace, target, identidad, interacción, túneles), alineadas con los hitos y las capacidades de OpenSpec.
- **Paquetes base compartidos** (por ejemplo, `internal/config`): utilidades sin lógica de ninguna capacidad, que cualquier slice puede usar.
- **Adaptadores** (`internal/sys/<adaptador>`): lo único que ejecuta procesos externos. Incluyen los **ejecutores del plan** (`internal/sys/local` y, más adelante, `internal/sys/ssh`).

### Reglas de dependencia

Las impone un test de fronteras que se ejecuta con `go test ./...`:

- Los drivers solo importan `internal/commands`.
- Las slices no importan drivers, `internal/commands` ni los ejecutores del plan. Pueden usar adaptadores de `internal/sys` para leer y observar, y la API pública de otra slice, sin ciclos.
- **Solo `internal/commands` importa los ejecutores del plan.**
- **En código de producción (archivos que no son `_test.go`), solo `internal/sys/*` importa directamente `os/exec`.** El test revisa las importaciones directas de cada paquete, no las transitivas: que una librería use `os/exec` por dentro no viola la regla. Los tests sí pueden usarlo, por ejemplo para compilar el binario o ejecutar `go list`.
- Nadie importa el SDK de Docker ni `golang.org/x/crypto/ssh` ([ADR-0002](./0002-lenguaje-y-runtime-del-launcher.md)).

### Núcleo funcional y plan como datos

- Dentro de cada slice, el **núcleo** es código puro: recibe el estado deseado y el observado, y devuelve un **plan**, una lista de pasos expresados como datos (crear una carpeta, escribir un archivo, ejecutar un comando). No ejecuta nada ni conoce el transporte.
- El **borde** de la slice lee las entradas y observa el estado mediante los adaptadores, y llama al núcleo. No aplica planes.
- **`internal/commands`** aplica el plan con un **ejecutor** que elige según el target: local o SSH. Así, la diferencia entre local y remoto vive en un solo lugar, también cuando un caso de uso combina varias slices.
- Los planes se pueden serializar, lo que da `--dry-run` (mostrar el plan sin aplicarlo) y un registro de lo ejecutado.

### Estado deseado contra observado

- Todo comando que cambia algo sigue el ciclo **observar → comparar con lo deseado → planear → aplicar**.
- Los comandos son **idempotentes**: repetirlos no rompe nada, y un comando interrumpido se retoma desde lo que se observa.
- Si no se puede observar un target, su estado es *desconocido* ([ADR-0007](./0007-formato-del-catalogo.md)).
- **Procesos de larga vida.** El ciclo anterior rige los comandos que cambian estado. Los procesos que quedan corriendo ([ADR-0006](./0006-interaccion-entre-host-y-workspace.md): el publicador del agente SSH, `yoby forward` y el supervisor de túneles) son **bucles supervisados**: obtienen del núcleo de su slice qué debería estar corriendo y usan los mismos adaptadores de `internal/sys`. Tienen otra forma, pero no son una excepción a la arquitectura.

### *Parse, don't validate* (Alexis King)

- Toda entrada externa (archivos del catálogo, `local.toml`, flags y salidas de los binarios) se convierte **una sola vez, en el borde**, a tipos de dominio que solo se pueden construir si son válidos (por ejemplo, un identificador en kebab-case o una identidad permitida por su proyecto).
- El núcleo solo recibe esos tipos, así que no repite validaciones ni puede recibir valores inválidos.

### Dependencias base

- **Biblioteca estándar primero.** Una dependencia nueva se justifica en el `design.md` del cambio que la agrega; si condiciona el código más allá de ese cambio, se registra en un ADR.
- **CLI: `spf13/cobra`**, por su autocompletado dinámico, maduro en bash, zsh y fish. Una herramienta *terminal-first* necesita que `yoby open <TAB>` liste los workspaces del catálogo. Se evaluó Kong, más cómodo de escribir pero con autocompletado de terceros, y urfave/cli v3, con cambios recientes en el autocompletado de fish. Fang (Charm) puede sumarse después sobre cobra para la presentación.
- **TOML: `pelletier/go-toml/v2`**, porque informa línea y columna en los errores y tiene modo estricto para rechazar campos desconocidos.
- **Pruebas:** el paquete `testing` de la biblioteca estándar.
  - El núcleo se prueba sin binarios.
  - Los adaptadores se prueban contra los binarios reales (`git`, y más adelante `docker` y `ssh`) en entornos temporales, sin simularlos.
  - El binario compilado se prueba de punta a punta con **`testscript`** (`rogpeppe/go-internal`): cada escenario de una spec tiene al menos un script con el comando, la salida y el código de salida esperados.

## Consecuencias

- **Positivas:** El código se organiza como los hitos y las specs. La lógica se prueba sin ejecutar procesos. La diferencia entre local y remoto vive solo en el ejecutor. `--dry-run`, la idempotencia y la reanudación salen de la estructura. Las fronteras se verifican en cada `go test`.
- **Negativas / Trade-offs:** Hay que modelar los pasos del plan como tipos y mantener el ejecutor al día con ellos. Convertir toda entrada a tipos de dominio agrega código en el borde. El test de fronteras exige actualizar sus reglas cuando aparece una slice nueva.
