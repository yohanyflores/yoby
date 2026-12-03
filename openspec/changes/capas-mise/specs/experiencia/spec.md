## ADDED Requirements

### Requirement: Herramientas declaradas por la experiencia
La imagen de experiencia SHALL declarar qué herramientas fija, de forma que yoby lo lea sin arrancar un contenedor. La lista MUST incluir `git`, `zellij` y `mise`.

#### Scenario: Lista de herramientas
- **WHEN** yoby lee la imagen de experiencia construida con `experience/build.sh`
- **THEN** la lista de herramientas de la experiencia incluye `git`, `zellij` y `mise`

## MODIFIED Requirements

### Requirement: Herramientas mínimas
La imagen de experiencia SHALL incluir `bash`, `git`, el cliente de OpenSSH, zellij y mise, en versiones fijadas por la experiencia. La shell del usuario del contenedor, y la que abre zellij, SHALL ser bash, y SHALL tener mise activado.

#### Scenario: Herramientas disponibles
- **WHEN** el workspace está en marcha y el usuario ejecuta `git --version`, `ssh -V`, `zellij --version` y `mise --version` dentro del contenedor
- **THEN** los cuatro comandos terminan con código 0

#### Scenario: Shell del usuario
- **WHEN** el usuario abre un panel nuevo en la sesión del workspace
- **THEN** el panel corre bash, y las herramientas de las capas de mise están en su `PATH`
