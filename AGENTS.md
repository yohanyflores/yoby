# AGENTS.md — Reglas del Proyecto `yoby`

Este archivo define las reglas operativas para cualquier agente de código que trabaje en este repositorio.

## 1. Resumen y Comandos Base

- **Proyecto:** `yoby`, plataforma de gestión de workspaces *terminal-first* con una experiencia homologada en local y en remoto. Propósito, principios y alcance: [`docs/adr/0001-proposito-y-alcance.md`](docs/adr/0001-proposito-y-alcance.md). Lenguaje y runtime (Go + Bubble Tea, binario estático único): [`docs/adr/0002-lenguaje-y-runtime-del-launcher.md`](docs/adr/0002-lenguaje-y-runtime-del-launcher.md). Arquitectura base y motor de ejecución (SSH + CLI de devcontainer en el target, contenedor desechable con zellij): [`docs/adr/0003-arquitectura-base-y-motor-de-ejecucion.md`](docs/adr/0003-arquitectura-base-y-motor-de-ejecucion.md). Persistencia y montaje: [`docs/adr/0004-persistencia-y-montaje.md`](docs/adr/0004-persistencia-y-montaje.md). Capas dentro del contenedor (mise): [`docs/adr/0005-mise-como-motor-de-capas.md`](docs/adr/0005-mise-como-motor-de-capas.md). Interacción entre host y workspace (portapapeles, archivos, forwarding, túneles, agente SSH): [`docs/adr/0006-interaccion-entre-host-y-workspace.md`](docs/adr/0006-interaccion-entre-host-y-workspace.md). Formato del catálogo (TOML, un archivo por entidad, git): [`docs/adr/0007-formato-del-catalogo.md`](docs/adr/0007-formato-del-catalogo.md). Clonado de repositorios (en el target, con el agente del perfil): [`docs/adr/0008-clonado-de-repositorios.md`](docs/adr/0008-clonado-de-repositorios.md). Organización del código y dependencias base (slices, núcleo que produce planes, adaptadores en `internal/sys`; cobra, go-toml/v2, testscript): [`docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md`](docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md).
- **Idioma:** Documentación, ADRs, propuestas, diseños y especificaciones en **Español** *(manteniendo en inglés únicamente los encabezados estructurales de OpenSpec —`## Purpose`, `## Requirements`, `### Requirement:`, `#### Scenario:`, `## ADDED/MODIFIED/REMOVED/RENAMED Requirements`— y las palabras clave `SHALL`/`MUST`)*.
- **Diagramas:** siempre como **código de diagrama**, en un bloque etiquetado con su lenguaje y listo para copiar y renderizar. Está prohibido el **arte ASCII**: cajas y flechas dibujadas con caracteres para leerse tal cual.
  - **En respuestas al usuario:** elegir el lenguaje que mejor exprese el caso, entre Mermaid, D2, PlantUML, Structurizr DSL, Graphviz (DOT), Pikchr y nomnoml.
  - **Link de Kroki:** cada diagrama en una respuesta al usuario va acompañado, debajo del bloque, de un link de Kroki en SVG generado con el skill [`kroki-link`](.agents/skills/kroki-link/SKILL.md).
  - **En documentos del repositorio:** Mermaid por defecto, porque se renderiza sin herramientas extra en GitHub, GitLab y los IDEs. Usar otro lenguaje solo si es claramente mejor para ese diagrama.
  - Si ningún lenguaje de diagramas alcanza (por ejemplo, mockups de terminal o UI), usar **SVG** o **HTML autocontenido**.
- **Comandos del proyecto** *(Go; aplican cuando exista el módulo `go.mod`)*:
  - Build: `CGO_ENABLED=0 go build ./...`
  - Test: `go test ./...`
  - Lint / Typecheck: `gofmt -l .` (no debe listar archivos) y `go vet ./...`

## 2. Mapa de Fuentes de Verdad

| Ruta | Rol | Mutabilidad |
| :--- | :--- | :--- |
| `openspec/specs/` | **Qué hace el sistema hoy** (*Living Specs* por capacidad). | Se actualiza al sincronizar/archivar cambios. |
| `openspec/changes/` | **Trabajo activo** (`proposal.md`, `design.md`, `specs/`, `tasks.md`) e historial en `archive/`. | Efímero mientras está activo; inmutable en `archive/`. |
| `docs/ARCHITECTURE.md` | **Mapa global del sistema** (módulos, fronteras y flujos; máx. 1–2 páginas). | Vivo; se revisa antes de archivar cada cambio. |
| `docs/adr/NNNN-*.md` | **Decisiones duraderas de arquitectura** y sus *trade-offs*. | Editable mientras no exista implementación, es decir, hasta que se archive el primer cambio de OpenSpec con código. Desde entonces es inmutable: para cambiar una decisión se crea un ADR nuevo, y en el anterior solo se edita `Estado` → `Reemplazado por ADR-XXXX`. |

## 3. Flujo de Trabajo y Reglas Innegociables

### 3.1 Criterio de Fast-Track vs. OpenSpec (`changes/`)
- **Pasa por `openspec/changes/`:** Todo trabajo que agregue, modifique o elimine algún requisito en `openspec/specs/`. Cualquier capacidad o comportamiento nuevo que aún no exista en `openspec/specs/` cuenta como requisito `ADDED` y debe pasar por `changes/`.
- **Fast-Track directo (sin abrir `changes/`):** Trabajo que **no altera ningún requisito** de `openspec/specs/` (bugfix que restaura un comportamiento ya especificado, refactor interno, optimización, mantenimiento de CI/tooling o corrección documental). Va con commit directo; si toca código ejecutable, incluye un test que cubra el cambio (en un bugfix, un test que falla antes del fix).

### 3.2 Frontera `ADR` vs. `design.md` (cero duplicación)
- **`design.md` es opcional.** Crearlo solo si hay complejidad real: varias alternativas viables, migración de datos, un cambio que cruza módulos o un riesgo que deba explicarse. Si no, se omite.
- **Va en `openspec/changes/<cambio>/design.md`:** Decisiones tácticas que **dejan de importar cuando se archiva el cambio** (orden de implementación, pasos de migración puntual, alternativas locales descartadas durante la tarea).
- **Va en `docs/adr/NNNN-<slug>.md`:** Decisiones que **siguen vigentes después de archivar** (elección de librerías/stack, forma o esquema de datos, autenticación/autorización, contratos entre módulos, invariantes transversales). Usar `docs/adr/0000-plantilla.md`; en este caso, `design.md` **solo enlaza el ADR** sin repetir su contenido.

### 3.3 Trazabilidad de Tests en `tasks.md`
- Todo `tasks.md` de un cambio con código ejecutable debe incluir ítems explícitos con rutas reales de archivo en el formato exacto:
  - `- [ ] Tests: ruta/real/al/archivo.test.ext`
- No marcar `[x]` hasta que el archivo exista en esa ruta y las pruebas pasen.

### 3.4 Gate de `docs/ARCHITECTURE.md` antes de archivar
- Antes de archivar cualquier cambio (`openspec archive` / `/openspec-archive-change`), responder explícitamente:
  > *¿Este cambio altera módulos, límites o flujos del sistema?*
- Si la respuesta es **sí**, actualizar `docs/ARCHITECTURE.md` antes de archivar. Mantenerlo siempre entre 1 y 2 páginas como mapa estructural, nunca como tutorial.

### 3.5 Reglas de código (aplican también en fast-track)
- **Procesos externos:** usar los binarios del sistema (`ssh`, `scp`, `docker`, `devcontainer`, `git`) mediante `os/exec`. Prohibido usar el SDK de Docker, `golang.org/x/crypto/ssh` o reimplementar sus protocolos ([ADR-0002](docs/adr/0002-lenguaje-y-runtime-del-launcher.md)).
- **`os/exec` solo en `internal/sys/*`:** en código de producción (archivos que no son `_test.go`), ningún otro paquete importa directamente `os/exec` ([ADR-0009](docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)).
- **Planes:** el núcleo de cada slice es puro y devuelve un plan como datos; el borde de la slice solo lee y observa. **Solo `internal/commands` importa los ejecutores del plan y lo aplica** ([ADR-0009](docs/adr/0009-organizacion-del-codigo-y-dependencias-base.md)).
- **Entradas externas** (catálogo, `local.toml`, flags, salidas de binarios): se convierten una sola vez, en el borde, a tipos de dominio válidos por construcción (*parse, don't validate*).
- **TUI:** llama, en el mismo proceso, a la misma capa de comandos que usa el CLI y consume el mismo resultado estructurado que serializa `--json`. Nunca llama a paquetes internos directamente ni tiene lógica propia ([ADR-0002](docs/adr/0002-lenguaje-y-runtime-del-launcher.md)).
- **Conexiones SSH de larga vida** (agente reenviado, port forwards): siempre en una conexión propia con `ControlPath=none` ([ADR-0006](docs/adr/0006-interaccion-entre-host-y-workspace.md)).
- Antes de un cambio que cruce componentes, leer los invariantes de [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) §4.
