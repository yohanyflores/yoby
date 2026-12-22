# Tasks

## 1. Antes de empezar

- [x] 1.1 Comprobar con `git status` que el trabajo de `puertos` ya está commiteado (sin cambios en `experience/Dockerfile` ni en sus archivos). Si no, anotarlo en el handoff y detenerse: los dos cambios tocan la experiencia.

## 2. Nivel `identity` en el catálogo

- [x] 2.1 `[persist]` acepta el nivel `identity`, y el error de nivel desconocido nombra `user`, `identity` y `workspace` (spec catalogo, "Carpetas persistentes del perfil"). Verificar con `go test ./internal/catalog/` y el script `validate-entorno`.
- [x] Tests: internal/catalog/validate_test.go
- [x] Tests: internal/cli/testdata/script/validate-entorno.txtar

## 3. Dónde se guarda y cómo se monta

- [x] 3.1 Una carpeta `identity` se guarda en `<raíz>/user/identity-home/<perfil>/<ruta>`; `user/identity-home/` y la carpeta del perfil se crean con `0700` y no se montan; cada carpeta es su propio montaje con escritura (design.md, "Decisions"). Verificar con los tests del plan y de compose, y con un caso `identity` en la regla de montajes que falle si la fuente queda dentro de `user/identities/<perfil>/`.
- [x] Tests: internal/workspace/open_test.go
- [x] Tests: internal/workspace/mount_rule_test.go
- [x] Tests: internal/workspace/create_test.go
- [x] Tests: internal/workspace/mise_test.go
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lane_test.go
- [x] 3.2 Integración de los escenarios de spec workspaces, "Nivel de las carpetas persistentes": compartida entre dos workspaces del mismo perfil de identidad, separada de un workspace de otro perfil y conservada tras `open --recreate` (con un archivo, sin login real). El auxiliar `checkmounts`, que hoy solo acepta `user` y `workspace` y exige el conjunto exacto de montajes, suma el nivel `identity`.
- [x] Tests: internal/cli/testdata/integration-open/entorno.txtar
- [x] Tests: internal/cli/open_integration_test.go
- [x] 3.3 Documentación: `docs/ARCHITECTURE.md` (persistencia del contenedor desechable y tabla de ADRs con el 0032) y, en el ADR-0026, solo `Estado` → `Reemplazado en parte por ADR-0032`. Verificar que `docs/ARCHITECTURE.md` sigue en 1–2 páginas.

## 4. Experiencia sin clientes de plataformas

- [x] 4.1 Quitar `gh`, `gh-dash` y `glab` de `experience/mise/config.toml` (también sus alias), regenerar `experience/mise/mise.lock` con `experience/lock.sh` y actualizar la etiqueta `dev.yoby.experience.tools` del Dockerfile. Verificar con `go test ./internal/experience/`: la etiqueta coincide con la configuración, el lockfile cubre las herramientas, y un caso nuevo falla si `gh`, `gh-dash` o `glab` vuelven a la configuración o a la etiqueta.
- [x] Tests: internal/experience/experience_test.go
- [x] 4.2 Integración de spec experiencia, con la experiencia nueva y un proyecto que no declara ningún cliente: la lista de herramientas sin los tres clientes; `gh`, `gh-dash` y `glab` ausentes del `PATH` con un perfil que no los declara; y un perfil que declara `gh = "latest"` con su lockfile abre sin `profile.experience_tool` y `gh --version` muestra la versión fijada.
- [x] Tests: internal/cli/testdata/integration-open/experiencia.txtar

## 5. Verificación y publicación

- [x] 5.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, las integraciones de las tareas 3.2 y 4.2, y `mise exec -- openspec validate clientes-de-plataformas --strict`. Anotar los resultados en el handoff.
- [x] 5.2 El usuario publica `experience-v5` e integra el PR que fija su digest en `internal/experience/published.go`.
- [x] 5.3 Validación en vivo con el usuario, en el orden de design.md, "Migration Plan": con el yoby que fija `experience-v5`, `yoby experience upgrade --yes` en cada workspace y target; después, su perfil declara los clientes que usa y sus carpetas `identity`, `yoby profile lock` y `yoby open <ws> --recreate`. Comprobar que `gh auth login` en un workspace se ve en otro del mismo perfil de identidad y no en uno de otro perfil, y que la sesión sobrevive a `open --recreate`. Anotar el resultado en el handoff.
- Complementario, no bloquea el cierre: probar el login de `twg` (URL y código) desde el contenedor. Si falla por algo propio de `twg`, anotarlo en el handoff como seguimiento aparte.

## 6. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Archivar solo con la autorización del usuario, después de la revisión.
- El ADR-0032 pasa a `Aceptado` al archivar.
