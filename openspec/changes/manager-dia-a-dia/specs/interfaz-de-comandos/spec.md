# Spec Delta

## ADDED Requirements

### Requirement: yoby sin argumentos
`yoby` sin argumentos ni opciones SHALL abrir el manager si la entrada y la salida estándar son una terminal. Si no lo son, SHALL mostrar la ayuda y terminar con código 0. `yoby --help` SHALL mostrar la ayuda siempre.

#### Scenario: En una terminal
- **WHEN** el usuario ejecuta `yoby` en una terminal
- **THEN** se abre el manager

#### Scenario: Sin terminal
- **WHEN** un script ejecuta `yoby` con la salida redirigida a un archivo
- **THEN** el archivo tiene la ayuda, sin secuencias de control, y el código es 0
