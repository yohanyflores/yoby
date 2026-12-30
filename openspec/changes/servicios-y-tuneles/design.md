# Design

## Context

Ver [proposal.md](./proposal.md). Lo que sigue vigente después de archivar está en el [ADR-0049](../../../docs/adr/0049-servicios-del-workspace.md) y el [ADR-0050](../../../docs/adr/0050-tuneles-del-workspace.md). Lo probado y lo que falta probar, en la [exploración](../../../docs/exploraciones/servicios-y-tuneles/README.md).

- yoby genera hoy un compose con un solo servicio, `workspace`, y lo levanta con `up --wait`.
- `yoby forward` ya llega a la IP del contenedor, y `task run` ya abre un comando en la sesión de zellij.
- `project edit-ports` ya edita un archivo del proyecto con una copia, validación y commit.

## Goals / Non-Goals

**Goals:** reutilizar esos tres caminos, y que un proyecto sin servicios ni túneles se comporte igual que hoy.

**Non-Goals:** cambiar cómo se crea o se recrea el contenedor del workspace.

## Decisions

1. **Tres pasos para el fragmento.** `internal/workspace` lee el YAML, rechaza un segundo documento y comprueba las claves; `internal/sys/docker` corre `compose config`; y `internal/workspace` convierte ese JSON en servicios válidos y arma `services.json`, que se valida entero con `compose config -q` antes de usarse. Los volúmenes y los `configs` se escriben desde cero, sin copiar el `name` que agrega compose. El catálogo guarda el fragmento sin interpretarlo. *Dependencia nueva:* `go.yaml.in/yaml/v3`. Sin ella no se puede ver un `include` o un `extends`: compose los resuelve y los quita del resultado, y buscarlos con una expresión en el texto confunde el contenido de un `configs`.
2. **La contraseña** se escribe con `0600` explícito en sus tres archivos: el suyo, `services.json` y `mise/conf.d/00-yoby.toml`. `compose.json` sigue en `0644`. Un solo filtro la oculta en los errores y avisos que citan a compose, a mise o a un servicio. `project lock` pasa un valor ficticio y fijo al contenedor de `mise lock`, y rechaza un lockfile que lo contenga. El identificador de la contraseña va junto a ella y en una etiqueta de cada volumen. Las etiquetas de un volumen no cambian entre versiones de yoby: compose propone recrear uno con otra configuración.
3. **Encender:** yoby ordena los servicios por sus dependencias. Descarga las imágenes sin el candado; después, por cada uno, `up -d --no-recreate --no-deps --pull never <servicio>` con el candado, y la espera del *healthcheck* sin él. Si uno falla, los que dependen de él no se encienden. Cada vez que recupera el candado, comprueba que el contenedor del workspace es el mismo arranque (id y `State.StartedAt`) y que las dependencias siguen encendidas; si no, deja el resto y lo dice. *Alternativa:* dejarle el orden a compose, que descarga y espera dentro del mismo comando.
4. **En `open`,** los servicios y volúmenes que ya existen se comprueban con el contenedor del workspace, antes de crearlo o arrancarlo, también en `lane open`. Encenderlos va después de abrir la ventana y soltar el candado, con la misma conexión, y sus fallos son avisos del resultado. Con `--here`, antes de conectarse. `lane open` usa el mismo paso cuando arranca el workspace.
5. **Reiniciar** es lo mismo que encender, con `--force-recreate` en vez de `--no-recreate`: descarga antes, espera después, y nada de eso con el candado. **Vaciar** quita el contenedor con sus volúmenes anónimos (los que declara la imagen sin que el fragmento los nombre), borra los volúmenes con nombre y lo enciende si estaba encendido.
6. **Desactualizado:** una etiqueta con el hash de la configuración, sin la contraseña, como `yoby.config` en el workspace.
7. **Reenviar un servicio** suma un servicio opcional al destino, de punta a punta: los argumentos que `--window` y `--keep` vuelven a armar, la marca del panel de kitty, el registro del reenvío, `--stop`, `--open` y la búsqueda del contenedor en cada reconexión. Como una llamada lleva un solo servicio, el transporte sigue con una sola IP. No usa el puente de los puertos que escuchan solo en `127.0.0.1`. La pestaña `red` y `--list` no cambian: filtran esos registros. Tres cuidados del código de hoy: `applyConfiguredLocals` asigna por número y no debe alcanzar a un servicio; el adaptador de kitty parte la marca por `-`, que un nombre de servicio puede tener; y `ReadyContainer` exige un *healthcheck*, que un servicio puede no tener.
8. **La salida en el control** es la lectura corta de `service logs`, repetida con las demás consultas y con sus caracteres de control escapados: ceder la terminal pausaría la vigilancia. **`service logs --follow` remoto** usa el flujo de `send` y `receive`, no el protocolo de una respuesta por pedido, y termina `docker logs` al cortarse.
9. **El envoltorio de los túneles** es una copia adaptada del de las tareas, con un bucle: corre el comando, anota el código y espera 1, 2, 4… hasta 30 s. Una conexión que duró más de 60 s vuelve la espera a 1 s. Reconocer su panel usa el mismo registro que las tareas: la instancia de la sesión y el id del panel. Recibe esa instancia como argumento y no corre nada si `ZELLIJ_SESSION_ID` es otra; `up` cierra los paneles que quedaron de sesiones anteriores.
10. **El `ssh` del túnel** es `ssh -F <config> -N -L …`. La configuración va en `ssh/`, que ya se monta en solo lectura, y la reescribe `tunnel up`. Su nombre **no** termina en `.conf`: esa carpeta es `/etc/ssh/ssh_config.d`, y el `ssh` de Git la leería. Lleva `IdentityFile none`, `IdentityAgent` del perfil, `ControlPath none`, `PasswordAuthentication no`, `PreferredAuthentications publickey,keyboard-interactive`, `ExitOnForwardFailure yes`, `ConnectTimeout 15`, `ServerAliveInterval 15` y `ServerAliveCountMax 2`. Si el target conoce al bastión, sus claves copiadas son el único archivo, con `StrictHostKeyChecking yes`. Si no, vale solo el `known_hosts` del home del contenedor, con ruta absoluta, donde queda lo que se acepte en el panel.
11. **`.yoby/tunnels.json`** guarda, por túnel, el id del contenedor, su `State.StartedAt`, si es de producción y cuándo se abrió. `up` lo escribe antes de abrir el panel, con el candado; `tunnel list` lo limpia solo si el arranque coincide, el panel no está y nadie tiene el candado. Con otro arranque, el túnel queda «por reabrir» y no se borra hasta reabrirlo o cerrarlo. `stop`, `open --recreate` y lo que recrea el contenedor hacen esa limpieza antes, con el arranque todavía vivo; si no pueden mirar los paneles, no borran nada. La lista de workspaces lo lee junto con el estado del contenedor.
12. **Tabs en rojo:** el control pinta los tabs con las marcas `yoby_tab` y `yoby_worktree`, nunca los que abrió el usuario, y repite en cada consulta para alcanzar a los nuevos. Quita el color al cerrarse el túnel o al salir.
13. **Siete secciones en el control:** en 80 columnas la barra acorta los nombres.
14. **Orden:** primero los servicios de punta a punta en la CLI, después los túneles, y al final la TUI. Cada bloque queda usable solo.

## Risks / Trade-offs

- [Una versión vieja de compose da otro JSON en `config`] → se prueba también con la mínima admitida, la 2.24.0; si no sirve, se sube el mínimo en un ADR.
- [Oracle, MySQL y S3 no se probaron] → la validación en vivo incluye al menos uno que no arranque como root.
- [Un yoby viejo en otro host borra el workspace sin conocer los volúmenes] → quedan volúmenes sueltos sin su contraseña. Al crear un workspace con ese nombre, `open` avisa que ya hay datos de antes, no enciende ese servicio y sugiere `service reset`.
- [Un script que se va al fondo, como `ssh -f`, o que no termina al perder la conexión] → yoby no puede saberlo. El comentario inicial de `edit-tunnels` lo explica.
- [zellij restaura los paneles de una sesión terminada] → en dos pruebas no lo hizo al reiniciar el contenedor, y los guarda suspendidos; el envoltorio se protege igual.
- [El color de los tabs solo se leyó en el código de kitty] → se confirma en vivo.
