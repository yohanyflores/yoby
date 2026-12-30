# Spec Delta

## Purpose

Abrir, desde un workspace, caminos a servicios privados que no alcanza directo, como una base de datos detrás de un bastión. El proyecto los declara con un nombre, y yoby los mantiene a la vista en la sesión del workspace.

## ADDED Requirements

### Requirement: Declarar túneles
Un proyecto MAY declarar túneles en `projects/<id>/tunnels.toml`, con una tabla `[tunnels.<nombre>]` cada uno: `port`, el puerto en el workspace, y `via` y `to` (el bastión y el destino visto desde él), o `command`, un comando con sus argumentos. `production = true` marca los de producción. `yoby project edit-tunnels <proyecto>` SHALL editarlo como `edit-ports` edita los puertos.

#### Scenario: Agregar uno
- **WHEN** el usuario ejecuta `yoby project edit-tunnels api`, declara `pedidos` con `via`, `to` y `port`, y cierra el editor
- **THEN** `projects/api/tunnels.toml` queda guardado, hay un commit, y `yoby tunnel list api-fix` muestra `pedidos`

### Requirement: Declaración de túnel inválida
Un nombre que no está en kebab-case, un valor inválido, una clave desconocida, las dos formas a la vez o ninguna, o dos túneles con el mismo `port` SHALL hacer inválido el catálogo, con el archivo y el campo.

#### Scenario: Las dos formas a la vez
- **WHEN** `[tunnels.pedidos]` declara `via` y `command`
- **THEN** el catálogo es inválido y el error nombra `projects/api/tunnels.toml` y `pedidos`

### Requirement: Abrir un túnel
`yoby tunnel up <ws> <túnel>` SHALL abrirlo en un panel con su nombre, dentro de una sola pestaña `túneles` de la sesión del workspace, sin cambiar la pestaña con foco. SHALL terminar cuando el puerto escucha; si a los 30 s no escucha, SHALL avisar que sigue intentando y dónde verlo, con código 0. Un `command` SHALL correr en el repositorio principal, o en `/workspace/repositories` si no hay ninguno. Un túnel que no existe MUST fallar con `tunnel.not_found`.

#### Scenario: Base detrás de un bastión
- **WHEN** `pedidos` declara `via = "deploy@bastion"`, `to = "db.interna:5432"` y `port = 15432`, y el usuario ejecuta `yoby tunnel up api-fix pedidos`
- **THEN** un proceso del workspace llega a esa base por `127.0.0.1:15432`, y el usuario sigue en la pestaña donde estaba

#### Scenario: Un script propio
- **WHEN** `panel` declara `command = ["bash", "scripts/tunel.sh"]` y `port = 18080`, y el usuario lo abre
- **THEN** el script corre en el repositorio principal, y el túnel cuenta como abierto cuando el 18080 escucha

#### Scenario: Dos túneles
- **WHEN** `pedidos` está abierto y el usuario abre `panel`
- **THEN** la sesión tiene una sola pestaña `túneles` con dos paneles

### Requirement: Un panel por túnel
Si el panel de un túnel ya está, `tunnel up` SHALL decir su estado sin abrir otro, también si conecta o reintenta.

#### Scenario: Abrirlo otra vez mientras reintenta
- **WHEN** `pedidos` reintenta porque su bastión no responde y el usuario ejecuta otra vez `yoby tunnel up api-fix pedidos`
- **THEN** el comando dice que reintenta, y sigue habiendo un solo panel

### Requirement: Dónde escucha un túnel
Un túnel con `via` SHALL escuchar solo en `127.0.0.1` del contenedor del workspace. Si otro proceso ya usa el puerto, `up` MUST fallar con `tunnel.port_in_use` sin abrir nada.

#### Scenario: Puerto ocupado
- **WHEN** la aplicación escucha en el 15432 del workspace y el usuario abre `pedidos`
- **THEN** falla con código 1 y `tunnel.port_in_use`, y nombra el 15432

### Requirement: Reconexión de un túnel
Un túnel que se corta SHALL volver a intentarlo solo mientras su panel siga abierto, con una espera creciente de hasta 30 s, y mostrar en su panel el motivo y la espera. Una conexión con `via` que deja de responder SHALL contar como cortada en menos de un minuto. Un `command` SHALL contar como cortado cuando termina.

#### Scenario: Cae el bastión
- **WHEN** el bastión se reinicia con `pedidos` abierto
- **THEN** el túnel vuelve a servir cuando el bastión responde, sin intervención

### Requirement: Llave y servidor de un túnel
Un túnel con `via` SHALL autenticarse solo con el agente SSH del perfil del workspace, nunca con llaves del contenedor. Lo que el bastión pregunte además, como un segundo factor, SHALL responderlo el usuario en el panel, y yoby MUST NOT guardarlo. La clave del bastión SHALL tomarse del `known_hosts` del usuario en el target, y entonces MUST valer solo esa; si no está, `ssh` SHALL preguntarla en el panel. Una clave que no coincide MUST impedir la conexión.

#### Scenario: Bastión conocido
- **WHEN** el `known_hosts` del target tiene la clave de `bastion` y el usuario abre `pedidos`
- **THEN** el túnel se abre sin preguntar

#### Scenario: Túnel agregado con el workspace abierto
- **WHEN** `api-fix` está abierto, el usuario agrega un túnel hacia `bastion`, que el target conoce, y lo abre
- **THEN** el túnel se abre sin preguntar y sin volver a abrir el workspace

#### Scenario: Clave aceptada antes en el panel
- **WHEN** el usuario aceptó una clave de `bastion` en el panel, y después el `known_hosts` del target tiene otra
- **THEN** un servidor que presenta la primera se rechaza

#### Scenario: Clave cambiada
- **WHEN** `bastion` presenta otra clave que la conocida
- **THEN** el túnel no se abre, y su panel muestra el aviso de `ssh`

### Requirement: Confirmar un túnel de producción
Abrir un túnel con `production = true` SHALL pedir confirmación, nombrando el túnel y su destino. Sin terminal o con `--json`, MUST NOT preguntar: sin `--yes`, MUST fallar con `tunnel.confirmation_required` sin abrir nada.

#### Scenario: Decir que no
- **WHEN** el usuario ejecuta `yoby tunnel up api-fix pedidos`, que es de producción, y responde que no
- **THEN** no se abre nada y el comando termina con código 0

### Requirement: Señal de producción
Mientras un túnel de producción está abierto, yoby SHALL señalarlo en rojo en el control, en los tabs que abrió en la ventana de kitty del workspace y en la lista del manager, y quitar la señal al cerrarlo. SHALL señalarlo aunque el comando que lo abría se corte. En los tabs, también los que se abran después y los de los worktrees, la señal SHALL depender de un control vivo.

#### Scenario: Abrir y cerrar
- **WHEN** el control de `api-fix` está abierto y el usuario abre y después cierra `pedidos`, de producción
- **THEN** los tabs de la ventana se pintan de rojo en 5 s y vuelven a su color en 5 s

### Requirement: Cerrar un túnel
`yoby tunnel down <ws> <túnel>` SHALL terminar el túnel y cerrar solo su panel. Cerrar el panel a mano SHALL contar como cerrarlo, también sin un control vivo. Cerrar uno que no está abierto SHALL terminar con código 0 y decirlo.

#### Scenario: Cerrar uno de dos
- **WHEN** `pedidos` y `panel` están abiertos y el usuario ejecuta `yoby tunnel down api-fix pedidos`
- **THEN** el 15432 deja de escuchar, y `panel` sigue abierto

#### Scenario: Cerrado a mano y apagado después
- **WHEN** sin un control vivo, el usuario cierra el panel de `panel`, ejecuta `yoby workspace stop api-fix` y vuelve a abrirlo con el control
- **THEN** `panel` sigue cerrado

### Requirement: Túnel cuya declaración cambió
Un túnel abierto SHALL seguir en `tunnel list` y en el control, y poder cerrarse, aunque el proyecto ya no lo declare. SHALL contar como de producción si lo es en la declaración o lo era al abrirlo.

#### Scenario: Quitarlo del proyecto
- **WHEN** `pedidos`, de producción, está abierto y el usuario lo borra de `tunnels.toml`
- **THEN** el control lo sigue mostrando en rojo, y `yoby tunnel down api-fix pedidos` lo cierra

### Requirement: Listar los túneles
`yoby tunnel list <ws> [--json]` SHALL listar los túneles declarados con su puerto, su destino, si son de producción y su estado: cerrado, conectando, abierto, reintentando (con el código del último corte) o por reabrir. Con el workspace apagado SHALL listarlos cerrados.

#### Scenario: Bastión caído
- **WHEN** el bastión de `pedidos` no responde y el túnel sigue intentando
- **THEN** `tunnel list` lo muestra reintentando, con el código del último intento

### Requirement: Sesión necesaria para un túnel
`tunnel up` y `tunnel down` MUST fallar con `workspace.not_running` si el contenedor no está en marcha, y `tunnel up` con `tunnel.no_session` si ninguna terminal está conectada a la sesión del workspace. SHALL excluirse con los demás comandos que cambian el workspace solo mientras abren o cierran el panel, y funcionar igual en un target remoto.

#### Scenario: Sin ventana
- **WHEN** `api-fix` está en marcha sin ninguna terminal conectada y el usuario ejecuta `yoby tunnel up api-fix panel`
- **THEN** falla con código 1 y `tunnel.no_session`, y sugiere `yoby open api-fix`

### Requirement: Volver a abrir los túneles
Con un control vivo, los túneles que estaban abiertos cuando el contenedor se detuvo, aunque después arranque el mismo, o se recreó SHALL abrirse solos cuando la sesión vuelve a tener una terminal. Los de producción MUST NOT abrirse solos: el control SHALL decir que estaban abiertos y ofrecer abrirlos, con su confirmación.

#### Scenario: Apagar y volver a abrir
- **WHEN** `panel` está abierto y el usuario ejecuta `yoby workspace stop api-fix` y después `yoby open api-fix`
- **THEN** `panel` se abre solo cuando la sesión tiene una terminal

#### Scenario: Panel de una sesión anterior
- **WHEN** zellij restaura el panel de `pedidos`, de producción, de una sesión terminada, y el usuario pulsa `⏎` en él
- **THEN** no se abre ningún túnel, y el panel dice que se abra con `yoby tunnel up`

#### Scenario: Recrear con dos abiertos
- **WHEN** `panel` y `pedidos`, de producción, están abiertos, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** `panel` se abre solo, y el control dice que `pedidos` estaba abierto
