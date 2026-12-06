# ADR-0016: Publicación, herramientas y dotfiles de la experiencia

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0018](./0018-experiencia-de-cada-workspace.md)
- **Fecha:** 2026-12-03

## Contexto

Hasta H3a, la imagen de experiencia solo existía si cada usuario la construía con `experience/build.sh`, y traía lo mínimo. El [ADR-0005](./0005-mise-como-motor-de-capas.md) fijó que las herramientas de la experiencia se instalan al construir la imagen y que sus dotfiles de shell usan `block`. Los spikes del 2026-12-03 con mise 2026.12.1 mostraron que:

- `block` no es un modo de mise, sino una entrada de edición (`"<archivo>/<id>" = { block = … }`).
- Una edición (`block`, `line` o `merge`) y un reemplazo completo del mismo archivo hacen fallar `mise dot apply` (`target is a symlink`).
- `mise install --system --locked` instala al construir la imagen en `/usr/local/share/mise/installs`, fuera del `~/.local/share/mise` que tapa el montaje de `user/mise/`. Con eso, las herramientas quedan activas sin reinstalarse y un proyecto puede fijar otra versión.

## Opciones Consideradas

Para distribuir la imagen:

1. **Solo construcción local** — Sin infraestructura / cada máquina construye la suya, sin garantía de que sean iguales.
2. **Publicar en cada cambio, con una sola etiqueta móvil** — Siempre lo último / nadie decide cuándo actualizar, en contra del [ADR-0001](./0001-proposito-y-alcance.md).
3. **Dos canales: `main` para probar y versiones `experience-vN` fijadas por digest en yoby** — Pruebas sin fricción y actualización deliberada / un workflow y un paso más al publicar.

## Decisión

Elegimos la **opción 3**.

- **Publicación:** un workflow de GitHub Actions publica en GHCR, como paquete público `ghcr.io/yohanyflores/yoby-experience`, para `linux/amd64` y `linux/arm64`, con la procedencia de su construcción (attestation).
  - Con cada cambio en `experience/` integrado en `main`, publica las etiquetas `main` y `sha-<commit>`.
  - Con cada etiqueta `experience-vN` del repositorio, publica esa versión y abre un PR que fija su digest en el código de yoby.
- **Qué imagen usa yoby:** por defecto, la que su versión trae fijada por digest. La descarga si falta, y nunca la vuelve a descargar. `local.toml` puede elegir otro canal por máquina:
  - `experience = "main"`: la última del canal `main`, que se descarga en cada uso si cambió.
  - `experience = "local"`: la de `experience/build.sh`, que nunca se descarga.
- **Herramientas de la experiencia:**
  - Las declara `experience/mise/config.toml`, con su `mise.lock`, que fija versión y checksum para las dos arquitecturas. Se instalan al construir con `mise install --system --locked`. La etiqueta `dev.yoby.experience.tools` las lista todas, también las aplicaciones de Python, con el nombre con que el perfil las declararía en mise. Si el nombre del registro no coincide con el del comando (por ejemplo, `github:fish-shell/fish-shell`), se declaran con `[tool_alias]`.
  - Solo entra una herramienta cuyo proyecto publique checksums o firmas de sus binarios, o cuyos binarios estén en una release oficial de GitHub con el sha256 que GitHub publica para cada archivo. Queda fuera una herramienta sin ninguna de las dos cosas, como una release en Codeberg sin hashes.
  - Lo básico del sistema (`python3`, `curl`, `sqlite3`, `less`, `procps`, terminfo, `file`, compresores) viene de apt, sin versiones fijadas: los targets bajan la imagen publicada por digest.
  - Las aplicaciones en Python se instalan en entornos propios sobre ese `python3`, con los hashes de todas sus dependencias.
- **Dotfiles de la experiencia** (reemplaza la regla de `block` del ADR-0005 y la de la autoactualización de los agentes):
  - La experiencia no edita archivos de shell del home. Su configuración de shell va en `/etc/bash.bashrc` y `/etc/fish/conf.d/`, que se leen antes que los del usuario.
  - Los defaults de sus aplicaciones usan `merge = "missing"`, o `template` con `vars` para formatos que mise no combina, como hasta ahora.
  - La etiqueta `dev.yoby.experience.dotfiles` lista los archivos del home a los que aplica defaults.
  - La autoactualización de los agentes la apagan sus envoltorios ([ADR-0015](./0015-agentes-de-codigo-en-el-target.md)).
- **Dotfiles del perfil:** primero `block` o `line` para agregar, después `merge = true` para fijar claves, y como último recurso el reemplazo completo. yoby rechaza dos choques:
  - una edición y un reemplazo completo del mismo archivo, al validar el catálogo;
  - un reemplazo completo de un archivo al que la experiencia aplica defaults, al abrir.
- **Contrato:** sube a la versión `3` ([ADR-0013](./0013-motor-con-docker-compose.md)). Suma:
  - la etiqueta de dotfiles, obligatoria;
  - la lista completa de herramientas;
  - los envoltorios de los agentes en el `PATH`;
  - los padres de los montajes de los agentes, atravesables (`0755`) por cualquier UID, incluido `/home/yoby`, porque los contenedores efímeros de yoby corren con el UID del usuario sin ajustar el de la imagen.

## Consecuencias

- **Positivas:**
  - Todas las máquinas usan la misma imagen, verificable por su digest y su procedencia.
  - Actualizar la experiencia es un acto deliberado, y probarla no exige etiquetar.
  - Las herramientas de la experiencia no se descargan en cada target ni ocupan `user/mise/`.
  - Un perfil puede reemplazar `~/.bashrc` sin perder la configuración de la experiencia. Los choques de dotfiles se detectan antes de abrir, con un mensaje accionable.
- **Negativas / Trade-offs:**
  - La imagen pesa más, y la primera apertura en una máquina la descarga.
  - La lista de herramientas exige mantener el lockfile de la experiencia.
  - Una herramienta útil queda fuera si no tiene checksums ni firmas de su proyecto ni hashes en GitHub.
  - Los paquetes de apt pueden variar entre dos construcciones de la misma fuente.
  - Publicar depende de GitHub Actions y GHCR.
