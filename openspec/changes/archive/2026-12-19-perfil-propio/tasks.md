# Tareas

## 0. Revisión

- [x] 0.1 El revisor revisa la propuesta, la delta de `experiencia`, el diseño y el ADR-0025 contra el código de `internal/catalog`, `internal/workspace`, `internal/commands` y `experience/`. Una o dos rondas (AGENTS.md §3.8): los bajos no bloquean. Registra su dictamen en `handoff.md`.

## 1. Configuración de zellij del perfil

- [x] 1.1 En `internal/catalog`, un método del perfil que indica si despliega su propia configuración de zellij (diseño, decisión 1). Probar: `~/.config/zellij/config.kdl` con `source`, con `template` y con la forma abreviada; la carpeta `~/.config/zellij`; `mode = "absent"` sobre el archivo y sobre la carpeta, que no cuentan; una edición (`block` o `merge`) sobre ese archivo, que no cuenta; un perfil sin entradas; y otro archivo de `~/.config/zellij/`, como `layouts/dev.kdl`, que no cuenta. Comprobar que `mode = "absent"` junto con un `block` sobre el mismo archivo sigue siendo un choque.
- [x] Tests: internal/catalog/validate_test.go
- [x] 1.2 `PlanAttach`, `PlanLanePrepareSession` y `PlanLaneAttach` reciben la decisión y, cuando es verdadera, agregan `ZELLIJ_CONFIG_FILE=/home/yoby/.config/zellij/config.kdl` a su `Env`, sin quitar el `ZELLIJ_SOCKET_DIR` de las lanes (diseño, decisión 2). Probar los tres planes con y sin configuración propia.
- [x] Tests: internal/workspace/open_test.go
- [x] 1.3 `internal/commands` pasa la decisión del perfil del catálogo a esos planes (diseño, decisión 2). Probar: `PlanAttach` en `open --here` y en `attach`, por el puerto local y por el remoto; en local, el `ExecStep` de `PlanLanePrepareSession` y `PlanLaneAttach` en `lane open --here` y `attach --lane`, conservando `ZELLIJ_SOCKET_DIR`; que `lane open` y `attach --lane` sobre un target remoto siguen fallando con `target.remote_unsupported` sin conectarse; y un perfil que deja de declararla (escenario «Perfil que deja de declararla»).
- [x] Tests: internal/commands/open_test.go
- [x] Tests: internal/commands/lane_test.go

## 2. Imagen

- [x] 2.1 En `experience/Dockerfile` (diseño, decisión 4): `chafa`, `ffmpeg`, `7zip`, `poppler-utils` y `locales` desde apt con `--no-install-recommends`; `en_US.UTF-8` generado con `locale-gen`, sin cambiar `LANG`; y el enlace `/usr/local/bin/fish` hacia la instalación de mise.
- [x] 2.2 En `experiencia.txtar`: los cuatro programas de previsualización (`chafa --version`, `ffmpeg -version`, `7z i`, `pdftoppm -v`), `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 locale` sin avisos en la salida de error, y `fish` en el `PATH` del sistema sin mise activado (`env -i PATH=<PATH de la imagen> fish -c true`).
- [x] Tests: internal/cli/testdata/integration-open/experiencia.txtar
- [x] 2.3 En `open_integration_test.go`, un caso con PTY y `open --here` sobre un perfil que despliega su `config.kdl` como plantilla de mise, con `default_shell "fish"` y un valor tomado de sus `vars` (por ejemplo, el nombre de un tema), conservando el atajo de desconexión que usa la prueba. Comprobar: que el archivo generado en el contenedor contiene el valor de `vars` ya reemplazado; que en la sesión creada por yoby el panel corre fish y que una herramienta de mise está en su `PATH`; y, con el mismo perfil sin la entrada, que una sesión nueva vuelve a bash.
- [x] Tests: internal/cli/open_integration_test.go

## 3. Verificación

- [x] 3.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, `YOBY_INTEGRATION=1 go test ./internal/cli -run TestIntegrationOpen -timeout 30m` con la imagen local, y `mise exec -- openspec validate perfil-propio --strict`. Anotar los resultados en el handoff.
- [x] 3.2 Con la imagen local y una copia del `config.kdl` real del usuario (`.home/.yobydev/environments/sources/yohany-dotfiles-*/checkout/zellij/config.kdl`), comprobar `zellij setup --check` dentro del contenedor con zellij 0.46.1. Anotar en el handoff si es válido o qué falla, para avisarle al usuario. No modificar su archivo ni copiarlo al repositorio.

## 4. Documentación y cierre

- [x] 4.1 ADR-0025 → Aceptado; en el ADR-0005, `Estado` agrega «y ADR-0025» a «Reemplazado en parte por». `docs/ROADMAP.md`: anotar el cambio y quitar de `experience-v2` lo que este cambio resuelve.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Después de integrar en `main`, el usuario crea la etiqueta `experience-v2`. El workflow publica la imagen y abre el PR que fija su digest en `internal/experience/published.go`.
- Llevar los dotfiles del usuario a su catálogo (LazyVim, micro con `EDITOR=micro`, fish sin las inicializaciones duplicadas, starship y lazygit con `merge = true`, git sin el `credential helper` de VS Code, yazi con `eza-preview` fijado, scripts de `git-ai-commit` y su `config.kdl`), con el usuario.
