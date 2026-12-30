# ADR-0044: Puertos del workspace: configuración y reenvíos vivos

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0045](./0045-control-del-workspace.md)
- **Fecha:** 2026-12-27

## Contexto

Reenviar un puerto (ADR-0030, ADR-0043) solo dice qué puerto local tomó. No hay forma de darle un nombre a un puerto, de pedir siempre el mismo puerto local ni de decir qué hacer cuando aparece. Tampoco se sabe qué reenvíos están vivos: cada uno vive en su pestaña y nadie más lo ve ni lo puede cortar. La referencia es la vista de puertos de VS Code. Ahí la receta, que va en el `devcontainer.json` del repositorio, dice qué puertos expone la aplicación, con su nombre y qué hacer al aparecer. Lo que se cambia a mano en una instancia queda solo en esa instancia. En yoby, la receta es el proyecto y la instancia es el workspace.

## Opciones Consideradas

1. **Solo en el workspace** — Simple / cada workspace nuevo del mismo proyecto empieza de cero.
2. **En el proyecto y en el workspace, que gana campo por campo** — Es el modelo de VS Code: un workspace nuevo ya sabe que el 5173 es «web», y lo que se cambia en uno no toca a los demás / dos lugares y una regla de precedencia.
3. **Solo en el proyecto** — Un lugar / lo que se cambia en un workspace cambia todos, y dos workspaces que piden el mismo puerto local chocan siempre.

## Decisión

Elegimos la **opción 2**.

- **Dónde se guarda:** la receta va en `projects/<id>/ports.toml`, que es opcional y se edita con el editor, como `mise.toml`. Los cambios de un workspace van en su ficha, `workspaces/<id>.toml`, con las mismas tablas. yoby los escribe desde la ficha o con `yoby workspace port`.
- **Formato:** una tabla por puerto del contenedor, con tres campos opcionales:

  ```toml
  [ports.5173]
  label = "web"          # nombre, hasta 40 caracteres, sin caracteres de control
  local = 5173           # puerto local fijo, 1–65535
  on_appear = "open"     # notify (por defecto) | silent | forward | open | ignore
  ```

- **Precedencia:** campo por campo, el workspace gana sobre el proyecto.
- **Un puerto definido** es uno que declara el proyecto o el workspace, aunque sea con una tabla vacía (`[ports.3000]`). Definirlo es pedir que se reenvíe, escuche algo o no: el reenvío espera a que escuche. Quitar un campo deja el puerto definido; solo quitar la tabla lo deja de definir.
- **El puerto local configurado es fijo:** `forward` lo usa como si se hubiera escrito `<puerto>:<local>`. Si está ocupado, falla y lo dice; no elige otro en silencio.
- **Al aparecer:** se aplica a un puerto que empieza a escuchar mientras alguien lo mira. Hasta que exista el panel del workspace, ese alguien es la pestaña red de la ficha, que vuelve a consultar cada 5 s. Los valores:
  - `notify`: lo marca y avisa;
  - `silent`: solo lo lista;
  - `forward`: lo reenvía;
  - `open`: lo reenvía y abre el navegador cuando está listo;
  - `ignore`: no lo lista, salvo que esté reenviado, para poder detenerlo.

  Lo que ya escuchaba al empezar a mirar no dispara nada.
- **Reenvíos vivos:** cada `forward`, cuando queda listo, deja un registro por puerto en `$XDG_RUNTIME_DIR/yoby/forwards/<ws>/<puerto>.json`. El registro tiene el puerto, el puerto local, el PID y el estado: `ready`, o `retrying` mientras `--keep` espera para volver a intentar. Se borra al terminar. Al leerlos se descartan, y se borran, los de un proceso que ya no existe o que no es un `yoby forward`. Sin `XDG_RUNTIME_DIR` no hay registro: el reenvío funciona igual, pero no se lista.
- **El estado de cada puerto**, cruzando lo que escucha en el contenedor con el registro. En la ficha va con un color:
  - **verde:** reenviado, con una aplicación escuchando detrás;
  - **amarillo:** reenviado, pero sin aplicación detrás (suele estar reiniciándose, y el reenvío conecta solo cuando vuelve) o reintentando;
  - **rojo:** definido y sin reenviar, escuche o no; o reenviado, pero la aplicación escucha donde `forward` no llega;
  - **sin color:** escucha, sin definir ni reenviar. Es lo normal, no un error.
- **Cortar un reenvío:** `forward --stop` le manda SIGTERM al proceso del registro, que termina limpio, incluso con `--keep`. Su pestaña se cierra con él.

## Consecuencias

- **Positivas:** la ficha muestra qué está reenviado y a qué dirección, deja cortarlo y abrirlo, y recuerda cómo tratar cada puerto. Un workspace nuevo hereda la receta del proyecto.
- **Negativas / Trade-offs:** «al aparecer» solo funciona con la ficha abierta en red, y cada consulta es una conexión al servidor. Un registro lo puede leer o borrar cualquier proceso del mismo usuario en el host. Cortar un `forward` que sostiene varios puertos los corta todos. Cuando exista el panel del workspace, el panel vigila los puertos y este ADR se revisa en esa parte.
