# ADR-0034: Editor por defecto de la experiencia

- **Estado:** Propuesto
- **Fecha:** 2026-12-22

## Contexto

El editor del workspace se declara en las capas de mise (`EDITOR`, `VISUAL`), y `yoby view` lo lee de ahí ([ADR-0031](./0031-abrir-y-traer-rutas-del-workspace.md)). El servidor de zellij arranca sin mise activado: no ve esas variables ni tiene los editores en su `PATH`, así que "editar el historial del panel" busca `vi`, que la imagen no trae, y falla sin avisar en pantalla. Lo mismo le pasa a cualquier programa que use `EDITOR` y no corra dentro de una shell con mise.

## Opciones Consideradas

1. **`scrollback_editor` en la configuración de zellij** — sin código nuevo / no sirve con la configuración del perfil, que yoby no modifica ([ADR-0025](./0025-configuracion-de-zellij-del-perfil.md)), y repite el valor de `EDITOR`.
2. **Arrancar zellij con `mise exec`** — el servidor ve las capas / las congela al crear la sesión: un cambio de editor o de versión no llega hasta recrearla.
3. **Comando `yoby-editor` en la imagen, fijado como `EDITOR`** — resuelve el editor en cada uso y sirve para zellij, git y los demás / exige publicar otra imagen.

## Decisión

Elegimos la **opción 3**.

- La imagen trae `/usr/local/bin/yoby-editor` y fija `EDITOR=yoby-editor`. El comando abre los archivos con `$VISUAL` o `$EDITOR` de las capas de mise del workspace, o con `nvim`, la misma regla que `yoby view`. Una capa que declara el propio `yoby-editor` cuenta como si no declarara editor, para que no se llame a sí mismo sin fin.
- Es solo un valor por defecto: en una shell con mise activado manda el `EDITOR` de las capas, y en zellij, el `scrollback_editor` del perfil.
- No cambia el contrato de la imagen: yoby no depende del comando, y las imágenes anteriores siguen sirviendo.

## Consecuencias

- **Positivas:** el editor se declara una sola vez, en mise, y vale para zellij, `git commit` y `yoby view`.
- **Negativas / Trade-offs:** zellij solo pasa la línea a los editores que reconoce por su nombre, así que el historial se abre al principio del archivo y no en la posición del scroll.
