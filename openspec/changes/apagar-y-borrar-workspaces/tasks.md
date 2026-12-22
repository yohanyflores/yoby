# Tasks

## 1. Revisar los repositorios en cualquier target

- [ ] 1.1 Comprobar con el servidor de pruebas que la copia de yoby del target puede abrir el relevo de Git ahí, con los repositorios en solo lectura, y revisar uno (design.md, "Risks"). Anotar el resultado en el handoff; si no puede, detenerse y avisar al usuario.
- [ ] 1.2 El relevo monta `repositories/` y `lanes/` en solo lectura cuando se le pide, y su cliente puede devolver la salida de errores de Git aunque salga con 0. Verificar los argumentos de Docker y que las lanes no cambian.
- [ ] Tests: internal/sys/docker/docker_test.go
- [ ] Tests: internal/sys/gitrelay/relay_test.go
- [ ] 1.3 En `internal/sys/git`, contar por el relevo los commits de cada rama local y HEAD que no están en ninguna rama remota, y los stashes (spec workspaces, "Trabajo en riesgo"). Verificar con repositorios reales: sin remoto, sin commits, HEAD separado, etiqueta sin rama y rama usada por un worktree; y que quedan como incompletos una carpeta ilegible, una rama dañada, `core.worktree` hacia otra copia y un submódulo con una rama sin subir.
- [ ] Tests: internal/sys/git/git_test.go
- [ ] 1.4 Clasificación pura del trabajo en riesgo y de la confirmación que exige, en `internal/workspace/delete.go`, incluidos los repositorios no revisables y los archivos ignorados. Verificar con una tabla que cruce el riesgo con terminal, `--json`, `--yes` y `--discard-work`.
- [ ] Tests: internal/workspace/delete_test.go
- [ ] 1.5 Operación `ReviewWork` del puerto del target, local y remota, con las lanes y los repositorios que no declara el proyecto. Verificar que un repositorio dañado y una imagen ausente o sin la capacidad salen como no revisados; que una caída del relevo, de Docker o de SSH falla con su código; y que el resultado es igual por los dos caminos.
- [ ] Tests: internal/commands/target_port_test.go
- [ ] Tests: internal/commands/target_server_test.go

## 2. Apagar y listar

- [ ] 2.1 Paso del plan que detiene un contenedor, y `yoby workspace stop` con sus casos: en marcha, detenido, sin contenedor, ajeno, ocupado y fallo de Docker (`workspace.stop_failed`). Verificar los códigos, el texto y `--json`.
- [ ] Tests: internal/commands/workspace_stop_test.go
- [ ] Tests: internal/sys/local/executor_test.go
- [ ] 2.2 `yoby workspace list`, con los targets en paralelo, el plazo y los avisos (spec workspaces, "Listar los workspaces" y "Estado que no se puede consultar"). Verificar los cinco estados, que un target que no responde no frena a los demás, y que una primera subida lenta no se corta.
- [ ] Tests: internal/sys/remote/bootstrap_test.go
- [ ] Tests: internal/commands/workspace_list_test.go

## 3. Borrar

- [ ] 3.1 Una tabla `[interaction.workspaces.<ws>]` de un workspace inexistente deja de ser un error (spec catalogo, "Referencias de local.toml"). Verificar con `catalog validate` y con otro comando, y que `workspace settings` de un workspace inexistente sigue fallando con `workspace.not_found`.
- [ ] Tests: internal/catalog/validate_test.go
- [ ] Tests: internal/cli/testdata/script/validate-roto.txtar
- [ ] Tests: internal/cli/testdata/script/workspace-settings.txtar
- [ ] 3.2 Pasos del plan que eliminan la red del proyecto y descartan la carpeta: enlace hacia afuera, carpetas `0555`, un `.deleting-<ws>` anterior, el mismo nombre como enlace a `user/`, un archivo que no se puede borrar, y una red ausente, ajena y en uso. Verificar que nada fuera de la carpeta cambia.
- [ ] Tests: internal/sys/local/executor_test.go
- [ ] 3.3 `yoby workspace delete`: revisión, confirmación en terminal, modo sin preguntas, segunda revisión, secuencia y reintento (design.md, "Decisions"). Verificar cada código de error y, con fallos inyectados en cada paso, que el workspace sigue en el catálogo y que repetir el comando termina; incluido un corte real entre quitar el archivo y su commit. Cubrir también: ya borrado desde otro host, un cambio o una revisión incompleta que aparecen durante la confirmación, `workspace.busy` y el contenedor ajeno.
- [ ] Tests: internal/commands/workspace_delete_test.go
- [ ] 3.4 Los tres comandos en `internal/cli`, con su ayuda, los errores de uso de `--discard-work` y sin tomar el nombre de `YOBY_WORKSPACE`.
- [ ] Tests: internal/cli/testdata/script/workspace-delete.txtar

## 4. Integración y documentación

- [ ] 4.1 Integración con Docker real: apagar y volver a abrir conservando un archivo del home; listar; negarse con `--yes` ante un commit sin subir y ante un worktree de lane con cambios; un filtro `clean` que intenta escribir en otro repositorio; borrar repitiendo el nombre, sin contenedor, red ni carpeta; y volver a crear con el mismo nombre.
- [ ] Tests: internal/cli/testdata/integration-open/workspace-delete.txtar
- [ ] 4.2 Integración remota: `list`, `stop`, la revisión con un cambio sin commitear y con el filtro `clean`, y `delete`.
- [ ] Tests: internal/cli/remote_integration_test.go
- [ ] 4.3 Documentación: `docs/ARCHITECTURE.md` (comandos, flujo del borrado, la excepción de la regla de Git sobre repos expuestos y tabla de ADRs) y, en los ADR 0004 y 0021, solo `Estado`, con el ADR-0033 en «Reemplazado en parte por». Verificar que `docs/ARCHITECTURE.md` sigue en su tope.

## 5. Verificación

- [ ] 5.1 `CGO_ENABLED=0 go build ./...`, `go test ./...`, `go vet ./...`, `gofmt` según AGENTS.md §1, las integraciones de 4.1 y 4.2, y `mise exec -- openspec validate apagar-y-borrar-workspaces --strict`. Anotar los resultados en el handoff.
- [ ] 5.2 Validación en vivo con el usuario, un paso a la vez, con workspaces de prueba creados para esto, en local y en remoto: `list`, `stop` y `open`; `delete` limpio con un sí; `delete` con un cambio sin commitear, primero respondiendo `s` y después con el nombre. Anotar el resultado en el handoff.

## 6. Cierre

- [ ] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar
- [ ] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [ ] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [ ] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí

## Workflow follow-up

- Archivar solo con la autorización del usuario, después de la revisión.
- El ADR-0033 pasa a `Aceptado` al archivar.
