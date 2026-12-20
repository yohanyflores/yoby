# Design

## Context

La decisión durable está en el [ADR-0025](../../../docs/adr/0025-configuracion-de-zellij-del-perfil.md). Este diseño solo fija cómo implementarla y cómo se entrega la imagen.

Estado actual, observado en el código:

- La imagen fija `ENV ZELLIJ_CONFIG_FILE=/etc/yoby/zellij/config.kdl` (`experience/Dockerfile`). Un `config.kdl` del perfil se despliega, pero zellij no lo lee.
- yoby lanza zellij en tres lugares: `workspace.PlanAttach` (`zellij attach --create <ws>`), `workspace.PlanLanePrepareSession` (`attach --create-background`) y `workspace.PlanLaneAttach` (`attach --index 0`). Los tres son `ExecStep` o `AttachStep` con un mapa `Env`. El `AttachStep` del workspace ya viaja con su `Env` por el puerto del target remoto. Las lanes rechazan un target remoto sin conectarse (`target.remote_unsupported`), así que sus dos planes solo corren en local.
- Las herramientas de la experiencia, fish incluido, están en `/usr/local/share/mise/installs` y entran al `PATH` cuando se activa mise. El `PATH` de la imagen no incluye fish, así que zellij no lo encuentra como `default_shell` (reproducido en la ronda 1).
- `catalog.Profile.Dotfiles()` ya da cada entrada de `[dotfiles]` con su destino normalizado y si reemplaza o edita el archivo.

## Goals / Non-Goals

**Goals:** un solo punto que decide qué configuración de zellij usar, y el mismo entorno en los tres comandos de zellij: el del workspace en local y en remoto, y los de las lanes en local.

**Non-Goals:** comprobar el contenido del archivo del usuario; migrar sus dotfiles; publicar la imagen desde la sesión del implementador.

## Decisions

1. **Detección en el catálogo.** Un método del perfil indica si despliega su propia configuración de zellij. Es verdadero si alguna entrada de tipo reemplazo que escribe el archivo (no `mode = "absent"`) tiene como destino `/home/yoby/.config/zellij/config.kdl` o `/home/yoby/.config/zellij`. Una edición (`block`, `line` o `merge`) no cuenta. El `Dotfile` guarda además si la entrada es un borrado, sin cambiar su clasificación como reemplazo, de la que depende la regla de choques (`capas`, «Dotfiles del perfil sin choques entre sí»).
2. **Entorno en los planes.** Los tres planes de zellij reciben esa decisión, y cuando es verdadera agregan `ZELLIJ_CONFIG_FILE=/home/yoby/.config/zellij/config.kdl` a su `Env`, junto al `ZELLIJ_SOCKET_DIR` de las lanes. Si es falsa no agregan nada, y queda el `ENV` de la imagen. `internal/commands` pasa el perfil del catálogo ya cargado en `open` (también con `--here`) y `attach`, por los dos puertos, y en `lane open` y `attach --lane`, solo en local. No hace falta cambiar el puerto ni el protocolo.
3. **`list-sessions`, `kill-session` y `delete-session`** no dependen de la configuración y quedan como están.
4. **Imagen.**
   - Los paquetes (`chafa`, `ffmpeg`, `7zip`, `poppler-utils`, `locales`) vienen de apt con `--no-install-recommends`, como los demás básicos del sistema (ADR-0016).
   - El locale se genera con `locale-gen` a partir de `en_US.UTF-8` en `/etc/locale.gen`. `LANG=C.UTF-8` sigue siendo el valor por defecto.
   - fish queda en el `PATH` del sistema con un enlace en `/usr/local/bin/fish` hacia la instalación de mise, creado al construir la imagen (`mise which fish`). Como el enlace apunta a la versión fijada, cambiar fish de versión en la experiencia lo actualiza en la misma construcción.
   - El paquete `7zip` de trixie instala el comando `7z` (comprobado en la ronda 1 en amd64 y arm64).
5. **Publicación.** El usuario crea la etiqueta `experience-v2` después de integrar el cambio en `main`. El workflow publica la imagen y abre el PR que fija su digest en `internal/experience/published.go`. Mientras tanto, las pruebas usan la imagen local (`experience/build.sh`).

## Criterio de amenaza

El contenedor puede escribir `~/.config/zellij/config.kdl`, pero zellij corre dentro del mismo contenedor: cambiar ese archivo no le da ningún poder nuevo (ADR-0021 y ADR-0022). yoby solo pasa una ruta en el entorno y nunca lee el archivo desde el target.

## Risks / Trade-offs

- **Configuración del usuario escrita para zellij 0.45 (la imagen trae 0.46.1):** puede fallar o abrir el asistente. Es responsabilidad del usuario, pero la tarea 3.2 la prueba con su archivo real antes de cerrar, para avisarle.
- **La prueba de integración de `experiencia.txtar` no crea la sesión** (usa una terminal falsa que solo registra argumentos). La sesión real con la configuración propia se prueba en `open_integration_test.go`, con su PTY y `open --here`. La configuración de prueba debe dejar el atajo de desconexión que esa prueba usa.
- **Tamaño de la imagen:** `ffmpeg` agrega bastante peso. Se acepta, porque el usuario usa las previsualizaciones de yazi.
