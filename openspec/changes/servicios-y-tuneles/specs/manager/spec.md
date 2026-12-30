# Spec Delta

## ADDED Requirements

### Requirement: Producción en la lista
La fila de un workspace en marcha con un túnel de producción abierto SHALL llevar una señal roja, y su vista previa SHALL nombrar el túnel. Consultarlo MUST NOT entrar al contenedor. Un workspace apagado MUST NOT llevar la señal.

#### Scenario: Ver la señal
- **WHEN** `pedidos`, de producción, está abierto en `api-fix`, y el usuario abre el manager
- **THEN** la fila de `api-fix` lleva la señal roja, y su vista previa nombra `pedidos`

### Requirement: Editar servicios y túneles desde administrar
El menú de acciones de un proyecto SHALL ofrecer editar sus servicios y sus túneles, como `yoby project edit-services` y `edit-tunnels`, cediendo la terminal al editor. Un error SHALL mostrarse al volver, sin cambiar el catálogo.

#### Scenario: Fragmento que no se admite
- **WHEN** el usuario edita los servicios de `api` desde el manager y agrega `build: .` a `postgres`
- **THEN** al volver ve que `build` no se admite en `postgres`, y `services.yaml` no cambia

## MODIFIED Requirements

### Requirement: Lo que muestra la revisión del borrado
La revisión SHALL mostrar lo que se borraría: el estado del contenedor, los repositorios, las lanes, las entradas ignoradas por Git, las carpetas con contenido, los servicios cuyos datos se perderían, si quedan restos de un borrado cortado, y el trabajo que se perdería, con la rama y la cantidad de commits sin subir.

#### Scenario: Ver qué se borra
- **WHEN** el usuario elige borrar `api-fix`, en marcha, con dos archivos en el inbox y un `.env` ignorado por Git
- **THEN** la ventana dice que revisa, y después que el contenedor está en marcha, sus repositorios, una entrada ignorada, `inbox/ (2)`, y que no hay trabajo en riesgo

#### Scenario: Base que se pierde
- **WHEN** `postgres` de `api-fix` tiene datos y el usuario elige borrar `api-fix`
- **THEN** la ventana nombra `postgres` entre los datos que se borrarían, antes de confirmar
