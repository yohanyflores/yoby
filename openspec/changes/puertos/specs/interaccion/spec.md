## ADDED Requirements

### Requirement: Reenviar puertos
`yoby forward <puerto>[:<local>]…` SHALL reenviar cada puerto TCP del contenedor del workspace a `127.0.0.1:<local>` del host, en local y en remoto, hasta que el usuario lo corte, y entonces salir con código 0. MUST escuchar solo en `127.0.0.1`, sin publicar puertos ni recrear el contenedor, y SHALL avisar que está listo solo cuando todo escucha. El workspace y el contenedor se eligen como en `send`. Un puerto inválido MUST fallar con código 2 y `forward.invalid_port`.

#### Scenario: Vite en un target remoto
- **WHEN** en el workspace remoto `api-fix` una app escucha en `0.0.0.0:5173` y el usuario ejecuta `yoby forward --workspace api-fix 5173` con el puerto 5173 libre en la laptop
- **THEN** `http://127.0.0.1:5173` en la laptop llega a la app, y el puerto no queda abierto en otras interfaces de la laptop

#### Scenario: Target local
- **WHEN** el workspace está en el target local y el usuario ejecuta `yoby forward 8000` desde su ventana
- **THEN** `127.0.0.1:8000` del host llega al puerto 8000 del contenedor, sin SSH de por medio

#### Scenario: Cortar el reenvío
- **WHEN** el usuario presiona Ctrl+C en la terminal donde corre `yoby forward`, con una conexión del navegador todavía abierta
- **THEN** el reenvío y los puentes que arrancó terminan, también esa conexión, el puerto local queda libre y el comando sale con código 0

#### Scenario: Falla la conexión al empezar
- **WHEN** el usuario ejecuta `yoby forward --json 5173` y `ssh` no logra autenticarse con el target
- **THEN** el comando falla con un error tipado y no escribe la línea de listo

#### Scenario: Puerto mal escrito
- **WHEN** el usuario ejecuta `yoby forward 70000` o `yoby forward abc`
- **THEN** el comando falla con código 2 y `error.code` vale `forward.invalid_port`, sin conectarse

### Requirement: Puerto local del reenvío
Sin local indicado, `forward` SHALL usar el mismo puerto si es 1024 o mayor y está libre en `127.0.0.1`; si no, el primero libre desde el siguiente, o desde 1024, hasta 49151, o fallar con `forward.no_free_port`. Los locales indicados se asignan antes. SHALL mostrar cada correspondencia, y con `--json` una sola línea al quedar listo. Si cambió, SHALL avisar que un callback de OAuth atado al puerto puede fallar. Un local indicado y ocupado MUST fallar con `forward.port_busy`.

#### Scenario: Puerto ocupado en la laptop
- **WHEN** el puerto 5173 de la laptop está ocupado, el 5174 está libre y el usuario ejecuta `yoby forward 5173`
- **THEN** el reenvío queda en `127.0.0.1:5174`, la salida muestra `5173 → 127.0.0.1:5174` y avisa que el puerto cambió

#### Scenario: Puerto privilegiado
- **WHEN** el usuario ejecuta `yoby forward 80` y el puerto 1024 de la laptop está libre
- **THEN** el reenvío queda en `127.0.0.1:1024` y la salida lo muestra con el aviso

#### Scenario: Puerto alto libre
- **WHEN** el usuario ejecuta `yoby forward 50000` y el puerto 50000 de la laptop está libre
- **THEN** el reenvío queda en `127.0.0.1:50000`, sin aviso

#### Scenario: Local indicado antes que el automático
- **WHEN** el 5173 de la laptop está ocupado, el 5174 y el 5175 libres, y el usuario ejecuta `yoby forward 5173 8000:5174`
- **THEN** el 8000 queda en `127.0.0.1:5174` y el 5173 en `127.0.0.1:5175`

#### Scenario: Puerto local indicado y ocupado
- **WHEN** el puerto 15173 de la laptop está ocupado y el usuario ejecuta `yoby forward 5173:15173`
- **THEN** el comando falla con código 1 y `error.code` vale `forward.port_busy`, sin reenviar nada

#### Scenario: Correspondencia en JSON
- **WHEN** el usuario ejecuta `yoby forward --json 5173` y el puerto queda en `127.0.0.1:5174`
- **THEN** al quedar listo se escribe una sola línea JSON con `port` 5173, `local` 5174 y si hay puente

### Requirement: Puente para aplicaciones en localhost
Si un puerto escucha en el contenedor solo en `127.0.0.1` o `::1`, `forward` SHALL arrancar en el contenedor, como su usuario, un puente en la IP del contenedor hacia esa dirección, y detenerlo al terminar. SHALL volver a mirar cada pocos segundos y arrancar, cambiar o quitar el puente según escuche la app. Si al empezar hace falta un puente y no se puede, MUST fallar con `forward.bridge_unavailable`; si falta `socat`, sugiriendo `yoby experience upgrade <ws>`. Después, solo avisa.

#### Scenario: Vite que escucha en localhost
- **WHEN** en el contenedor Vite escucha solo en `127.0.0.1:5173` y el usuario ejecuta `yoby forward 5173`
- **THEN** `127.0.0.1:5173` en la laptop llega a Vite, y al cortar el reenvío el puente ya no corre en el contenedor

#### Scenario: La app arranca después
- **WHEN** el usuario ejecuta `yoby forward 3000` sin nada escuchando en el puerto 3000, y después arranca una app en `127.0.0.1:3000` dentro del contenedor
- **THEN** `forward` avisa al empezar que el puerto no escucha, y a los pocos segundos `127.0.0.1:3000` en la laptop llega a la app

#### Scenario: La app vuelve en otra dirección
- **WHEN** `yoby forward 5173` reenvía a una app en `127.0.0.1:5173` con un puente, y la app se reinicia escuchando en `[::1]:5173`
- **THEN** a los pocos segundos el puente apunta a `[::1]:5173` y el reenvío vuelve a llegar a la app

#### Scenario: Imagen sin socat al empezar
- **WHEN** el workspace usa una imagen sin `socat`, Vite escucha solo en `127.0.0.1:5173` y el usuario ejecuta `yoby forward 5173`
- **THEN** el comando falla con código 1, `error.code` vale `forward.bridge_unavailable` y el mensaje sugiere `yoby experience upgrade` con el workspace

#### Scenario: Imagen sin socat después
- **WHEN** el workspace usa una imagen sin `socat`, el usuario ejecuta `yoby forward 3000` sin nada escuchando y después arranca una app en `127.0.0.1:3000`
- **THEN** `forward` avisa que no puede tender el puente, sugiere `yoby experience upgrade` y sigue corriendo

### Requirement: Cambios del contenedor y cortes
`forward` SHALL observar el contenedor cada pocos segundos. Si cambia de ID o de IP, o se corta la conexión con el target, SHALL avisar, dejar de enviar conexiones nuevas al destino anterior, rearmar los puentes y reconectar con una espera creciente y un tope, hasta que el usuario lo corte. MUST NOT cambiar los puertos locales ya mostrados.

#### Scenario: Contenedor recreado
- **WHEN** `yoby forward 5173` está activo y otro comando recrea el contenedor del workspace, que vuelve con otra IP
- **THEN** a los pocos segundos `forward` avisa, las conexiones nuevas van a la IP nueva y `127.0.0.1:5173` vuelve a llegar a la app cuando esta escucha de nuevo

#### Scenario: Red caída
- **WHEN** `yoby forward 5173` está activo contra un target remoto y la laptop pierde la red durante un rato
- **THEN** `forward` avisa del corte, reintenta con espera creciente y, al volver la red, el mismo `127.0.0.1:5173` vuelve a funcionar

### Requirement: Exclusión del reenvío
`forward` SHALL tomar la exclusión del workspace solo para observar el contenedor al empezar y para arrancar o cambiar puentes, y soltarla antes de seguir reenviando. Si al empezar otro comando la tiene, MUST fallar con `workspace.busy`. Mientras reenvía, los demás comandos del workspace MUST funcionar; si otro comando la tiene cuando `forward` la necesita después, SHALL esperar y reintentar.

#### Scenario: Otro comando mientras se reenvía
- **WHEN** `yoby forward 5173` está activo y el usuario ejecuta `yoby send --workspace api-fix foto.png`
- **THEN** `send` funciona, y el reenvío sigue activo

#### Scenario: Otro comando al empezar
- **WHEN** `yoby open --recreate api-fix` está en curso y el usuario ejecuta `yoby forward --workspace api-fix 5173`
- **THEN** el comando falla con `workspace.busy` sin reenviar nada

### Requirement: Listar puertos del contenedor
`yoby forward --list` SHALL mostrar los puertos TCP que escuchan en el contenedor del workspace, cada uno con su alcance: todas las interfaces, la IP del contenedor, solo `localhost`, u otra dirección, que `forward` no alcanza. Sale en texto y con `--json`. MUST NOT reenviar, arrancar nada ni tomar la exclusión.

#### Scenario: Puertos con distinto alcance
- **WHEN** en el contenedor una API escucha en `0.0.0.0:8000`, Vite en `127.0.0.1:5173`, otra app en `127.0.0.2:9000`, y el usuario ejecuta `yoby forward --list`
- **THEN** la salida muestra el 8000 con alcance «todas las interfaces», el 5173 con «solo localhost» y el 9000 con «otra dirección»

#### Scenario: Listar con otro comando en curso
- **WHEN** `yoby open --recreate api-fix` está en curso con el contenedor ya listo y el usuario ejecuta `yoby forward --list --workspace api-fix`
- **THEN** el listado se muestra sin fallar con `workspace.busy`
