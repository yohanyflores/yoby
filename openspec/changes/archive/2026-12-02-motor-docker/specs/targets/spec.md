## ADDED Requirements

### Requirement: Dependencias del target
Para crear y operar los contenedores de un target, yoby SHALL necesitar en él solo Docker con su plugin de compose, y git. MUST NOT descargar ni instalar en el target ningún runtime ni herramienta propia para levantar contenedores.

#### Scenario: Primera apertura en la máquina
- **WHEN** la máquina actual tiene Docker con el plugin de compose y git, no tiene Node, y el usuario ejecuta por primera vez `yoby open api-fix`
- **THEN** el contenedor de `api-fix` queda en marcha y yoby no descargó nada
- **AND** no existe `<raíz>/user/runtime/`

## REMOVED Requirements

### Requirement: Runtime fijado del target
**Reason**: El motor ya no usa el CLI de devcontainer, así que el target no necesita Node ni el CLI (ADR-0013).
**Migration**: Ninguna. Un `<raíz>/user/runtime/` instalado por una versión anterior queda sin uso, y el usuario lo puede borrar a mano.

### Requirement: Instalación del runtime al primer uso
**Reason**: No hay runtime que instalar (ADR-0013).
**Migration**: Ninguna. `yoby open` ya no informa la instalación del runtime.

### Requirement: Runtime instalado sin cambios
**Reason**: No hay runtime que conservar (ADR-0013).
**Migration**: Ninguna.

### Requirement: Descargas verificadas
**Reason**: Yoby ya no descarga nada para levantar contenedores (ADR-0013). Los códigos `runtime.checksum_mismatch` y `runtime.download_failed` desaparecen.
**Migration**: Ninguna.

### Requirement: Sin runtimes a medio instalar
**Reason**: No hay runtime que instalar (ADR-0013).
**Migration**: Ninguna.

### Requirement: Arquitectura no soportada
**Reason**: La arquitectura del target ya no limita el motor, porque yoby no instala binarios en el target para levantar contenedores (ADR-0013). El código `runtime.unsupported_arch` desaparece.
**Migration**: Ninguna. La arquitectura vuelve a importar en H4, para `user/bin/`.
