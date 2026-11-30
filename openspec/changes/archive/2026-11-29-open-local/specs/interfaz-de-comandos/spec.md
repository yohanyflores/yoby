# Spec Delta

## ADDED Requirements

### Requirement: Comandos interactivos
Los comandos que conectan la terminal del usuario con una sesión (`yoby attach` y `yoby open --here`) SHALL exigir que la entrada y la salida estándar sean una terminal. Sin terminal, MUST fallar con código 1 y el código de error `terminal.required` antes de modificar nada. Con `--json`, MUST fallar con código 2, como uso inválido, sin hacer nada.

#### Scenario: Sin terminal
- **WHEN** el usuario ejecuta `yoby attach api-fix` con la entrada estándar redirigida desde `/dev/null`
- **THEN** el comando falla con código 1 y `error.code` vale `terminal.required`

#### Scenario: Conexión interactiva con --json
- **WHEN** el usuario ejecuta `yoby open api-fix --here --json`
- **THEN** el comando falla con código 2 y no se crea ninguna carpeta ni contenedor
