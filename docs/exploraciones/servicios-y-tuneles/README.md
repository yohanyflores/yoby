# Spike: servicios y túneles del workspace

Fecha: 2026-12-29. Pruebas desechables antes de redactar el cambio `servicios-y-tuneles`. No deciden nada: lo decidido está en el [ADR-0049](../../adr/0049-servicios-del-workspace.md) y el [ADR-0050](../../adr/0050-tuneles-del-workspace.md).

Con Docker 29.10.2, compose 5.8.1, `localhost/yoby/experience:dev` (zellij 0.46.1, mise 2026.12.1, OpenSSH 10.0), `postgres:17` y `redis:7-alpine`.

## Servicios

| Pregunta | Observado |
| :--- | :--- |
| ¿Hace falta un lector de YAML? | Para convertirlo, no: `docker compose --project-directory <vacía> -f - --env-file /dev/null config --no-interpolate --format json` lee un fragmento por la entrada y lo da en JSON canónico, con `${VAR}` y `$$` intactos |
| ¿Y si trae `include` o `extends`? | Compose los resuelve, también hacia un archivo de fuera de la carpeta vacía, y los quita del resultado. Hay que rechazarlos antes, leyendo el YAML |
| ¿Y una variable sin valor (`environment: [X]`)? | La lectura sin interpolar la conserva, y al levantar toma el valor del entorno de quien corre compose |
| ¿Es válido lo que da esa lectura? | No siempre: con `--no-interpolate` acepta un intervalo inválido que la lectura normal rechaza. Los volúmenes salen con un `name` fijo y conservan `driver_opts`, que puede montar una carpeta |
| ¿Qué trae un fragmento típico que estorba? | `container_name`, `restart`, `ports`, `networks` y carpetas montadas, que compose resuelve a rutas absolutas |
| ¿Se ven por su nombre? | Sí: desde el contenedor de la experiencia, `postgres:5432` y `redis:6379` responden por la red por defecto del proyecto, sin publicar puertos |
| ¿Se pueden sumar sin tocar el workspace? | Sí: `up --no-deps <servicio>` crea solo ese contenedor, y recrear el del workspace no toca los servicios |
| ¿Los servicios en un segundo archivo? | Sí: con `-f compose.json -f services.json` se levantan junto al workspace sin recrearlo. Recrear el workspace solo con `compose.json` avisa de contenedores huérfanos en su salida, termina con 0 y no los toca. Recrear un servicio conserva sus datos |
| ¿Y si un servicio está roto? | `up --wait` de todo el proyecto termina con 1. Levantar solo `workspace` termina con 0: los servicios tienen que ir aparte |
| ¿Un servicio con `profiles`? | `up` sin nombrarlo no lo arranca, y nombrándolo sí. Pero `compose stop` **no lo detiene**: hay que detener los contenedores uno por uno |
| ¿Cambia la configuración de un servicio? | `up --no-deps <servicio>` recrea solo ese, y los datos del volumen siguen |
| ¿Datos en una carpeta del usuario? | No sirve. `postgres` la deja a nombre del UID 999 con `0700` y el usuario no la puede borrar, y una imagen que no arranca como root (`redis` con `user: 999`; la de Oracle que hay en este host declara `user=oracle`) no puede escribir. Con un volumen de Docker funcionan los dos casos |
| ¿Un SQL inicial sin montar archivos? | `configs` con `content` dentro del fragmento: se probó con `/docker-entrypoint-initdb.d/10.sql` |
| ¿Cómo llega la contraseña a la aplicación? | En `config.local.toml`, la plantilla `{{ env.YOBY_PASSWORD }}` de la capa del proyecto falla, porque mise la evalúa antes. En `.mise/conf.d/00-yoby.toml` funciona, en la shell y en las tareas, y sin recrear el contenedor |

## Túneles

Con un cliente conectado a la sesión, un bastión con `sshd` y un PostgreSQL en una red que el workspace no alcanza:

| Pregunta | Observado |
| :--- | :--- |
| ¿Abrir sin mover al usuario? | `new-tab --no-focus -n túneles -- …` y `new-pane --no-focus --tab-id <id> -n <nombre> -- …`: el tab activo no cambia |
| ¿Llega a la base? | Sí, por `127.0.0.1:15432` del workspace, con `ssh -N -L` y `ExitOnForwardFailure=yes` |
| ¿Se reconecta? | Sí: se mató el `sshd` del bastión y el envoltorio volvió a conectar en 1 s. Espera el doble cada vez, hasta 30 s |
| ¿Cerrar uno solo? | `close-pane --pane-id <id>` termina el envoltorio y su `ssh`; el otro panel y el tab siguen |
| ¿Puerto ocupado? | `ssh` termina con 255 y `Address already in use` |
| ¿Sin llave? | `ssh` termina con 255 y `Permission denied` |
| ¿zellij restaura la pestaña al reiniciar el contenedor? | Guarda la sesión a los 60 s, con el panel suspendido (`start_suspended true`) hasta un ⏎. En dos pruebas, `attach --create` después de `docker restart` abrió una sesión sin esa pestaña; no se investigó por qué |
| ¿Un script? | El mismo envoltorio corre cualquier comando; se probó con `socat` |
| ¿`socat` hacia un servicio, en vez de `ssh`? | `socat TCP-LISTEN:15432,bind=127.0.0.1,fork,reuseaddr TCP:postgres:5432` llega al servicio. Cerrar su panel lo termina con sus conexiones |
| ¿Y con el servicio apagado? | Sigue escuchando y cada conexión se corta; el motivo queda en el panel. Al encender el servicio vuelve a servir, sin tocar el túnel |
| ¿El reenvío al host sigue al cambiar de túnel? | Sí: un puente como el de `yoby forward`, vivo todo el tiempo, llevó primero a la base local y después al otro destino. La conexión que estaba abierta se cortó. Falta probarlo con `yoby forward` |

## Sin probar

- MySQL, almacenamiento S3 y Oracle: se eligieron los volúmenes por las dos formas de arrancar que cubren, no por haberlos corrido.
- Una versión de compose anterior a la 5.8.1. El ADR-0013 admite desde la 2.24.0.
- El color de los tabs de kitty: solo se leyó que `set-tab-color` existe en su código.
- Nada en un target remoto.
