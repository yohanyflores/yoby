# ADR-0033: Apagar y borrar workspaces

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0046](./0046-worktrees-del-workspace.md)
- **Fecha:** 2026-12-22

## Contexto

El [ADR-0004](./0004-persistencia-y-montaje.md) fijó que borrar un workspace elimina por defecto el contenedor y no sus datos, y que cada tipo de dato se borra con una acción aparte. Se escribió antes de que existiera el ciclo de vida. Hoy el contenedor ya es descartable (`open --recreate`), y lo que falta es apagarlo y deshacerse de un workspace entero. Con esa regla, un workspace borrado seguiría en el catálogo, casi igual que apagado, o dejaría una carpeta huérfana que `workspace create` no reusa. El riesgo real de borrar es perder trabajo que solo existe ahí: cambios sin commitear, commits sin subir y stashes.

## Opciones Consideradas

1. **Mantener la regla: borrar solo el contenedor** — Nunca pierde datos / no libera disco ni el nombre, y deja la limpieza a mano, sin ninguna comprobación.
2. **Borrar todo con una confirmación simple** — Lo más directo / un «sí» por costumbre pierde trabajo que no está en otro lado.
3. **Borrar todo, con una revisión del trabajo en riesgo y una confirmación proporcional** — Protege justo lo que no se puede recuperar / hay que correr Git sobre repositorios expuestos, y la revisión puede avisar de más.

## Decisión

Elegimos la **opción 3**. Apagar y borrar son dos comandos distintos: `stop` nunca toca datos, y `delete` los borra todos.

- **Qué borra `delete`:** el contenedor y su red, la carpeta entera del workspace en el target y su archivo del catálogo. Nunca `user/`, que comparten los workspaces.
- **Qué es trabajo en riesgo:** en cada repositorio y cada worktree de lane, los cambios sin commitear, los commits que no están en ninguna rama remota conocida y los stashes. Lo que no se puede revisar entero también cuenta como en riesgo: un aviso de Git, una operación a medias, un submódulo con contenido, un archivo con un filtro de Git o un checkout que no es el esperado nunca se informan como limpios. Los archivos ignorados por Git se informan, pero no cuentan: casi siempre son dependencias, y contarlos haría escribir el nombre siempre. Las etiquetas tampoco cuentan: una etiqueta descargada puede apuntar a un commit que ya no está en ninguna rama remota.
- **Confirmación proporcional:** un sí o no cuando todo está a salvo; el nombre exacto del workspace cuando hay trabajo en riesgo. Pedir siempre el nombre lo volvería un reflejo. Sin terminal, `--yes` solo alcanza para el primer caso, y el segundo exige además repetir el nombre en `--discard-work`.
- **Dónde corre la revisión:** en el contenedor desechable de Git del [ADR-0021](./0021-git-del-workspace-en-un-contenedor-desechable.md), en el target del workspace. En un target remoto lo abre la copia de yoby del target ([ADR-0023](./0023-yoby-en-el-target-remoto.md)), y vuelve solo el resultado. A diferencia de las lanes, ese contenedor monta los repositorios en solo lectura, porque Git puede ejecutar programas que configura el repositorio.
- **Sin la imagen:** es una excepción a la regla del ADR-0021 de que el comando falla. Si la imagen del workspace no está en Docker o no sirve para la revisión, los repositorios quedan como no revisados y borrar exige el nombre: si no, un workspace viejo no se podría borrar sin descargar antes su imagen. No se descargan imágenes. Que Docker, el contenedor de Git o la conexión fallen durante la revisión no es ese caso: el comando falla y no borra nada.
- **Orden del borrado:** primero el target y al final el catálogo. En el target, el contenedor, su red y la carpeta, en ese orden, para que nadie escriba en ella. La carpeta se aparta con un renombre dentro de `<raíz>/workspaces/`, a `.deleting-<ws>`, y recién ahí se borra. Ese nombre queda reservado para yoby, y ningún workspace puede llamarse así: una carpeta real con ese nombre es siempre el resto de un borrado ya confirmado, y se borra sin revisarla. Un enlace o un archivo ahí se rechaza. El workspace sigue en el catálogo hasta que no queda nada, así que repetir el comando completa un borrado cortado.
- **Referencias al workspace en `local.toml`:** la configuración de un workspace que no existe se ignora. `local.toml` es de cada host y el catálogo es de todos, así que borrar en uno no puede limpiar los demás.

Reemplaza en parte el [ADR-0004](./0004-persistencia-y-montaje.md), la regla «Borrar un workspace», y el [ADR-0021](./0021-git-del-workspace-en-un-contenedor-desechable.md), solo en lo que hace `delete` cuando falta la imagen.

## Consecuencias

- **Positivas:**
  - Un workspace que ya no se usa libera su disco, su red de Docker y su nombre con un comando.
  - El trabajo que solo existe en el workspace no se pierde con una confirmación por costumbre.
- **Negativas / Trade-offs:**
  - Lo borrado no se recupera, salvo el archivo del catálogo, que queda en su historial de Git.
  - La revisión no se conecta a los remotos: puede avisar de commits que ya se subieron desde otra máquina, y no nota que alguien borró una rama en el remoto.
  - Un secreto que solo está en un archivo ignorado, como un `.env`, se borra con un «sí»: la revisión informa cuántas entradas ignoradas hay.
  - Un repositorio con submódulos descargados o con filtros, como Git LFS, siempre exige escribir el nombre.
  - Un error de escritura en el nombre de una tabla `[interaction.workspaces.<ws>]` ya no se detecta.
  - Un servidor que ya no existe impide borrar sus workspaces con yoby: hay que quitar el archivo del catálogo a mano.
