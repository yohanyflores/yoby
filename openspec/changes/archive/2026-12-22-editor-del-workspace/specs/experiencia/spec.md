## ADDED Requirements

### Requirement: Editor por defecto
La imagen SHALL fijar un editor por defecto que funcione también en los programas que corren sin mise activado, como zellij. Ese editor SHALL abrir los archivos con `$VISUAL` o `$EDITOR` de las capas de mise del workspace, leídos en cada uso, y si no declaran ninguno, con `nvim`. Una ruta relativa SHALL resolverse desde la carpeta donde se invocó. `scrollback_editor` de la configuración de zellij del perfil, si existe, MUST prevalecer en zellij.

#### Scenario: Historial de un panel con el editor del workspace
- **WHEN** la configuración de mise del workspace define `EDITOR=micro`, la de zellij no fija `scrollback_editor`, y el usuario edita el historial del panel desde el modo scroll
- **THEN** el historial se abre con `micro` en el lugar del panel, y al salir vuelve el panel original

#### Scenario: Historial de un panel sin editor configurado
- **WHEN** las capas de mise del workspace no definen `VISUAL` ni `EDITOR`, y el usuario edita el historial del panel desde el modo scroll
- **THEN** el historial se abre con `nvim`

#### Scenario: Cambio de editor con la sesión abierta
- **WHEN** la sesión de zellij ya existe, la configuración de mise del workspace pasa a definir `EDITOR=micro`, y el usuario edita el historial del panel
- **THEN** el historial se abre con `micro`, sin recrear la sesión

#### Scenario: Capa que declara el editor por defecto
- **WHEN** la configuración de mise del workspace define `EDITOR=yoby-editor`, no define `VISUAL`, y el usuario edita el historial del panel
- **THEN** el historial se abre con `nvim`

#### Scenario: Editor de git
- **WHEN** ni las capas de mise ni la configuración de git definen un editor, y se ejecuta `git var GIT_EDITOR` dentro del workspace
- **THEN** la salida es el editor por defecto de la imagen, y no `vi`
