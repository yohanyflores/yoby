# servicios Specification

## Purpose

Encender, al lado de cada workspace, los programas que su proyecto necesita, como una base de datos. El proyecto los declara con un fragmento de compose y yoby decide su red, sus nombres, su contraseña y dónde viven sus datos.

## Requirements

### Requirement: Declarar servicios
Un proyecto MAY declarar servicios en `projects/<id>/services.yaml`, un fragmento de compose con `services` y, opcionales, `volumes` y `configs`. Cada workspace del proyecto SHALL tener los suyos. `yoby project edit-services <proyecto>` SHALL editarlo como `edit-ports` edita los puertos: con el editor, sobre una copia, validando y con un commit. Sin Docker en el host, SHALL guardarlo con un aviso de que no se validó.

#### Scenario: Agregar una base
- **WHEN** el usuario ejecuta `yoby project edit-services api`, declara `postgres` con la imagen `postgres:17` y cierra el editor
- **THEN** `projects/api/services.yaml` queda guardado y hay un commit

#### Scenario: Proyecto sin servicios
- **WHEN** `api` no tiene `services.yaml` y el usuario ejecuta `yoby open api-fix`
- **THEN** el proyecto de compose tiene solo el contenedor del workspace

### Requirement: Cambiar cuándo arranca un servicio, sin editor
`yoby project service <proyecto> <servicio> --start auto|manual` SHALL cambiar en `services.yaml` solo cuándo arranca ese servicio, conservando lo demás y los comentarios, con un commit. MUST NOT encender ni apagar nada. Si uno que arranca con el workspace depende de él, SHALL avisar que se enciende igual. Si no puede cambiarlo sin tocar otra cosa, MUST fallar con `services.edit_unsupported`; uno que no existe, con `service.not_found`.

#### Scenario: A pedido
- **WHEN** `postgres` no declara `x-yoby` y el usuario ejecuta `yoby project service api postgres --start manual`
- **THEN** el archivo suma solo `x-yoby: {start: manual}` en `postgres`, y `yoby open` ya no lo enciende

#### Scenario: Servicio escrito en una línea
- **WHEN** el archivo declara `postgres: {image: postgres:17}` y el usuario ejecuta el mismo comando
- **THEN** falla con código 1 y `services.edit_unsupported`, sin cambiar el archivo, y sugiere `edit-services`

### Requirement: Fragmento homologado
yoby SHALL quitar de cada servicio `networks`, `ports`, `expose`, `container_name`, `hostname`, `restart`, `labels`, `logging` y `pull_policy`, y del archivo, `name`, `version` y `networks`, con un aviso que nombra el servicio y las claves, y ponerlo en la red del workspace con su propio nombre, sin publicar puertos y sin reiniciarse solo. SHALL conservar los volúmenes con nombre y los `configs` con su contenido escrito en el fragmento, con nombres propios de cada workspace.

#### Scenario: Compose copiado de un proyecto
- **WHEN** `postgres` declara `container_name: mi_pg`, `ports: ["5432:5432"]` y `networks: [interna]`, y el usuario abre `api-fix`
- **THEN** el servicio corre en la red de `api-fix` como `postgres`, el 5432 del target no escucha por él, y un aviso nombra las tres claves

#### Scenario: Dos workspaces del mismo proyecto
- **WHEN** `api-fix` y `api-main` están en marcha en el mismo target, y `api` declara `postgres`
- **THEN** cada uno tiene su `postgres` con sus propios datos, y desde `api-fix` ese nombre lleva al suyo

### Requirement: Lo que un servicio no admite
Una clave que yoby no quita ni conserva MUST fallar con `services.unsupported`, nombrando el servicio y la clave, sin leer otros archivos ni encender ningún servicio. Entre ellas están `build`, las carpetas montadas, `privileged`, `network_mode`, `env_file`, `extends`, `include`, los volúmenes sin nombre, externos o con opciones propias, y una variable de entorno sin valor.

#### Scenario: Carpeta montada
- **WHEN** `postgres` monta `./init` y el usuario guarda el fragmento con `edit-services`
- **THEN** falla con `services.unsupported`, nombra `postgres` y la carpeta, sugiere `configs` con `content`, y el catálogo no cambia

#### Scenario: Volumen que apunta a una carpeta
- **WHEN** el fragmento declara el volumen `pg` con `driver_opts` hacia `/srv/pg`
- **THEN** falla con `services.unsupported` y nombra `pg`

#### Scenario: Otro archivo
- **WHEN** el fragmento usa `include` con `../comun.yaml`, que existe
- **THEN** falla con `services.unsupported` y nombra `include`

#### Scenario: Variable sin valor
- **WHEN** `postgres` declara `environment: [HTTP_PROXY]` y el target la tiene definida
- **THEN** falla con `services.unsupported` y nombra `HTTP_PROXY`

### Requirement: Fragmento inválido
Un fragmento con más de un documento YAML, o que compose no acepta, también después de homologarlo, MUST fallar con `services.invalid` y su detalle, sin encender ningún servicio.

#### Scenario: Dependencia que no existe
- **WHEN** `postgres` depende de `cache`, que el fragmento no declara, y el usuario guarda con `edit-services`
- **THEN** falla con `services.invalid`, y el catálogo no cambia

#### Scenario: Abrir con un fragmento inválido
- **WHEN** `services.yaml` no es un YAML válido y el usuario ejecuta `yoby open api-fix`
- **THEN** el workspace se abre, con un aviso `services.invalid`, y ningún servicio se enciende

### Requirement: Nombres de los servicios
El nombre de un servicio SHALL ser kebab-case y empezar con una letra. `workspace`, `localhost` y el identificador del workspace que se abre MUST rechazarse con `services.unsupported`.

#### Scenario: Nombre que parece un puerto
- **WHEN** el fragmento declara un servicio `"5432"`
- **THEN** falla con `services.unsupported` y nombra el servicio

### Requirement: Usar un servicio desde el workspace
Desde el contenedor del workspace, cada servicio encendido SHALL responder en `<servicio>:<puerto>`, igual en un target local y en uno remoto. MUST NOT verse desde los contenedores de otro workspace por su nombre.

#### Scenario: Conectarse a la base
- **WHEN** `postgres` de `api-fix` está encendido y un proceso del workspace se conecta a `postgres:5432`
- **THEN** responde el PostgreSQL de `api-fix`

### Requirement: Contraseña generada
yoby SHALL generar una contraseña al azar por workspace, de hasta 30 letras y números y empezada por una letra, guardarla en el target solo para su usuario y usarla donde el fragmento diga `${YOBY_PASSWORD}`. MUST NOT cambiarla después ni escribirla en el catálogo. Cualquier otra variable en el fragmento, u otra forma de escribir esta, MUST fallar con `services.unsupported`.

#### Scenario: Misma contraseña al recrear
- **WHEN** `postgres` usa `POSTGRES_PASSWORD: ${YOBY_PASSWORD}` y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** la aplicación entra a la base con la misma contraseña que antes

#### Scenario: Otra variable
- **WHEN** el fragmento usa `${DB_USER}`
- **THEN** falla con `services.unsupported` y nombra `DB_USER`

### Requirement: Contraseña fuera de los mensajes
yoby MUST ocultar la contraseña en sus errores y avisos, también en las líneas que cita de compose, de mise o de un servicio. Lo que escriben los programas del usuario, como `service logs` o una tarea, SHALL mostrarse tal cual.

#### Scenario: Servicio que la imprime al fallar
- **WHEN** un servicio escribe su contraseña y termina con un error al ejecutar `yoby service start`
- **THEN** el error `service.start_failed` cita sus últimas líneas con la contraseña oculta

### Requirement: Encender al abrir
`yoby open` SHALL encender los servicios del proyecto después de que el contenedor del workspace esté listo, salvo los que declaran `x-yoby: {start: manual}` y de los que ningún otro depende. Un servicio que ya corre MUST NOT recrearse. Uno que no enciende o no llega a estar sano MUST NOT impedir abrir: SHALL ser un aviso con su nombre y el motivo.

#### Scenario: Servicio roto
- **WHEN** `redis` termina al arrancar con un error, `postgres` funciona, y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre, `postgres` queda encendido, y un aviso dice que `redis` falló, con código 0

#### Scenario: Dependencia
- **WHEN** `api-mock` depende de que `postgres` esté sano, y `postgres` no llega a estarlo
- **THEN** `api-mock` no se enciende, y un aviso nombra a los dos

#### Scenario: A pedido
- **WHEN** `oracle` declara `x-yoby: {start: manual}` y el usuario ejecuta `yoby open api-fix`
- **THEN** `oracle` queda apagado, y `yoby service start api-fix oracle` lo enciende

### Requirement: Abrir sin esperar a los servicios
`yoby open` SHALL abrir la ventana sin esperar a los servicios y mostrar su progreso, también al descargar una imagen que falta; con `--here`, SHALL encenderlos antes de conectarse. Ir a una ventana que ya estaba abierta MUST NOT encender nada.

#### Scenario: Primera descarga
- **WHEN** la imagen de `postgres` no está en el target y el usuario ejecuta `yoby open api-fix`
- **THEN** la ventana se abre mientras se descarga, y el comando termina cuando `postgres` está encendido

#### Scenario: Ventana ya abierta
- **WHEN** la ventana de `api-fix` ya está abierta en Hyprland, `postgres` está apagado, y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby va a esa ventana y `postgres` sigue apagado

### Requirement: Estado de los servicios
`yoby service list <ws> [--json]` SHALL listar los servicios declarados y los que quedaron de antes, con su imagen, sus puertos, si arrancan solos, dónde se reenvían en este host y su estado: apagado, arrancando, encendido, con fallas (y su código si terminó) o desactualizado. Sus puertos SHALL ser los que nombra el fragmento en `ports` y `expose`, y los que declara su imagen si está descargada. Un servicio sin *healthcheck* SHALL contar como encendido si su contenedor corre.

#### Scenario: Configuración cambiada
- **WHEN** `postgres` está encendido y el usuario cambia su imagen en `services.yaml`
- **THEN** `service list` lo muestra encendido y desactualizado, y sigue corriendo con la imagen anterior

### Requirement: Ver el compose final
`yoby service config <ws> [--json]` SHALL mostrar en YAML, sin cambiar nada, los archivos de compose que usa yoby: el del contenedor del workspace, según la última vez que se abrió, y el de los servicios, según lo que declara hoy el proyecto. La contraseña MUST salir como `${YOBY_PASSWORD}`. SHALL avisar qué corre con otra configuración y cómo aplicar la nueva.

#### Scenario: Revisar un cambio antes de aplicarlo
- **WHEN** `postgres` está encendido, el usuario cambia su comando en `services.yaml` y ejecuta `yoby service config api-fix`
- **THEN** ve el comando nuevo y un aviso con `yoby service restart api-fix postgres`, y `postgres` sigue como estaba

#### Scenario: Workspace sin abrir
- **WHEN** `api-fix` todavía no se abrió
- **THEN** muestra sus servicios y avisa que el archivo del workspace se escribe al abrirlo

### Requirement: Manejar los servicios
`yoby service start|stop|restart <ws> [servicio…]` SHALL encender, apagar o volver a crear los servicios nombrados, y esperar a que `start` y `restart` los dejen sanos. `restart` SHALL aplicar la configuración actual y conservar los datos. Un servicio que no existe MUST fallar con `service.not_found`, y uno que no enciende, con `service.start_failed` y las últimas líneas de su salida.

#### Scenario: Aplicar un cambio
- **WHEN** `postgres` está desactualizado y el usuario ejecuta `yoby service restart api-fix postgres`
- **THEN** corre con la configuración nueva, conserva sus datos, y el contenedor del workspace no se reinicia

#### Scenario: Workspace apagado
- **WHEN** el contenedor de `api-fix` está detenido y el usuario ejecuta `yoby service start api-fix`
- **THEN** falla con código 1 y `workspace.not_running`, y sugiere `yoby open api-fix`

### Requirement: Qué servicios alcanza un comando
Sin nombres, `service start` SHALL encender los que arrancan solos, y `stop` y `restart`, actuar sobre los encendidos. `start` SHALL encender también aquellos de los que dependen, con o sin nombres, aunque sean a pedido.

#### Scenario: Sin nombres
- **WHEN** `postgres` arranca solo, `oracle` es a pedido, los dos están apagados, y el usuario ejecuta `yoby service start api-fix`
- **THEN** se enciende `postgres`, y `oracle` sigue apagado

### Requirement: Salida de un servicio
`yoby service logs <ws> <servicio> [--follow]` SHALL mostrar la salida del servicio, también si ya terminó, y con `--follow`, seguirla hasta que el usuario la corte, en local y en remoto. `--follow` con `--json` MUST fallar con código 2 y `cli.usage`.

#### Scenario: Por qué falló
- **WHEN** `redis` terminó con un error y el usuario ejecuta `yoby service logs api-fix redis`
- **THEN** ve las últimas líneas que escribió, con código 0

### Requirement: Datos de un servicio
Los volúmenes de un servicio SHALL ser propios de cada workspace y sobrevivir a apagar, recrear y actualizar el workspace o el servicio. `yoby service reset <ws> <servicio>` SHALL borrar los datos de ese servicio y volver a encenderlo si estaba encendido, después de confirmar. Sin terminal o con `--json`, MUST NOT preguntar: sin `--yes`, SHALL decir qué borraría, sin borrar nada. Si otro servicio usa uno de esos volúmenes, MUST fallar con `service.shared_volume` y nombrarlo, sin borrar nada.

#### Scenario: Recrear el workspace
- **WHEN** la base de `api-fix` tiene la tabla `pedidos` y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** la tabla sigue

#### Scenario: Empezar de cero
- **WHEN** el usuario ejecuta `yoby service reset api-fix postgres` y confirma
- **THEN** `postgres` vuelve a encenderse vacío, y los datos de los demás servicios no cambian

### Requirement: Datos sin su contraseña
Si un servicio tiene datos creados con una contraseña que el workspace ya no tiene, `yoby open`, `yoby service start` y `yoby service restart` MUST NOT encenderlo ni tocar sus datos: SHALL decirlo y sugerir `yoby service reset`. SHALL seguir así aunque el workspace ya tenga una contraseña nueva.

#### Scenario: Datos de un borrado viejo
- **WHEN** quedaron datos de `postgres` de un `api-fix` anterior, y el usuario crea y abre otro `api-fix`
- **THEN** el workspace se abre, `postgres` sigue apagado con sus datos, y un aviso sugiere `yoby service reset api-fix postgres`
- **AND** al abrirlo por segunda vez pasa lo mismo

### Requirement: Reenviar un servicio
`yoby forward <servicio>:<puerto>[:<local>]` SHALL reenviar ese puerto del servicio a `127.0.0.1` del host, como un puerto del workspace, en local y en remoto, sin publicarlo en el target. Sin `<local>`, SHALL usar el mismo número o, si está ocupado, otro libre.

#### Scenario: Cliente gráfico
- **WHEN** `api-fix` está en un target remoto y el usuario ejecuta `yoby forward postgres:5432:15432 --workspace api-fix`
- **THEN** un cliente del host entra a esa base por `127.0.0.1:15432`

### Requirement: Opciones de forward con un servicio
`--window`, `--keep`, `--stop` y `--open` SHALL admitir un servicio como un puerto del workspace, y el reenvío SHALL volver al mismo servicio si se recrea o se corta la conexión. Una llamada SHALL llevar puertos de un solo servicio, o solo del workspace; mezclarlos MUST fallar con código 2 y `cli.usage`. `yoby forward --list` SHALL seguir mostrando los puertos del workspace, y `service list`, los de los servicios.

#### Scenario: El mismo puerto en dos servicios
- **WHEN** `postgres` y `reportes` usan el 5432, y el usuario los reenvía con `--window` uno después del otro
- **THEN** hay dos paneles, cada uno con su puerto local y su servicio, sin usar el puerto local que `ports.toml` fija para el 5432 del workspace, y `forward --stop reportes:5432` cierra solo el segundo

#### Scenario: Servicio recreado
- **WHEN** `postgres` está reenviado con `--window` y el usuario ejecuta `yoby service restart api-fix postgres`
- **THEN** el reenvío vuelve a servir en el mismo puerto local

### Requirement: Servicios de otra raíz
yoby MUST NOT usar, detener ni borrar un contenedor o un volumen de servicio creado desde otra raíz, aunque su workspace se llame igual: SHALL fallar con `workspace.foreign_container` y nombrarlo. `yoby open` SHALL comprobarlo antes de crear o arrancar el contenedor del workspace, también si el proyecto no declara servicios.

#### Scenario: Dos raíces
- **WHEN** otra raíz del mismo usuario tiene datos de `postgres` en su `api-fix`, y el usuario borra el `api-fix` de esta raíz
- **THEN** los datos de la otra siguen, y el comando dice de quién son

#### Scenario: Abrir junto a los servicios de otra raíz
- **WHEN** `postgres` del `api-fix` de otra raíz sigue encendido sin su contenedor principal, y el usuario abre el `api-fix` de esta raíz
- **THEN** el comando falla con `workspace.foreign_container` y no crea ningún contenedor

### Requirement: Apagar mientras un servicio se enciende
Si el workspace se apaga, se borra o se recrea mientras un comando descarga o espera un servicio, ese comando MUST NOT encender después los que faltaban, y SHALL decirlo.

#### Scenario: Apagar durante la descarga
- **WHEN** `yoby open api-fix` está descargando la imagen de `oracle` y el usuario ejecuta `yoby workspace stop api-fix`
- **THEN** `stop` termina con código 0 y, cuando la descarga termina, `oracle` sigue apagado

### Requirement: Exclusión de los servicios
Encender, apagar, reiniciar y vaciar servicios SHALL excluirse con los demás comandos que cambian el workspace: el segundo falla con `workspace.busy`. Descargar una imagen o esperar a que un servicio esté sano MUST NOT tener ocupado el workspace. Un comando cortado SHALL poder repetirse.

#### Scenario: Descarga larga
- **WHEN** `yoby open api-fix` está descargando la imagen de `oracle` y el usuario ejecuta `yoby task run api-fix test`
- **THEN** la tarea se abre sin esperar la descarga
