# ADR-0049: Servicios del workspace

- **Estado:** Aceptado
- **Fecha:** 2026-12-29

## Contexto

Un proyecto necesita programas encendidos al lado del workspace: PostgreSQL, MySQL, Redis, almacenamiento S3, Oracle. El [ADR-0001](./0001-proposito-y-alcance.md) los declara con compose, sin que yoby los modele, y el [ADR-0013](./0013-motor-con-docker-compose.md) ya da un proyecto de compose por workspace. Falta decidir qué se acepta de un compose escrito para otro lugar, de dónde salen las contraseñas y dónde viven los datos. Las pruebas están en la [exploración](../exploraciones/servicios-y-tuneles/README.md).

## Opciones Consideradas

**Cómo se declaran**

1. **Un fragmento de compose** — Se copia lo que ya existe y admite cualquier imagen / hay que homologarlo.
2. **Un formato propio** — Cabe en un formulario / solo admite lo que yoby conozca, contra el ADR-0001.

**Dónde viven los datos**

1. **Una carpeta del workspace** (`services/`, [ADR-0004](./0004-persistencia-y-montaje.md)) — A la vista del usuario / las imágenes la dejan a nombre de otro UID, que el usuario no puede leer ni borrar, y las que no arrancan como root no pueden escribir.
2. **Volúmenes de Docker** — Funcionan con cualquier imagen y se borran por su etiqueta / quedan fuera de la raíz: copiar la carpeta del workspace no copia sus datos.

## Decisión

Elegimos **un fragmento de compose** y **volúmenes de Docker**.

- **Dónde:** `projects/<id>/services.yaml` del catálogo, con `services` y, si hacen falta, `volumes` y `configs`.
- **Dos lecturas.** Primero yoby lee el YAML, de un solo documento, y comprueba sus claves, porque compose resuelve `include` y `extends` sin dejar rastro, incluso hacia archivos de fuera. Después se lo da por la entrada a `docker compose config`, sin interpolar, que convierte las formas cortas en JSON. Se lee donde está Docker: en el target. Para lo primero se suma `go.yaml.in/yaml/v3`, que es Go puro.
- **yoby homologa.** El fragmento dice qué es el servicio; dónde y cómo corre lo pone yoby:

  | Del fragmento | Qué hace yoby |
  | :--- | :--- |
  | `networks`, `ports`, `expose`, `container_name`, `hostname`, `restart`, `labels`, `logging`, `pull_policy`, y `name` y `version` del archivo | Los quita, con un aviso. De `ports` y `expose` recuerda qué puertos son |
  | `image`, `platform`, `command`, `entrypoint`, `environment`, `healthcheck`, `depends_on`, `user`, `working_dir`, `init`, `tmpfs`, `shm_size`, `ulimits`, `mem_limit`, `cpus`, `deploy.resources.limits`, `stop_signal` y `stop_grace_period` | Los conserva |
  | Volúmenes con nombre y `configs` con `content` | Los vuelve a armar con nombres propios del workspace: del fragmento solo sale el nombre corto, la ruta y el contenido |
  | Todo lo demás (`build`, carpetas montadas, volúmenes sin nombre o con `driver_opts`, `external` o `name`, `configs` con `file`, `privileged`, `network_mode`, `env_file`, `extends`, `include`…) | Falla y nombra el servicio y la clave |

  Es una lista de lo permitido: una clave nueva de compose se rechaza hasta que yoby la conozca. El resultado completo se valida otra vez con compose antes de usarlo.
- **El entorno del target no entra.** Una variable de `environment` tiene que traer su valor: compose toma del entorno la que no lo trae.
- **`depends_on` lo resuelve yoby,** con `service_started` y `service_healthy`: ordena, descarga, levanta cada servicio por separado y espera. Encender un servicio, también al abrir, enciende aquellos de los que depende, aunque sean a pedido. Uno sin *healthcheck* cuenta como sano si corre.
- **Una red por workspace:** la del proyecto de compose. La aplicación usa `postgres:5432`, igual en todos los workspaces, y uno no ve los servicios de otro.
- **Contraseña:** una por workspace, al azar, de hasta 30 caracteres (el tope de Oracle hasta la 21), guardada en su `.yoby/` del target con `0600`, y nunca en el catálogo. El fragmento la nombra `${YOBY_PASSWORD}`, escrita así, la única variable que se admite, y solo en `environment`, `command`, `entrypoint`, `healthcheck` y `configs`. Empieza con una letra y solo tiene letras y números, para que valga en cualquier motor y dentro de una URL. No rota sola: los motores solo la leen al crear sus datos. Tiene un identificador al azar, que no es secreto, y cada volumen lleva el de la contraseña con que se creó (`yoby.password`): así yoby reconoce los datos de una contraseña que ya no existe y no los enciende.
- **La aplicación la recibe** como `YOBY_PASSWORD`, por `conf.d/00-yoby.toml` de la capa del proyecto, que mise lee antes que `config.toml`. Así el `mise.toml` del proyecto arma su `DATABASE_URL`, sin recrear el contenedor.
- **Un segundo archivo,** `.yoby/services.json`, en el mismo proyecto de compose. El contenedor del workspace se sigue creando solo con `compose.json`, así que agregar o cambiar un servicio no lo toca ni lo marca desactualizado, y recrearlo no toca los servicios.
- **Arranque:** `x-yoby.start` vale `auto` (por defecto) o `manual`. Los servicios se levantan aparte y después del contenedor del workspace: uno que falla es un aviso y nunca impide abrir.
- **Sin sorpresas:** abrir no recrea un servicio que ya corre. Uno con otra configuración se marca desactualizado, y `service restart` lo aplica.
- **Identidad:** los contenedores y los volúmenes de un servicio llevan `yoby.service` y `yoby.root`, el hash de la raíz que ya usa el relevo de Git. Dos raíces del mismo usuario pueden tener un workspace con el mismo nombre, y por lo tanto el mismo proyecto de compose: yoby solo adopta, detiene o borra lo que lleva la suya, y lo comprueba antes de crear el contenedor del workspace, para no entrar en la red de otra. Nunca llevan `yoby.workspace`, que identifica al contenedor del workspace. yoby detiene y borra por contenedor, no con `compose stop`, que omite los servicios a pedido.
- **Datos:** sobreviven a apagar, recrear y actualizar. Solo los borran `service reset` y `workspace delete`.

Reemplaza en parte el [ADR-0004](./0004-persistencia-y-montaje.md): los datos no van en `services/` del workspace, que queda sin uso, ni hay servicios compartidos (`shared: project`).

## Consecuencias

- **Positivas:** el compose de un proyecto se copia casi igual. Dos workspaces del mismo proyecto no chocan por puertos, nombres ni datos.
- **Negativas / Trade-offs:** un servicio que necesita construir su imagen o montar un archivo no se admite; un archivo de texto va en `configs`. Hay una dependencia más. La contraseña se ve con `docker inspect`, en el entorno del workspace y en lo que escriban los programas que la usan: protege de publicarla en git, no de quien ya entró al target. Un respaldo de la raíz no incluye los datos.
