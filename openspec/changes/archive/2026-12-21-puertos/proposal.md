## Why

Para trabajar con el workspace hay que ver en el navegador de la laptop lo que corre adentro: un Vite, una API, el callback de login de una CLI. Hoy no hay forma de hacerlo sin publicar puertos a mano, y la mayoría de esas aplicaciones escuchan solo en `localhost`, que el ADR-0006 dejó fuera. Es lo que falta para cerrar la interacción del MVP.

## What Changes

- **`yoby forward [--workspace <ws>] <puerto>[:<local>]…`:** reenvía uno o varios puertos del contenedor al `127.0.0.1` de la laptop, en primer plano, hasta que el usuario lo corta. El workspace sale de `--workspace` o de `YOBY_WORKSPACE`, como en `send`.
  - **Remoto:** `ssh -L` hacia la IP del contenedor en su red de Docker, en una conexión propia.
  - **Local:** un proxy TCP de yoby, sin SSH.
- **Puerto local:** sin indicarlo, el mismo; si está ocupado o es menor que 1024, el primero libre hacia arriba hasta 49151. Siempre se muestra la correspondencia, y se avisa si cambió. Un puerto local indicado que está ocupado falla.
- **Aplicaciones que escuchan solo en `localhost`:** yoby arranca un puente `socat` dentro del contenedor, como su usuario, y lo detiene al terminar.
- **Cambios y cortes:** `forward` mira el contenedor y sus puertos cada pocos segundos. Si la app arranca después o cambia de dirección, ajusta el puente; si el contenedor se recrea con otra IP o se corta la conexión, rearma los puentes y reconecta solo, con los mismos puertos locales.
- **`yoby forward --list`:** los puertos que escuchan en el contenedor y su alcance.
- **Imagen:** suma `socat` y se publica `experience-v4`.

## Non-goals

- Reenvío en segundo plano y reenvío automático de los puertos que aparecen.
- Servicios de compose distintos del contenedor del workspace y túneles de salida hacia un bastión.
- Puertos UDP.
- Escuchar en otra interfaz que no sea `127.0.0.1` del host.
- Las sesiones de las lanes, que están congeladas (las lanes comparten el contenedor, así que sus puertos se reenvían igual).

## Capabilities

### New Capabilities
- Ninguna.

### Modified Capabilities
- `interaccion`: suma el reenvío de puertos.

## Impact

- **Código:**
  - `internal/cli` y `internal/commands`: el comando `forward`.
  - Núcleo puro en `internal/interaction`: leer `/proc/net/tcp`, elegir el puerto local y armar el puente.
  - `internal/sys/docker`: la IP del contenedor en su red, en `ContainerInfo`.
  - `internal/sys/remote`: los argumentos de `ssh -L`. En `internal/sys`, el proxy TCP local y la prueba de un puerto libre.
- **Imagen:** `socat` en `experience/Dockerfile`; nueva versión publicada.
- **ADR nuevo:** «Reenvío de puertos» (ADR-0030). Reemplaza en parte la sección «Port forwarding» del ADR-0006.
