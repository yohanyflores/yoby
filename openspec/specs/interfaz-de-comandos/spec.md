# interfaz-de-comandos Specification

## Purpose

Define el contrato común de todos los comandos de yoby: cómo presentan su resultado a personas y a programas (scripts, agentes y la TUI), cómo informan errores y qué códigos de salida usan.

## Requirements

### Requirement: Salida legible por defecto
Cada comando SHALL mostrar su resultado en texto legible para personas en la salida estándar cuando no se indica `--json`.

#### Scenario: Comando sin --json
- **WHEN** el usuario ejecuta `yoby version`
- **THEN** la salida estándar muestra la versión en texto legible
- **AND** el código de salida es 0

### Requirement: Salida estructurada con --json
Con la opción `--json`, cada comando SHALL escribir en la salida estándar exactamente un documento JSON válido con su resultado, y nada más.

#### Scenario: Comando con --json
- **WHEN** el usuario ejecuta `yoby version --json`
- **THEN** la salida estándar contiene un único objeto JSON con el campo `version`
- **AND** no contiene texto adicional fuera de ese objeto

### Requirement: Errores estructurados
Cuando un comando falla con `--json`, SHALL escribir en la salida estándar un objeto JSON con un campo `error` que contenga `code` (identificador estable) y `message` (descripción para personas). Sin `--json`, el mensaje de error SHALL ir a la salida de error estándar.

#### Scenario: Error con --json
- **WHEN** un comando falla y se ejecutó con `--json`
- **THEN** la salida estándar contiene un objeto JSON con `error.code` y `error.message`

#### Scenario: Error sin --json
- **WHEN** un comando falla y se ejecutó sin `--json`
- **THEN** el mensaje de error aparece en la salida de error estándar
- **AND** la salida estándar no contiene el mensaje de error

### Requirement: Códigos de salida
Los comandos SHALL terminar con código 0 si tienen éxito, 2 si el uso es inválido (comando u opción inexistente, argumentos faltantes), 3 si el catálogo no es válido y 1 ante cualquier otro error.

#### Scenario: Uso inválido
- **WHEN** el usuario ejecuta `yoby` con un comando inexistente
- **THEN** el código de salida es 2

#### Scenario: Catálogo inválido
- **WHEN** `yoby catalog validate` encuentra errores en el catálogo
- **THEN** el código de salida es 3

### Requirement: Comandos interactivos
Los comandos que conectan la terminal del usuario con una sesión (`yoby attach` y `yoby open --here`) SHALL exigir que la entrada y la salida estándar sean una terminal. Sin terminal, MUST fallar con código 1 y el código de error `terminal.required` antes de modificar nada. Con `--json`, MUST fallar con código 2, como uso inválido, sin hacer nada.

#### Scenario: Sin terminal
- **WHEN** el usuario ejecuta `yoby attach api-fix` con la entrada estándar redirigida desde `/dev/null`
- **THEN** el comando falla con código 1 y `error.code` vale `terminal.required`

#### Scenario: Conexión interactiva con --json
- **WHEN** el usuario ejecuta `yoby open api-fix --here --json`
- **THEN** el comando falla con código 2 y no se crea ninguna carpeta ni contenedor

### Requirement: yoby sin argumentos
`yoby` sin argumentos ni opciones SHALL abrir el manager si la entrada y la salida estándar son una terminal. Si no lo son, SHALL mostrar la ayuda y terminar con código 0. `yoby --help` SHALL mostrar la ayuda siempre.

#### Scenario: En una terminal
- **WHEN** el usuario ejecuta `yoby` en una terminal
- **THEN** se abre el manager

#### Scenario: Sin terminal
- **WHEN** un script ejecuta `yoby` con la salida redirigida a un archivo
- **THEN** el archivo tiene la ayuda, sin secuencias de control, y el código es 0
