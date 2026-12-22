# ADR-0035: Agente SSH en el workspace

- **Estado:** Aceptado
- **Fecha:** 2026-12-22

## Contexto

El [ADR-0006](./0006-interaccion-entre-host-y-workspace.md) previó que el agente del perfil se publicara en el workspace mientras hubiera workspaces abiertos, con un único proceso dueño por (target, perfil) que rota `agent-N.sock`. Nunca se implementó. Hoy yoby usa el agente solo para clonar y lo detiene al terminar ([ADR-0008](./0008-clonado-de-repositorios.md), [ADR-0023](./0023-yoby-en-el-target-remoto.md)). Dentro del workspace, `git push` y `git pull` por SSH no tienen con qué autenticarse.

Además, el contenedor no tiene `known_hosts`, y sin terminal `ssh` falla con `Host key verification failed` aunque el agente responda. El 2026-12-22, con la imagen de `experience-v6`, se probó montar en solo lectura en `/etc/ssh/ssh_config.d` un `.conf` con `GlobalKnownHostsFile` y las claves filtradas con `ssh-keygen -F`. Funcionó sin imagen nueva, y un servidor que no está en la lista se siguió rechazando.

El alcance es el del [ADR-0024](./0024-modelo-de-uso-y-concurrencia.md). Para la seguridad, el atacante es el contenedor ([ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)).

## Opciones consideradas

Para la vida del agente:

1. **Hasta apagar el workspace.** Ventaja: no depende de la terminal. Desventaja: el contenedor puede pedir firmas sin que nadie mire, horas después de cerrar todo.
2. **Mientras haya una ventana conectada a un workspace del perfil en ese target.** Ventaja: el agente está disponible solo cuando el usuario está presente. Desventaja: con todas las ventanas cerradas, un push falla y se repite al reabrir.

Para el reenvío en remoto:

1. **Un proceso dueño por (target, perfil),** como preveía el ADR-0006, con conteo de referencias. Ventaja: una sola conexión por par. Desventaja: un proceso en segundo plano que hay que lanzar, adoptar y traspasar entre ventanas.
2. **Una conexión por ventana**, con su propio socket en la carpeta del agente. Ventaja: el reenvío vive y se reconecta exactamente lo que vive la ventana, sin procesos aparte. Desventaja: una conexión SSH más por ventana remota.

Para las claves de los servidores Git:

1. **Imagen nueva** con claves conocidas de GitHub y GitLab. Desventaja: no cubre servidores propios, y las claves envejecen dentro de la imagen.
2. **Copiar del `known_hosts` del usuario en el target solo las claves de los servidores del proyecto.** Ventaja: son las mismas claves con las que yoby ya clona, sin imagen nueva. Desventaja: un montaje nuevo, así que cada contenedor se recrea una vez.

## Decisión

Elegimos **mientras haya una ventana**, **una conexión por ventana** y **copiar las claves del `known_hosts` del target**.

### Vida del agente

- Una **ventana** es un `yoby attach <ws>` o un `yoby open <ws> --here`, desde que empieza hasta que termina. Cada ventana sostiene una referencia al agente del perfil en la máquina que la ejecuta. La referencia es un candado compartido que el sistema suelta solo si el proceso muere.
- `yoby open` también toma una referencia, después de la exclusión del workspace y antes del candado del agente. Así, una ventana que se cierra mientras `open` trabaja (por ejemplo, porque `--recreate` reemplaza su contenedor) no detiene el agente que `open` va a dejar. Con `--here`, `open` es la ventana y conserva su referencia. Si lanza una ventana nueva, se la traspasa: le pasa una marca, espera a que la ventana confirme que tomó su propia referencia, con un plazo de 30 s y sin otros candados tomados, y recién entonces suelta la suya. Si la ventana no confirma, `open` suelta la referencia y avisa. Si era la última, el agente se detiene.
- `yoby open` arranca el agente si no responde, sin vencimiento de llaves, y pide la passphrase en ese momento. El agente queda **listo** solo cuando se cargaron todas las llaves. Uno que responde pero no quedó listo (por ejemplo, porque `open` murió mientras pedía la passphrase) se detiene y se arranca otro. Uno listo se reutiliza sin pedir nada. Si `open` falla, detiene el agente que arrancó. Si termina bien, el agente queda para la ventana.
- Al terminar, una ventana suelta su referencia. Si era la última de ese agente, detiene el agente. Cerrar una ventana no corta a las demás.
- Una ventana que muere de golpe no limpia. El siguiente `open` del perfil en ese target quita los sockets muertos y el enlace roto, y reutiliza el agente si sigue listo: así no hay que repetir la passphrase, y la ventana nueva lo vuelve a sostener.
- Los agentes siguen siendo dos, como hoy: el de la raíz para el target local y el del host para los targets remotos. Cada uno tiene sus referencias y pide su passphrase. La **publicación** es por target: se retira cuando se cierra la última ventana del perfil en ese target. El **proceso** del agente es por máquina: el del host lo comparten las ventanas de todos los targets remotos, y se detiene cuando no queda ninguna.
- `workspace create` y `lane open` (que solo funciona en local) no sostienen el agente: su agente sigue siendo temporal (`-t 900`, detenido al terminar), y la ventana de una lane no toma referencia. Como `open`, comprueban, cargan y clonan por el socket propio, y nunca tocan el selector. Un agente temporal nunca queda **listo**: si uno queda huérfano, el siguiente `open` lo reemplaza en vez de adoptar llaves que vencen.

### Publicación en el workspace

- La carpeta `user/ssh-agents/<perfil>/` del target, montada en solo lectura en `/run/yoby/agent` ([ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)), guarda sockets `agent-*.sock`. Son el del agente local (`agent-local.sock`) y uno por cada ventana remota. `agent.sock` es un enlace relativo a uno de ellos: el selector que usa el contenedor.
- yoby comprueba, carga, clona con y detiene el agente local por su propio socket, `agent-local.sock`, nunca por el selector. El selector puede apuntar a la publicación de otro host.
- Cada ventana, al empezar, apunta `agent.sock` a su publicación. Al terminar, si el enlace apunta a la suya, lo apunta a otra publicación que responda o lo quita. Un socket que no acepta conexiones está muerto y se borra. Nunca se borra una publicación viva de otra ventana.
- Esos cambios se hacen en el target, con el candado de la carpeta del agente, y el enlace se reemplaza de forma atómica.

### Reenvío en remoto

- Cada ventana remota abre una conexión propia (`ControlPath=none`, `-a`, `BatchMode=yes`, `ServerAliveInterval=15`, `ServerAliveCountMax=3`, `ExitOnForwardFailure=yes`). La conexión lleva el `-R` del agente del host a `user/ssh-agents/<perfil>/agent-<sufijo>.sock` y, como comando remoto, el servidor del protocolo de la copia de yoby del target ([ADR-0023](./0023-yoby-en-el-target-remoto.md)). Una sesión de ese servidor publica el socket cuando aparece y lo retira cuando la conexión termina. Así, el target limpia aunque el host ya no lo alcance.
- La ventana establece el reenvío antes de conectar la terminal. Si cae, lo reabre con un socket nuevo y una espera creciente con tope, mientras la ventana siga conectada. No vuelve a pedir la passphrase, porque el agente del host sigue vivo.
- **Cierre acotado.** OpenSSH no termina mientras haya canales reenviados abiertos, y el contenedor puede mantener uno abierto contra el socket. Al terminar, la ventana tiene 5 s en total, contados desde que empieza a cerrar. Primero cierra la entrada de la sesión y espera parte de ese plazo; si el `ssh` sigue vivo, lo termina con el resto, primero con SIGTERM y después con SIGKILL. Suelta su referencia en cualquier caso.
- El reenvío del clonado no cambia: sigue en `/tmp/yoby-<uid>/fwd/<id>/`, fuera de toda carpeta montada.

### Claves de los servidores Git

- En cada `open`, yoby toma los hosts de las URLs SSH de los repositorios del proyecto (`[host]:puerto` si el puerto no es 22). Busca cada uno con `ssh-keygen -F` en `~/.ssh/known_hosts` y `~/.ssh/known_hosts2` del usuario en el target. Cada coincidencia se reescribe con el host consultado como único nombre, conservando el marcador (`@cert-authority`, `@revoked`), el tipo y la clave, y sin comentario. Así no pasan al contenedor otros nombres, comodines ni comentarios del `known_hosts`. El resultado va en `workspaces/<id>/ssh/known_hosts`, junto con `yoby.conf`, cuyo `GlobalKnownHostsFile` apunta a ese archivo.
- `workspaces/<id>/ssh/` es parte de la estructura del workspace. Se monta en solo lectura en `/etc/ssh/ssh_config.d` y sus dos archivos se reescriben en cada `open` sin recrear el contenedor, como la identidad de git ([ADR-0027](./0027-identidad-de-git-del-workspace.md)). `lane open` no los toca. El montaje existe aunque no haya hosts SSH, para que la configuración generada no dependa del proyecto.
- yoby no agrega hosts ni acepta claves. Un host que no está en el `known_hosts` del target se avisa, y el usuario lo verifica conectándose una vez desde el target.

## Consecuencias

- **Positivas:**
  - Se puede hacer push y pull por SSH desde el workspace, en local y en remoto, solo con las llaves del perfil.
  - El agente no queda disponible para el contenedor sin una ventana abierta, salvo después de un corte abrupto, hasta el siguiente `open`.
  - Si la ventana sobrevive a un corte de red, el agente vuelve sin reabrirla ni repetir la passphrase. Que la ventana misma sobreviva no depende de este ADR.
  - Ningún proceso en segundo plano: cada reenvío es parte de su ventana.
  - `open` espera, como mucho 30 s, a que la ventana que lanzó se conecte, así que un fallo de la terminal se informa.
- **Negativas / Trade-offs:**
  - Cambia la configuración generada: cada contenedor queda desactualizado y se recrea una vez con `open --recreate`.
  - Un agente huérfano (por ejemplo, tras un `kill -9` de la ventana) sigue disponible en el target local hasta el siguiente `open`, que lo adopta.
  - Con todas las ventanas cerradas, un push desde un agente de código falla.
  - En remoto hay una conexión SSH más por ventana. Si autenticarse en el target exige interacción (contraseña, OTP), el reenvío no puede abrirse, y la ventana queda sin agente y con un aviso.
  - Si la red cae y la ventana se cierra antes de reconectar, el target conserva el enlace a un socket muerto hasta que sshd nota la caída. El siguiente `open` o la siguiente ventana lo corrigen. El proceso del agente en el host sí se detiene.
  - Reemplaza en parte al [ADR-0006](./0006-interaccion-entre-host-y-workspace.md), sección «Agente SSH y credenciales por perfil de identidad»: la publicación por ventana reemplaza al dueño único por (target, perfil) y a la rotación de `agent-N.sock`, y la carpeta es la del ADR-0022. Reemplaza en parte al [ADR-0023](./0023-yoby-en-el-target-remoto.md), «Agente para clonar»: el agente del host ya no se detiene al terminar `open` si quedan ventanas, y `user/ssh-agents/<perfil>/` recibe la publicación persistente.
