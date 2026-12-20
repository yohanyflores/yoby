# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, las tres deltas, el diseño y los ADR-0026 y ADR-0027 contra el código de `internal/catalog`, `internal/workspace`, `internal/commands`, `internal/experience` y `experience/`. Una o dos rondas (AGENTS.md §3.8): los bajos no bloquean. Registra su dictamen en `handoff.md`.

## 1. Catálogo

- [ ] 1.1 `profile/yoby.toml` opcional, decodificado en modo estricto, con `[persist]` convertido en carpetas válidas por construcción (diseño, decisión 1). Probar: carpetas válidas en las cuatro bases y los dos niveles; ruta a dos niveles de la base; `~/` sin base; base desconocida; `.` y `..` como nombre; nivel desconocido; las cuatro carpetas que usa yoby; campo desconocido (`[persists]`); TOML inválido con su línea; y perfil sin `yoby.toml`.
- [ ] Tests: internal/catalog/validate_test.go
- [ ] 1.2 `[git]` en `identities/<id>.toml` con `name` y `email` (diseño, decisión 1). Probar: los dos campos; falta uno (`git.email`); vacío; con salto de línea; campo desconocido dentro de `[git]`; e identidad sin `[git]`.
- [ ] Tests: internal/catalog/validate_test.go
- [ ] 1.3 `yoby catalog validate` falla con código 3 por una carpeta persistente inválida y por un `[git]` incompleto, por la CLI, como `validate-dotfiles.txtar`.
- [ ] Tests: internal/cli/testdata/script/validate-entorno.txtar

## 2. Etiquetas y choques con el perfil

- [ ] 2.1 En `internal/experience`, las constantes de `dev.yoby.experience.persist-bases` y `dev.yoby.experience.git-identity`, y sus lectores (diseño, decisión 6). Probar: etiqueta ausente, vacía, con las cuatro bases, con una base mal escrita, y `git-identity` con `true` y con otro valor.
- [ ] Tests: internal/experience/experience_test.go
- [ ] 2.2 `detectProfileExperienceConflicts` informa las carpetas sin base declarada y las que son o contienen un archivo con defaults de la experiencia, comparando por componentes (diseño, decisión 6). `open` falla con `profile.persist_unsupported` o `profile.persist_conflict` después de `profile.dotfile_conflict`, sin modificar nada, y la sugerencia lleva `--target <id>` en un target remoto. Probar en `open`:
  - los dos códigos, sin carpetas creadas;
  - una carpeta igual a un archivo con defaults (`~/.config/starship.toml`);
  - un prefijo que no es la misma carpeta (`~/.config/lazy` frente a `~/.config/lazygit/config.yml`);
  - la sugerencia con `--target` en remoto.
- [ ] Tests: internal/commands/open_test.go
- [ ] 2.3 La revisión de `experience upgrade|rollback` informa los dos choques en texto y en `--json`, y con `--yes` falla sin modificar el registro ni el contenedor. El código es el del primer tipo presente (herramientas, dotfiles, sin soporte, con defaults) y el mensaje nombra todos (diseño, decisión 6). Probar:
  - `rollback` y `rollback --yes` hacia una imagen sin la etiqueta, con el registro y el contenedor intactos;
  - `upgrade --yes` con un choque de dotfiles y otro de carpeta, que da `profile.dotfile_conflict` y nombra los dos.
- [ ] Tests: internal/commands/experience_test.go

## 3. Estructura y montajes

- [ ] 3.1 `home` y `git` en `WorkspaceSubdirs`, y `user/home/` con `0700` en las carpetas de `user/` (diseño, decisión 2). Ajustar los tests que cuentan las carpetas del workspace. Probar `workspace create` y un `open` sobre un workspace sin esas carpetas, que las crea sin tocar el resto.
- [ ] Tests: internal/workspace/create_test.go
- [ ] Tests: internal/workspace/open_test.go
- [ ] 3.2 `PlanOpen` crea la carpeta de cada carpeta persistente en su nivel, y `RenderComposeJSON` monta cada una con escritura en su ruta del home, en orden estable, y `git/` en `/etc/yoby/git` en solo lectura (diseño, decisión 4). Actualizar los tres golden de Compose. Probar:
  - montajes sin carpetas persistentes (los siete y los de capas y agentes), y con una de cada nivel;
  - hash estable al reordenar la declaración, y distinto al agregar una carpeta;
  - ningún montaje anidado según `NestedMounts`.
- [ ] Tests: internal/workspace/open_test.go
- [ ] Tests: internal/workspace/mount_rule_test.go
- [ ] 3.3 Una sola función de `internal/commands` arma `Persist` y `GitIdentity` para las cinco llamadas a `PlanOpen` y `PlanOpenPublish` (diseño, decisión 3). Con carpetas persistentes e identidad, comprobar en cada caso las carpetas persistentes creadas, el hash de `PlanOpen` igual al de la configuración publicada, y el contenido de `git/config`:
  - en `open` local;
  - en `open` remoto, con el puerto remoto de los tests;
  - en el arranque de `lane open` con clones faltantes (preparación);
  - en el arranque de `lane open` sin clones faltantes.

  Probar también que agregar una carpeta da el aviso de contenedor desactualizado y que cambiar solo el correo no lo da.
- [ ] Tests: internal/commands/open_test.go
- [ ] Tests: internal/commands/lane_test.go

## 4. Identidad de git

- [ ] 4.1 `local.ReadHostGitIdentity` sobre `git.ReadGlobalIdentity`, que devuelve solo `user.name` y `user.email` e ignora los valores con caracteres de control. `ReadGlobalGitIdentity` conserva los seis campos del relevo (diseño, decisión 5). Probar con una configuración global aislada (`GIT_CONFIG_GLOBAL`): las dos claves, una sola, ninguna, un `include`, y un valor con salto de línea.
- [ ] Tests: internal/sys/local/git_identity_test.go
- [ ] 4.2 Render puro de `git/config`: `[user]` con los valores entre comillas y `\` y `"` escapados, o vacío sin identidad. `PlanOpenPublish` lo escribe siempre de forma atómica (diseño, decisión 5). Probar el render (comillas, barra, vacío) y que el paso está en la publicación.
- [ ] Tests: internal/workspace/open_test.go
- [ ] 4.3 `open` resuelve la identidad (primero el perfil de identidad, después el host) y avisa cuando hay identidad y la experiencia no declara `git-identity`: en `warnings`, con `--target <id>` en remoto, y con `--here` en `Progress` antes de conectar (diseño, decisión 6). Probar:
  - perfil con `[git]`, que gana sobre el host;
  - host sin perfil;
  - ninguna (archivo vacío y sin aviso);
  - identidad retirada (el archivo queda vacío);
  - el aviso con una imagen sin la etiqueta, en remoto y con `--here` antes del `attach`;
  - `open --recreate` con la v2 registrada y una posterior disponible, sin `[persist]`, que conserva la v2 y avisa de la identidad solo si hay identidad.
- [ ] Tests: internal/commands/open_test.go

## 5. Imagen

- [ ] 5.1 En `experience/Dockerfile` (diseño, decisión 7):
  - `gcc` y `libc6-dev` desde apt con `--no-install-recommends`;
  - `~/.local/state` y `~/.cache` creados con el usuario del contenedor;
  - el punto de montaje `/etc/yoby/git`;
  - `/etc/gitconfig` con `[include] path = /etc/yoby/git/config`;
  - las etiquetas `dev.yoby.experience.persist-bases="~/.config,~/.local/share,~/.local/state,~/.cache"` y `dev.yoby.experience.git-identity="true"`.
- [ ] 5.2 En `experiencia.txtar`:
  - compilar y ejecutar con `cc` un programa que incluye `stdio.h`;
  - las etiquetas de la imagen construida;
  - `git status` sin avisos con el archivo de identidad vacío.
- [ ] Tests: internal/cli/testdata/integration-open/experiencia.txtar
- [ ] 5.3 En `TestIntegrationExperienceUID`, con UID y GID ajustados: las cuatro bases pertenecen al UID y GID del target, y existe `/etc/yoby/git` en una imagen arrancada sin montarlo, donde git no da avisos.
- [ ] Tests: internal/cli/experience_integration_test.go
- [ ] 5.4 En `open_integration_test.go`, con el canal `local`: un perfil con `"~/.local/share/prueba" = "user"` y `"~/.local/state/prueba" = "workspace"`, y un perfil de identidad con `[git]`. Ajustar `checkmounts` a los montajes nuevos. Comprobar:
  - que un archivo escrito en las dos carpetas sobrevive a `open --recreate`;
  - que la de nivel `user` se ve desde un segundo workspace y la de nivel `workspace` no;
  - que, al quitar la carpeta del perfil y recrear, deja de montarse y su contenido sigue en el target;
  - que `git config user.email` devuelve el del perfil de identidad, y que lo pisan `~/.gitconfig` del perfil y la configuración de un repositorio;
  - que, al cambiar el correo y volver a abrir sin `--recreate`, devuelve el nuevo en el mismo contenedor, sin aviso de desactualizado;
  - que, al retirar `[git]` con el host sin identidad (configuración global aislada), git queda sin identidad puesta por yoby.
- [ ] Tests: internal/cli/open_integration_test.go
- [ ] 5.5 En `experience-upgrade.txtar`, con las dos variantes de imagen de distinto ID que ya crea (`experiencevariant`), las dos con bases persistibles: un perfil con una carpeta persistente de nivel `workspace`, un archivo escrito en ella, y `yoby experience upgrade <ws> --yes`. Exigir el estado `updated` y, al reabrir, un contenedor con otro identificador y el archivo conservado.
- [ ] Tests: internal/cli/testdata/integration-open/experience-upgrade.txtar

## 6. Verificación

- [ ] 6.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, `YOBY_INTEGRATION=1 go test ./internal/cli -run 'TestIntegrationOpen|TestIntegrationExperienceUID' -timeout 30m` con la imagen local, y `mise exec -- openspec validate entorno-propio --strict`. Anotar los resultados en el handoff.
- [ ] 6.2 Con la imagen local y una copia del perfil real del usuario más un `profile/yoby.toml` con `~/.local/share/nvim` de nivel `user`, en un catálogo aislado: abrir LazyVim sin interfaz hasta que instale sus plugins y compile un parser de treesitter, recrear el contenedor y comprobar que la segunda apertura no descarga nada. La persistencia tras una actualización efectiva la cubre 5.5. Anotar los resultados en el handoff. No modificar el catálogo real del usuario.

## 7. Documentación y cierre

- [ ] 7.1 ADR-0026 y ADR-0027 → Aceptado; en el ADR-0004, `Estado` agrega «y ADR-0026» a «Reemplazado en parte por». `docs/ROADMAP.md`: anotar el cambio.
- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Después de integrar en `main`, el usuario crea la etiqueta `experience-v3`. El workflow publica la imagen y abre el PR que fija su digest en `internal/experience/published.go`.
- Con la v3 publicada, el usuario agrega su `profile/yoby.toml` y el `[git]` de su perfil de identidad, y actualiza `mig` con `yoby experience upgrade mig`.
