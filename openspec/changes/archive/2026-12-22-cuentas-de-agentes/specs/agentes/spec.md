# Spec Delta

## ADDED Requirements

### Requirement: Guardar la cuenta de un agente
`yoby agent account save <agente> <cuenta> --workspace <ws>` SHALL guardar con ese nombre la sesión que el agente tiene abierta en el perfil y el target del workspace. Si esa cuenta ya estaba guardada, SHALL actualizarla y, si el nombre es otro, renombrarla. MUST NOT modificar la sesión del agente ni reemplazar otra cuenta, aunque esté dañada.

#### Scenario: Primera cuenta
- **WHEN** el usuario inició sesión en `claude` dentro de `api-fix` y ejecuta `yoby agent account save claude personal --workspace api-fix`
- **THEN** el comando termina con código 0, `yoby agent account list --workspace api-fix` muestra `personal` como activa y `claude` sigue con la misma sesión

#### Scenario: Sin sesión
- **WHEN** `codex` no tiene sesión en el perfil de `api-fix` y el usuario ejecuta `yoby agent account save codex personal --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_no_session`, y no guarda nada

#### Scenario: Nombre de otra cuenta
- **WHEN** `personal` guarda una cuenta, el agente tiene abierta otra y el usuario ejecuta `yoby agent account save claude personal --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_exists`, y lo guardado en `personal` no cambia

#### Scenario: Nombre de una cuenta dañada
- **WHEN** lo guardado de `trabajo` es ilegible y el usuario ejecuta `yoby agent account save claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, el mensaje dice qué archivo es, y ese archivo no cambia

#### Scenario: Corregir un nombre
- **WHEN** la cuenta en uso está guardada como `personl` y el usuario ejecuta `yoby agent account save claude personal --workspace api-fix`
- **THEN** la cuenta queda guardada solo como `personal` y `claude` sigue con la misma sesión

#### Scenario: Mismo correo en dos organizaciones
- **WHEN** `personal` está guardada y el usuario inicia sesión en `claude` con el mismo correo en otra organización y ejecuta `yoby agent account save claude trabajo --workspace api-fix`
- **THEN** quedan guardadas las dos cuentas

### Requirement: Cambiar de cuenta
`yoby agent account use <agente> <cuenta> --workspace <ws>` SHALL dejar activa esa cuenta en el perfil y el target del workspace, sin cerrar la sesión de la anterior en el proveedor. MUST conservar las conversaciones y la configuración del agente, y los datos que no son de la cuenta aunque estén en el mismo archivo.

#### Scenario: Seguir la conversación con otra cuenta
- **WHEN** `personal` y `trabajo` están guardadas, `personal` está activa, `codex` está cerrado, el usuario ejecuta `yoby agent account use codex trabajo --workspace api-fix` y después retoma por su ID, con `codex resume <ID>`, una conversación empezada con `personal`
- **THEN** la conversación sigue donde estaba y usa la cuenta `trabajo`

#### Scenario: Volver sin iniciar sesión
- **WHEN** después el usuario ejecuta `yoby agent account use codex personal --workspace api-fix`
- **THEN** `codex` usa `personal` sin pedir un inicio de sesión

#### Scenario: Otros secretos del agente
- **WHEN** el archivo donde `claude` guarda su credencial tiene además datos que no son de la cuenta, y el usuario cambia de cuenta
- **THEN** esos datos quedan iguales

#### Scenario: Cuenta ya activa
- **WHEN** `trabajo` está activa y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando termina con código 0, informa `unchanged`, el agente sigue con la misma sesión y lo guardado de `trabajo` queda al día

#### Scenario: Cuenta inexistente
- **WHEN** no hay ninguna cuenta `otra` y el usuario ejecuta `yoby agent account use claude otra --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_not_found`, y la sesión no cambia

#### Scenario: Agente sin sesión
- **WHEN** `personal` está guardada, `claude` no tiene sesión y el usuario ejecuta `yoby agent account use claude personal --workspace api-fix`
- **THEN** `claude` usa `personal` sin pedir un inicio de sesión

#### Scenario: Cuenta guardada dañada
- **WHEN** lo guardado de `trabajo` está incompleto o es ilegible y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, y ni la sesión ni las otras cuentas cambian

### Requirement: No perder la cuenta en uso
Antes de cambiar, `use` SHALL actualizar lo guardado de la cuenta en uso con su sesión actual, porque el agente la renueva. La cuenta en uso MUST reconocerse por la identidad que trae la credencial, no por el último nombre usado. Si no está guardada, o su credencial está incompleta, MUST fallar sin cambiar nada.

#### Scenario: Sesión renovada
- **WHEN** `claude` renovó la credencial de `personal` después de guardarla, y el usuario cambia a `trabajo` y vuelve a `personal`
- **THEN** la credencial activa es la renovada

#### Scenario: Sesión iniciada a mano
- **WHEN** `personal` estaba activa, el usuario inició sesión dentro del agente con una cuenta sin guardar y ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsaved`, sugiere `save`, y ni la sesión ni lo guardado en `personal` cambian

#### Scenario: Credencial incompleta
- **WHEN** la credencial en uso conserva la identidad de `personal` pero le falta un token, y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, y lo guardado en `personal` no cambia

#### Scenario: Cambio cortado
- **WHEN** el cambio de `personal` a `trabajo` se corta en cualquier punto y el usuario repite el comando
- **THEN** `trabajo` queda activa y `personal` sigue guardada

### Requirement: Agregar otra cuenta
`yoby agent account use <agente> <cuenta> --new --workspace <ws>` SHALL actualizar lo guardado de la cuenta en uso, dejar al agente sin sesión, esperar a que el usuario inicie otra dentro de él y guardarla con ese nombre. Interrumpir la espera MUST NOT perder ninguna sesión. Sin terminal o con `--json`, SHALL terminar sin esperar e indicar que falta `save`.

#### Scenario: Cuenta nueva
- **WHEN** `personal` está activa, el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix` e inicia sesión en `claude` con otra cuenta
- **THEN** el comando termina con código 0, las dos cuentas quedan guardadas con `trabajo` activa, y `use` pasa de una a otra sin pedir un inicio de sesión

#### Scenario: Espera interrumpida
- **WHEN** el usuario interrumpe la espera antes de iniciar sesión y ejecuta `yoby agent account use claude personal --workspace api-fix`
- **THEN** `claude` vuelve a usar `personal` sin pedir un inicio de sesión, y no existe ninguna cuenta `trabajo`

#### Scenario: Sesión iniciada después de interrumpir
- **WHEN** el usuario interrumpe la espera, inicia sesión en `claude` y ejecuta `yoby agent account save claude trabajo --workspace api-fix`
- **THEN** la cuenta queda guardada como `trabajo`

#### Scenario: Sin terminal
- **WHEN** `personal` está activa y el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix --json`
- **THEN** el comando termina con código 0 sin esperar, informa `signed_out` e indica que falta iniciar sesión y ejecutar `save`

#### Scenario: Misma cuenta otra vez
- **WHEN** durante la espera el usuario inicia sesión con la cuenta ya guardada como `personal`
- **THEN** el comando falla con código 1 y `agent.account_exists`, el mensaje nombra `personal`, y `claude` conserva la sesión

#### Scenario: Nombre en uso
- **WHEN** `trabajo` ya existe y el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_exists`, y la sesión no cambia

#### Scenario: Cuenta en uso sin guardar
- **WHEN** la sesión de `claude` no está guardada y el usuario ejecuta `yoby agent account use claude trabajo --new --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsaved`, y la sesión no cambia

### Requirement: Listar cuentas
`yoby agent account list --workspace <ws>` SHALL mostrar, por agente, las cuentas guardadas, cuál está activa, cuáles están dañadas y si la sesión abierta no está guardada, sin modificar nada.

#### Scenario: Listado
- **WHEN** `personal` está activa, `trabajo` está guardada y el usuario ejecuta `yoby agent account list --workspace api-fix --json`
- **THEN** el resultado incluye las dos cuentas de `claude` y solo `personal` figura como activa

#### Scenario: Sesión sin guardar
- **WHEN** el usuario inició sesión en `claude` con una cuenta que no guardó y ejecuta `yoby agent account list --workspace api-fix`
- **THEN** la salida dice que la sesión de `claude` no está guardada, y ninguna cuenta figura como activa

### Requirement: Privacidad de las cuentas guardadas
Las cuentas guardadas MUST quedar en el target, con acceso solo para el usuario y en una ruta que ningún contenedor de yoby monta. Ninguna salida, error ni resultado de yoby MUST contener una credencial, y las de un target remoto MUST NOT llegar al host.

#### Scenario: Cuenta inactiva
- **WHEN** `trabajo` está guardada y no está activa, también si un cambio de cuenta se cortó antes de activarla
- **THEN** ningún archivo visible dentro del contenedor de `api-fix` contiene su credencial

#### Scenario: Error con una credencial ilegible
- **WHEN** el archivo de la credencial de `claude` está dañado y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_invalid`, sin mostrar el contenido ni cambiar nada

#### Scenario: Datos escritos por el contenedor
- **WHEN** el archivo de la credencial tiene un token en un campo de identidad y el usuario ejecuta cualquier comando de cuentas sobre un target remoto
- **THEN** el token no aparece en la salida, en `--json`, en los errores ni en los mensajes que recibe el host

### Requirement: Alcance del cambio de cuenta
El cambio SHALL valer para todos los workspaces del mismo perfil en ese target, y MUST NOT afectar a otros perfiles ni targets. `use` SHALL avisar si un agente abierto toma la cuenta nueva solo o hay que salir y retomar la conversación.

#### Scenario: Claude abierto
- **WHEN** `claude` está abierto con `personal` y el usuario ejecuta `yoby agent account use claude trabajo --workspace api-fix`
- **THEN** el siguiente mensaje de esa sesión usa `trabajo` o pide confirmación para hacerlo, sin reiniciar `claude`

#### Scenario: Aviso con Codex
- **WHEN** el usuario ejecuta `yoby agent account use codex trabajo --workspace api-fix`
- **THEN** la salida dice que un `codex` abierto sigue con la cuenta anterior y sugiere retomar la conversación por su ID, con `codex resume <ID>`

#### Scenario: Otro perfil
- **WHEN** `api-fix` usa el perfil `cliente`, `web-fix` usa `personal` en el mismo target y el usuario cambia la cuenta de `claude` con `--workspace api-fix`
- **THEN** la sesión de `claude` en `web-fix` no cambia

#### Scenario: Mismo perfil
- **WHEN** `api-fix` y `otra-api` usan el perfil `cliente` en el mismo target y el usuario cambia la cuenta de `codex` con `--workspace api-fix`
- **THEN** `codex` usa la cuenta nueva también en `otra-api`

### Requirement: Agentes con cuentas
Las cuentas SHALL funcionar con `claude` y `codex`, cuando la sesión es de una cuenta del proveedor. Con otro agente u otro tipo de sesión, los comandos MUST fallar con código 1 y `agent.account_unsupported` sin modificar nada.

#### Scenario: Agente sin cuentas
- **WHEN** el usuario ejecuta `yoby agent account save opencode personal --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsupported`, y el mensaje nombra `claude` y `codex`

#### Scenario: Clave de API
- **WHEN** `codex` usa una clave de API y el usuario ejecuta `yoby agent account save codex api --workspace api-fix`
- **THEN** el comando falla con código 1 y `agent.account_unsupported`, y no guarda nada
