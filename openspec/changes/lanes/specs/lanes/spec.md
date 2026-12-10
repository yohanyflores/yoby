# Delta de lanes

## Purpose

Permite trabajar en paralelo sobre los repositorios de un mismo workspace, con checkouts independientes y una sesión de terminal por frente de trabajo.

## ADDED Requirements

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
`lane open` MUST validar la entrada, la terminal, compatibilidad del Git y la imagen, propiedad y montaje del contenedor existente y viabilidad de los worktrees antes de arrancar el workspace. Si faltan clones, SHALL prepararlos mediante el flujo normal para poder validar sus referencias. Una preparación o un arranque fallidos MUST impedir que se creen o modifiquen worktrees de la lane.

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
`yoby lane list <ws>` SHALL consultar los worktrees registrados en Git bajo las rutas de lanes, incluidos los creados manualmente. SHALL mostrar nombre, worktrees observados, rama o HEAD separado por repo y estado completo o incompleto respecto al proyecto. El comando SHALL funcionar con el contenedor apagado y MUST NOT modificar el workspace.

#### Scenario: Lane manual e incompleta
- **WHEN** un proyecto declara `api` y `shared` y solo existe registrado `lanes/fix-login/api`, creado a mano, con el workspace apagado
- **THEN** `lane list --json` incluye `fix-login`, su worktree existente y `shared` como faltante
- **AND** el comando no inicia Docker ni el workspace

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
