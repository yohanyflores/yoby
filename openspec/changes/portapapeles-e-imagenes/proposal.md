## Why

Con los agentes de código el usuario necesita pasarles capturas y archivos, y copiar lo que ve en el workspace a su laptop. Hoy no hay forma de subir una imagen al workspace, y copiar por OSC 52 nunca se comprobó, ni en local ni en remoto. Es el cuarto paso del MVP, y el ADR-0006 ya fija el enfoque.

## What Changes

- **Copiar:** lo que se selecciona en zellij, y lo que copian por OSC 52 programas como micro, llega al portapapeles del host, en local y en remoto, si la configuración de zellij no desactiva la copia. Las ventanas de yoby permiten escribir en el portapapeles pero no leerlo.
- **`yoby send`:**
  - Sin argumentos, envía lo que hay en el portapapeles del host: los archivos copiados desde un gestor de archivos, después de que el usuario los confirme en el host, o, si no hay, la imagen.
  - Con argumentos, envía esos archivos.
  - Los deja en `/workspace/inbox/` sin sobrescribir y escribe sus rutas, sin Enter, en el panel con foco de la sesión de zellij.
  - Lee el portapapeles en Wayland (`wl-paste`) y en X11 (`xclip`).
- **`yoby receive`:** trae un archivo del contenedor al host, sin sobrescribir.
- **Atajo `ctrl+alt+v`:**
  - **kitty:** la ventana de cada workspace lo trae, sin tocar el `kitty.conf` del usuario.
  - **ghostty:** `yoby send --active-window` sirve para un atajo de Hyprland que agrega el usuario.
- **En remoto:** los bytes viajan por la copia de yoby del target. Ya no se usa `scp`.

## Non-goals

- Puertos (`yoby forward`): son el cambio siguiente.
- Enviar o recibir carpetas.
- Que un proceso del workspace lea el portapapeles del host.
- `send` hacia las sesiones de las lanes, que están congeladas.
- macOS y Windows.

## Capabilities

### New Capabilities
- `interaccion`: portapapeles entre el workspace y el host, envío y recepción de archivos, y atajos de terminal y de escritorio.

### Modified Capabilities
- Ninguna.

## Impact

- **Código:**
  - `internal/cli` y `internal/commands`: los comandos `send` y `receive`, más dos subcomandos ocultos del servidor del target.
  - `internal/terminal`: el atajo de kitty.
  - `internal/sys`: portapapeles del host, `hyprctl`, escritura anclada en `inbox/` y lectura desde el contenedor.
- **Imagen:** `experience/` solo si OSC 52 falla en la comprobación.
- **ADR nuevo:** «Envío y recepción de archivos». Reemplaza en parte el ADR-0006, porque cambia `scp` por la copia de yoby y define cómo se nombran los archivos, y amplía las líneas de comando remotas del ADR-0023.
