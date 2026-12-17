# lanes Specification

## Purpose

Permite trabajar en paralelo sobre los repositorios de un mismo workspace, con checkouts independientes y una sesión de terminal por frente de trabajo.

## Requirements

### Requirement: Crear una lane
`yoby lane open <ws> <nombre>` SHALL crear en el target local un worktree por repositorio declarado, bajo `workspaces/<ws>/lanes/<nombre>/<repo>`, en la rama local `lane/<nombre>` de cada repositorio. Por defecto, cada rama parte del commit actual de su propio checkout en `repositories/`. El nombre SHALL usar kebab-case.

#### Scenario: Repos principal y auxiliar
- **WHEN** el usuario abre `fix-login` en un workspace con `api` en `develop` y `shared` en `main`, y `api` tiene cambios sin commit
- **THEN** `lanes/fix-login/api` y `lanes/fix-login/shared` están en su respectiva `lane/fix-login`, desde los commits de `develop` y `main`
- **AND** los cambios sin commit de `repositories/api` y los checkouts principales siguen intactos

#### Scenario: Proyecto sin repositorios
- **WHEN** el usuario intenta abrir una lane de un workspace cuyo proyecto carece de repositorios
- **THEN** falla con `lane.no_repositories` antes de arrancar el workspace o crear una lane

#### Scenario: Nombre inválido
- **WHEN** se pasa como nombre de lane una ruta como `../fix-login`
- **THEN** falla con código 2 y `cli.usage` antes de arrancar el workspace o tocar Git

#### Scenario: Repositorio auxiliar sin commits
- **WHEN** uno de los checkouts auxiliares tiene `HEAD` sin ningún commit
- **THEN** `lane open` falla con `lane.base_not_found`, identifica el repo y no arranca el workspace ni crea ramas o worktrees

### Requirement: Elegir la base del repositorio principal
En una creación, `--from <revisión>` SHALL seleccionar el commit inicial del repo principal a partir de una revisión resoluble en ese clon. Una referencia como `origin/release/1.2` representa el último estado obtenido de ese remoto. La operación MUST NOT hacer fetch ni push ni configurar seguimiento remoto. Una revisión que no resuelve a un commit válido MUST impedir crear la lane.

#### Scenario: Rama de origen distinta de la rama actual
- **WHEN** el checkout principal de `api` está en `main` y el usuario abre `fix-login --from origin/release/1.2`
- **THEN** `lanes/fix-login/api` queda en `lane/fix-login` en el commit indicado por `origin/release/1.2`
- **AND** el checkout principal sigue en `main` y los auxiliares parten de sus propios checkouts

#### Scenario: Referencia remota aún sin descargar
- **WHEN** el clon principal existe y carece de la referencia pasada a `--from`
- **THEN** el error `lane.base_not_found` indica la revisión sin arrancar el workspace ni crear la lane

### Requirement: Retomar una lane
Al abrir una lane completa con las ramas esperadas, `lane open` SHALL reutilizar sus worktrees, incluso con `--resume`. Al retomar una lane cerrada, `--resume` MUST exigir todas las ramas esperadas y que estén disponibles para checkout. `--from` solo se admite al crear ramas nuevas. Una rama existente MUST NOT sobrescribirse.

#### Scenario: Reabrir una lane cerrada
- **GIVEN** el usuario cerró `fix-login` con un commit propio
- **WHEN** ejecuta `lane open <ws> fix-login --resume`
- **THEN** recupera el worktree en el commit conservado, aunque haya avanzado el checkout principal

#### Scenario: Nombre con ramas conservadas
- **WHEN** se pide crear una lane cuyo nombre ya está ocupado por ramas conservadas
- **THEN** falla con `lane.branch_exists` e indica `--resume` cuando todas son reutilizables
- **AND** las ramas existentes siguen intactas

#### Scenario: Rama que ocupa el prefijo lane
- **WHEN** un repositorio tiene una rama local llamada `lane` que impide crear `lane/fix-login`
- **THEN** falla con `lane.branch_exists`, identifica la rama en conflicto y conserva los repositorios intactos

#### Scenario: Reapertura con flags incompatibles
- **WHEN** el usuario indica tanto `--resume` como `--from`
- **THEN** falla con código 2 y `cli.usage` antes de arrancar el workspace o tocar Git

#### Scenario: Base nueva para una lane ya abierta
- **WHEN** se abre con `--from` una lane que ya tiene todos sus worktrees
- **THEN** falla con `lane.already_open` y conserva las ramas y sus checkouts

#### Scenario: Reapertura con ramas faltantes
- **WHEN** se solicita `--resume` y falta alguna o todas las ramas esperadas
- **THEN** falla con `lane.incomplete`, identifica las ramas faltantes y no crea ningún worktree

#### Scenario: Reapertura con rama en uso fuera de la lane
- **WHEN** una rama conservada está en uso en otro worktree y se solicita `--resume`
- **THEN** falla con `lane.branch_in_use`, indica el worktree que usa esa rama y no crea ningún checkout

#### Scenario: Worktree incompleto o ajeno
- **WHEN** el nombre corresponde a worktrees parciales, con ramas distintas de las esperadas o registrados con ruta ausente
- **THEN** `lane open` falla con `lane.incomplete`, identifica los repos y conserva sus metadatos

#### Scenario: Ruta ocupada por contenido ajeno
- **WHEN** la carpeta de la lane contiene datos sin registrar como worktrees de esa lane
- **THEN** `lane open` falla con `lane.path_conflict` e indica la ruta antes de sobrescribir o adoptar contenido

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

### Requirement: Entrar a la sesión de la lane
`lane open` SHALL usar el arranque normal del workspace si está apagado. Con el contenedor listo, SHALL conectar a la sesión de zellij de esa lane o crearla en el repo principal de la lane con el layout normal de zellij. Usará la terminal del host elegida para el workspace, o la actual con `--here`. `--here` exige una terminal interactiva y es incompatible con `--json`.

#### Scenario: Abrir con el workspace apagado
- **WHEN** el usuario abre `fix-login` y el workspace está apagado
- **THEN** el workspace arranca y la terminal se conecta a la sesión de `fix-login`, con directorio inicial `/workspace/lanes/fix-login/api` si `api` es el repo principal

#### Scenario: Retomar una sesión viva
- **WHEN** el usuario se desconecta de zellij, deja corriendo un proceso y vuelve a ejecutar `lane open`
- **THEN** vuelve a la misma sesión con el proceso en marcha y el layout que dejó

#### Scenario: Terminal actual con JSON
- **WHEN** el usuario abre una lane con `--here --json`
- **THEN** el comando falla con código 2 antes de arrancar el workspace o crear la lane

#### Scenario: Terminal actual sin TTY
- **WHEN** el usuario ejecuta `lane open --here` sin una terminal interactiva en la entrada o la salida estándar
- **THEN** falla con código 1 y `terminal.required` antes de arrancar el workspace o crear la lane

### Requirement: Iniciar una sesión limpia al crear o reabrir una lane
Al crear o reabrir una lane cerrada, `lane open` MUST descartar todo registro resucitable de la sesión anterior de esa lane antes de crear worktrees. Si falla la limpieza o hay una sesión viva sin worktrees que la identifiquen, MUST devolver código 1 y `lane.session_failed` antes de crear worktrees, cambiar ramas o detener la sesión viva.

#### Scenario: Reapertura después de cerrar con el contenedor apagado
- **WHEN** el usuario cierra una lane con el contenedor apagado y después la reabre con `--resume`
- **THEN** la sesión se inicia con el layout normal de zellij y conserva los commits de la lane, sin resucitar los paneles ni los procesos de la sesión anterior

#### Scenario: Apertura nueva con el nombre de una lane cerrada
- **GIVEN** se cerró la lane con el contenedor apagado, queda un registro resucitable y las ramas conservadas ya no existen
- **WHEN** el usuario abre otra lane con el mismo nombre sin `--resume`
- **THEN** se crean los nuevos worktrees y una sesión con el layout normal, sin resucitar la sesión anterior

#### Scenario: Sesión viva sin worktrees
- **WHEN** `lane open` va a crear o reabrir worktrees y hay una sesión viva reservada para ese nombre sin worktrees que la identifiquen
- **THEN** falla con `lane.session_failed` y conserva la sesión y las ramas

#### Scenario: Falla la limpieza de la sesión anterior
- **WHEN** el registro resucitable de una lane nueva o reabierta no se puede eliminar
- **THEN** `lane open` falla con `lane.session_failed` antes de crear worktrees, cambiar ramas o iniciar una sesión

### Requirement: Conexión a una lane existente
`yoby attach <ws> --lane <nombre>` SHALL comprobar la terminal interactiva, el contenedor propio listo y compatible, su montaje y que los worktrees estén completos en las ramas esperadas. MUST NOT arrancar el contenedor ni crear worktrees. Con `--json` MUST fallar con código 2 y `cli.usage`.

#### Scenario: La lane se cerró antes de conectar la ventana
- **WHEN** `attach --lane` se ejecuta tras el cierre completo de la lane
- **THEN** falla con código 1 y `lane.not_found` y deja intacto el workspace

#### Scenario: Worktree alterado antes de conectar
- **WHEN** una lane está incompleta o uno de los worktrees ya no apunta a su rama esperada
- **THEN** `attach --lane` falla con código 1 y `lane.incomplete` sin abrir una sesión en otro checkout

### Requirement: Conectar únicamente a la sesión viva de la lane
La conexión interactiva, tanto en `attach --lane` como en la etapa final de `lane open --here`, SHALL usar solo la sesión viva de la lane. MUST NOT crear, resucitar ni elegir otra sesión, incluso si la sesión desaparece después de validar. Si no la encuentra viva, MUST fallar con código 1 y `lane.session_failed` y sugerir `yoby lane open <ws> <nombre>`. El nombre de sesión de cada lane SHALL ser estable y distinto del de cualquier otra lane y del de la principal.

#### Scenario: Conexión tardía después de la validación
- **WHEN** la sesión desaparece después de validar `attach --lane` o la conexión final de `lane open --here`, aunque quede un registro resucitable u otra sesión con nombre parecido
- **THEN** la conexión falla con `lane.session_failed`, sugiere `yoby lane open <ws> <nombre>` y no crea ni recupera ninguna sesión

#### Scenario: Worktrees completos con la sesión apagada
- **WHEN** los worktrees de la lane siguen completos, el contenedor está listo y el usuario ejecuta `attach --lane` sin una sesión viva de esa lane
- **THEN** falla con `lane.session_failed`, sugiere `yoby lane open <ws> <nombre>` y conserva los worktrees

#### Scenario: Identidades de sesión distintas
- **WHEN** el workspace se llama `lane-fix`, se abre `fix` y la sesión principal está activa
- **THEN** la sesión de `fix` se abre por separado y la principal conserva su cliente y sus procesos

### Requirement: Identidad de la ventana gráfica de una lane
La ventana gráfica de `lane open` SHALL tener el título `yoby · <ws> · <lane>`, la clase `dev.yoby.ws-<ws>` y las variables `YOBY_WORKSPACE` y `YOBY_LANE`. SHALL ejecutar `yoby attach <ws> --lane <nombre>` con el mismo binario de yoby que la abrió. Cerrar la ventana deja activa la sesión.

#### Scenario: Ventana del host
- **WHEN** se abre `fix-login` en `api-fix` con kitty o ghostty
- **THEN** la ventana lleva el título `yoby · api-fix · fix-login`, clase `dev.yoby.ws-api-fix` y la identidad del workspace y la lane en su entorno
- **AND** el proceso ejecuta `yoby attach api-fix --lane fix-login` con el mismo binario de yoby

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

### Requirement: Cerrar una lane sin perder trabajo
`yoby lane close <ws> <nombre>` SHALL comprobar todos los worktrees antes de detener la sesión. MUST rechazar cambios sin commit, archivos nuevos o ignorados, operaciones de Git en curso y worktrees protegidos o en otra rama. La comprobación MUST detectar esos estados aunque la configuración de Git oculte archivos o cambios de submódulos. Al cerrar, SHALL quitar los worktrees y conservar las ramas y sus commits.

#### Scenario: Trabajo pendiente en un auxiliar
- **WHEN** `api` está limpio y `shared` tiene cambios sin commit o un archivo ignorado en la lane
- **THEN** `lane close` falla, identifica `shared` y conserva los dos worktrees y la sesión

#### Scenario: Cerrar una lane con commits
- **WHEN** todos los worktrees están limpios y `lane/fix-login` contiene commits que pueden estar pendientes de integrar
- **THEN** se cierra la sesión si está activa, se retiran los worktrees y se conservan sus ramas en los mismos commits
- **AND** la lane principal y el ambiente del workspace siguen disponibles

#### Scenario: HEAD separado
- **WHEN** un worktree de la lane está en HEAD separado
- **THEN** `lane close` indica qué repo requiere revisión y conserva su checkout y la sesión

#### Scenario: Configuración que oculta archivos nuevos
- **WHEN** el checkout contiene un archivo ignorado o sin rastrear y Git tiene `status.showUntrackedFiles=no`
- **THEN** `lane close` bloquea el retiro con `lane.dirty`, conserva el archivo y deja la sesión activa

#### Scenario: Operación de Git en un árbol limpio
- **WHEN** un worktree está en medio de un bisect, merge, rebase, cherry-pick o revert, aunque no haya cambios de archivos
- **THEN** `lane close` identifica el repo y conserva su estado para que el usuario pueda continuar

### Requirement: Límites del retiro de worktrees
`lane close` MUST rechazar entradas ajenas en la carpeta de la lane con `lane.path_conflict` y registros de worktrees sin checkout con `lane.incomplete`. MUST NOT podar registros automáticamente. SHALL retirar la carpeta de la lane solo si queda vacía. Una lane sin registros ni rutas en conflicto MUST devolver código 1 y `lane.not_found`.

#### Scenario: Datos ajenos en la carpeta de la lane
- **WHEN** la lane contiene un worktree válido y una nota en la carpeta padre
- **THEN** el comando devuelve `lane.path_conflict`, indica la nota y conserva tanto la nota como el worktree

#### Scenario: Worktree registrado pero ausente
- **WHEN** Git indica que el worktree está registrado pero la ruta no existe
- **THEN** el comando devuelve `lane.incomplete`, conserva el registro y pide que se revise la ruta

### Requirement: Detener solo la sesión de la lane
`lane close` MUST comprobar el estado del contenedor y su pertenencia antes de retirar worktrees. Con el contenedor apagado, SHALL cerrar los worktrees sin arrancarlo. Si no puede comprobar el contenedor o detener la sesión correcta, MUST fallar y conservar los worktrees. Después de detener la sesión, MUST volver a comprobar el estado de los worktrees antes de retirarlos.

#### Scenario: Docker indisponible o contenedor ajeno
- **WHEN** Docker no responde o el contenedor pertenece a otra raíz de yoby
- **THEN** `lane close` falla con `docker.unavailable` o `workspace.foreign_container`, respectivamente, y conserva los worktrees y las ramas

#### Scenario: Falla la detención de zellij
- **WHEN** los worktrees están limpios pero yoby no puede detener la sesión activa de la lane
- **THEN** `lane close` falla con `lane.session_failed` antes de retirar ningún worktree

#### Scenario: Un proceso deja cambios durante el cierre
- **WHEN** el chequeo posterior a detener la sesión detecta cambios en un repo
- **THEN** `lane close` informa que la sesión quedó detenida, identifica el repo y conserva los worktrees restantes

### Requirement: Fallos y recuperación de una lane
Si falla la creación de algún worktree, `lane open` SHALL revertir únicamente los worktrees y ramas nuevos de esa ejecución que sigan intactos. Si falla la limpieza, SHALL informar lo que quedó. Un fallo de conexión después de completar los worktrees SHALL conservarlos. Si el cierre se interrumpe, un nuevo cierre SHALL poder retirar los worktrees restantes que sigan siendo seguros.

#### Scenario: Fallo en el segundo worktree
- **WHEN** se crea `api` y falla la creación de `shared`
- **THEN** yoby retira el worktree y la rama de `api` que acaba de crear, o informa sus rutas y ramas si no puede revertirlos sin pérdida

#### Scenario: Falla el segundo worktree durante una reapertura
- **WHEN** `--resume` ya creó el checkout de `api` sobre su rama conservada y falla al preparar el de `shared`
- **THEN** yoby retira solo el checkout nuevo de `api` si sigue intacto y conserva ambas ramas en sus commits originales

#### Scenario: Cierre parcial
- **WHEN** un cierre retira `api` y se interrumpe antes de retirar `shared`
- **THEN** `lane list` informa una lane incompleta mientras quede registrado `shared`
- **AND** otro `lane close` puede terminar de cerrar el worktree restante tras comprobarlo

### Requirement: Resultados de los comandos de lanes
Con `--json`, los comandos de lanes SHALL usar la interfaz de comandos. `lane open` gráfico y `lane close` SHALL identificar workspace, target, lane y worktrees. La apertura gráfica SHALL indicar la sesión y los avisos de arranque. El cierre SHALL informar las ramas conservadas y, si falla parcialmente, los worktrees pendientes. `lane list` SHALL incluir el workspace y la lista de lanes.

#### Scenario: Apertura gráfica con JSON
- **WHEN** `yoby lane open <ws> fix-login --json` abre una terminal gráfica
- **THEN** la salida contiene un solo documento JSON con el workspace, el target, la lane, su sesión y los repositorios

#### Scenario: Avisos al arrancar el workspace para abrir una lane
- **WHEN** `lane open` arranca el workspace y el arranque produce avisos
- **THEN** la apertura gráfica los incluye en su resultado y `--here` los escribe en stderr antes de conectar la sesión

#### Scenario: Cierre parcial con JSON
- **WHEN** `yoby lane close <ws> fix-login --json` retira un worktree y falla al retirar el siguiente
- **THEN** el error incluye qué worktrees se retiraron, cuáles quedan pendientes y las ramas conservadas

#### Scenario: Cierre completo con JSON
- **WHEN** `yoby lane close <ws> fix-login --json` retira todos los worktrees
- **THEN** el resultado identifica los worktrees retirados y las ramas conservadas por repo

#### Scenario: Consulta con JSON y sin lanes activas
- **WHEN** se ejecuta `lane list --json` con el contenedor apagado y sin worktrees registrados para lanes
- **THEN** el resultado incluye el workspace y una lista vacía de lanes

### Requirement: Registrar la base de una lane
Al crear la rama `lane/<nombre>` de un repositorio, `lane open` SHALL registrar en la configuración de Git de ese repo, asociada a la rama, el commit desde el que parte. Al retomar con `--resume` SHALL conservar el registro existente y MUST NOT reemplazarlo. Si la creación se revierte, el registro MUST revertirse con la rama.

#### Scenario: Lane creada desde otra revisión
- **WHEN** el usuario abre `hotfix --from origin/release/1.2` y `origin/release/1.2` apunta a `R2`
- **THEN** la configuración de `api` registra `R2` como base de `lane/hotfix`
- **AND** cada repo auxiliar registra el commit de su propio checkout principal

#### Scenario: Reapertura con base registrada
- **GIVEN** `fix-login` se creó desde `B`, se cerró y la copia principal avanzó a `C`
- **WHEN** el usuario ejecuta `lane open <ws> fix-login --resume`
- **THEN** la base registrada sigue siendo `B`

#### Scenario: Reversión por fallo del segundo repo
- **WHEN** se crea la rama de `api` con su registro y falla la creación del worktree de `shared`
- **THEN** la rama de `api` y su registro de base se eliminan

### Requirement: Base de origen de una lane
Cada repo con rama de lane SHALL tener una base de origen: en orden, la indicada con `--base`, la base registrada o el registro de creación de la rama que conserve Git. Una base de origen que no sea ancestro de la lane MUST rechazarse con `lane.base_invalid`.

#### Scenario: Base registrada que no es ancestro
- **WHEN** la base registrada de `api` no es ancestro de `lane/fix-login`, porque la rama se reescribió
- **THEN** `lane diff` marca `api` con `lane.base_invalid` y `lane apply` falla sin integrar ningún repo

#### Scenario: Lane de L1 con reflog
- **WHEN** `lane/fix-login` de `api` se creó antes de este cambio y su reflog conserva la creación desde `B`
- **THEN** la base de origen de `api` es `B`

### Requirement: Cambios de una lane que se integran
Lo que se integra de un repo SHALL ser lo que la lane cambió respecto de lo que ya recibió de su base de origen, de su destino y de sus integraciones anteriores, incluidas las resoluciones de sus merges, combinado en tres vías con el destino. Si el destino no contiene la base de origen, la lane MUST ser lineal desde esa base o desde el commit de su última marca válida; si tiene merges en ese tramo, MUST fallar con `lane.unsupported` y sugerir rehacerla sobre el destino.

#### Scenario: Lane creada desde una rama de release
- **GIVEN** `lane/hotfix` partió de `R2` en `release/1.2`, contiene `H1` y la copia principal está en `develop`
- **WHEN** el usuario consulta o integra `hotfix`
- **THEN** solo se toman los cambios de `H1`, sin `R1` ni `R2`

#### Scenario: Hotfix integrado que recibe otro commit
- **GIVEN** `release` y `develop` cambiaron la misma línea, `hotfix` partió de `release` y `H1` ya se integró en `develop`
- **WHEN** la lane recibe `H2` y el usuario la integra
- **THEN** solo se integran los cambios de `H2`, sin conflicto, y la línea queda como en `develop`

#### Scenario: Lane desde otra rama con merges
- **GIVEN** `hotfix` partió de `release`, que el destino no contiene, y después incorporó `release` con un merge
- **WHEN** el usuario consulta o integra `hotfix`
- **THEN** `api` aparece `bloqueada` con `lane.unsupported` y la sugerencia de rehacer la lane sobre el destino

#### Scenario: Release incorporada al destino
- **GIVEN** `hotfix` partió de `R2` y después `develop` incorporó `release`
- **WHEN** el usuario consulta `hotfix`
- **THEN** la lane se integra como una lane creada desde su destino, aunque tenga merges

#### Scenario: Lane puesta al día con su destino
- **GIVEN** `lane/fix-login` partió de `B` en `develop` y después incorporó `develop` en `C` con un merge
- **WHEN** el usuario consulta `fix-login`
- **THEN** los cambios de `develop` no se cuentan como cambios de la lane

#### Scenario: Conflicto resuelto al incorporar el destino
- **GIVEN** `L1` de `fix-login` y `develop` cambiaron la misma línea, y la lane incorporó `develop` resolviendo el conflicto
- **WHEN** el usuario integra `fix-login`
- **THEN** se integra sin conflicto y la línea queda como la resolvió la lane

#### Scenario: Conflicto después de una integración anterior
- **GIVEN** `L1` ya se integró, `develop` y `L2` cambiaron después la misma línea, y la lane incorporó `develop` resolviendo el conflicto y recibió `L3`
- **WHEN** el usuario integra `fix-login`
- **THEN** se integran la resolución y `L3`, sin conflicto

#### Scenario: Cambio revertido dentro de la lane
- **GIVEN** la lane cambió una línea y después la devolvió a su valor original, y `develop` hizo ese mismo cambio por su cuenta
- **WHEN** el usuario integra la lane
- **THEN** la línea queda como en `develop`

#### Scenario: Merges cruzados con dos bases
- **GIVEN** la lane y `develop` se incorporaron mutuamente en paralelo, de modo que tienen dos ancestros comunes, y después `develop` borró `a`
- **WHEN** el usuario integra la lane
- **THEN** `a` sigue borrado en el resultado

#### Scenario: Varias integraciones que no se pueden ordenar
- **GIVEN** se integraron por separado los commits `A2`, `X` e `Y` de la lane, ninguno ancestro de otro, y la lane no incorporó esas integraciones
- **WHEN** la lane recibe otro commit y el usuario la integra
- **THEN** solo se integra ese commit

#### Scenario: Lane que incorporó otra rama
- **GIVEN** `lane/fix-login` incorporó con un merge la rama `feature-x`, que el destino no contiene
- **WHEN** el usuario consulta `fix-login`
- **THEN** los cambios de `feature-x` se cuentan como cambios de la lane

#### Scenario: Copia principal en otra rama
- **GIVEN** `lane/fix-login` partió de `B` en `develop`, es lineal y la copia principal se cambió a `feature-x`, que no contiene `B`
- **WHEN** el usuario consulta `fix-login`
- **THEN** solo se cuentan los cambios de los commits de la lane posteriores a `B`

#### Scenario: Integración incremental
- **GIVEN** el commit `L2` de `fix-login` ya está integrado y la lane recibe `L3`
- **WHEN** el usuario integra `fix-login`
- **THEN** solo se integran los cambios de `L3`

### Requirement: Historia ambigua
La historia SHALL ser ambigua si hay integraciones que la lane no incorporó y alguna base de `merge-base --all <destino> <lane>` no es ancestro de la base de origen ni de todas las integraciones pendientes más recientes, o si hay más de una base y alguna marca válida cuyo commit integrado es ancestro de la lane. Entonces `lane diff` SHALL mostrar el repo `bloqueada` con `lane.ambiguous` y `lane apply` MUST fallar con ese código sin integrar ningún repo. yoby MUST bloquear en lugar de adivinar.

#### Scenario: Una integración incorporada y otra no
- **GIVEN** `L1` pone `f=1` y se integró como `S1`, `L2` vuelve a `f=0` y se integró como `S2`, y después `develop` volvió a poner `f=1`
- **WHEN** la lane incorporó `S1` después de `L2`, así que `S1` no es ancestro de `L2`, no incorporó `S2`, recibió `L3` y el usuario la integra
- **THEN** `api` queda `bloqueada` con `lane.ambiguous`, no se integra ningún repo y `f` sigue en `1`

#### Scenario: Integración incorporada a través de una rama lateral
- **GIVEN** la misma historia, pero la lane incorporó `S1` a través de una rama `X` creada desde `S1` e integrada por separado
- **WHEN** el usuario integra la lane
- **THEN** `api` queda `bloqueada` con `lane.ambiguous` y `f` sigue en `1`

#### Scenario: Integración recibida antes del commit siguiente
- **GIVEN** la lane incorporó `S1` antes de crear `L2`, y solo la integración de `L2` está pendiente
- **WHEN** la lane recibe `L3` y el usuario la integra
- **THEN** no hay ambigüedad y solo se integra `L3`

#### Scenario: Rama nacida en la lane unida al destino
- **GIVEN** `L1` pone `f=1` y se integró como `S1`, `L2` vuelve a `f=0` y se integró como `S2`, y la lane incorporó `S2` y recibió `L3`, que solo agrega `g`
- **AND** `develop` volvió a poner `f=1` y unió una rama nacida en `L1` que solo agrega `x`
- **WHEN** el usuario integra la lane
- **THEN** `api` queda `bloqueada` con `lane.ambiguous` y `f` sigue en `1`

#### Scenario: Rama compartida nacida antes de una integración
- **GIVEN** `L1` se integró, la lane incorporó `develop` y después unió una rama `Y`, creada antes de esa integración, que `develop` también unió
- **WHEN** el usuario integra la lane
- **THEN** `api` queda `bloqueada` con `lane.ambiguous`, aunque el resultado habría sido correcto, y sugiere incorporar el `develop` actual

#### Scenario: Sugerencia ante una historia ambigua
- **WHEN** un repo queda `bloqueada` con `lane.ambiguous`
- **THEN** la sugerencia es incorporar el destino actual en la lane y revisar el resultado de ese merge aunque no tenga conflictos

#### Scenario: Revisión del merge que quita la ambigüedad
- **GIVEN** la lane del escenario de la rama nacida en `L1` incorpora `develop`, y ese merge, sin conflictos, deja `f=0`
- **WHEN** el usuario vuelve a poner `f=1` en la lane y la integra
- **THEN** no hay ambigüedad y `develop` queda con `f=1`, `g` y `x`

#### Scenario: Salida de la ambigüedad
- **WHEN** la lane de cualquiera de los escenarios anteriores de este requisito incorpora el `develop` actual
- **THEN** la integración se calcula sin ambigüedad

### Requirement: Base desconocida e indicada por el usuario
Si un repo con rama de lane no tiene base de origen, `lane diff` SHALL marcarlo con base desconocida, y `lane apply` MUST fallar con `lane.base_unknown`. En `lane diff` y `lane apply`, `--base <repo>=<revisión>` SHALL fijar la base de origen de ese repo para esa ejecución, sin registrarla, y puede repetirse una vez por repo.

#### Scenario: Rama creada a mano sin registro
- **WHEN** `lane/manual` de `api` se creó con Git, sin registro de creación, y el usuario ejecuta `lane apply <ws> manual`
- **THEN** falla con `lane.base_unknown`, identifica `api` y sugiere `--base api=<revisión>`

#### Scenario: Base indicada por el usuario
- **WHEN** el usuario repite el comando con `--base api=B`
- **THEN** yoby usa `B` como base de origen de `api` sin modificar la configuración del repo

#### Scenario: Lane rehecha sobre el destino
- **GIVEN** `hotfix` se rehízo sobre `develop` en `D5`, así que su base registrada ya no es ancestro, y sus marcas anteriores tienen la base vieja
- **WHEN** el usuario ejecuta `lane diff <ws> hotfix --base api=D5`
- **THEN** la consulta usa `D5`, no cuenta las marcas anteriores y muestra solo los commits posteriores a `D5`

#### Scenario: Punta reescrita con base inválida
- **WHEN** `lane/fix-login` de `api` se reescribió a un commit de `develop` y su base registrada ya no es ancestro
- **THEN** `lane diff` muestra `api` `bloqueada` con `lane.base_invalid`, no `integrada`

#### Scenario: Argumento mal formado
- **WHEN** `--base` no tiene la forma `<repo>=<revisión>`, nombra un repo que no es del proyecto o repite un repo
- **THEN** el comando falla con código 2 y `cli.usage` antes de tocar ningún repo

#### Scenario: Revisión inexistente
- **WHEN** `--base api=no-existe` no resuelve a un commit en el clon de `api`
- **THEN** falla con código 1 y `lane.base_not_found` sin integrar ningún repo

### Requirement: Marca de integración
Cada commit integrado SHALL llevar, en un párrafo final propio, el trailer `Yoby-Lane: <nombre> <commit de la lane> <base de origen>`. Una marca SHALL ser válida solo si su nombre y su base de origen coinciden con los de la lane actual y su commit es ancestro de la lane. Lo integrado por todas las marcas válidas del destino SHALL contar como ya integrado en el cálculo, sin importar su orden ni si la lane incorporó su commit integrado.

#### Scenario: Lane recreada con el mismo nombre
- **GIVEN** `fix-login` se integró, el usuario borró sus ramas con Git y se volvió a crear desde otra base
- **WHEN** el usuario consulta la nueva `fix-login`
- **THEN** las marcas de la lane anterior no cuentan y la lane aparece `pendiente` si tiene cambios

#### Scenario: Marcas de ramas incomparables
- **GIVEN** el destino tiene marcas válidas de `A1`, de su descendiente `A2` y de `X`, que no es ancestro ni descendiente de `A2`
- **WHEN** el usuario consulta la lane
- **THEN** los cambios ya integrados por `A2` y por `X` no se cuentan como pendientes

#### Scenario: Destino sin historia común con la base
- **WHEN** el destino no tiene ancestro común con la base de origen
- **THEN** las marcas se buscan en toda la historia del destino

#### Scenario: Trailer reservado en el mensaje
- **WHEN** el usuario pasa en `-m` una línea que empieza con `Yoby-Lane:`
- **THEN** el comando falla con código 2 y `cli.usage` antes de tocar ningún repo

#### Scenario: Asunto de la lane con la línea reservada
- **WHEN** un commit de la lane tiene un asunto que empieza con `Yoby-Lane:` y el usuario integra sin `-m`
- **THEN** ninguna línea del mensaje integrado empieza con `Yoby-Lane:`, salvo la marca de esta integración

### Requirement: Consultar la integración de una lane
`yoby lane diff <ws> <nombre>` SHALL informar por repo: destino, base de origen y su procedencia, si el destino contiene esa base, commits que trae (incluidos sus merges), archivos que cambiaría (ruta anterior y nueva en los renombres), conflictos predichos con su tipo, sus rutas y cómo resolverlos, y un estado: `sin_rama`, `sin_cambios`, `pendiente`, `integrada`, `conflicto` o `bloqueada` con su código.

#### Scenario: Lane con un repo cambiado
- **WHEN** `fix-login` tiene dos commits en `api` y ninguno en `shared`
- **THEN** `api` aparece `pendiente` con sus dos commits y sus archivos, y `shared` aparece `sin_cambios`

#### Scenario: Conflicto de contenido
- **WHEN** `develop` y `lane/fix-login` cambian las mismas líneas de `api/login.go`
- **THEN** `api` aparece en `conflicto`, con `login.go` como conflicto de contenido

#### Scenario: Renombre contra borrado
- **WHEN** la lane renombra `auth.go` a `login.go` y el destino borró `auth.go`, aunque el repo tenga `merge.renames=false`
- **THEN** `api` aparece en `conflicto`, con un conflicto de renombre y borrado que indica ambas rutas

#### Scenario: Lane que solo trae la resolución de un merge
- **WHEN** después de su última integración la lane solo tiene un merge del destino cuya resolución cambia `f`
- **THEN** `api` aparece `pendiente`, el merge figura entre los commits que trae y `L1`, ya integrado, no figura

#### Scenario: Punta ya integrada
- **WHEN** la punta de `lane/fix-login` en `api` es el commit de una marca válida
- **THEN** `api` aparece `integrada`, aunque el resultado sea igual al destino

#### Scenario: Salida en JSON
- **WHEN** el usuario ejecuta `lane diff <ws> fix-login --json`
- **THEN** el documento incluye por repo el destino, la base y su procedencia, si el destino la contiene, los commits, los archivos, los conflictos, el estado, su código y si el destino está contenido en la lane

### Requirement: Consulta sin efectos
`lane diff` MUST NOT modificar checkouts, índices, ramas, referencias ni la configuración de Git, ni crear commits de integración. Puede escribir objetos sin referencia. SHALL funcionar con la lane abierta o cerrada mientras existan sus ramas y con el contenedor del workspace apagado, sin arrancarlo. Si ningún repo tiene la rama `lane/<nombre>`, MUST fallar con `lane.not_found`.

#### Scenario: Lane cerrada con el contenedor apagado
- **GIVEN** `fix-login` se cerró conservando sus ramas y el workspace está apagado
- **WHEN** el usuario ejecuta `lane diff <ws> fix-login`
- **THEN** recibe el resumen sin que se inicie el contenedor del workspace y sin cambios en ningún repo

#### Scenario: Consulta con conflicto y destino sucio
- **WHEN** `repositories/api` tiene cambios sin commit y el usuario consulta una lane con conflictos en `api`
- **THEN** el resumen se obtiene y las refs, el índice, el checkout y la configuración de `api` quedan iguales

### Requirement: Lanes parciales y repos ausentes
Un repo cuyo clon existe sin la rama `lane/<nombre>` SHALL figurar `sin_rama` y no impedir la integración de los demás. Un repo cuyo clon falta o no se puede observar SHALL figurar `bloqueada` con `lane.repo_unavailable`. Si un worktree registrado en la ruta de la lane está en otra rama o falta su checkout, `lane apply` MUST fallar con `lane.incomplete` antes de modificar nada.

#### Scenario: Lane manual de un solo repo
- **WHEN** solo `api` tiene `lane/manual` y `shared` no tiene la rama
- **THEN** `shared` aparece `sin_rama` y `api` se puede integrar

#### Scenario: Clon ausente
- **WHEN** `repositories/shared` no existe
- **THEN** `shared` aparece `bloqueada` con `lane.repo_unavailable` y `lane apply` falla sin integrar ningún repo

#### Scenario: Worktree en otra rama
- **WHEN** `lanes/fix-login/api` está registrado en la rama `otra`
- **THEN** `lane apply` falla con `lane.incomplete`, identifica `api` y no integra ningún repo

### Requirement: Integrar una lane en la copia principal
`yoby lane apply <ws> <nombre>` SHALL crear, por cada repo `pendiente`, un commit en la rama actual de su checkout de `repositories/`, con el destino más los cambios propios de la lane y con la marca de integración. MUST NOT hacer fetch ni push, ni tocar las ramas de la lane. Sin `-m`, el mensaje SHALL tener el asunto `Integra la lane <nombre>` y una línea `- <asunto>` por cada commit integrado.

#### Scenario: Integración de dos repos
- **WHEN** `fix-login` tiene cambios en `api` y en `shared` y el usuario ejecuta `lane apply <ws> fix-login -m "fix(login): valida el token"`
- **THEN** `api` y `shared` reciben cada uno un commit con ese mensaje y su marca
- **AND** las ramas `lane/fix-login` siguen en los mismos commits

#### Scenario: Mensaje por defecto
- **WHEN** el usuario no indica `-m` y la lane trae un solo commit
- **THEN** el mensaje tiene el asunto `Integra la lane fix-login`, una línea con el asunto de ese commit y la marca

#### Scenario: Repo sin cambios
- **WHEN** la lane no cambia `shared`
- **THEN** `shared` no recibe ningún commit

### Requirement: Comprobaciones antes de integrar
Antes de crear cualquier commit de integración, `lane apply` MUST comprobar en todos los repos: trabajo sin commit u operaciones en curso en la lane (`lane.dirty`) y en el destino (`lane.target_dirty`), incluidos los archivos y directorios ignorados o sin rastrear que la integración reemplazaría, la identidad de autor y de committer (`lane.identity_missing`) y los conflictos (`lane.conflict`). El resultado SHALL listar todos los repos con su estado.

#### Scenario: Conflicto en un repo
- **WHEN** `shared` integraría limpio y `api` tiene un conflicto predicho
- **THEN** falla con `lane.conflict`, identifica `api` y sus archivos, sugiere `git merge develop` en la lane y no crea ningún commit de integración en `shared`

#### Scenario: Conflicto en una lane creada desde otra rama
- **WHEN** `hotfix` partió de `release`, que `develop` no contiene, y tiene un conflicto predicho en `api`
- **THEN** falla con `lane.conflict` y sugiere rehacer los commits de la lane sobre el destino e indicar la nueva base con `--base`

#### Scenario: Destino con trabajo sin commit
- **WHEN** `repositories/api` tiene un archivo modificado sin commit
- **THEN** falla con `lane.target_dirty`, identifica `api` y conserva ese archivo

#### Scenario: Archivo ignorado que la integración sobrescribiría
- **WHEN** `repositories/api` tiene un archivo ignorado `local.log` y la lane agrega un archivo rastreado con esa ruta
- **THEN** falla con `lane.target_dirty`, identifica `local.log` y conserva su contenido

#### Scenario: Archivo que reemplazaría un directorio ignorado
- **WHEN** `repositories/api` tiene el directorio ignorado `slot/` con contenido y la lane agrega un archivo rastreado `slot`
- **THEN** falla con `lane.target_dirty`, identifica `slot` y conserva el directorio

#### Scenario: Directorio existente y archivos ignorados ajenos
- **WHEN** la lane agrega `src/nuevo.go`, `repositories/api` ya tiene el directorio `src/` y tiene ignorado `node_modules/`, que la integración no toca
- **THEN** ninguna de las dos cosas impide la integración

#### Scenario: Configuración que oculta archivos nuevos
- **WHEN** `repositories/api` tiene un archivo sin rastrear y Git tiene `status.showUntrackedFiles=no`
- **THEN** falla con `lane.target_dirty` e identifica ese archivo

#### Scenario: Identidad de autor inválida
- **WHEN** la identidad de committer de `api` es válida pero la de autor no
- **THEN** falla con `lane.identity_missing` antes de crear ningún commit de integración

#### Scenario: Lane con trabajo sin commit
- **WHEN** la lane está abierta y `lanes/fix-login/api` tiene un archivo nuevo sin commit
- **THEN** falla con `lane.dirty` y no integra ningún repo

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

### Requirement: Cambios no soportados
`lane apply` MUST fallar con `lane.unsupported` antes de integrar nada si la integración agregaría, quitaría o cambiaría en el destino la referencia de un submódulo. `lane diff` SHALL mostrar ese repo `bloqueada` con el mismo código y la ruta del submódulo.

#### Scenario: Lane que mueve un submódulo
- **WHEN** un commit de la lane cambia el commit al que apunta el submódulo `vendor/lib` de `api`
- **THEN** `lane apply` falla con `lane.unsupported`, identifica `api` y `vendor/lib`, y no integra ningún repo

#### Scenario: Submódulo agregado y quitado dentro de la lane
- **WHEN** un commit de la lane agrega el submódulo `vendor/tmp` y otro posterior lo quita
- **THEN** el submódulo no impide la integración

### Requirement: Destino de cada repositorio
El destino de cada repo SHALL ser la rama actual de su checkout en `repositories/`. MUST fallar antes de integrar nada si un checkout con cambios está en HEAD separado (`lane.target_branch`), si un auxiliar con cambios está en la rama por defecto de su remoto (`lane.target_branch`) o si no se puede determinar esa rama (`lane.default_branch_unknown`, indicando cómo fijarla).

#### Scenario: Auxiliar en la rama por defecto
- **WHEN** la lane cambia `shared` y `repositories/shared` está en `main`, la rama por defecto de su remoto
- **THEN** `lane diff` muestra `shared` como `bloqueada` y `lane apply` falla con `lane.target_branch`, sugiriendo crear una rama de trabajo en `repositories/shared`

#### Scenario: Rama por defecto desconocida
- **WHEN** la lane cambia `shared` y `refs/remotes/origin/HEAD` no existe en su clon
- **THEN** `lane apply` falla con `lane.default_branch_unknown` y sugiere `git remote set-head origin --auto`

#### Scenario: Repo principal en la rama por defecto
- **WHEN** el repo principal está en `main`, la rama por defecto de su remoto, y la lane lo cambia
- **THEN** `api` se integra en `main`

#### Scenario: Repo principal en HEAD separado
- **WHEN** `repositories/api` está en HEAD separado y la lane cambia `api`
- **THEN** `lane apply` falla con `lane.target_branch` e identifica `api`

#### Scenario: Auxiliar sin cambios en la rama por defecto
- **WHEN** `repositories/shared` está en `main` y la lane no cambia `shared`
- **THEN** la integración de los demás repos continúa

### Requirement: Integrar con el destino adelantado
Si el commit actual del destino de un repo `pendiente` no está contenido en la lane, `lane apply` SHALL integrar cuando no haya conflictos predichos y SHALL avisar, en texto y en JSON, que el resultado no se probó sobre ese destino. Con `--strict` MUST fallar con `lane.behind`, identificar los repos y no integrar ninguno.

#### Scenario: Otra lane se integró antes
- **GIVEN** se integró la lane `a` y `develop` avanzó, y la lane `b` no toca los mismos archivos
- **WHEN** el usuario ejecuta `lane apply <ws> b`
- **THEN** `b` se integra y el resultado avisa que `api` no se probó sobre el destino actual

#### Scenario: Modo estricto
- **WHEN** el usuario ejecuta `lane apply <ws> b --strict` en la misma situación
- **THEN** falla con `lane.behind`, identifica `api` y no crea ningún commit de integración

#### Scenario: Modo estricto con repos sin cambios
- **WHEN** `shared` no tiene cambios en la lane y su destino avanzó, y el usuario usa `--strict`
- **THEN** `shared` no impide la integración

### Requirement: Avance verificado de cada checkout
Justo antes de avanzar un checkout, yoby SHALL comprobar que HEAD apunta a la rama esperada, que esa rama y el árbol del índice están en lo observado y que el checkout sigue limpio. Al avanzarlo MUST NOT sobrescribir ignorados ni guardar cambios temporalmente. Después SHALL verificar lo mismo contra el commit creado. MUST NOT terminar con éxito si avanzó otra rama o algo no coincide.

#### Scenario: El usuario commitea durante la integración
- **WHEN** después de las comprobaciones previas el usuario commitea en `repositories/shared` antes de que yoby lo avance
- **THEN** `shared` no se modifica y el resultado es `lane.partial_apply`, con `api` integrado y `shared` pendiente

#### Scenario: El usuario cambia de rama durante el avance
- **WHEN** entre la comprobación y el avance el checkout de `api` pasa a la rama `other`, en el mismo commit
- **THEN** el resultado es `lane.publish_failed` e indica que avanzó `other` en lugar de la rama esperada, sin terminar con éxito

#### Scenario: Falla la actualización de la rama
- **WHEN** el índice y los archivos de `api` avanzan pero la rama no se puede actualizar porque está bloqueada
- **THEN** si HEAD sigue apuntando a la rama esperada, yoby la actualiza de forma condicional, desde el commit observado al creado, conservando las ediciones posteriores, y repite toda la verificación
- **AND** si tampoco puede, falla con `lane.publish_failed` e indica la rama, su commit, el árbol del índice y el commit creado

### Requirement: Integración parcial y reintento
Si `lane apply` se detiene después de integrar algún repo, SHALL informar cuáles quedaron integrados y cuáles pendientes y MUST NOT deshacer los commits creados. Un rechazo antes de avanzar un repo SHALL dar `lane.partial_apply`, y un fallo durante o después del avance, `lane.publish_failed`. Volver a ejecutarlo SHALL omitir los repos ya integrados. Sin pendientes, SHALL terminar con éxito sin crear commits de integración.

#### Scenario: Falla el segundo repo
- **WHEN** `api` se integra y la creación del commit de `shared` falla
- **THEN** el resultado indica `api` integrado y `shared` pendiente con `lane.partial_apply`, y `api` conserva su commit

#### Scenario: Rechazo en el primer repo
- **WHEN** la comprobación previa al avance de `api`, el primer repo, detecta un archivo nuevo sin commit
- **THEN** falla con `lane.target_dirty` y ningún repo queda integrado

#### Scenario: Reintento
- **WHEN** el usuario vuelve a ejecutar `lane apply` después de un `lane.partial_apply`
- **THEN** solo `shared` recibe un commit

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
