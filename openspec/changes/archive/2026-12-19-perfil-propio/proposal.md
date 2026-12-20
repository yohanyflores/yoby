## Why

El usuario quiere encontrar su entorno en cada workspace: su zellij, fish, micro, LazyVim y yazi. El perfil del catálogo ya despliega dotfiles, pero un `config.kdl` de zellij del perfil no tiene efecto, porque la imagen fija `ZELLIJ_CONFIG_FILE` con su propia configuración. Es el segundo paso del MVP, después del target remoto.

## What Changes

- Si el perfil despliega su propia configuración de zellij (`~/.config/zellij/config.kdl` o la carpeta `~/.config/zellij`), yoby crea y conecta con ese archivo la sesión del workspace, en local y en remoto, y las de las lanes, que son solo locales. El archivo puede ser plano o una plantilla de mise. yoby no lo lee ni lo corrige.
- La shell que abre zellij es la que fija esa configuración (`default_shell`), por ejemplo fish, que la imagen deja en el `PATH` del sistema. Sin configuración propia, sigue siendo bash.
- La imagen agrega el locale `en_US.UTF-8` y los paquetes que yazi usa para previsualizar: `chafa`, `ffmpeg`, `7zip` (comando `7z`) y `poppler-utils`.
- Se publica `experience-v2` y yoby fija su digest.

## Non-goals

- Variables de identidad del proyecto (tema y color) que yoby conozca y pida: van con la ventana de kitty.
- Llevar los dotfiles del usuario a su catálogo: es configuración del usuario, se hace por fuera del cambio.
- Traer al catálogo lo que se cambie dentro del contenedor.
- Cambiar el `LANG` por defecto de la imagen.

## Capabilities

### New Capabilities
- Ninguna.

### Modified Capabilities
- `experiencia`: la shell y la configuración de zellij pueden venir del perfil; básicos del sistema con `en_US.UTF-8` y las previsualizaciones de yazi.

## Impact

- `internal/catalog` (detectar la configuración de zellij del perfil), `internal/workspace` (planes de attach y sesiones de lanes), `internal/commands` (pasar el perfil a esos planes).
- `experience/Dockerfile`, publicación de `experience-v2` y `internal/experience/published.go`.
- ADR nuevo que reemplaza en parte el ADR-0005 (zellij sin reemplazo completo).
