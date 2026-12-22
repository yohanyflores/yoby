# ADR-0030: Reenvío de puertos

- **Estado:** Aceptado
- **Fecha:** 2026-12-20

## Contexto

El [ADR-0006](./0006-interaccion-entre-host-y-workspace.md) fijó `yoby forward` con `ssh -L` hacia la IP del contenedor en remoto y un proxy TCP directo en local, siempre en el loopback del host y sin recrear el contenedor. Dejó tres cosas abiertas o mal resueltas para el uso diario:

- Las aplicaciones que escuchan solo en `127.0.0.1` dentro del contenedor quedaron fuera. Es el caso por defecto de Vite, de muchos servidores de desarrollo y de los callbacks de login de varias CLI.
- «Detecta conflictos de puerto» no dice qué pasa con un puerto local ocupado, ni con uno privilegiado (por debajo de 1024).
- No dice cuánto dura un reenvío, qué pasa si se corta la conexión o si se recrea el contenedor, ni cómo se relaciona con la exclusión del workspace del [ADR-0024](./0024-modelo-de-uso-y-concurrencia.md).

Además, el [ADR-0023](./0023-yoby-en-el-target-remoto.md) hace que todo lo del target pase por la copia de yoby del target, y yoby no publica puertos en el compose del workspace: el destino es la IP del contenedor en su red de Docker, que el host Linux alcanza sin publicar nada.

## Opciones Consideradas

Para las aplicaciones que escuchan solo en `localhost`:

1. **Dejarlas fuera** (como el ADR-0006) — Nada nuevo / el usuario tiene que acordarse de `--host 0.0.0.0` en cada herramienta, y algunas no lo permiten.
2. **Un puente por `docker exec -i` sobre el mismo SSH**, un proceso por conexión — No toca la imagen / cada conexión TCP es un `docker exec` y, en remoto, un canal SSH con un comando; un navegador abre decenas de conexiones.
3. **Un puente `socat` dentro del contenedor**, que escucha en la IP del contenedor y reenvía a `127.0.0.1` — Un solo proceso por puerto y el reenvío sigue siendo `ssh -L` o el proxy local / suma `socat` a la imagen y yoby tiene que arrancarlo y detenerlo.

Para un puerto local ocupado:

1. **Fallar** — Predecible / obliga a elegir otro a mano cada vez.
2. **Buscar uno libre** y mostrar la correspondencia — Funciona siempre / cambia el origen de la aplicación (callbacks de OAuth y lo que dependa del origen exacto).

## Decisión

Elegimos **la opción 3** para `localhost` y **buscar uno libre** para el puerto local, salvo que el usuario lo indique.

```mermaid
flowchart LR
    subgraph H["Host personal"]
        NAV["navegador"]
        Y["yoby forward"]
    end
    subgraph T["Target"]
        SSHD["sshd"]
        subgraph C["Contenedor (IP en su red de Docker)"]
            S["socat (solo si la app escucha en localhost)"]
            APP["app"]
        end
    end
    NAV -->|"127.0.0.1:local"| Y
    Y -->|"remoto: ssh -L, conexión propia"| SSHD
    SSHD -->|"IP:puerto"| S
    Y -.->|"local: proxy TCP"| S
    S -->|"127.0.0.1:puerto"| APP
```

### El comando

- `yoby forward [--workspace <ws>] <puerto>[:<local>]…` reenvía uno o varios puertos y corre **en primer plano** hasta que el usuario lo corta. No hay modo en segundo plano: dura lo que dura la terminal donde corre.
- El destino es siempre `<IP del contenedor>:<puerto>`, con la IP observada en la red del proyecto de compose del workspace. No se publican puertos ni se recrea el contenedor.
- **Remoto:** un solo `ssh -N -a -o ControlPath=none -o ExitOnForwardFailure=yes` con un `-L 127.0.0.1:<local>:<IP>:<puerto>` por cada puerto, en una conexión propia (regla de conexiones del ADR-0006), con `ServerAliveInterval` para notar una conexión muerta. Las conexiones del protocolo con el target, también la maestra, llevan los mismos *keepalives*. La IP y los puertos se validan como dirección y números antes de armar los argumentos.
- **Local:** un proxy TCP en el mismo proceso de yoby, de `127.0.0.1:<local>` a `<IP>:<puerto>`, sin SSH.
- Escucha **solo en `127.0.0.1`** del host. Nunca en todas las interfaces.

### Puerto local

- Sin indicarlo, el puerto local es el mismo del contenedor, si es 1024 o mayor y está libre en `127.0.0.1`.
- Si no, yoby busca hacia arriba, desde el siguiente (o desde 1024), el primer puerto libre hasta 49151, el final del rango de usuario. Un puerto alto ocupado, sin lugar arriba, falla.
- Los puertos locales **indicados** (`5173:15173`) se asignan antes que los automáticos, y si están ocupados el comando falla. Nunca se cambia uno que el usuario eligió.
- Siempre muestra la correspondencia (`5173 → 127.0.0.1:5174`), también en la salida estructurada. Si el puerto cambió, avisa que un callback de OAuth atado al puerto puede fallar.

### Puente para `localhost`

- yoby lee `/proc/net/tcp` y `/proc/net/tcp6` del contenedor, con un `docker exec` como su usuario, para saber en qué dirección escucha cada puerto. Distingue cuatro alcances: todas las interfaces (`0.0.0.0`, `::`), la IP del contenedor, solo `localhost` (`127.0.0.1`, `::1`) y otra dirección (por ejemplo, `127.0.0.2`), que `forward` no alcanza y solo informa.
- Si el puerto escucha solo en `127.0.0.1` o `::1`, yoby arranca dentro del contenedor, como su usuario y en un grupo de procesos propio, `socat TCP-LISTEN:<puerto>,bind=<IP>,fork,reuseaddr TCP:127.0.0.1:<puerto>` (o hacia `[::1]`). Al terminar `forward` detiene el grupo entero, también las conexiones ya abiertas, con una orden que funciona en el `sh` de la imagen (`kill -TERM -<pgid>`).
- yoby identifica sus puentes por su línea de comandos exacta, la que él genera, en la misma observación de los puertos, y descuenta su escucha antes de decidir dónde escucha la aplicación. Si hay que cambiar el destino o ya no hace falta, lo detiene; nunca reutiliza un puente, tampoco uno que quedó de un `forward` cortado de golpe. Así el destino del puente es siempre el que yoby acaba de observar. Un `socat` del usuario con otras opciones u otro destino es una aplicación más: nunca se detiene. Antes de detener un puente se vuelve a comparar su línea de comandos, y si no termina no se arranca otro encima.
- yoby vuelve a mirar los puertos cada pocos segundos, mientras reenvía. Si la aplicación aparece, cambia de dirección o deja de escuchar, arranca, cambia o quita el puente. Así una aplicación que arranca después funciona sin relanzar `forward`, sin depender de lo que `ssh` imprima.
- Un puente que quedó vivo porque `forward` murió sin poder detenerlo es un proceso del usuario del contenedor que escucha en la IP del contenedor: no da ningún poder nuevo, muere con el contenedor y lo reemplaza el siguiente `forward` del mismo puerto.
- `socat` viene en la imagen de experiencia. Con una imagen que no lo trae, `forward` falla antes de reenviar si algún puerto necesita el puente al empezar, con un error que sugiere `yoby experience upgrade` con el workspace (y `--target`, si corresponde). Si la necesidad aparece después, avisa lo mismo y sigue reenviando.
- `forward` da por listo un puerto solo cuando escucha de verdad: el puerto local acepta conexiones y, si hay puente, `/proc/net/tcp` muestra su escucha en la IP del contenedor.

### Duración, cambios y exclusión

- `forward` observa el contenedor cada pocos segundos por la misma conexión con el target. Si cambia de ID o de IP, deja de mandar conexiones nuevas a la dirección anterior, rearma los puentes y relanza el transporte hacia la nueva. No espera a que falle una conexión: una IP vieja puede quedar asignada a otro contenedor.
- Si la conexión con el target se corta, reconecta con una espera creciente y un tope, y vuelve a observar todo. No es un error: se informa y se sigue. Cada observación y cada intento de reconexión tienen un plazo, para que un Docker o una conexión que no contestan no retengan la exclusión. Establecer la conexión SSH queda fuera de ese plazo: todavía no hay exclusión tomada, y Ctrl+C la corta. Mientras no hay un contenedor observado no se reenvía nada: en remoto se termina el `ssh -L`, y al volver se toman los mismos puertos locales.
- Si el workspace o su contenedor dejan de existir, `forward` sigue intentando con la espera tope hasta que el usuario lo corta. No hay un plazo que lo termine solo.
- `forward` toma la exclusión del workspace **solo** para observar el contenedor al empezar y para arrancar o cambiar puentes, y la suelta enseguida. Retenerla horas bloquearía `open`, `send` y los demás comandos del workspace. Mirar los puertos y el contenedor cada pocos segundos es solo lectura, como `attach`, y no la toma.
- Al cortarlo, `forward` detiene los puentes que arrancó por la conexión con el target que mantiene abierta, con un plazo corto, antes de cerrarla. Como Ctrl+C también puede terminar el `ssh` de esa conexión, si la limpieza falla abre una conexión nueva con el mismo plazo, comprueba que el contenedor es el mismo y detiene los puentes. Si el target no responde, avisa y sale igual.
- `yoby forward --list` muestra los puertos que escuchan en el contenedor y su alcance, sin reenviar nada ni tomar la exclusión.

## Consecuencias

- **Positivas:** las aplicaciones de desarrollo funcionan sin configurar su dirección. El usuario nunca tiene que buscar un puerto libre a mano. Un corte de red o un `open --recreate` no obligan a relanzar el reenvío. Nada se publica fuera del loopback del host.
- **Negativas / Trade-offs:** la imagen suma `socat` y una versión nueva. Un puerto local distinto del original rompe lo que dependa del origen exacto, como un callback de OAuth, y solo se avisa. En remoto hay un proceso `ssh` más mientras dura el reenvío, y mirar cada pocos segundos es un `docker exec` por la conexión con el target. Un puente huérfano puede quedar vivo hasta que se recree el contenedor o el siguiente `forward`. Dos `forward` del mismo puerto del mismo workspace se quitan el puente uno al otro: no se corrompe nada, pero las conexiones se cortan. Cualquier proceso del host puede conectarse al puerto local mientras dura el reenvío, igual que con cualquier servidor de desarrollo local. `::` con `IPV6_V6ONLY` se ve igual que `::` sin él en `/proc/net/tcp6`: se trata como todas las interfaces, y una app así no se alcanza por IPv4.
- **Cookies:** los navegadores no separan las cookies por puerto. Al abrir `127.0.0.1:<local>`, la aplicación del contenedor recibe las cookies que el navegador tiene para `127.0.0.1`, también las de otras aplicaciones locales en otros puertos, incluso `HttpOnly`. Pasa con cualquier servidor de desarrollo local; la diferencia es que acá la aplicación corre en el contenedor, que el modelo de amenaza trata como atacante. Se acepta porque solo ocurre cuando el usuario reenvía el puerto y abre esa página en su navegador, y se documenta. No depende de que el puerto cambie. Quien tenga sesiones valiosas en `127.0.0.1` puede usar otro perfil del navegador para el workspace.
- Reemplaza en parte el [ADR-0006](./0006-interaccion-entre-host-y-workspace.md), sección «Port forwarding»: suma el puente para `localhost`, la elección del puerto local y la duración en primer plano. Los servicios de compose y los túneles de salida siguen como los dejó el ADR-0006, fuera de este cambio.
