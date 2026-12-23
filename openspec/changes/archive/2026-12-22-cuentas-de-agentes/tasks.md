# Tasks

## 1. Antes de empezar

- [x] 1.1 Comprobar que `agente-ssh-en-el-workspace` ya está integrado en `main` y traerlo con `git merge main`; `go test ./...` en verde. Si no está integrado, anotarlo en el handoff y detenerse.

## 2. Credenciales en el target

- [x] 2.1 Reconocer la sesión de `claude` y `codex`, su huella, y extraer y combinar las claves de la cuenta (tabla del ADR-0036). Verificar, en los dos agentes, con: sesión completa, sin sesión, cada campo obligatorio ausente o vacío, JSON dañado, clave de API y claves desconocidas (en Claude se conservan; en Codex viajan con la cuenta).
- [x] Tests: internal/sys/local/agent_credential_test.go
- [x] 2.2 Observación y pasos *guardar*, *renombrar*, *activar*, *quitar la sesión* y *etiqueta* (design.md, decisiones 2 y 3), anclados desde la raíz y con lectura acotada. Verificar con carpetas temporales:
  - permisos `0600`/`0700`, y huella distinta de la esperada;
  - guardar o renombrar sobre una cuenta dañada falla y no la toca;
  - un resultado que supera el tope no se publica y el archivo anterior queda igual;
  - carpeta del agente, credencial y `.claude.json` como enlace, FIFO o de tamaño excesivo;
  - un fallo inyectado antes de cada renombrado: en el perfil no queda ningún archivo con la credencial de la cuenta inactiva;
  - la etiqueta: se guarda solo si coinciden cuenta y organización, conserva la previa si no, y se repone tras un corte y tras una reescritura de Claude.
- [x] Tests: internal/sys/local/agent_account_test.go
- [x] Tests: internal/plan/plan_test.go
- [x] 2.3 Los pasos nuevos quedan clasificados como anclados en la regla del ADR-0022, y el test falla si `user/agent-accounts/` se monta en el contenedor.
- [x] Tests: internal/workspace/mount_rule_test.go

## 3. Decisión

- [x] 3.1 Núcleo de `save`, `use`, `use --new` y `list`. Verificar con una tabla de tests que cubra cada celda de design.md, decisión 4, los nombres dañados, y que repetir `save` o `use B` desde el estado que deja cada corte termina igual.
- [x] Tests: internal/agent/account_test.go

## 4. Comandos

- [x] 4.1 Operación del puerto en local y en remoto, con el candado de cuentas tomado antes de observar. Verificar: dos comandos a la vez (el segundo espera), raíz insegura, formato de raíz más nuevo, y tokens sembrados que no aparecen en ningún mensaje del protocolo ni error, en los dos sentidos.
- [x] Tests: internal/commands/target_server_test.go
- [x] 4.2 `yoby agent account save|use|list`, con `--workspace` obligatorio, nombres validados con `catalog.ParseID` antes de formar rutas, texto y `--json`, los códigos de design.md, decisión 8, y los avisos por agente. Verificar con los escenarios de la spec que no necesitan un agente real, incluidos: dos workspaces del mismo perfil, otro perfil, otro target, y éxito con aviso de la etiqueta en local y en remoto.
- [x] Tests: internal/commands/agent_account_test.go
- [x] Tests: internal/cli/testdata/script/agent-account.txtar

- [x] 4.3 `use --new` con su espera (design.md, decisión 5), en local y en remoto. Verificar con un reloj de prueba y sesiones que aparecen durante la espera: cuenta nueva, cuenta ya guardada, sesión a medias, sesión no admitida, sin terminal o con `--json`, y una interrupción y un corte de SSH en cada estado de la tabla de la decisión 5. Mientras espera, otro comando de cuentas no queda bloqueado, y una segunda espera informa el nombre que ganó.
- [x] Tests: internal/commands/agent_account_test.go

## 5. Verificación

- [x] 5.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1 y `mise exec -- openspec validate cuentas-de-agentes --strict`. Anotar los resultados en el handoff.
- [x] 5.2 Validación en vivo con el usuario, un paso por vez, en un workspace remoto y con sus cuentas reales. Anotar en el handoff solo lo confirmado:
  - Claude: `save`, `use --new` con el login durante la espera, y cambio en los dos sentidos con la sesión abierta y la misma conversación; `/usage` cambia.
  - Codex: lo mismo, saliendo y con `codex resume <ID>`; la primera cuenta sigue sirviendo después de iniciar la segunda.
  - Los MCP y la configuración siguen después de cambiar.
  - Un Claude recién abierto muestra en `/status` la organización correcta.

## 6. Cierre

- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar (como mínimo: `user/agent-accounts/`, el flujo y el ADR-0036)
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Archivar solo con la autorización del usuario, después de la revisión.
- El ADR-0036 pasa a `Aceptado` al archivar.
