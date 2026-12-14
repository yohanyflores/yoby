## ADDED Requirements

### Requirement: Docker y la imagen para operar las lanes
`lane list`, `diff`, `apply` y `close` y `attach --lane` MUST disponer de Docker y de la imagen del workspace en Docker, aunque el contenedor esté apagado, y MUST NOT descargarla. `lane open` SHALL usar la imagen que elige para el workspace. Sin Docker, MUST fallar con código 1 y `docker.unavailable`. Sin la imagen, con código 1 y `experience.image_missing`, indicando cómo recuperarla. Ninguno de esos fallos MUST modificar un repo.

#### Scenario: Docker detenido al consultar
- **WHEN** Docker no responde y el usuario ejecuta `lane diff <ws> fix-login`
- **THEN** el comando falla con código 1 y `docker.unavailable`, y ningún repo cambia

#### Scenario: Imagen del workspace borrada
- **WHEN** la experiencia del workspace es una construcción local que ya no está en Docker y el usuario ejecuta `lane list <ws>`
- **THEN** el comando falla con código 1 y `experience.image_missing`, y el mensaje sugiere `yoby experience upgrade <ws>`

#### Scenario: Imagen publicada que falta en Docker
- **WHEN** la experiencia del workspace tiene digest, ya no está en Docker y el usuario ejecuta `lane list <ws>`
- **THEN** el comando falla con código 1 y `experience.image_missing`, sugiere `yoby open <ws>` y no descarga ninguna imagen

#### Scenario: Workspace nunca abierto
- **WHEN** el workspace no tiene experiencia registrada ni contenedor y el usuario ejecuta `lane list <ws>`
- **THEN** el comando falla con código 1 y `experience.image_missing`, sugiere `yoby open <ws>` y no descarga ninguna imagen

### Requirement: Fallo del contenedor de Git
Si el contenedor de Git falla a mitad de un comando de lanes, el comando MUST fallar con código 1 y `lane.git_container_failed`, y MUST NOT informarlo como un estado de los repos. En `lane apply`, si ya integró algún repo, SHALL seguir las reglas de la integración parcial e indicar que la causa fue el contenedor de Git. Si avanzó un repo y no pudo verificarlo, SHALL indicarlo sin verificar.

#### Scenario: Contenedor de Git caído a mitad de la consulta
- **WHEN** el contenedor de Git termina mientras `lane list <ws>` consulta el segundo repo
- **THEN** el comando falla con código 1 y `lane.git_container_failed`, y no informa ningún repo como no disponible ni ninguna lane como `desconocida`

#### Scenario: Contenedor de Git caído después de integrar un repo
- **WHEN** `lane apply` integró `api` y el contenedor de Git termina antes de integrar `shared`
- **THEN** el resultado indica `api` integrado y `shared` pendiente, con el código de la integración parcial y la causa en el contenedor de Git

#### Scenario: Contenedor de Git caído al verificar la integración
- **WHEN** `lane apply` avanzó la rama de `api`, su primer repo, y el contenedor de Git termina antes de verificarla
- **THEN** el comando falla con código 1 y `lane.git_container_failed`, indica `api` sin verificar y sugiere revisarlo con `lane diff`

### Requirement: Identidad de la integración con Git aislado
La identidad de autor y de committer de los commits de integración SHALL resolverse como lo haría Git en el target para ese repo: primero la configuración del repo y después la configuración global del usuario en el target. De esa configuración global SHALL aplicarse solo la identidad: nombre y correo de `user`, `author` y `committer`. Sin identidad en ninguna de las dos, MUST fallar con `lane.identity_missing` y no deducirla del sistema.

#### Scenario: Identidad solo global
- **WHEN** `api` no define `user.name` ni `user.email` y la configuración global del usuario en el target sí
- **THEN** el commit de integración de `api` lleva la identidad global del usuario

#### Scenario: Identidad propia del repo
- **WHEN** `api` define `user.email` en su configuración y la configuración global define otro
- **THEN** el commit de integración de `api` lleva el `user.email` del repo

#### Scenario: Committer global distinto del usuario
- **WHEN** `api` no define identidad y la configuración global define `user.email` y otro `committer.email`
- **THEN** el commit de integración de `api` lleva como autor el `user.email` y como committer el `committer.email` globales

## MODIFIED Requirements

### Requirement: Comprobaciones antes de arrancar para una lane
`lane open` MUST validar la entrada, la terminal, compatibilidad de la imagen que ejecuta su Git y la del workspace, propiedad y montaje del contenedor existente y viabilidad de los worktrees antes de arrancar el workspace. Si faltan clones, SHALL prepararlos mediante el flujo normal para poder validar sus referencias. Una preparación o un arranque fallidos MUST impedir que se creen o modifiquen worktrees de la lane.

#### Scenario: Conflicto de rama con workspace detenido
- **WHEN** los repos ya existen, el workspace está detenido y uno de los repos tiene una rama reservada para la lane que el usuario intenta crear
- **THEN** `lane open` indica el conflicto y deja el contenedor detenido

#### Scenario: Repositorio agregado al proyecto
- **WHEN** falta un repo auxiliar nuevo en `repositories/`, aunque el contenedor ya esté listo, y se abre una nueva lane
- **THEN** yoby prepara el clon antes del preflight de Git y la lane tiene el worktree de ese repo

#### Scenario: Contenedor en arranque
- **WHEN** el contenedor propio está arrancando al ejecutar `lane open`
- **THEN** se espera a que esté listo antes de crear los worktrees y abrir la sesión
- **AND** si el contenedor no llega a estar listo, no se crean worktrees ni se conecta ningún cliente

### Requirement: Listar las lanes
`yoby lane list <ws>` SHALL consultar los worktrees registrados en Git bajo las rutas de lanes, incluidos los creados manualmente. SHALL mostrar nombre, worktrees observados, rama o HEAD separado por repo y estado completo o incompleto respecto al proyecto. El comando SHALL funcionar con el contenedor del workspace apagado, MUST NOT arrancarlo y MUST NOT modificar el workspace.

#### Scenario: Lane manual e incompleta
- **WHEN** un proyecto declara `api` y `shared` y solo existe registrado `lanes/fix-login/api`, creado a mano, con el workspace apagado
- **THEN** `lane list --json` incluye `fix-login`, su worktree existente y `shared` como faltante
- **AND** el comando no inicia el contenedor del workspace

#### Scenario: Lane cerrada con ramas conservadas
- **WHEN** Git conserva ramas de `fix-login`, pero ningún worktree registrado bajo esa lane
- **THEN** `lane list` omite `fix-login`

#### Scenario: Registro sin checkout en disco
- **WHEN** Git conserva la entrada de un worktree de una lane cuya carpeta ya no existe
- **THEN** `lane list` enumera la lane como incompleta e indica el checkout ausente sin podar el registro de Git

### Requirement: Consulta sin efectos
`lane diff` MUST NOT modificar checkouts, índices, ramas, referencias ni la configuración de Git, ni crear commits de integración. Puede escribir objetos sin referencia. SHALL funcionar con la lane abierta o cerrada mientras existan sus ramas y con el contenedor del workspace apagado, sin arrancarlo. Si ningún repo tiene la rama `lane/<nombre>`, MUST fallar con `lane.not_found`.

#### Scenario: Lane cerrada con el contenedor apagado
- **GIVEN** `fix-login` se cerró conservando sus ramas y el workspace está apagado
- **WHEN** el usuario ejecuta `lane diff <ws> fix-login`
- **THEN** recibe el resumen sin que se inicie el contenedor del workspace y sin cambios en ningún repo

#### Scenario: Consulta con conflicto y destino sucio
- **WHEN** `repositories/api` tiene cambios sin commit y el usuario consulta una lane con conflictos en `api`
- **THEN** el resumen se obtiene y las refs, el índice, el checkout y la configuración de `api` quedan iguales

### Requirement: Precedencia de errores de la integración
Si hay varios problemas, el código de `lane apply` SHALL ser el del primero en este orden: uso del CLI, Docker, imagen o contenedor de Git no disponibles o incompatibles, lane inexistente o incompleta, repo no disponible, base, trabajo en curso en la lane y luego en el destino, destino, cambios no soportados, historia ambigua, identidad, conflicto y, con `--strict`, destino adelantado. Dentro de un mismo nivel, SHALL decidir el primer repo en el orden del proyecto.

#### Scenario: Varios problemas a la vez
- **WHEN** `api` tiene un conflicto y `shared` tiene trabajo sin commit en su destino
- **THEN** el código es `lane.target_dirty` y el resultado lista también el conflicto de `api`

#### Scenario: Mismo problema en dos repos
- **WHEN** `api` y `shared`, en ese orden en el proyecto, tienen conflictos
- **THEN** el código es `lane.conflict` y el mensaje empieza por `api`

#### Scenario: Modo estricto con conflicto
- **WHEN** `api` tiene un conflicto y su destino avanzó, y el usuario usa `--strict`
- **THEN** el código es `lane.conflict`

#### Scenario: Docker detenido con una lane inexistente
- **WHEN** Docker no responde y el usuario integra una lane que no existe
- **THEN** el código es `docker.unavailable`

### Requirement: Integración sin el contenedor y bajo el candado del workspace
`lane apply` SHALL funcionar con el contenedor del workspace apagado, sin arrancarlo. SHALL ejecutarse bajo el mismo candado que las demás mutaciones de lanes del workspace. MUST NOT detener ni modificar la sesión de zellij de la lane.

#### Scenario: Integración con el workspace apagado
- **WHEN** el workspace está apagado y el usuario integra una lane cerrada
- **THEN** la integración se completa sin iniciar el contenedor del workspace

#### Scenario: Integración con la lane abierta
- **WHEN** la sesión de `fix-login` está activa y sus worktrees están limpios
- **THEN** la integración se completa y la sesión sigue activa

### Requirement: Estado de integración en la lista
`lane list` SHALL conservar su descubrimiento por worktrees y su campo de estado, y agregar por repo y por lane la integración según los commits: `sin_cambios` (la punta es la base de origen), `integrada` (la punta es el commit de una marca válida o está en el destino), `pendiente` o `desconocida` (falta la base o el repo). La lane toma el estado de sus repos que va primero en el orden `desconocida`, `pendiente`, `integrada`, `sin_cambios`. MUST NOT predecir conflictos ni arrancar el workspace.

#### Scenario: Lane integrada y abierta
- **WHEN** `fix-login` está abierta y completa, su commit actual ya se integró en `api` y no cambia `shared`
- **THEN** `lane list --json` muestra `fix-login` con su estado completo y su integración `integrada`

#### Scenario: Lane con un commit nuevo
- **WHEN** la lane recibe un commit después de integrarse
- **THEN** `lane list` muestra su integración como `pendiente`
