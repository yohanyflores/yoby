# ADR-0050: Túneles del workspace

- **Estado:** Aceptado
- **Fecha:** 2026-12-29

## Contexto

Un túnel lleva un puerto del workspace a algo privado, como una base detrás de un bastión. El [ADR-0006](./0006-interaccion-entre-host-y-workspace.md) lo hacía un proceso supervisado por el binario de yoby, y el [ADR-0045](./0045-control-del-workspace.md), un panel de zellij. Hoy el usuario los abre con scripts de `ssh`. Las pruebas están en la [exploración](../exploraciones/servicios-y-tuneles/README.md).

## Opciones Consideradas

1. **Un proceso en segundo plano**, supervisado por yoby dentro del contenedor — No ocupa pestañas y no depende de la sesión / no se ve, y no puede preguntar nada.
2. **Una pestaña `túneles` de zellij, con un panel por túnel** — La salida está a la vista y `ssh` puede preguntar en su panel / necesita un cliente conectado para abrirse, y se puede cerrar sin querer.

## Decisión

Elegimos la **opción 2**, por decisión del usuario.

- **Dónde se declaran:** `projects/<id>/tunnels.toml`, una tabla por túnel. Hay tres formas: un SSH que arma yoby; un destino que el workspace alcanza directo, como un servicio suyo, que yoby sirve con `socat`; o un comando del usuario.

  ```toml
  [tunnels.pedidos]
  via = "deploy@bastion.example.com"   # [usuario@]host[:puerto]
  to = "db.interna:5432"               # visto desde el bastión
  port = 15432                         # puerto en el workspace
  production = true

  [tunnels.pedidos-local]
  to = "postgres:5432"                 # sin via: directo, un servicio del workspace
  port = 15432                         # el mismo puerto: es una alternativa

  [tunnels.panel]
  command = ["bash", "scripts/tunel.sh"]   # corre en el repositorio principal, en primer plano
  port = 18080
  ```

- **Dónde escucha:** en `127.0.0.1:<port>` del contenedor. Desde el host se llega con `yoby forward`.
- **Un puerto, varios destinos:** los túneles que comparten `port` son alternativas, y solo uno está abierto. Abrir otro lo reemplaza, sin volver nunca solo al anterior. La aplicación queda fija en un puerto, y el reenvío al host lleva siempre al que está abierto. Cambia el destino, no las credenciales.
- **Un envoltorio fijo**, como el de las tareas ([ADR-0047](./0047-tareas-en-tabs-de-zellij.md)), corre el comando, lo vuelve a correr cuando se corta, con una espera de 1 a 30 s, y anota lo que pasa en el contenedor. Los valores van como argumentos, nunca como texto de shell. Abrir no cambia el tab con foco.
- **Un comando propio** debe quedarse en primer plano y terminar cuando pierde la conexión: yoby solo ve si el proceso vive y si el puerto escucha.
- **Abierto de verdad:** el envoltorio vive y el puerto escucha. Vale igual para las tres formas. Uno directo escucha aunque su servicio esté apagado, así que yoby dice además el estado del servicio.
- **Llaves:** solo el agente del perfil ([ADR-0035](./0035-agente-ssh-en-el-workspace.md)). El `ssh` que arma yoby usa un archivo de configuración generado, con la base del [ADR-0011](./0011-configuracion-ssh-generada-por-perfil.md): ni llaves del contenedor ni su `~/.ssh/config`, sin conexión maestra y con plazos. Lo que el bastión pregunte además de la llave, como un segundo factor, lo responde el usuario en el panel y yoby no lo guarda. Desde el cliente no se puede distinguir de un bastión que pide una contraseña por esa vía, y se acepta: la escribe el usuario a la vista. Sin una ventana abierta no hay agente, así que un túnel cortado espera a la próxima.
- **Clave del bastión:** se toma del `known_hosts` del target cada vez que se abre un túnel, en un archivo aparte del de los servidores Git. Si el target la tiene, solo valen las suyas. Si falta, `ssh` la pregunta en el panel y la recuerda en el contenedor.
- **Un panel de una sesión anterior no abre nada.** zellij guarda los paneles de una sesión terminada, suspendidos hasta un ⏎. El envoltorio recibe la instancia de la sesión en que `up` lo abrió y, en otra, solo lo dice: un ⏎ no se salta la confirmación.
- **Producción:** abrirlo pide confirmación siempre, y nunca se reabre solo. Cuenta como de producción si lo es en la declaración o lo era al abrirlo. Mientras está abierto se señala en rojo en el control, en los tabs de kitty del workspace y en la lista del manager. Si su puerto se reenvía al host, el control además lo notifica: un programa del host no puede saber que cambió de base.
- **Cuáles están abiertos** queda en `.yoby/tunnels.json` del target, fuera del alcance del contenedor, con el **arranque** del contenedor en que se abrieron: su id y la hora en que arrancó, porque apagar y encender conserva el id y mata los paneles. `up` lo escribe antes de abrir el panel, así que un corte nunca deja uno de producción sin señal. En el mismo arranque, un túnel sin panel se cerró a mano y sale del registro; yoby lo comprueba también antes de apagar o recrear. En otro arranque queda por reabrir: el control reabre los que no son de producción. El manager señala producción solo con los del arranque actual, sin entrar al contenedor.

Reemplaza en parte el ADR-0006, la sección «Túneles de salida»: el supervisor, `switch` y la llave dedicada.

## Consecuencias

- **Positivas:** el error de un túnel se lee donde ocurre. Un bastión que pide un código funciona, porque `ssh` tiene una terminal. Los scripts que ya existen sirven sin cambios.
- **Negativas / Trade-offs:** hace falta una sesión con un cliente conectado. Sin el control (por ejemplo, en ghostty), nada reabre un túnel ni pinta los tabs. La señal del manager puede tardar en apagarse si el panel se cierra a mano sin un control vivo: se equivoca hacia el lado seguro.
