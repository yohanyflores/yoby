# Plantillas de herramientas y servicios

Conversación del 2026-12-27. Es una exploración: no decide nada. Lo que se decida pasa a un ADR, al roadmap o a un cambio.

## Decisión recomendada

- Una entidad nueva en el catálogo: una **plantilla que se copia**, nunca una referencia. Elegir una plantilla escribe la línea en el `mise.toml` del proyecto o en `profile/config.toml`. La plantilla guarda qué y cómo; el proyecto, la versión que usa. Editar una plantilla no toca los proyectos que ya la usan.
- Descartado: que el proyecto referencie la plantilla y yoby genere `mise.toml`. Rompe `mise.toml` como fuente, la importación y el lockfile por capa.

## Entidad

- `presets/tools/<id>.toml`: `key` (la clave de mise con su backend, por ejemplo `aqua:jqlang/jq` o `npm:prettier`), `version` por defecto, `options` opcional y `description` opcional.
- El id es el nombre normalizado de la herramienta (el último segmento, en minúsculas), como compara el lockfile: no hay dos plantillas de la misma herramienta.
- Compartir entre hosts ya lo da el catálogo en git. Compartir con otras personas queda fuera de alcance.

## Validación con mise

- Al crear una plantilla o escribir texto libre, se le pregunta a mise en la imagen de experiencia: resolver en el registro y listar versiones. Si no existe, no se guarda.
- Al elegir una plantilla ya validada, sin red, salvo que se pida otra versión.
- Una caché local del registro, con un plazo, porque levantar un contenedor tarda.
- Pendiente: un spike de qué da cada comando en la imagen (`mise registry`, `mise ls-remote`, `mise search`).

## Buscador (un componente común de la TUI)

- `a` en la pestaña herramientas busca en tres fuentes, en este orden:
  1. tus plantillas;
  2. lo que ya usan tus otros proyectos y el perfil, con «guardar como plantilla»;
  3. el registro de mise, o texto libre, validado.
- Al elegir: la versión, se escribe la línea en `[tools]`, un commit y el aviso de fijar. `x` quita.
- El editor de `mise.toml` sigue para lo que una línea no cubre.
- Riesgo: editar `mise.toml` sin romper el formato ni los comentarios. Edición por línea en `[tools]`, como el ícono del workspace; lo que no sepa editar va al editor.

## Servicios: el mismo patrón

- `presets/services/<id>.toml`: imagen, tag, puertos, variables (sin secretos), volúmenes y healthcheck. Se valida que la imagen y el tag existan.
- Antes hay que decidir cómo declara servicios un proyecto: es el hito «Servicios y túneles». El ADR define el concepto para los dos usos, y los servicios se implementan en ese hito, con el mismo buscador.

## Tareas: un tercer tipo de plantilla

- Hoy una tarea sale de tres lugares: `[tasks]` en `projects/<id>/mise.toml`, escrita a mano, que yoby no lista; la importación (`mise-imports.toml`), que la ficha sí muestra; y el `mise.toml` del repositorio, que es el origen de la importación.
- El editor de `mise.toml` ya sirve para las tareas escritas a mano: abre el archivo completo y la validación cubre `[tasks]`. Las importadas no se editan: se cambian volviendo a importar o retirando la importación.
- Falta que la ficha muestre las tareas escritas a mano, al menos por nombre, en la pestaña herramientas. Es un cambio chico, aparte.
- Una plantilla de tarea tiene sentido, pero vale menos que una de herramienta:
  - se reutiliza menos, porque una tarea depende del repo (comando, carpeta, dependencias); se repiten solo las genéricas, como formatear con prettier, actualizar dependencias o abrir lazygit;
  - no hay contra qué validarla: es código que se ejecuta, así que solo se comprueba que el TOML esté bien;
  - arrastra herramientas: una tarea de prettier necesita `npm:prettier`, y al elegirla el buscador ofrece también esa plantilla o avisa si falta, como las dependencias de la importación.
- `presets/tasks/<id>.toml` copia una tabla `[tasks.<nombre>]`. El ADR define el concepto para los tres tipos, y las tareas van después de las herramientas.

## Orden

1. Terminar el editor de `mise.toml`, en curso en `manager-red-herramientas-y-perfil`.
2. Spike de los comandos de mise en la imagen.
3. ADR «plantillas en el catálogo», para herramientas, tareas y servicios.
4. Cambio de herramientas: la entidad, administrarla en «tuyo», el buscador con tres fuentes, y agregar y quitar en `mise.toml` y en `profile/config.toml`.
5. Tareas como tercer tipo, después de las herramientas.
6. Servicios dentro de su hito, reutilizando el buscador y la entidad.

Aparte y antes, si se quiere: listar las tareas escritas a mano en la pestaña herramientas.
