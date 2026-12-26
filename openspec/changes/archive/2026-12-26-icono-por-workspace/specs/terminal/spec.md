## MODIFIED Requirements

### Requirement: Ícono de la ventana
Cuando `yoby open <ws>` abre una ventana o va a ella, SHALL dejar en este host, antes de abrirla o de enfocarla, una entrada de escritorio oculta para la clase de la ventana, con el ícono del workspace. La barra del escritorio SHALL poder mostrar con ella el ícono en la ventana. La entrada MUST NOT aparecer en el lanzador de aplicaciones. Si no se puede escribir, `yoby open` SHALL terminar igual, con un aviso. `yoby workspace delete` SHALL quitarla.

#### Scenario: Ícono del proyecto
- **WHEN** el proyecto de `api-fix` tiene el ícono `shapes:api`, `api-fix` no declara uno y el usuario ejecuta `yoby open api-fix`
- **THEN** en este host hay una entrada de escritorio oculta para `dev.yoby.ws-api-fix` con el ícono `shapes:api-fix`

#### Scenario: Dos workspaces del mismo proyecto
- **WHEN** el usuario abre `pr-32` y `pr-32-srv`, del mismo proyecto y sin ícono propio
- **THEN** la entrada de `pr-32` tiene el ícono `dogs:pr-32` y la de `pr-32-srv`, `dogs:pr-32-srv`, si el proyecto tiene `dogs:pr-32`

#### Scenario: No se puede escribir
- **WHEN** la carpeta de aplicaciones del usuario no se puede escribir y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre, el comando termina con código 0 y el resultado trae un aviso

#### Scenario: Cambia el ícono del proyecto
- **WHEN** `api-fix` no declara un ícono, el usuario cambia el estilo del ícono de su proyecto y vuelve a ejecutar `yoby open api-fix`
- **THEN** la entrada de escritorio tiene el ícono con el estilo nuevo y la semilla `api-fix`

#### Scenario: Cambia el ícono del workspace
- **WHEN** el usuario cambia el ícono de `api-fix` con `yoby workspace edit` y vuelve a ejecutar `yoby open api-fix`
- **THEN** la entrada de escritorio tiene el ícono nuevo, en un archivo con otra ruta que el anterior, y el anterior ya no está, para que una barra que guarda la imagen según su ruta muestre el nuevo

#### Scenario: Borrar el workspace
- **WHEN** el usuario borra `api-fix` con `yoby workspace delete api-fix`
- **THEN** en este host no queda la entrada de escritorio de `api-fix` ni su ícono
