# terminal Specification

## Purpose

Elige la terminal del host personal (kitty o ghostty) y abre en ella ventanas con la identidad del workspace, conectadas a su sesión.

## Requirements

### Requirement: Terminal declarada
Si `local.toml` declara `terminal`, `yoby open` SHALL abrir la ventana con esa terminal. Si la terminal declarada no está instalada, MUST fallar con código 1 y el código de error `terminal.not_found` antes de modificar nada, indicando la terminal.

#### Scenario: Terminal declarada e instalada
- **WHEN** `local.toml` declara `terminal = "ghostty"`, kitty y ghostty están instaladas, y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre con ghostty

#### Scenario: Terminal declarada sin instalar
- **WHEN** `local.toml` declara `terminal = "kitty"`, kitty no está en el `PATH` y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `terminal.not_found` y no se crea ninguna carpeta ni contenedor

### Requirement: Terminal sin declarar
Si `local.toml` no declara `terminal`, `yoby open` SHALL usar kitty o ghostty si solo una de las dos está instalada. Si están las dos o ninguna, MUST fallar con código 1 y el código de error `terminal.not_configured` antes de modificar nada, y sugerir declarar `terminal` en `local.toml`.

#### Scenario: Una sola terminal instalada
- **WHEN** `local.toml` no declara `terminal`, solo kitty está instalada y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre con kitty

#### Scenario: Las dos terminales instaladas
- **WHEN** `local.toml` no declara `terminal`, kitty y ghostty están instaladas y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando falla con código 1, `error.code` vale `terminal.not_configured` y el mensaje sugiere declarar `terminal = "kitty"` o `terminal = "ghostty"`

### Requirement: Identidad de la ventana
La ventana que abre `yoby open <ws>` SHALL tener el título `yoby · <ws>`, la clase (o *app ID*) `dev.yoby.ws-<ws>` y la variable de entorno `YOBY_WORKSPACE=<ws>`, igual en kitty y en ghostty. SHALL ejecutar `yoby attach <ws>` con el mismo binario de yoby que la abrió.

#### Scenario: Ventana de un workspace
- **WHEN** el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana tiene el título `yoby · api-fix`, la clase `dev.yoby.ws-api-fix` y `YOBY_WORKSPACE=api-fix`
- **AND** ejecuta `yoby attach api-fix` con la ruta absoluta del binario que ejecutó `yoby open`

### Requirement: Ventana independiente
La ventana SHALL abrirse como un proceso propio de la terminal, sin pasar por una instancia de la terminal que ya esté abierta. `yoby open` SHALL terminar sin esperar a que se cierre la ventana. Cerrar la ventana MUST NOT detener el contenedor ni la sesión de zellij.

#### Scenario: Cerrar la ventana
- **WHEN** el usuario cierra la ventana de `api-fix`
- **THEN** el contenedor de `api-fix` sigue en marcha y un nuevo `yoby attach api-fix` vuelve a la misma sesión
