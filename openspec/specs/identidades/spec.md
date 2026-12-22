# identidades Specification

## Purpose

Aísla las credenciales SSH de cada perfil de identidad: un agente dedicado por perfil, cargado solo con sus llaves, de modo que yoby nunca use otra llave del usuario para actuar en nombre de un perfil.

## Requirements

### Requirement: Agente del perfil en la máquina actual
Para usar el perfil `<p>` en la máquina actual, yoby SHALL usar un `ssh-agent` dedicado, con su propio socket `agent-local.sock` en `<raíz>/user/ssh-agents/<p>/`, cargado solo con las llaves que `local.toml` declara para `<p>`. yoby SHALL comprobar, cargar, clonar con y detener ese agente por su propio socket, nunca por `agent.sock`, que es el enlace simbólico relativo a la publicación vigente. MUST NOT usar `<raíz>/user/identities/<p>/agent/`.

#### Scenario: Agente con las llaves del perfil
- **WHEN** `local.toml` declara `keys = ["~/.ssh/cliente"]` para `cliente` y el usuario ejecuta `yoby open api-fix` en la máquina actual
- **THEN** el agente de `<raíz>/user/ssh-agents/cliente/agent-local.sock` contiene solo la llave `~/.ssh/cliente`
- **AND** `agent.sock` es un enlace simbólico relativo dentro de esa carpeta

#### Scenario: Clonado temporal sin publicación
- **WHEN** no existe `agent.sock` de `cliente` y el usuario ejecuta `yoby workspace create web-fix` con un repositorio por clonar
- **THEN** al terminar, `agent.sock` sigue sin existir

#### Scenario: Publicación de otro host
- **WHEN** en `server`, `agent.sock` de `cliente` apunta al reenvío de una ventana abierta desde la laptop, y en `server` el usuario ejecuta `yoby open api-fix` y después cierra la ventana de la laptop
- **THEN** el `open` local arranca su propio agente en `agent-local.sock`, y la ventana local sigue pudiendo usar el agente después de cerrar la de la laptop

#### Scenario: Clonado temporal con la publicación de otro host
- **WHEN** en `server`, `agent.sock` de `cliente` apunta al reenvío de una ventana abierta desde la laptop, y en `server` el usuario ejecuta `yoby workspace create web-fix` o `yoby lane open api-fix fix-1` con un repositorio por clonar
- **THEN** el clonado usa el agente propio de `server` con la llave de su `local.toml`, y `agent.sock` sigue apuntando al reenvío de la laptop

#### Scenario: Carpeta vieja del agente reemplazada desde el contenedor
- **WHEN** `<raíz>/user/identities/cliente/agent` es un enlace simbólico hacia una carpeta testigo del target que yoby no usa, y yoby usa el perfil `cliente`
- **THEN** los nombres, el contenido y los enlaces de la carpeta testigo no cambiaron

### Requirement: Agente vivo reutilizado
Si el socket propio del agente del perfil ya responde y es un agente sin vencimiento cuya carga de llaves terminó, yoby SHALL usarlo tal como está, sin cargar llaves ni pedir passphrase, y un comando MUST NOT detenerlo al terminar. La única excepción es la última ventana que lo usa (requisito «Agente del perfil mientras haya ventanas»).

#### Scenario: Agente temporal huérfano
- **WHEN** `yoby workspace create web-fix` arrancó el agente temporal de `cliente`, cargó las llaves y murió con `kill -9` durante el clonado, y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby detiene ese agente, arranca uno sin vencimiento y pide la passphrase

#### Scenario: Agente ya iniciado
- **WHEN** ya hay un agente del perfil respondiendo, con sus llaves cargadas, y yoby usa ese perfil en un comando que no es una ventana
- **THEN** yoby no inicia otro agente y, al terminar, el agente sigue respondiendo

### Requirement: Agente temporal
Si un comando inicia el agente de un perfil, SHALL detenerlo y eliminar su socket al terminar, tanto si tiene éxito como si falla. La excepción es un `yoby open` que termina bien: ese agente queda para las ventanas (requisito «Agente que deja yoby open»).

#### Scenario: Comando que termina con error
- **WHEN** yoby inicia el agente del perfil para clonar y el clonado falla
- **THEN** al terminar el comando no queda ningún proceso de ese agente ni su socket

#### Scenario: Falla después de clonar
- **WHEN** no hay agente de `cliente` en marcha, `yoby open api-fix` lo arranca, clona bien un repositorio y después falla al levantar el contenedor
- **THEN** el repositorio clonado se conserva, y al terminar no queda ningún proceso de ese agente ni su socket

#### Scenario: Crear un workspace
- **WHEN** no hay agente de `cliente` en marcha y el usuario ejecuta `yoby workspace create api-fix` con el perfil `cliente`
- **THEN** al terminar el comando no queda ningún proceso de ese agente ni su socket

### Requirement: Perfil sin llaves utilizables
Un comando que necesita el perfil `<p>` MUST fallar con código 1 sin modificar nada si `local.toml` no declara llaves para `<p>`, con el código de error `identity.no_keys` y la indicación de declararlas, o si alguna llave declarada no existe, indicando su ruta.

#### Scenario: Perfil sin llaves en esta máquina
- **WHEN** el catálogo tiene la identidad `cliente`, `local.toml` no declara `[identities.cliente]`, y el usuario crea un workspace con `cliente`
- **THEN** el comando falla con código 1 y `error.code` vale `identity.no_keys`
- **AND** no se modifica el catálogo ni ninguna carpeta

### Requirement: Passphrase de las llaves
Si una llave tiene passphrase, yoby SHALL dejar que `ssh-add` la pida en la terminal del usuario, solo al arrancar el agente: mientras el agente siga en marcha, ni otro `open`, ni las ventanas, ni las reconexiones la SHALL pedir otra vez. Sin terminal, un comando que necesita clonar MUST fallar con un mensaje que indique que la llave necesita su passphrase. yoby MUST NOT abrir ventanas gráficas para pedirla.

#### Scenario: Llave con passphrase sin terminal
- **WHEN** la llave del perfil tiene passphrase, falta un repositorio por clonar y el comando se ejecuta sin terminal
- **THEN** el comando falla con código 1 e indica que la llave necesita su passphrase
- **AND** no se abre ninguna ventana

#### Scenario: Segunda apertura con el agente vivo
- **WHEN** hay una ventana de `cliente` abierta y el usuario ejecuta `yoby open web-fix`, también de `cliente`, en el mismo target
- **THEN** yoby no pide la passphrase

### Requirement: Solo las llaves del perfil
Las conexiones SSH que yoby hace en nombre del perfil `<p>` MUST autenticarse solo con las llaves de su agente: ni con los archivos de llaves por defecto del usuario, ni con los `IdentityFile` de su configuración SSH, ni con su agente principal. SHALL verificar el host con el `known_hosts` del usuario, sin desactivar la verificación.

#### Scenario: Llave personal autorizada y llave del perfil no
- **WHEN** el servidor git autoriza la llave por defecto del usuario (`~/.ssh/id_ed25519`) pero no la del perfil, y yoby clona con el perfil
- **THEN** el clonado falla por autenticación

#### Scenario: Llave del perfil autorizada
- **WHEN** el servidor git autoriza la llave del perfil y yoby clona con el perfil
- **THEN** el clonado termina bien

#### Scenario: Host desconocido sin terminal
- **WHEN** el host del servidor git no está en el `known_hosts` del usuario y el comando se ejecuta sin terminal
- **THEN** el clonado falla y el host no se agrega a `known_hosts`

### Requirement: Largo de la ruta del socket
Si la ruta del socket en el que escucha el agente de un perfil (en la máquina actual, `agent-local.sock`, no el enlace `agent.sock`) supera los 107 bytes, yoby MUST fallar con código 1 sin modificar nada, indicando la ruta y sugiriendo una raíz más corta para el target.

#### Scenario: Raíz demasiado larga
- **WHEN** la raíz del target hace que la ruta de `agent-local.sock` supere los 107 bytes, aunque la de `agent.sock` no los supere
- **THEN** el comando falla con código 1, indica la ruta y sugiere configurar `root` en el target

### Requirement: Agente del perfil para un target remoto
Para clonar o para una ventana con el perfil `<p>` en un target remoto, yoby SHALL usar un `ssh-agent` dedicado en la máquina actual, fuera de toda raíz de yoby, cargado solo con las llaves que `local.toml` declara para `<p>`, con las mismas reglas de agente vivo, agente temporal, carga interrumpida y passphrase que en la máquina actual. Ese agente lo comparten las ventanas de `<p>` en todos los targets remotos.

#### Scenario: Clonar en un servidor
- **WHEN** `local.toml` declara `keys = ["~/.ssh/cliente"]` para `cliente`, falta un repositorio de `api-fix` en el target remoto `server`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el repositorio se clona en `server` autenticándose solo con la llave `~/.ssh/cliente`
- **AND** la llave privada no se copió a `server`

### Requirement: Largo del socket del agente para un target remoto
Para un target remoto, la regla del largo de la ruta del socket SHALL aplicarse al socket del agente en la máquina actual, no a la raíz del target, y el mensaje SHALL sugerir una carpeta de ejecución (`XDG_RUNTIME_DIR`) más corta en lugar de otra raíz.

#### Scenario: Raíz larga en un servidor
- **WHEN** la raíz de yoby de `server` haría que `agent-local.sock` superara los 107 bytes, el socket del agente en la laptop no los supera, y el usuario ejecuta `yoby open api-fix` con repositorios por clonar
- **THEN** el comando termina con código 0 y los repositorios quedan clonados

#### Scenario: Socket del host demasiado largo
- **WHEN** `XDG_RUNTIME_DIR` en la laptop hace que el socket del agente de `cliente` supere los 107 bytes, y el usuario ejecuta `yoby open api-fix` sobre un workspace de `server` con repositorios por clonar
- **THEN** el comando falla con código 1, indica la ruta del socket y sugiere un `XDG_RUNTIME_DIR` más corto, sin sugerir otra raíz

### Requirement: Reenvío del clonado
Para clonar en un target remoto, yoby SHALL hacer accesible el agente del perfil en un socket fuera de toda carpeta que un contenedor de yoby monte, solo mientras clona. Al terminar el clonado, tanto si tiene éxito como si falla, ese socket MUST NOT existir en el target, y el clonado MUST NOT publicar nada en `<raíz>/user/ssh-agents/<p>/` de ese target; solo puede crearla vacía si falta.

#### Scenario: Después de clonar
- **WHEN** no hay ventanas de `cliente` en `server` y yoby clona un repositorio en `server` con el perfil `cliente`
- **THEN** al terminar no queda en `server` ningún socket del reenvío del clonado
- **AND** el clonado no agregó nada en `<raíz>/user/ssh-agents/cliente/` de `server`

#### Scenario: Agente local del servidor
- **WHEN** en `server` el yoby local tiene publicado el agente de `cliente` en `<raíz>/user/ssh-agents/cliente/agent.sock` y desde la laptop el usuario abre un workspace de `server` que necesita clonar
- **THEN** el clonado no cambia a qué agente apunta `agent.sock`

#### Scenario: Contenedor durante el clonado
- **WHEN** el contenedor de otro workspace de `server` está en marcha mientras yoby clona con el perfil `cliente`
- **THEN** ninguna carpeta que ese contenedor monta contiene el socket del reenvío del clonado

### Requirement: Un agente del perfil compartido en el host
Dos comandos de yoby que usan a la vez el agente del perfil `<p>` en la máquina actual MUST NOT interferirse: ninguno SHALL detener el agente mientras el otro lo usa, y los dos SHALL autenticarse solo con las llaves de `<p>`.

#### Scenario: Dos clonados del mismo perfil a la vez
- **WHEN** el usuario abre `api-fix` en `server` y `web-fix` en `otro`, los dos con el perfil `cliente` y con repositorios por clonar, al mismo tiempo
- **THEN** los dos comandos terminan con código 0 y sus repositorios quedan clonados
- **AND** al cerrar las ventanas de los dos, no queda el agente que yoby arrancó para ellos

### Requirement: Verificación del host al clonar en un target remoto
Al clonar en un target remoto, el servidor git SHALL verificarse con el `known_hosts` del usuario en ese target, sin desactivar la verificación y sin agregar hosts.

#### Scenario: Host desconocido en el servidor
- **WHEN** el servidor git está en el `known_hosts` de la laptop pero no en el del usuario en `server`, y yoby clona en `server`
- **THEN** el clonado falla y el host no se agrega al `known_hosts` de `server`

### Requirement: Agente que deja yoby open
Una ventana es un `yoby attach <ws>` o un `yoby open <ws> --here`, mientras dura. Si las llaves del perfil `<p>` se pudieron cargar, `yoby open <ws>` SHALL dejar en marcha el agente de `<p>` en la máquina que ejecuta yoby, sin vencimiento de llaves, y lo SHALL sostener hasta que la ventana que lanzó tome su propia referencia o venza un plazo de 30 s. En la máquina actual, el agente SHALL publicarse en `agent.sock` al quedar listo y seguir publicado solo mientras alguna referencia lo sostenga.

#### Scenario: Push desde la ventana
- **WHEN** el proyecto de `api-fix` tiene un repositorio `git@github.com:…` cuya llave autorizada es la del perfil, el usuario ejecuta `yoby open api-fix` y, en la ventana, `git push`
- **THEN** el push se autentica con la llave del perfil y termina bien

#### Scenario: Recrear con una ventana abierta
- **WHEN** hay una única ventana conectada a `api-fix`, con el agente de `cliente` en marcha, y desde otra terminal el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** la ventana anterior se cierra, yoby no pide la passphrase, y en la ventana nueva `ssh-add -l` muestra la llave del perfil

#### Scenario: Ventana que no llega a conectarse
- **WHEN** no hay otras ventanas de `cliente`, `yoby open api-fix` arranca el agente y la terminal lanzada termina antes de ejecutar `yoby attach`
- **THEN** a más tardar 30 s después, no queda el agente que arrancó ese `open`
- **AND** el resultado de `open` avisa que la ventana no se conectó

### Requirement: Agente del perfil mientras haya ventanas
El agente del perfil `<p>` SHALL estar publicado en un target mientras haya al menos una ventana conectada a un workspace de `<p>` en ese target, y lo SHALL poder usar cualquier workspace de `<p>` en marcha ahí. Cerrar una ventana MUST NOT cortarlo a las demás. Al terminar la última ventana de `<p>` en un target, yoby SHALL retirar su publicación de ese target, y SHALL detener el proceso del agente si ninguna otra ventana de la máquina que lo ejecuta lo usa.

#### Scenario: Cerrar una de dos ventanas
- **WHEN** hay dos ventanas conectadas a workspaces de `cliente` en el mismo target y el usuario cierra una
- **THEN** en la otra, `ssh-add -l` sigue mostrando la llave del perfil

#### Scenario: Cerrar la última ventana
- **WHEN** el usuario cierra la única ventana conectada a un workspace de `cliente` en el target
- **THEN** no queda el agente de `cliente` que arrancó yoby, y dentro del contenedor `ssh-add -l` no lo encuentra
- **AND** el contenedor y la sesión siguen en marcha

#### Scenario: Otro workspace del mismo perfil
- **WHEN** `api-fix` y `web-fix` usan el perfil `cliente` en el mismo target, los dos contenedores están en marcha y solo `api-fix` tiene una ventana
- **THEN** desde la sesión de `web-fix`, `ssh-add -l` muestra la llave del perfil

#### Scenario: Dos servidores con el mismo perfil
- **WHEN** desde la laptop hay una ventana de `cliente` en `server` y otra en `otro`, y el usuario cierra la de `server`
- **THEN** en `server` ya no está publicado el agente de `cliente`
- **AND** en la ventana de `otro`, `ssh-add -l` sigue mostrando la llave del perfil

### Requirement: Ventana que termina de golpe
Si una ventana termina sin poder limpiar (por ejemplo, con `kill -9`), el siguiente `yoby open` de un workspace del perfil en ese target SHALL quitar de `<raíz>/user/ssh-agents/<p>/` los sockets que no aceptan conexiones y el enlace `agent.sock` roto, y SHALL reutilizar el agente que siga en marcha con todas sus llaves cargadas, sin pedir la passphrase.

#### Scenario: Ventana terminada con kill -9
- **WHEN** la única ventana de `cliente` en el target termina con `kill -9` y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0, sin pedir la passphrase, y `agent.sock` responde con la llave del perfil
- **AND** en `<raíz>/user/ssh-agents/cliente/` no queda ningún socket que rechace conexiones

### Requirement: Carga de llaves interrumpida
Un agente que yoby arrancó y cuya carga de llaves no terminó MUST NOT reutilizarse. El siguiente `yoby open` del perfil SHALL detenerlo, arrancar otro y cargar las llaves, pidiendo la passphrase.

#### Scenario: open cortado mientras pide la passphrase
- **WHEN** `yoby open api-fix` arranca el agente de `cliente`, el proceso muere con `kill -9` mientras `ssh-add` pide la passphrase, y el usuario vuelve a ejecutar `yoby open api-fix`
- **THEN** yoby pide la passphrase, y al terminar el agente tiene la llave del perfil

### Requirement: Agente en las ventanas de un target remoto
Cada ventana conectada a un workspace de un target remoto SHALL publicar, en `<raíz>/user/ssh-agents/<p>/` del target, el agente del perfil que corre en la máquina actual, por una conexión SSH propia que no comparte una conexión maestra. `agent.sock` SHALL apuntar a la publicación más reciente que responda.

#### Scenario: Push desde un servidor
- **WHEN** `api-fix` está en el target remoto `server`, su repositorio es `git@github.com:…` con la llave del perfil autorizada, y el usuario ejecuta `yoby open api-fix` en la laptop y, en la ventana, `git push`
- **THEN** el push termina bien y la llave privada no se copió a `server`

#### Scenario: Dos ventanas en un servidor
- **WHEN** hay dos ventanas conectadas a workspaces de `cliente` en `server` y el usuario cierra la que publicó la última vez
- **THEN** `agent.sock` apunta a la publicación de la otra ventana y `ssh-add -l` sigue mostrando la llave del perfil

### Requirement: Cortes de la conexión de una ventana remota
La conexión que publica el agente de una ventana remota SHALL usar `ServerAliveInterval=15` y `ServerAliveCountMax=3`. Si cae, yoby SHALL reabrirla mientras la ventana siga conectada, sin pedir la passphrase.

#### Scenario: Corte de red
- **WHEN** hay una ventana conectada a `api-fix` en `server`, la red de la laptop cae durante un minuto y vuelve, y la ventana sigue conectada a su sesión
- **THEN** después de la reconexión, `git push` en el workspace termina bien sin que yoby pida la passphrase

### Requirement: Ventana remota cerrada
Al terminar una ventana remota con su conexión viva, su socket MUST NOT quedar en el target y `agent.sock` SHALL apuntar a otra publicación que responda o no existir. Su conexión SHALL terminar en un plazo de 5 s, aunque un proceso del target mantenga abierta una conexión al socket.

#### Scenario: Ventana cerrada en un servidor
- **WHEN** el usuario cierra la única ventana de `cliente` en `server`
- **THEN** en `<raíz>/user/ssh-agents/cliente/` de `server` no queda su socket ni un `agent.sock` hacia él

#### Scenario: Cliente del agente con la conexión abierta
- **WHEN** dentro del contenedor un proceso mantiene abierta una conexión al agente y el usuario cierra la única ventana de `cliente` en `server`
- **THEN** a más tardar 5 s después, ese proceso ya no puede pedir firmas por esa conexión

### Requirement: Ventana sin agente
Si una ventana no puede tener el agente del perfil, SHALL conectarse igual, con un aviso antes de conectar la terminal que diga por qué y cómo resolverlo. Pasa con `yoby attach` sin un agente en marcha, con una ruta de la publicación remota de más de 107 bytes, y con un reenvío remoto que no se puede abrir.

#### Scenario: Attach sin agente
- **WHEN** no hay ningún agente de `cliente` en marcha y el usuario ejecuta `yoby attach api-fix`
- **THEN** la terminal se conecta a la sesión y, antes, yoby avisa que no hay agente y sugiere `yoby open api-fix`

#### Scenario: Reenvío que no se puede abrir
- **WHEN** autenticarse en `server` exige escribir una contraseña y el usuario ejecuta `yoby attach api-fix`
- **THEN** la terminal se conecta a la sesión y, antes, yoby avisa que la ventana queda sin agente

### Requirement: Abrir sin poder cargar las llaves
Un `yoby open` sin nada que clonar que no puede cargar las llaves del perfil, porque no están declaradas o porque tienen passphrase y no hay terminal, SHALL terminar con código 0 y un aviso de que la ventana queda sin agente. El aviso de llaves no declaradas solo SHALL aparecer si el proyecto tiene algún repositorio con URL SSH.

#### Scenario: Abrir sin terminal y sin clonar
- **WHEN** la llave de `cliente` tiene passphrase, no hay agente en marcha, no falta ningún repositorio y el usuario ejecuta `yoby open api-fix --json` sin terminal
- **THEN** el comando termina con código 0 y trae un aviso de que la ventana queda sin agente

#### Scenario: Proyecto solo con HTTPS
- **WHEN** `local.toml` no declara llaves para `cliente`, todos los repositorios del proyecto usan HTTPS y no falta ninguno
- **THEN** `yoby open api-fix` termina con código 0 sin avisos sobre llaves
