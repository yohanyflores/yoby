## ADDED Requirements

### Requirement: Ícono al crear un workspace
`yoby workspace create` SHALL aceptar `--icon <estilo>:<semilla>`, con las reglas del ícono de un workspace, y escribirlo en `workspaces/<id>.toml` salvo que coincida con el valor por defecto. Un `--icon` que no es válido MUST hacer fallar el comando con código 1 antes de crear nada.

#### Scenario: Con un ícono propio
- **WHEN** el usuario ejecuta `yoby workspace create pr-32-srv --project pr-32 --target srv --icon rings:remoto`
- **THEN** `workspaces/pr-32-srv.toml` declara `icon = "rings:remoto"`

#### Scenario: El de por defecto
- **WHEN** el proyecto `pr-32` tiene el ícono `dogs:pr-32` y el usuario crea `pr-32-srv` con `--icon dogs:pr-32-srv`
- **THEN** `workspaces/pr-32-srv.toml` no declara `icon`

#### Scenario: Ícono inválido
- **WHEN** el usuario ejecuta `yoby workspace create web --project pagos --icon acuarela:web`
- **THEN** el comando falla con código 1, lista los estilos admitidos y no crea nada

### Requirement: Editar el ícono de un workspace
`yoby workspace edit <id>` SHALL cambiar el ícono de `workspaces/<id>.toml` con `--icon <estilo>:<semilla>`, o volver al valor por defecto con `--no-icon` o con un `--icon` igual a él, quitando `icon` del archivo, sin tocar el resto del archivo ni el target, en un commit local que incluya solo ese archivo. Si no hay nada que cambiar y el archivo está registrado, SHALL terminar con código 0 sin commit.

#### Scenario: Cambiar el ícono
- **WHEN** el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:remoto`
- **THEN** `workspaces/pr-32-srv.toml` declara `icon = "rings:remoto"`, conserva lo demás, y hay un commit que solo incluye ese archivo

#### Scenario: Volver al de por defecto
- **WHEN** `pr-32-srv` declara `icon = "rings:remoto"` y el usuario ejecuta `yoby workspace edit pr-32-srv --no-icon`
- **THEN** el archivo ya no declara `icon` y el ícono de `pr-32-srv` vuelve a ser el estilo de su proyecto con `pr-32-srv` como semilla

#### Scenario: Elegir el de por defecto
- **WHEN** el proyecto `pr-32` tiene el ícono `dogs:pr-32`, `pr-32-srv` declara `icon = "rings:remoto"` y el usuario ejecuta `yoby workspace edit pr-32-srv --icon dogs:pr-32-srv`
- **THEN** el archivo ya no declara `icon`

#### Scenario: Edición cortada antes del commit
- **WHEN** `yoby workspace edit pr-32-srv --icon rings:remoto` se corta después de escribir el archivo y antes del commit, y el usuario lo repite
- **THEN** el comando registra el cambio en un commit local

#### Scenario: Sin cambios
- **WHEN** `pr-32-srv` declara `icon = "rings:remoto"`, registrado, y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:remoto`
- **THEN** el comando termina con código 0, informa que no había nada que cambiar y no hay commit nuevo

### Requirement: Edición de un workspace rechazada
`yoby workspace edit` MUST fallar sin modificar nada: con código 2 si no se pide ningún cambio o se combinan `--icon` y `--no-icon`; con código 1 y `workspace.not_found` si el workspace no existe; con código 1 si el ícono no es válido; y con código 1 y `workspace.edit_unsupported` si el archivo declara `icon` de una forma que yoby no sabe editar; y con código 1 y `workspace.busy` si otro comando de este host está creando, editando o borrando ese workspace.

#### Scenario: Nada que editar
- **WHEN** el usuario ejecuta `yoby workspace edit pr-32-srv` sin opciones
- **THEN** el comando falla con código 2 y nombra `--icon` y `--no-icon`

#### Scenario: Workspace que no existe
- **WHEN** el usuario ejecuta `yoby workspace edit nada --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.not_found`, y no hay commit

#### Scenario: Ícono inválido
- **WHEN** el usuario ejecuta `yoby workspace edit pr-32-srv --icon acuarela:x`
- **THEN** el comando falla con código 1, lista los estilos admitidos, y el archivo no cambia

#### Scenario: Mientras se borra
- **WHEN** `yoby workspace delete pr-32-srv` está en curso en este host y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.busy`, y no deja la ficha escrita

#### Scenario: Mientras se crea
- **WHEN** `yoby workspace create pr-32-srv` ya escribió la ficha y todavía no hizo su commit, y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.busy`, y la ficha no cambia

#### Scenario: Borrar mientras se edita
- **WHEN** `yoby workspace edit pr-32-srv` está en curso en este host y el usuario ejecuta `yoby workspace delete pr-32-srv`
- **THEN** `delete` falla con `workspace.busy` antes de revisar el trabajo o tocar el target, y no cambia nada

#### Scenario: Forma que yoby no sabe editar
- **WHEN** `pr-32-srv` declara `icon` en varias líneas y el usuario ejecuta `yoby workspace edit pr-32-srv --icon rings:x`
- **THEN** el comando falla con código 1 y `workspace.edit_unsupported`, indica el archivo para editarlo a mano, y el archivo no cambia

## MODIFIED Requirements

### Requirement: Listar los workspaces
`yoby workspace list` SHALL mostrar todos los workspaces del catálogo, ordenados por identificador, con su proyecto, las labels de su proyecto, su target, su perfil de identidad, su última apertura en este host y su estado: `running`, `stopped`, `not_created` si no tiene contenedor, `foreign` si el que hay es de otra raíz, o `unknown`. Con `--json` SHALL incluir además su ícono. MUST NOT modificar nada, salvo la copia del binario en un target remoto, ni esperar la exclusión de un workspace.

#### Scenario: Estados distintos
- **WHEN** `api-fix` está en marcha, `web` está detenido, `docs` nunca se abrió, y el usuario ejecuta `yoby workspace list --json`
- **THEN** la salida trae los tres con estado `running`, `stopped` y `not_created`

#### Scenario: Labels heredadas
- **WHEN** el proyecto `pagos` tiene la label `acme`, `infra` no tiene ninguna, y el usuario ejecuta `yoby workspace list --json`
- **THEN** los workspaces de `pagos` traen `acme` y los de `infra`, una lista vacía

#### Scenario: Ícono de cada workspace
- **WHEN** el proyecto `pr-32` tiene el ícono `dogs:pr-32`, `pr-32-srv` no declara uno y `otro` declara `rings:remoto`, y el usuario ejecuta `yoby workspace list --json`
- **THEN** `pr-32-srv` trae `icon` `dogs:pr-32-srv` y `otro`, `rings:remoto`

#### Scenario: Catálogo sin workspaces
- **WHEN** el catálogo no tiene workspaces y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0 e informa que no hay ninguno
