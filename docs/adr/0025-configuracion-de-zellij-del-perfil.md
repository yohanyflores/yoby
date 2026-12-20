# ADR-0025: Configuración de zellij del perfil

- **Estado:** Aceptado
- **Fecha:** 2026-12-19

## Contexto

El [ADR-0005](./0005-mise-como-motor-de-capas.md) fijó que zellij se personaliza solo con las `vars` que expone la experiencia, sin reemplazo completo, porque yoby dependía de su configuración: la sesión, copiar al seleccionar y `write-chars`. En la práctica, la imagen fija `ZELLIJ_CONFIG_FILE` con su configuración, así que un `config.kdl` del perfil no tiene efecto. La configuración real del usuario (atajos propios, tema, modo inicial y shell) no cabe en unas pocas `vars`. Además, KDL es un formato que mise no combina. Ninguna función actual de yoby depende de una opción del archivo: el nombre de la sesión y `ZELLIJ_SOCKET_DIR` van por la línea de comandos y el entorno, y `write-chars` no depende de la configuración.

## Opciones Consideradas

1. **Solo `vars` de la experiencia (lo vigente)** — yoby controla la configuración / el usuario no puede traer la suya, y cada personalización obliga a exponer una `var` nueva.
2. **Configuración del perfil, que yoby revisa y corrige** — garantiza copiar al seleccionar y OSC 52 / yoby tiene que leer KDL, y con una plantilla de mise solo sabe qué contiene después de generarla dentro del contenedor.
3. **Configuración del perfil, y yoby fuerza sus opciones al lanzar zellij** — no toca el archivo / depende de qué opciones admite la línea de comandos de zellij, y fuerza decisiones que son del usuario.
4. **Configuración del perfil, que yoby usa tal cual** — lo más simple; funciona igual con un archivo plano o una plantilla / si el usuario fija un `copy_command`, el portapapeles por OSC 52 deja de funcionar en remoto, y es su decisión.

## Decisión

Elegimos la **opción 4**.

- **Quién decide:** el perfil del catálogo. Si el perfil despliega `~/.config/zellij/config.kdl` o la carpeta `~/.config/zellij` entera (una entrada de `[dotfiles]` que escribe el archivo, en cualquier modo, incluido `template`; `mode = "absent"` no cuenta), yoby crea y conecta las sesiones de zellij con `~/.config/zellij/config.kdl` del contenedor. Si no, usa la configuración de la imagen. No decide por los archivos que haya en el home, que persiste entre `open`.
- **Cómo:** con `ZELLIJ_CONFIG_FILE` en el entorno de cada comando de zellij que crea o conecta una sesión: la del workspace, en un target local y en uno remoto, y las de las lanes, que son solo locales.
- **yoby no lee, valida ni modifica el archivo.** Lo que contenga, incluida la shell (`default_shell`), es del usuario. Para que esa elección funcione, las shells de la experiencia (bash y fish) están en el `PATH` del sistema, sin depender de que mise esté activado.
- **Funciones futuras:** si una función de yoby llega a necesitar una opción de zellij, la pasa al lanzar la sesión, por la línea de comandos o el entorno, nunca editando el archivo del usuario.

## Consecuencias

- **Positivas:** el usuario trae su zellij completo, plano o como plantilla con `vars`, y lo ve igual en local y en remoto. yoby no necesita leer KDL ni conocer las versiones del formato.
- **Negativas / Trade-offs:** una configuración del perfil incompleta o escrita para otra versión de zellij puede abrir su asistente o fallar al crear la sesión, y eso lo resuelve el usuario en su catálogo. Con un `copy_command` propio, copiar desde un target remoto deja de funcionar. Este ADR reemplaza la regla de zellij del ADR-0005; el resto de ese ADR sigue vigente.
