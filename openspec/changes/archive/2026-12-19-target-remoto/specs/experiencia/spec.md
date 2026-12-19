## ADDED Requirements

### Requirement: Target de la actualización de la experiencia
`yoby experience upgrade` y `rollback` SHALL operar sobre el target que indica `--target <id>`, la máquina actual o uno remoto, y sin la opción, sobre la máquina actual. Un target que no existe en el catálogo MUST fallar con código 1 y `target.not_found`. Un workspace nombrado de otro target MUST fallar con código 1 y `workspace.other_target`, indicando su target. En los dos casos, MUST NOT modificar nada ni conectarse a ningún target, aunque otros workspaces nombrados sean del target elegido.

#### Scenario: Actualizar en un servidor
- **WHEN** `api-fix` está en el target remoto `server` con la `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade --target server --yes`
- **THEN** `api-fix` queda con la `v2` en `server` y los workspaces de la máquina actual no cambiaron

#### Scenario: Workspace de otro target
- **WHEN** `api-fix` está en `server` y el usuario ejecuta `yoby experience upgrade api-fix` sin `--target`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.other_target`, el mensaje sugiere `--target server` y no hubo conexión SSH a `server`

#### Scenario: Lote con un workspace de otro target
- **WHEN** `api-fix` está en `server`, `web` está en la máquina actual, y el usuario ejecuta `yoby experience upgrade api-fix web --target server --yes`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.other_target`, no hubo conexión SSH a `server` y ningún workspace cambió

#### Scenario: Target desconocido
- **WHEN** no existe `targets/nada.toml` y el usuario ejecuta `yoby experience upgrade --target nada`
- **THEN** el comando falla con código 1, `error.code` vale `target.not_found` y no hubo ninguna conexión SSH

## MODIFIED Requirements

### Requirement: Revisar la actualización de la experiencia
`yoby experience upgrade [ws…]` sin `--yes` SHALL informar, por cada workspace del target de la operación (o solo de los nombrados), su experiencia de origen y la de destino, y MUST NOT modificar ningún workspace ni su contenedor. Puede descargar la experiencia actual de yoby. Un workspace sin contenedor ni experiencia registrada está al día: recibirá la actual en su primer `yoby open`.

#### Scenario: Revisión sin cambios
- **WHEN** `api-fix` tiene la experiencia `v1`, yoby trae fijada la `v2`, y el usuario ejecuta `yoby experience upgrade api-fix`
- **THEN** el comando termina con código 0, informa que `api-fix` pasaría de la `v1` a la `v2`, y ni la experiencia registrada ni el contenedor de `api-fix` cambian

#### Scenario: Workspace al día
- **WHEN** la experiencia de `api-fix` ya es la actual de yoby y el usuario ejecuta `yoby experience upgrade api-fix`
- **THEN** el comando termina con código 0 e informa que `api-fix` está al día

### Requirement: Comprobaciones antes de actualizar la experiencia
`yoby experience upgrade` y `rollback` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, el target (`--target` o la máquina actual declarada, `target.not_declared`), que cada workspace nombrado existe (`workspace.not_found`) y es de ese target (`workspace.other_target`), los permisos de la raíz, que Docker y su plugin de compose responden, y que el destino está presente o se pudo descargar, y es compatible.

#### Scenario: Workspace inexistente
- **WHEN** no existe `workspaces/nada.toml` y el usuario ejecuta `yoby experience upgrade nada`
- **THEN** el comando falla con código 1, `error.code` vale `workspace.not_found` y no se descarga ninguna imagen
