# ADR-0006: Interacción entre el host personal y el workspace

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md), [ADR-0028](./0028-envio-y-recepcion-de-archivos.md), [ADR-0030](./0030-reenvio-de-puertos.md), [ADR-0035](./0035-agente-ssh-en-el-workspace.md) y [ADR-0050](./0050-tuneles-del-workspace.md)
- **Fecha:** 2026-11-28

## Contexto

El [ADR-0001](./0001-proposito-y-alcance.md) establece que la interacción es parte de la experiencia. En la v0.1 eso significa: portapapeles de texto, envío y recepción de archivos e imágenes, port forwarding hacia aplicaciones del workspace, túneles de salida hacia servicios privados y credenciales por perfil de identidad, todo igual en local y en remoto. Dos spikes con un target simulado probaron que:

- `scp` a una carpeta montada entrega archivos al workspace.
- `zellij action write-chars` escribe en el panel con foco, siempre que haya un cliente conectado.
- `ssh -L` hacia la IP del contenedor alcanza aplicaciones que escuchan en todas las interfaces.
- `ssh -R` de un socket Unix lleva el agente SSH hasta el contenedor y sobrevive a reconexiones.

También mostraron que un reenvío que pasa por una conexión maestra de SSH (ControlMaster) muere con ella. Una versión anterior resolvía el envío de archivos con un servidor HTTP y un panel web dentro del workspace.

## Opciones Consideradas

1. **Bridge propio** (un daemon en el workspace y un protocolo nuevo) — Control total / un componente permanente más, con su protocolo, su autenticación y su mantenimiento.
2. **Servicio HTTP en el workspace** (panel web para subir archivos, como en la versión anterior) — Funciona con cualquier navegador / abre un puerto, exige salir de la terminal y no resuelve portapapeles, puertos ni agente.
3. **Reutilizar lo que ya existe:** SSH, la terminal (OSC 52), las carpetas montadas, `docker exec` y las acciones de zellij — Sin componentes nuevos permanentes y el mismo transporte para todo / cada capacidad requiere su adaptador, y algunas dependen de la terminal o del escritorio.

## Decisión

Elegimos la **opción 3**.

```mermaid
flowchart LR
    subgraph HP["Host personal"]
        TERM["kitty / ghostty<br/>(identidad del workspace)"]
        Y["yoby"]
        AG["ssh-agent por perfil de identidad"]
        NAV["navegador / herramientas locales"]
    end
    subgraph TG["Target"]
        IN["workspaces/&lt;ws&gt;/inbox/"]
        SOCK["identities/&lt;perfil&gt;/agent/agent.sock"]
        subgraph WS["Workspace"]
            Z["zellij"]
            APP["app :8040"]
            TUN["túnel supervisado"]
        end
    end
    EXT["servicio privado tras bastión"]
    Z -- "OSC 52: copiar" --> TERM
    TERM -- "pegar texto" --> Z
    Y -- "yoby send: cp / scp" --> IN
    Y -- "zellij action write-chars: ruta" --> Z
    NAV -- "ssh -L → IP del contenedor" --> APP
    AG -- "ssh -R por conexión" --> SOCK
    SOCK -- "SSH_AUTH_SOCK" --> WS
    TUN -- "ssh -L vía bastión" --> EXT
```

### Portapapeles de texto

- **Copiar:** las herramientas de la experiencia (zellij con copiar al seleccionar, nvim, micro) escriben en el portapapeles del host con OSC 52, que viaja por SSH y la terminal.
- **Pegar:** con el pegado normal de la terminal.
- **Nunca** se habilita que un proceso del workspace *lea* el portapapeles del host.

### Archivos e imágenes (`yoby send` / `yoby receive`)

- `yoby send` copia el archivo, o la imagen del portapapeles (en Linux, con `wl-paste`), a `workspaces/<workspace>/inbox/` en el target: `cp` en local, `scp` en remoto. Usa un nombre único y nunca sobrescribe.
- Después escribe la ruta (`/workspace/inbox/<archivo>`) en el panel con foco de la sesión de zellij, con `zellij action write-chars` y sin Enter. Si no hay ningún cliente conectado, muestra la ruta y la deja en el portapapeles del host.
- `yoby receive` trae un archivo del workspace al host personal por el mismo camino.

### Identidad de la ventana y atajos

- Yoby abre cada ventana de terminal con la identidad del workspace: título, clase o *app ID* y variables de entorno.
- **kitty:** un atajo propio ejecuta `yoby send` en segundo plano y le pasa la identidad de la ventana activa (`launch --type=background --copy-env`).
- **ghostty:** no puede ejecutar comandos desde un atajo, así que lo hace un atajo del escritorio (Hyprland en la v0.1) que identifica el workspace por la clase de la ventana activa.
- Ambos mecanismos son adaptadores de terminal y de escritorio. Están verificados en la documentación de kitty 0.51 y ghostty 1.4, pero no en vivo; deben validarse al implementarlos.

### Port forwarding

- En un target remoto, `yoby forward` abre `ssh -L 127.0.0.1:<puerto local>:<IP del contenedor>:<puerto>` en una conexión propia. En el target local no hay SSH de por medio (el host personal no necesita sshd): yoby hace un proxy TCP directo de `127.0.0.1:<puerto local>` a `<IP del contenedor>:<puerto>`. En ambos casos escucha solo en loopback, detecta conflictos de puerto y no recrea el contenedor.
- Para un servicio de compose, el destino es la IP de ese servicio.
- Las aplicaciones que escuchan solo en `127.0.0.1` dentro del contenedor quedan fuera de la v0.1. El camino futuro ya probado es un puente con `docker exec -i` por el mismo SSH.

### Túneles de salida

- Son presets con nombre en el proyecto (bastión, host, puertos) y pueden envolver un script propio del usuario.
- Corren dentro del contenedor del workspace como un proceso supervisado, a cargo del mismo binario de yoby ([ADR-0002](./0002-lenguaje-y-runtime-del-launcher.md)), y se reconectan solos. Yoby los opera con `up`, `down`, `switch` y `ls`, y registra en `state/` cuáles estaban activos para levantarlos de nuevo al recrear el contenedor.
- Un preset marcado como producción pide confirmación, y mientras está activo se refleja en la identidad visual del workspace.
- La credencial del bastión la elige el usuario: el agente reenviado, que deja de funcionar si la laptop se desconecta, o una llave dedicada guardada en `identities/<perfil>/` en el target.

### Agente SSH y credenciales por perfil de identidad

- En el host personal, yoby usa un `ssh-agent` dedicado por perfil de identidad, que solo contiene las llaves de ese perfil. Las llaves nunca salen del host.
- **Una sola publicación por (target, perfil):** todos los workspaces de un perfil en un target comparten la carpeta `identities/<perfil>/agent/` ([ADR-0004](./0004-persistencia-y-montaje.md)), así que el agente se publica una sola vez por par (target, perfil), no una vez por workspace ni por ventana. Un proceso de yoby en el host personal mantiene esa publicación mientras haya al menos un workspace abierto de ese perfil en ese target (con un conteo de referencias), y la cierra con el último.
- **Target remoto:** el proceso publica el agente con `ssh -R <identities/<perfil>/agent>/agent-N.sock:<agente local>` en una conexión propia. `agent.sock` es un symlink relativo a la publicación vigente. Si la conexión se corta, el mismo proceso reconecta con `agent-N+1.sock`, cambia el symlink de forma atómica y recién entonces borra el socket anterior. Como hay un único dueño por (target, perfil), ninguna otra sesión puede dejar el symlink apuntando a un socket muerto.
- **Target local:** no hay SSH de por medio. Yoby arranca el `ssh-agent` del perfil con su socket **dentro** de la misma carpeta (`ssh-agent -a <identities/<perfil>/agent>/agent-local.sock`), y `agent.sock` es un symlink relativo a él. Un symlink hacia una ruta fuera de la carpeta no se resuelve dentro del contenedor (da ENOENT), porque el contenedor solo ve la carpeta montada.
- **Largo de las rutas de socket:** los sockets Unix admiten rutas de hasta 108 bytes. Yoby valida el largo de las rutas de `agent/` al registrar un target o un perfil, y si se excede falla con un mensaje claro; la raíz de yoby es configurable por target ([ADR-0004](./0004-persistencia-y-montaje.md)).
- El contenedor monta la carpeta `agent/`, no el socket, y usa `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`. Si la conexión se corta, el agente falla de forma limpia, y al reconectar vuelve a funcionar sin recrear el contenedor.
- **Almacenamiento de credenciales por perfil:** `disk` (por defecto, en `identities/<perfil>/`) o `memory` (en una carpeta del usuario en el tmpfs del target, `700`). Con `memory`, las credenciales sobreviven a recrear el contenedor pero no a reiniciar el target, que exige un nuevo login. Las carpetas de ambos modos están definidas en el [ADR-0004](./0004-persistencia-y-montaje.md).

### Regla de conexiones

- Los reenvíos de larga vida (agente, port forwards) usan **siempre** una conexión SSH propia (`ControlPath=none`). La conexión maestra (ControlMaster) se reserva para comandos cortos.

## Consecuencias

- **Positivas:** Ningún servidor ni protocolo nuevo, y todo viaja por el SSH que el usuario ya configuró. Las llaves privadas nunca salen del host personal. Las reconexiones no obligan a recrear el workspace. Las cuentas con políticas estrictas pueden mantener sus credenciales fuera del disco del target.
- **Negativas / Trade-offs:** Hay un proceso de yoby en el host personal por cada par (target, perfil) con workspaces abiertos. Cada terminal y cada escritorio necesitan su adaptador, y los atajos de kitty y de Hyprland están verificados solo en la documentación. Un túnel que usa el agente reenviado depende de que la laptop esté conectada. Dentro de un workspace, cualquier proceso puede pedir firmas al agente de su perfil mientras la conexión está activa. El modo `memory` no protege contra el root del target.
