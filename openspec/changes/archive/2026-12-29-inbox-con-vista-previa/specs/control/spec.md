# Spec Delta

## MODIFIED Requirements

### Requirement: Inbox y ajustes en el control
El control SHALL mostrar la cantidad de archivos de `inbox/` y el último que llegó. Su sección `inbox` SHALL ofrecer lo mismo que la pestaña de la ficha, con las mismas teclas: la lista, la vista previa, abrir, copiar las rutas y subir; las acciones con `m` o `espacio`, y `c` para limpiar. Los ajustes del workspace SHALL estar en una vista aparte que se abre con una tecla y ofrece lo mismo que la pestaña de ajustes de la ficha.

#### Scenario: Limpiar el inbox
- **WHEN** `inbox/` de `api-fix` tiene archivos viejos y el usuario pulsa la tecla de limpiar en el control
- **THEN** los archivos viejos se borran y el control muestra la cantidad nueva

#### Scenario: Subir una captura
- **WHEN** el portapapeles del host tiene una imagen PNG y el usuario pulsa `p` en la sección `inbox` del control
- **THEN** la imagen queda en `inbox/` de `api-fix` y elegida, con su vista previa al lado, y no se escribe nada en la sesión

#### Scenario: Copiar la ruta interna
- **WHEN** el usuario elige `captura.png` en la sección `inbox` del control y pulsa `y`
- **THEN** el portapapeles del host tiene `/workspace/inbox/captura.png`
