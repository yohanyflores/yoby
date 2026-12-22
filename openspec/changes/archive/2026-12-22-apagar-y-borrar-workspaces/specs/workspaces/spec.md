## ADDED Requirements

### Requirement: Apagar un workspace
`yoby workspace stop <ws>` SHALL detener el contenedor del workspace en su target, local o remoto, sin eliminarlo ni preguntar, y MUST NOT cambiar las carpetas del workspace ni el catálogo. La salida SHALL avisar que se cerraron las sesiones y los procesos que tenía. `yoby open <ws>` lo vuelve a arrancar. Si Docker no lo detiene, MUST fallar con código 1 y `workspace.stop_failed`.

#### Scenario: Apagar y volver a abrir
- **WHEN** el contenedor de `api-fix` está en marcha, el usuario creó `~/nota` dentro de él, y ejecuta `yoby workspace stop api-fix` y después `yoby open api-fix`
- **THEN** `stop` termina con código 0 y deja el contenedor detenido
- **AND** `open` arranca el mismo contenedor, donde `~/nota` existe

#### Scenario: Apagar en un target remoto
- **WHEN** el contenedor de `api-fix` está en marcha en el target remoto `server` y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** el comando termina con código 0 y el contenedor queda detenido en `server`

### Requirement: Apagar un workspace que no está en marcha
Si el contenedor del workspace ya está detenido o no existe, `yoby workspace stop` SHALL terminar con código 0, sin modificar nada, e informar cuál de los dos casos encontró.

#### Scenario: Ya estaba apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** el comando termina con código 0 e informa que ya estaba apagado

### Requirement: Listar los workspaces
`yoby workspace list` SHALL mostrar todos los workspaces del catálogo, ordenados por identificador, con su proyecto, su target, su perfil de identidad y su estado: `running`, `stopped`, `not_created` si no tiene contenedor, `foreign` si el que hay es de otra raíz, o `unknown`. MUST NOT modificar nada, salvo la copia del binario en un target remoto, ni esperar la exclusión de un workspace.

#### Scenario: Estados distintos
- **WHEN** `api-fix` está en marcha, `web` está detenido, `docs` nunca se abrió, y el usuario ejecuta `yoby workspace list --json`
- **THEN** la salida trae los tres con estado `running`, `stopped` y `not_created`

#### Scenario: Catálogo sin workspaces
- **WHEN** el catálogo no tiene workspaces y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0 e informa que no hay ninguno

### Requirement: Estado que no se puede consultar
Si `yoby workspace list` no puede consultar un target, porque es inalcanzable, no acepta la conexión en 10 segundos, se corta o su Docker no está disponible, SHALL mostrar sus workspaces con estado `unknown`, incluir un aviso con el target y la causa, y terminar con código 0. Los demás targets SHALL consultarse igual.

#### Scenario: Servidor apagado
- **WHEN** `api-fix` está en la máquina actual, `web` está en el target remoto `server`, que no responde, y el usuario ejecuta `yoby workspace list`
- **THEN** el comando termina con código 0, `api-fix` muestra su estado real, `web` muestra `unknown` y hay un aviso que nombra `server`

#### Scenario: Primera conexión con una subida lenta
- **WHEN** `server` acepta la conexión, todavía no tiene la copia de yoby, y subirla tarda más de 10 segundos
- **THEN** `yoby workspace list` espera la subida y muestra el estado real de sus workspaces

### Requirement: Borrar un workspace
`yoby workspace delete <ws>`, una vez confirmado, SHALL eliminar el contenedor del workspace y su red, la carpeta `<raíz>/workspaces/<ws>/` con todo su contenido, y `workspaces/<ws>.toml`, con un commit local. MUST NOT tocar `user/`, los demás workspaces ni nada fuera de esa carpeta, aunque dentro haya enlaces simbólicos. El nombre SHALL ser siempre un argumento, sin tomarlo de `YOBY_WORKSPACE`.

#### Scenario: Borrar y volver a crear
- **WHEN** el usuario confirma el borrado de `api-fix` y después ejecuta `yoby workspace create api-fix --project api`
- **THEN** el borrado termina con código 0, no quedan su contenedor, su red, su carpeta ni su archivo del catálogo, y hay un commit que registra el borrado
- **AND** la creación termina con código 0

#### Scenario: Enlace hacia afuera
- **WHEN** `sandbox/` de `api-fix` tiene un enlace simbólico a una carpeta fuera del workspace y el usuario confirma el borrado
- **THEN** la carpeta enlazada conserva su contenido

#### Scenario: Carpetas de solo lectura
- **WHEN** `sandbox/` de `api-fix` tiene archivos dentro de una carpeta del usuario con permisos `0555` y el usuario confirma el borrado
- **THEN** el borrado termina con código 0 y la carpeta del workspace no existe

#### Scenario: Ya se borró desde otro host
- **WHEN** `api-fix` está en el catálogo de este host, en el target no quedan ni su contenedor ni su carpeta, y el usuario confirma el borrado
- **THEN** el comando termina con código 0 y `workspaces/api-fix.toml` no existe

### Requirement: Revisión antes de borrar
Antes de confirmar, `yoby workspace delete` SHALL mostrar el workspace, su target, si tiene contenedor y si está en marcha, los repositorios y las lanes que se borrarían, cuántos archivos hay en `inbox/`, si `sandbox/` o `services/` tienen contenido, y el trabajo en riesgo de cada repositorio. SHALL indicar también cuántas entradas ignoradas por Git tiene cada checkout, donde una carpeta ignorada entera cuenta como una, sin contarlas como trabajo en riesgo.

#### Scenario: Archivo ignorado
- **WHEN** el único archivo de `api` que no está en su remoto es un `.env` ignorado por Git, y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión indica una entrada ignorada en `api`, y pide confirmar con un sí o no

#### Scenario: Carpeta ignorada
- **WHEN** `api` ignora `node_modules/`, que tiene dos archivos
- **THEN** la revisión indica una entrada ignorada en `api`

### Requirement: Revisión sin escrituras
La revisión MUST NOT modificar nada del workspace, aunque la configuración de un repositorio pida a Git ejecutar un programa: el contenedor de Git SHALL montar `repositories/` y `lanes/` en solo lectura.

#### Scenario: Filtro que escribe
- **WHEN** `api` tiene configurado un filtro `clean` que escribe un archivo en `repositories/web`, y el usuario ejecuta `yoby workspace delete api-fix`, en local o en un target remoto
- **THEN** ese archivo no existe después de la revisión

### Requirement: Trabajo en riesgo
En cada repositorio de `repositories/` y cada worktree de `lanes/`, la revisión SHALL considerar en riesgo los cambios sin commitear, incluidos los archivos sin rastrear y los que ocultan la configuración o el índice de Git; los commits de una rama local o de un HEAD que no están en ninguna rama remota conocida, sin conectarse a los remotos; y los stashes. SHALL indicar el repositorio, la lane, la rama y la cantidad, según corresponda.

#### Scenario: Cambios y commits sin subir
- **WHEN** `api` tiene tres archivos sin commitear, y `web` tiene dos commits en `arreglo-login` que no están en ninguna rama remota
- **THEN** la revisión informa tres archivos en `api` y dos commits de `arreglo-login` en `web`

#### Scenario: Trabajo en una lane
- **WHEN** la copia principal de `api` está limpia y su worktree de la lane `fix-login` tiene un archivo sin rastrear
- **THEN** la revisión informa ese archivo con la lane `fix-login`

#### Scenario: Stash olvidado
- **WHEN** `api` está limpio, sus commits están en el remoto y tiene un stash
- **THEN** la revisión informa el stash como trabajo en riesgo

#### Scenario: Repositorio sin remoto
- **WHEN** `api` no tiene remotos y tiene commits
- **THEN** la revisión informa esos commits como no subidos

### Requirement: Repositorio que no se puede revisar
Un repositorio o worktree que no se puede revisar entero SHALL informarse como trabajo en riesgo, con su causa: está dañado, no es un repositorio de Git, Git no pudo leer una parte o avisó de un problema, su configuración apunta a otro checkout, tiene una operación de Git a medias, submódulos con contenido o archivos con un filtro de Git, o falta la imagen con la que yoby corre Git. MUST NOT tratarse como limpio.

#### Scenario: Repositorio dañado
- **WHEN** `repositories/api/.git` está dañado y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión informa que `api` no se pudo revisar y exige escribir el nombre

#### Scenario: Carpeta ilegible
- **WHEN** `api` tiene una carpeta sin rastrear que Git no puede leer, y todo lo demás está limpio
- **THEN** la revisión informa que `api` no se pudo revisar entero

#### Scenario: Configuración que apunta a otra copia
- **WHEN** `api` tiene un cambio sin commitear y su `core.worktree` apunta a otra carpeta que está limpia
- **THEN** la revisión informa que `api` no se pudo revisar

#### Scenario: Submódulo con una rama sin subir
- **WHEN** un submódulo de `api` tiene commits sin subir en una rama local, y está de vuelta en el commit que registra `api`, que está limpio
- **THEN** la revisión informa que `api` tiene submódulos sin revisar y exige escribir el nombre

#### Scenario: Rebase a medias
- **WHEN** `api` tiene un `git rebase --autostash` detenido a la mitad, que apartó un cambio sin commitear, y el resto está limpio
- **THEN** la revisión informa que `api` tiene una operación a medias y exige escribir el nombre

#### Scenario: Ramas ilegibles
- **WHEN** `api` tiene una rama con un commit sin subir, dentro de una carpeta de `.git/refs/heads/` que no se puede leer
- **THEN** la revisión informa que `api` no se pudo revisar entero

#### Scenario: Filtro que oculta un cambio
- **WHEN** un archivo rastreado de `api` tiene un cambio, y un filtro de Git hace que `git status` lo dé por limpio
- **THEN** la revisión informa que `api` tiene archivos con un filtro y exige escribir el nombre

#### Scenario: Falta la imagen
- **WHEN** la imagen de la experiencia de `api-fix` no está en Docker y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** la revisión informa sus repositorios como no revisados, sin descargar nada

### Requirement: Revisión que falla
Si Docker deja de responder, o el contenedor de Git no arranca o se cae, `yoby workspace delete` MUST fallar con código 1, sin borrar nada, en vez de informarlo como estado de los repositorios: con `docker.unavailable` o `workspace.review_failed`. Si se corta la conexión con el target, MUST fallar con `target.ssh_failed`.

#### Scenario: El contenedor de Git se cae
- **WHEN** el contenedor de Git termina a mitad de la revisión de `api-fix`
- **THEN** el comando falla con código 1 y `workspace.review_failed`, no pide confirmar y nada cambia

### Requirement: Confirmación del borrado
En una terminal interactiva y sin `--json`, `yoby workspace delete` SHALL mostrar la revisión y pedir un sí o no si no hay trabajo en riesgo; si lo hay, SHALL exigir el nombre exacto del workspace. `--yes` SHALL reemplazar solo el sí o no, y `--yes --discard-work <ws>` también el nombre. Otra respuesta, una línea sin terminar o Ctrl+C MUST dejar todo como estaba y fallar con código 1 y `workspace.delete_cancelled`.

#### Scenario: Todo a salvo
- **WHEN** `api-fix` no tiene trabajo en riesgo y el usuario responde que sí
- **THEN** `api-fix` se borra

#### Scenario: Nombre correcto
- **WHEN** `api-fix` tiene cambios sin commitear y el usuario escribe `api-fix`
- **THEN** `api-fix` se borra con esos cambios

#### Scenario: Nombre con espacios o sin terminar
- **WHEN** `api-fix` tiene cambios sin commitear y el usuario escribe ` api-fix ` y Enter, o `api-fix` y Ctrl+D en vez de Enter
- **THEN** el comando falla con `workspace.delete_cancelled` y nada cambia

#### Scenario: --yes en una terminal
- **WHEN** el usuario ejecuta `yoby workspace delete api-fix --yes` en una terminal
- **THEN** si no hay trabajo en riesgo se borra sin preguntar, y si lo hay se pide el nombre

#### Scenario: Responder sí con trabajo en riesgo
- **WHEN** `api-fix` tiene cambios sin commitear y el usuario escribe `s`
- **THEN** el comando falla con `workspace.delete_cancelled`, y el contenedor, la carpeta y el catálogo no cambian

### Requirement: Borrado sin preguntar
Sin terminal interactiva o con `--json`, `yoby workspace delete` MUST NOT preguntar. Sin `--yes`, SHALL informar la revisión, con código 0 y sin borrar nada. Con `--yes` SHALL borrar si no hay trabajo en riesgo; si lo hay, MUST fallar con código 1 y `workspace.unsaved_work` sin modificar nada, salvo que `--discard-work <ws>` repita el nombre. `--discard-work` sin `--yes`, o con otro nombre, MUST fallar como error de uso antes de tocar el target.

#### Scenario: Solo la revisión
- **WHEN** el usuario ejecuta `yoby workspace delete api-fix --json`
- **THEN** la salida trae la revisión con `deleted` en `false`, y nada cambia

#### Scenario: Trabajo en riesgo con --yes
- **WHEN** `api-fix` tiene un commit sin subir y se ejecuta `yoby workspace delete api-fix --yes --json`
- **THEN** falla con código 1 y `workspace.unsaved_work`, `error.details` trae la revisión, y nada cambia

#### Scenario: Descartar repitiendo el nombre
- **WHEN** `api-fix` tiene un commit sin subir y se ejecuta `yoby workspace delete api-fix --yes --discard-work api-fix --json`
- **THEN** `api-fix` se borra y la salida trae `deleted` en `true`

### Requirement: Trabajo que aparece después de la revisión
Si el borrado se confirmó sin trabajo en riesgo, `yoby workspace delete` SHALL detener el contenedor y revisar otra vez antes de eliminar nada. Si entonces hay trabajo en riesgo, MUST fallar con código 1 y `workspace.unsaved_work`, informarlo, y conservar el contenedor detenido, la carpeta y el catálogo.

#### Scenario: Un agente escribe durante la confirmación
- **WHEN** la revisión de `api-fix` no encontró trabajo en riesgo, un agente crea `nuevo.go` en `api` antes de que el usuario responda, y el usuario responde que sí
- **THEN** el comando falla con `workspace.unsaved_work`, informa el cambio en `api`, y `nuevo.go` sigue ahí

#### Scenario: La segunda revisión queda incompleta
- **WHEN** la primera revisión no encontró trabajo en riesgo, el usuario responde que sí, y en la segunda Git no puede leer una carpeta de `api`
- **THEN** el comando falla con `workspace.unsaved_work` y conserva el contenedor detenido, la carpeta y el catálogo

### Requirement: Borrado interrumpido
Si `yoby workspace delete` falla o se corta después de confirmar, el workspace SHALL seguir en el catálogo hasta que ya no estén su contenedor, su red y su carpeta, y repetir el comando SHALL completar el borrado. MUST NOT quedar una carpeta a medio borrar en `<raíz>/workspaces/<ws>/`. Si algo no se puede borrar, MUST fallar con código 1 y `workspace.delete_failed`, indicando qué y la causa.

#### Scenario: Carpeta que no se puede borrar
- **WHEN** `api-fix` tiene archivos de otro usuario del sistema que yoby no puede borrar, y el usuario confirma el borrado
- **THEN** el comando falla con `workspace.delete_failed` e indica una ruta, y `workspaces/api-fix.toml` sigue en el catálogo
- **AND** cuando el usuario corrige los permisos y repite el comando, termina con código 0

#### Scenario: Commit que falla
- **WHEN** el contenedor y la carpeta ya se borraron y falla el commit del catálogo
- **THEN** el comando falla con código 1, `workspaces/api-fix.toml` sigue en el catálogo, y repetirlo completa el borrado

#### Scenario: Corte antes del commit
- **WHEN** yoby termina de golpe después de quitar `workspaces/api-fix.toml` del disco y antes de su commit, y el usuario repite `yoby workspace delete api-fix`
- **THEN** yoby toma el workspace del último commit del catálogo, vuelve a revisar y confirmar, y termina con código 0 y el borrado registrado

### Requirement: Red del workspace al borrar
`yoby workspace delete` SHALL eliminar la red del proyecto de compose del workspace antes que su carpeta. Si no existe, SHALL seguir. Una red con ese nombre que no es de ese proyecto de compose MUST NOT tocarse.

#### Scenario: Red en uso
- **WHEN** el usuario conectó otro contenedor a la red de `api-fix` y confirma el borrado
- **THEN** el comando falla con `workspace.delete_failed`, nombra la red, y la carpeta y `workspaces/api-fix.toml` siguen
- **AND** cuando el usuario desconecta ese contenedor y repite el comando, termina con código 0

### Requirement: Restos de un borrado cortado
Lo que quedó de un borrado confirmado y cortado SHALL borrarse al repetir el comando, sin revisarlo otra vez, y la revisión SHALL informarlo. Si en el lugar que yoby reserva para esos restos hay algo que no es una carpeta real, MUST fallar con `workspace.delete_failed` sin tocarlo.

#### Scenario: Repetir un borrado cortado
- **WHEN** un borrado confirmado de `api-fix` se cortó a la mitad de quitar su carpeta, y el usuario lo repite y confirma
- **THEN** el comando termina con código 0 y no queda nada de la carpeta de `api-fix` en el target

#### Scenario: Enlace en el lugar reservado
- **WHEN** el lugar reservado para los restos de `api-fix` es un enlace simbólico a `user/`
- **THEN** el comando falla con `workspace.delete_failed`, y el enlace y `user/` no cambian

### Requirement: Exclusión al apagar y borrar
`yoby workspace stop` y `yoby workspace delete` MUST tomar la misma exclusión por workspace que `yoby open`; `delete`, desde antes de la revisión hasta terminar. Si otro comando la tiene, MUST fallar con código 1 y `workspace.busy` sin modificar nada.

#### Scenario: Borrar mientras se abre
- **WHEN** un `yoby open api-fix` está en curso y el usuario ejecuta `yoby workspace delete api-fix`
- **THEN** falla con código 1 y `workspace.busy`, y nada cambia

### Requirement: Contenedor ajeno al apagar y borrar
Si el contenedor del proyecto de compose del workspace es de otra raíz de yoby, `yoby workspace stop` y `yoby workspace delete` MUST fallar con código 1 y `workspace.foreign_container`, sin modificar nada.

#### Scenario: Contenedor de otra raíz
- **WHEN** otra raíz del mismo usuario tiene en marcha el contenedor de su propio `api-fix`, y el usuario ejecuta `yoby workspace delete api-fix` en la raíz actual
- **THEN** falla con `workspace.foreign_container`, y ese contenedor sigue en marcha
