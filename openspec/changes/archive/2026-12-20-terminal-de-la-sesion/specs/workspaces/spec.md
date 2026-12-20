## ADDED Requirements

### Requirement: Entorno de la terminal en la sesión

Al conectarse a la sesión de zellij del workspace con `yoby open` (con o sin `--here`) o `yoby attach`, en local o en remoto, el sistema SHALL pasar a la conexión el `TERM` y el `COLORTERM` de la terminal, leídos en la máquina que ejecuta yoby. Un `TERM` no utilizable MUST reemplazarse por `xterm-256color`, y `COLORTERM` MUST pasarse solo si indica color real. Las sesiones de las lanes quedan fuera.

#### Scenario: Terminal con color real
- **WHEN** el usuario ejecuta `yoby attach api-fix` desde una terminal con `TERM=xterm-kitty` y `COLORTERM=truecolor`
- **THEN** la sesión de zellij se conecta con `TERM=xterm-kitty` y `COLORTERM=truecolor`, y un panel nuevo de una sesión creada en esa conexión los tiene

#### Scenario: TERM ausente o inválido
- **WHEN** `TERM` está vacío, vale `dumb` o tiene un carácter fuera de `[A-Za-z0-9._+-]`, como un espacio
- **THEN** la sesión se conecta con `TERM=xterm-256color`

#### Scenario: COLORTERM que no indica color real
- **WHEN** `COLORTERM` está vacío o vale `yes` (solo `truecolor` y `24bit` indican color real)
- **THEN** la conexión no define `COLORTERM`

#### Scenario: Target remoto
- **WHEN** `api-fix` está en el target remoto `remoto` y el usuario ejecuta `yoby attach api-fix` desde una terminal con `TERM=xterm-ghostty` y `COLORTERM=truecolor`
- **THEN** el yoby del target conecta la sesión con esos dos valores, leídos en el host
