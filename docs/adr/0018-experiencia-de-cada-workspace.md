# ADR-0018: Experiencia de cada workspace y su actualización

- **Estado:** Propuesto
- **Fecha:** 2026-12-04

## Contexto

El [ADR-0016](./0016-publicacion-y-dotfiles-de-la-experiencia.md) fija en cada versión de yoby la imagen de experiencia que usan todos los comandos. Al actualizar yoby, cada workspace queda con un contenedor de otra imagen: `open` no le aplica las capas y sugiere recrearlo, sin mostrar qué cambia ni qué choca con el perfil, y sin camino para volver atrás. El mecanismo de actualización del [ADR-0005](./0005-mise-como-motor-de-capas.md) (`mise dot diff` y `mise upgrade --dry-run`) ya no aplica: las herramientas de la experiencia vienen instaladas en la imagen, y `~` se arma desde cero en cada arranque, así que `mise dot diff` no muestra nada. Un perfil con plugins (nvim, yazi) se puede romper con una versión nueva de una herramienta, de un modo que ningún diff predice.

## Opciones Consideradas

1. **Todos los workspaces usan la imagen de yoby (como hoy)** — Sin estado nuevo / recrear es la única forma de actualizar, y volver atrás exige un yoby anterior.
2. **Cada workspace recuerda su experiencia, que solo cambia con `experience upgrade` o `experience rollback`** — Actualización por workspace, con diff y vuelta a la anterior, sin consultar ningún registro / un archivo de estado por workspace y una regla de retención de imágenes.
3. **La versión de la experiencia se fija aparte de yoby, en el catálogo o en `local.toml`** — La misma experiencia en varias máquinas y cualquier versión publicada / hay que consultar el registro y declarar qué contratos acepta cada yoby, y en la práctica sigue atada a yoby mientras el contrato cambie seguido.

## Decisión

Elegimos la **opción 2**. Reemplaza la regla de actualización del ADR-0005 y, del ADR-0016, que todos los comandos usen la imagen que trae yoby. Los canales del ADR-0016 siguen definiendo cuál es la experiencia actual de yoby. Donde el [ADR-0013](./0013-motor-con-docker-compose.md) y el [ADR-0014](./0014-aplicacion-de-las-capas-de-mise.md) hablan de la imagen de experiencia actual (contenedor desactualizado, capas), pasa a ser la experiencia del workspace.

- **Experiencia del workspace:** yoby guarda en `.yoby/` del workspace, en el target, la imagen actual del workspace y la anterior: su identificador y, si la imagen lo tiene, su digest. `open` y `--recreate` usan la actual. Un workspace sin registro toma la imagen de su contenedor; sin contenedor, la experiencia actual de yoby. `open` lee y escribe el registro con el candado del workspace tomado, y lo escribe antes de crear o arrancar el contenedor. yoby observa todo contenedor del servicio `workspace` del proyecto de compose del workspace (no solo los de su proyecto del catálogo), con un candado por proyecto de compose, y ni `open`, `attach` ni `upgrade` usan, adoptan, recrean ni eliminan uno que no es del workspace. El registro se reemplaza siempre entero, de forma atómica.
- **Experiencia actual de yoby:** la que resuelve su canal. `project lock`, `profile lock` y los comandos de agentes siguen usándola. En cada ejecución se resuelve una sola vez a una identidad que no cambia (identificador y, si lo tiene, digest), y es esa la que se ejecuta.
- **Compatibilidad:** la experiencia del workspace cumple el contrato que espera esta versión de yoby, o `open` falla y sugiere `experience upgrade`. Con una experiencia compatible, las capas se aplican aunque no sea la actual.
- **Contenedor desactualizado:** la imagen se compara por identificador con la experiencia del workspace; la configuración se compara sin la referencia de la imagen, para que cambiar cómo se escribe (etiqueta, digest o identificador) no lo marque como desactualizado.
- **Actualizar:** `yoby experience upgrade [ws…]` muestra por workspace qué cambia (contrato, herramientas que entran, salen o cambian de versión), los choques con el perfil que harían fallar `open` y qué contenedores se eliminarán. Con `--yes`, toma el candado de cada workspace, revisa de nuevo y, sin choques, registra y confirma el origen si no lo estaba, elimina el contenedor observado por su identificador (sin pasar por compose, y solo si es suyo: monta la carpeta `repositories/` de ese workspace en la raíz actual) y registra la experiencia nueva, dejando la que tenía como anterior. El siguiente `open` crea el contenedor. Ese orden garantiza que un fallo o un corte nunca deja un contenedor con una experiencia distinta de la registrada, ni pierde el origen.
- **Volver atrás:** `yoby experience rollback <ws>`, con las mismas dos etapas, intercambia la actual y la anterior. Solo funciona si la anterior cumple el contrato de esta versión de yoby.
- **Retención:** como con los agentes ([ADR-0015](./0015-agentes-de-codigo-en-el-target.md)), se conservan la imagen actual y la anterior de cada workspace. Al actualizar, yoby borra solo la imagen que esa actualización dejó de tener como anterior, si tiene digest con que volver a descargarla, ningún workspace de la raíz de yoby actual la registra, no es la experiencia actual de yoby y ningún contenedor la usa. Nunca borra una construcción local, que no se puede recuperar. Si algún registro no se puede leer, no borra nada.

## Consecuencias

- **Positivas:**
  - Actualizar yoby no cambia ningún workspace.
  - Cada actualización se puede revisar antes de aplicarla, se prueba en un workspace y se revierte con un comando.
  - Las imágenes publicadas que dejan de servir se borran solas; borrar una por error solo cuesta volver a descargarla.
- **Negativas / Trade-offs:**
  - Hay estado nuevo en `.yoby/` que yoby debe mantener coherente con el contenedor.
  - Aplicar una actualización elimina el contenedor: las sesiones se cierran y hay que volver a `open`.
  - Un cambio de contrato obliga a actualizar cada workspace antes de abrirlo, y no deja volver a una experiencia de otro contrato.
  - Las versiones que muestra el diff salen del lockfile de mise de cada imagen: las herramientas que no están en él solo aparecen como agregadas o quitadas.
  - Con los canales `main` y `local`, `--yes` aplica la imagen del canal en ese momento, aunque haya cambiado desde la revisión.
  - Las construcciones locales viejas se acumulan hasta que el usuario las borra.
  - La limpieza solo ve los registros de la raíz actual: puede borrar una imagen publicada que otra raíz o otro usuario del mismo Docker tiene como anterior, que tendrá que volver a descargarla (sin red, hasta tenerla no puede volver a ella). Tampoco se coordina con un `open` concurrente de la misma raíz: si en ese instante registra la imagen que se borra, ese `open` falla y el siguiente la vuelve a descargar.
  - `rollback` es un intercambio: repetirlo vuelve a la experiencia de la que se salió.
  - Varias máquinas con versiones distintas de yoby siguen teniendo experiencias distintas: fijarla en el catálogo queda para H4.
