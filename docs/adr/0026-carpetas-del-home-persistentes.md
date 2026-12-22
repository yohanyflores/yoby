# ADR-0026: Carpetas del home persistentes

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0032](./0032-clientes-de-plataformas-y-sesion-por-identidad.md)
- **Fecha:** 2026-12-19

## Contexto

El [ADR-0004](./0004-persistencia-y-montaje.md) fijó que `~` no se persiste: se genera en cada arranque desde la experiencia y el perfil, para que los defaults viejos de la imagen no queden pegados. Solo sobreviven carpetas concretas: `user/mise/`, la sesión de los agentes y `state/`, con el historial de la shell. Pero las herramientas del usuario guardan estado en el home: LazyVim descarga cientos de MB de plugins en `~/.local/share/nvim`, zoxide guarda su base de datos y micro su historial. Al recrear el contenedor, todo eso se pierde. La primera idea del usuario era una carpeta de persistencia general, como el `.home` de yobydev. Se descartó por los mismos problemas que tiene persistir el home completo.

## Opciones Consideradas

1. **Persistir `~` completo** — Lo más simple / vuelven los defaults pegados y se mezclan estado, caché y secretos ([ADR-0004](./0004-persistencia-y-montaje.md)).
2. **yoby conoce una lista fija por herramienta** (nvim, zoxide…) — Sin configuración / yoby tiene que aprender cada herramienta, y el perfil no puede agregar las suyas.
3. **La experiencia declara las carpetas de sus herramientas** — Viaja con la imagen / no cubre lo que el perfil agrega (scripts, plugins propios) y obliga a publicar otra imagen para cada cambio.
4. **El perfil declara qué carpetas persisten y en qué nivel, dentro de unas bases fijas** — El usuario decide carpeta por carpeta, sin persistir el resto / una regla más en el catálogo, y es responsabilidad del usuario no persistir defaults.

## Decisión

Elegimos la **opción 4**. Reemplaza en parte la regla "`~` no se persiste" del [ADR-0004](./0004-persistencia-y-montaje.md): el home sigue sin persistirse entero, pero el perfil puede persistir carpetas concretas.

- **Declaración:** `[persist]` en `profile/yoby.toml`, un archivo del perfil que lee yoby y no mise. Cada entrada es `"~/<base>/<nombre>" = "user" | "workspace"`.
- **Forma:** `<base>` es `.config`, `.local/share`, `.local/state` o `.cache`, y `<nombre>` es un solo componente. Con eso, dos carpetas nunca están una dentro de otra, y la imagen puede preparar de antemano todos sus padres. Se rechazan las carpetas que yoby ya monta o usa: `~/.config/mise`, `~/.local/share/mise`, `~/.local/share/yoby` y `~/.local/state/yoby`.
- **Dónde se guardan:**
  - Nivel `user`: en `<raíz>/user/home/<ruta relativa al home>`, compartida entre los workspaces del usuario en ese target. Es el nivel de las cachés de herramientas que el [ADR-0004](./0004-persistencia-y-montaje.md) ya ponía en `user/`.
  - Nivel `workspace`: en `<raíz>/workspaces/<id>/home/<ruta>`, propia del workspace.
  - Cada carpeta es su propio montaje con escritura. `user/home/` y `home/` no se montan, así que ningún montaje queda dentro de otro ([ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)).
- **Imagen:**
  - La experiencia declara en la etiqueta `dev.yoby.experience.persist-bases` qué bases prepara con el usuario del contenedor. Sin esa etiqueta, la imagen sigue siendo compatible, pero no admite carpetas persistentes.
  - `open` falla con `profile.persist_unsupported` si la base de una carpeta no está declarada, y con `profile.persist_conflict` si la experiencia aplica defaults a la carpeta misma o a un archivo dentro de ella (etiqueta de dotfiles del [ADR-0016](./0016-publicacion-y-dotfiles-de-la-experiencia.md)), porque con `merge = "missing"` esos defaults quedarían pegados.
  - La revisión de `experience upgrade|rollback` informa esos choques con la experiencia de destino, y con `--yes` los trata como los demás choques con el perfil: no aplica nada. Así, volver a una imagen anterior no deja un workspace que no se puede abrir.
- **Cambios:**
  - Agregar o quitar una carpeta cambia los montajes, así que da el aviso de contenedor desactualizado y se aplica con `open --recreate`.
  - Quitar una carpeta no borra sus datos en el target.
- **Concurrencia:** dos workspaces que escriben a la vez en una carpeta de nivel `user` quedan a cargo de la propia herramienta. Por el [ADR-0024](./0024-modelo-de-uso-y-concurrencia.md), yoby no agrega un mecanismo para eso.

## Consecuencias

- **Positivas:**
  - Los plugins y cachés pesadas se descargan una vez por target, y no en cada recreación ni en cada workspace.
  - El usuario agrega carpetas sin cambiar yoby ni la imagen.
  - yoby sigue sin saber de herramientas concretas.
- **Negativas / Trade-offs:**
  - Lo que persiste no se regenera. Si el usuario persiste una carpeta donde su propia configuración deja defaults, esos defaults quedan pegados: yoby solo comprueba los de la experiencia.
  - Una carpeta de nivel `user` se comparte entre perfiles de identidad. Para separar una sesión por cuenta, la carpeta debe ser de nivel `workspace`, o del agente ([ADR-0015](./0015-agentes-de-codigo-en-el-target.md)).
  - Los datos de carpetas que se dejan de declarar quedan en el target hasta que el usuario los borre.
  - Una imagen anterior a la etiqueta obliga a `yoby experience upgrade` antes de usar carpetas persistentes.
