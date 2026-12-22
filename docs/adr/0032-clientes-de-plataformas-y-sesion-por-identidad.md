# ADR-0032: Clientes de plataformas en el perfil y sesión por identidad

- **Estado:** Aceptado
- **Fecha:** 2026-12-21

## Contexto

La imagen de experiencia trae `gh`, `gh-dash` y `glab` fijados por versión ([ADR-0016](./0016-publicacion-y-dotfiles-de-la-experiencia.md)), y el perfil no puede redeclarar una herramienta de la experiencia ([ADR-0014](./0014-aplicacion-de-las-capas-de-mise.md)). A diferencia de `jq` o `rg`, estos clientes dependen de la API de un servicio externo que cambia sin aviso del usuario: si GitHub o GitLab rompen algo, hay que esperar una imagen nueva. No necesitan estar siempre en la última versión, como los agentes ([ADR-0015](./0015-agentes-de-codigo-en-el-target.md)), pero sí poder actualizarse a pedido.

Además, cada uno guarda su sesión en una carpeta del home. Sin llavero en el contenedor, `gh` y `glab` la escriben en texto plano en `~/.config/gh` y `~/.config/glab-cli`. Esa sesión es de una cuenta, y la cuenta depende del perfil de identidad. Los niveles de [ADR-0026](./0026-carpetas-del-home-persistentes.md) no lo cubren: `user` la comparte entre identidades, y `workspace` obliga a iniciar sesión en cada workspace.

## Opciones Consideradas

Dónde se instalan:

1. **En la imagen, como hoy** — Vienen listos / se actualizan solo con una imagen nueva.
2. **Como los agentes** (`yoby agent install`) — Siempre en la última versión, con sesión por identidad / exige un instalador oficial por cliente, cuando estos solo publican binarios, y fuerza la última versión aunque no haga falta.
3. **En la capa de mise del perfil** — Versión fijada en `profile/mise.lock`, que `yoby profile lock` vuelve a resolver cuando el usuario lo pide / un perfil vacío no los trae.

Dónde vive su sesión:

1. **Un llavero (Secret Service)** — Lo que estas herramientas prefieren / reenviar el del host entrega al contenedor todos los secretos de la sesión, y uno propio por perfil exige D-Bus y un desbloqueo sin contraseña.
2. **Envoltorios por herramienta** que apuntan su variable de configuración a la carpeta de la identidad, como los agentes — Sin nada nuevo en `[persist]` / yoby tiene que conocer cada cliente, y no sirve para las herramientas sin variable.
3. **Un nivel `identity` en `[persist]`** — Igual para cualquier herramienta, y yoby sigue sin conocerlas / el usuario declara cada carpeta.

## Decisión

Elegimos la **opción 3** en los dos casos.

- **Clientes de plataformas:** la experiencia no incluye herramientas cuyo uso depende de la API de un servicio externo y de una sesión del usuario (`gh`, `gh-dash`, `glab`). El perfil o el proyecto las declaran en su capa de mise. Para subir de versión, el usuario ejecuta `yoby profile lock`: mise vuelve a resolver cada versión pedida, y con `"latest"` o un rango, sube. yoby no conoce a ningún cliente en particular.
- **Nivel `identity`:** `[persist]` admite `"~/<base>/<nombre>" = "identity"`, con las mismas bases, carpetas reservadas y reglas de cambio que los otros niveles. La carpeta se guarda en `<raíz>/user/identity-home/<perfil>/<ruta relativa al home>`, donde `<perfil>` es el perfil de identidad del workspace, y la comparten los workspaces de ese perfil en ese target.
  - No va dentro de `user/identities/<perfil>/`: esa carpeta se monta entera con escritura para las sesiones de los agentes, y una fuente de montaje dentro de ella rompe la regla de montajes de [ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md).
  - Cada carpeta es su propio montaje con escritura, y `user/identity-home/` no se monta.
- **Credenciales:** quedan en el disco del target, en texto plano cuando la herramienta no encuentra un llavero, igual que las sesiones de los agentes. Una herramienta que guarda fuera de las cuatro bases se redirige con su propia variable en el `[env]` del perfil, por ejemplo `NETRC` para jira-cli o `DOCKER_CONFIG` para Docker.

Reemplaza en parte el [ADR-0026](./0026-carpetas-del-home-persistentes.md): los niveles pasan a ser `user`, `identity` y `workspace`.

## Consecuencias

- **Positivas:**
  - Un cliente se actualiza cuando el usuario lo decide, sin esperar una imagen.
  - Un login por cuenta y por target, que sobrevive a recrear el contenedor y a cambiar de experiencia, sin mezclar cuentas entre perfiles de identidad.
  - Sirve igual para cualquier herramienta con sesión (jira-cli, `twg`…), sin cambiar yoby.
- **Negativas / Trade-offs:**
  - Un perfil vacío no trae `gh` ni `glab`: quien los usa los declara y persiste su carpeta.
  - `yoby profile lock` mueve a la vez todas las herramientas del perfil con versión flotante.
  - Los tokens quedan en el disco del target, y cada target exige su propio login. Algunos clientes renuevan su token reescribiendo la carpeta (`gh` 2.108.0 lo hace cada unas 8 horas), así que el montaje necesita escritura.
  - Mientras un workspace siga con una experiencia que trae `gh`, declararlo en el perfil hace fallar `open` con `profile.experience_tool`: primero `yoby experience upgrade`.
