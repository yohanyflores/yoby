# Exploración: la TUI de yoby

> **Estado:** lluvia de ideas. Nada de lo que hay aquí está decidido. Lo que se decida pasa a un ADR, al [ROADMAP](../../ROADMAP.md) o a un cambio de OpenSpec; esta carpeta queda como referencia.

yoby tendrá dos TUIs, que corren en **kitty primero y en ghostty después**:

- **El manager:** lo que se abre en el host para elegir, crear, apagar o borrar un workspace. Se usa poco rato: su trabajo es llevarte a la ventana del workspace y quitarse del medio.
- **El panel del workspace:** el tab de control de la ventana de cada workspace. Siempre está abierto, pinta las señales en el tab de kitty, y se entra y se sale con un atajo.

Las dos solo presentan lo que da la capa de comandos ([ADR-0002](../../adr/0002-lenguaje-y-runtime-del-launcher.md)).

## Lo que aprendimos de las pruebas

Se hicieron dos pruebas desechables con datos falsos. Su código está en [`prototipos/`](prototipos/).

### Prueba 1: minimalismo ANSI (rechazada)

La idea era evitar el *AI slop* quitando todo: solo los 16 colores de la terminal, sin bordes, texto plano y una fila de teclas.

![Manager de la prueba 1](capturas/v1-manager.png)

El resultado se ve pobre, no sobrio:

- **Sin identidad:** nada dice "yoby".
- **Sin jerarquía:** todo es texto del mismo peso.
- **Pantalla vacía:** diez líneas de datos y veinte en blanco.
- **Selección débil:** un `▸` y negrita.
- **La barra inferior es una lista de teclas,** no una barra de estado.

**Lección:** evitar el slop no es quitar diseño. El slop es lo genérico, y se evita con una identidad deliberada.

### Prueba 2: htop, btop, yazi y zellij (aprobada en lo visual)

![Manager de la prueba 2](capturas/v2-manager.png)

![Panel de la prueba 2](capturas/v2-panel.png)

| Referencia | Qué se tomó |
| :--- | :--- |
| btop | Paneles con borde redondeado, título incrustado y numerado (`¹ workspaces`), etiqueta abajo a la derecha (`1/6`), medidores `■` con degradado verde → rojo y gráficos de varias filas |
| zellij | Barra superior con píldoras y barra inferior con el modo (`NORMAL`, `BORRAR`, `NUEVO`) y las teclas en cajitas; el panel con foco resalta su borde |
| htop, yazi | Selección como barra con fondo, con una marca de color a la izquierda |
| propio | Naranja de yoby (`#FF8F5A`) y un color por proyecto, que tiñe su píldora, su `■` y el borde de su detalle |

Más capturas: [crear](capturas/v2-crear.png), [borrar con trabajo en riesgo](capturas/v2-borrar.png), [target caído](capturas/v2-caido.png), [panel con un túnel a producción](capturas/v2-panel-prod.png), [manager vacío](capturas/v2-vacio.png), [panel a 80×24](capturas/v2-panel-80x24.png).

**Ojo:** se aprobó el aspecto, no el contenido. En la prueba 2, varios paneles están porque llenan la pantalla, no porque sirvan. El siguiente paso es buscarle utilidad a cada espacio.

### Prueba 3: el manager con contenido útil (por revisar)

![Manager de la prueba 3](capturas/v3-pendiente.png)

Solo el manager, con Bubble Tea v2. A la izquierda hay tres paneles en cascada, como en lazygit: **proyectos → servidores → workspaces**. Cada uno acota al siguiente y empieza en "todos", así que elegir proyecto o servidor es opcional. El de servidores ocupa una línea y se abre al entrar en él. Un workspace siempre tiene proyecto; un proyecto puede no tener workspaces.

Las labels (por ejemplo, un cliente) son del proyecto y se eligen con `f`, en el panel de proyectos. Con una elegida no aparece nada de los demás, ni sus servidores ni sus avisos: **un cliente no debe ver el nombre de otro**. Las elegidas se ven en la barra superior. El manager recuerda el último filtro. `/` busca mientras se escribe, en proyectos o en workspaces, según el panel activo.

A la derecha, lo elegido: del workspace, el ícono de su proyecto, el contenedor y la ventana por separado, y los repositorios con lo que falta subir. Salen CPU, memoria, ruta y experiencia. Los íconos son de DiceBear, elegidos a mano para la prueba.

Para el uso diario: los workspaces van por último uso, `!` marca los que tienen trabajo sin subir, apagar pregunta antes, abrir y crear van por pasos sin bloquear lo demás y muestran el error si fallan, y `?` abre la ayuda. `n` crea un proyecto o un workspace, según el panel, en un formulario a la derecha con lo elegido ya puesto.

Datos que hoy no da ningún comando: labels e ícono del proyecto, último uso, repositorios con lo que falta subir (solo los revisa `workspace delete`), si hay una ventana abierta y los pasos de `open` y `create`.

Más capturas: [proyecto elegido](capturas/v3-proyecto.png), [servidor elegido](capturas/v3-servidor.png), [elegir labels](capturas/v3-labels.png), [con una label](capturas/v3-label.png), [buscar un proyecto](capturas/v3-buscar-proyecto.png), [buscar un workspace](capturas/v3-buscar.png), [borrar](capturas/v3-borrar-limpio.png), [borrar con trabajo en riesgo](capturas/v3-borrar.png), [servidor caído](capturas/v3-caido.png), [proyecto nuevo](capturas/v3-crear-proyecto.png), [workspace nuevo](capturas/v3-crear-workspace.png), [abriendo](capturas/v3-abriendo.png), [no se pudo abrir](capturas/v3-fallo.png), [apagar](capturas/v3-apagar.png), [ayuda](capturas/v3-ayuda.png), [80×24](capturas/v3-80x24.png).

Un segundo agente revisó esta prueba: [hallazgos y respuesta](revision.md).

### Prueba 4: retomar un workspace (por comparar)

![Manager centrado en workspaces a 80×24](capturas/v4-80x24.png)

La pregunta es **¿sueles volver a un workspace conocido o explorar primero un proyecto?** La v3 deja los proyectos siempre a la vista. La v4 reserva la columna izquierda para workspaces y muestra los filtros arriba. `1` y `2` despliegan la cascada de la v3; `Enter` vuelve a la lista. `f` aplica las labels con `Enter` y vuelve directamente a workspaces. En ambas vistas `/` busca por nombre, proyecto y servidor dentro de las labels elegidas.

A 80×24, con los seis proyectos de la muestra, la v3 deja 8 filas útiles para workspaces y la v4 deja 20. La v4 usa dos líneas por workspace si caben y una si no. A la derecha separa el contenedor en el servidor de las ventanas en este host. El último uso, las ventanas y la revisión de Git son datos simulados.

**Para comparar:** ejecuta `go run . v4` desde `docs/exploraciones/tui/prototipos/v3` y alterna con `v` sin cambiar de selección. Con los filtros en «todos»:

- Elige `api-pagos`. ¿Se entiende qué hará `Enter` y por qué es distinto en `yoby-main`? Prueba a abrirlo y pulsa `Enter` de nuevo.
- Pulsa `f`, elige `acme` y busca `/pag`. ¿Distingues el remoto del local? ¿Desapareció el aviso de `vps-1`?
- Pulsa `Esc` y busca `facturas` con `1`, `/fac`, `Enter`. ¿Encontrarías ese proyecto sin workspaces si no supieras de antemano que existe? Esta es la principal ventaja de tener los proyectos siempre visibles.

Capturas: [v3 a 80×24](capturas/v3-80x24.png), [v4 a 120×30](capturas/v4-pendiente.png) y [búsqueda con una label](capturas/v4-buscar.png).

### Prueba 5: la lista se queda, el detalle cambia

![Workspaces y detalle a 80×24](capturas/v5-workspaces.png)

El manager abre en **workspaces**. La lista de la izquierda mantiene el lugar. A la derecha se ve el detalle de lo seleccionado o se trabaja sobre él. Abajo aparecen las acciones del panel con foco. No hay selectores arriba ni cambio de vista con `v`.

- **`/` busca** entre los workspaces visibles. `Enter` va a la ventana existente o abre una. `n` empieza un workspace.
- **[`f` filtra](capturas/v5-filtros.png)** por label, proyecto y servidor. Flechas para elegir, `Tab` para saltar de grupo, `Enter` para aplicar directamente. Para combinar, marca con `Espacio`, mira la lista y confirma con `Enter`. `Esc` descarta la prueba. Con una label activa, `l` muestra las otras solo si quieres cambiarla.
- **[`p` abre proyectos](capturas/v5-proyectos.png)** en el del workspace elegido. Moverse por el catálogo no filtra la lista. `e` edita, `n` crea un proyecto y `Enter` muestra sus workspaces. Si [aún no tiene ninguno](capturas/v5-proyecto-vacio.png), `Enter` propone crear el primero. Solo en ese caso se ofrece `d` para borrar el proyecto escribiendo su nombre.
- **`Esc` retrocede un paso.** Del formulario al proyecto, del proyecto al workspace. Desde la lista quita proyecto y servidor, conservando las labels.

Para probar la fluidez, parte de `api-pagos`, pulsa `p`, baja a `facturas` y pulsa `Enter`. Cancela dos veces: deberías seguir en `api-pagos`. Ahora prueba a crear un proyecto con `p`, `n`, un nombre y `Ctrl+S`. ¿Resulta evidente cómo crear su primer workspace?

La prueba usa el mismo módulo y los mismos datos simulados de las anteriores. Incluye la gestión de proyectos para evaluar el recorrido; no define las operaciones que admite el CLI.

### El elegido

![Día a día del prototipo elegido](capturas/elegido-dia.png)

El 2026-12-23 el usuario eligió el diseño, con partes de varias pruebas: [`prototipos/elegido/`](prototipos/elegido/README.md). Las otras quedan como referencia: las pruebas 3 a 5, las [mezclas](prototipos/mezclas/README.md) y los tres modelos de [`prototipos/modelos/`](prototipos/modelos/).

## Principios candidatos

- **Cada panel y cada barra se gana su lugar:** te dice algo que te importa con solo mirarlo, o te deja hacer algo desde ahí. Si no hace ninguna de las dos cosas, es adorno.
- **Identidad:** la paleta propia de yoby y el color de cada proyecto, definidos en un solo lugar del código.
- **Nada inventado:** lo que se muestra sale de un comando. Si falta un dato, primero se agrega al comando.
- **Estados completos:** cada pantalla define su versión vacía, cargando y con error.
- **Mirar antes de entregar:** todo cambio visual se renderiza a imagen y se revisa antes de mostrarlo.

## Un día con yoby (uso imaginado)

- **En la mañana se abre el manager.** Lo primero que se quiere saber no es la CPU, sino **en qué estaba ayer y qué pasó mientras no miraba**. Por ejemplo: "claude terminó el refactor en api-pagos hace 9 horas", "web-landing se cayó anoche", "vps-1 no responde".
- **Se elige un workspace y se entra.** Casi todo el tiempo se trabaja en el tab de la lane, con el agente. Al tab de control se va por pocas razones:
  - **el tab se puso amarillo:** ¿qué agente me espera y dónde? Saltar a él con una tecla;
  - **ver la app:** qué puerto está reenviado, y abrirla en el navegador con un clic;
  - **correr las pruebas o el lint:** las tareas del proyecto con su último resultado ("test falló hace 20 min"), y lanzarlas desde ahí;
  - **antes de terminar el día:** ¿subí todo? Repos con cambios sin commitear o commits sin subir.
- **Al final del día** se apagan los workspaces que no se usan, sin miedo a perder trabajo.
- **Una vez por semana** se borran workspaces viejos, se mira cuál ocupa más disco y se actualiza la experiencia cuando hay una nueva.

## Ideas por espacio

### Manager

| Espacio | Idea | Qué te dice o qué haces | Dato que falta |
| :--- | :--- | :--- | :--- |
| Lista | Además del estado: si algo te espera y la última actividad | Dónde retomar | Señales por workspace en `workspace list` |
| Detalle | Últimos eventos, repos con rama y trabajo sin subir, agentes que siguen corriendo, disco | En qué estabas y si es seguro apagar o borrar | Historial, estado de repos (borrar ya lo calcula), disco |
| Panel de abajo | Cambiar "targets" por **"te esperan"**: lo pendiente de todos los workspaces | La bandeja con la que empiezas el día | Señales de todos los workspaces |
| Barra superior | Estado de los targets, destacado solo cuando uno falla | Si un servidor no responde | Ya existe |
| Barra inferior | Modo, teclas y avisos (experiencia nueva disponible) | Qué puedes hacer ahora | Aviso de experiencia nueva |

### Panel del workspace

| Espacio | Idea | Qué te dice o qué haces | Dato que falta |
| :--- | :--- | :--- | :--- |
| Franja de atención | Se queda tal cual | ¿Me necesita algo ahora? | Señales |
| Agentes | Sesiones vivas, no versiones: qué agente en qué lane, si trabaja, espera o terminó, con qué cuenta; `enter` salta a él | A quién responder | Estado de las sesiones (hooks de los agentes) |
| Tareas (nuevo) | Tareas de mise con su último resultado y duración; `enter` la corre en un tab efímero | ¿Pasan las pruebas? | Último resultado de `yoby run` |
| Repos (nuevo) | Rama, cambios y commits sin subir | ¿Subí todo antes de apagar? | Estado de repos |
| Reenvíos | Se quedan, con el puerto como enlace que abre el navegador | ¿Dónde veo mi app? | Ya existe |
| Actividad | Se queda: la memoria del workspace | ¿Qué pasó mientras no miraba? | Historial de señales |
| Inbox | Baja a una línea en actividad ("llegó query.sql"), con una tecla para limpiar | Qué le pasé al agente | Ya existe |
| Recursos | Sale. Si la memoria se acerca al límite, es una señal en la franja (el caso del exit 137) | Por qué se cayó | `docker stats` |
| Ajustes | Salen de la pantalla, a una vista aparte con una tecla: se cambian muy poco | Configurar `view` y descargas | Ya existe |
| Lanes (congeladas) | El panel abre cada lane en un tab nuevo de kitty, lista las lanes con su estado y salta a su tab. El ROADMAP ya dice que las lanes y los tabs se abren desde el tab de control, no desde el contenedor. Se retoma cuando se descongelen las lanes | ¿En qué lanes trabajan los agentes, y cómo abro otra? | `lane list --json` (ya existe, solo local) |

## Lo que kitty y ghostty permiten

| Capacidad | Uso posible | kitty | ghostty |
| :--- | :--- | :--- | :--- |
| Enlaces OSC 8 | `localhost:5173` abre el navegador; una ruta abre el archivo | Sí | Por verificar |
| Protocolo de gráficos de kitty | El ícono DiceBear del proyecto en el encabezado del panel | Sí | Lo soporta; falta verificar hasta dónde |
| Mouse | Clic para seleccionar y para cambiar de panel | Sí | Sí |
| Color verdadero (24 bits) | La paleta propia y los degradados | Sí | Sí |
| Notificaciones OSC 99 | Avisar fuera de la ventana (ya está en el ROADMAP) | Sí | Por verificar |
| Color del tab (`kitty @ set-tab-color`) | El pintor de señales (ya está en el ROADMAP) | Sí | Sin control remoto: por verificar |

## Ideas sueltas (sin filtrar)

- **"Desde tu última visita":** al abrir el manager, un resumen de lo que pasó desde la última vez.
- **Copiar el comando equivalente** de cada acción con una tecla (`y`), para aprender el CLI o automatizar.
- **Workspaces fijados** arriba de la lista.
- **Búsqueda difusa global** en el manager: workspaces, proyectos y repos en un solo `/`.
- **Reenvíos recordados por proyecto:** el 5173 se reenvía solo al abrir.
- **Tareas favoritas** con atajo numérico.
- **Diff de un repo** desde el panel, o abrir lazygit en un tab.
- **Agente SSH del perfil** visible en el encabezado: cargado o no.
- **Cuenta del agente** visible y cambiable desde el panel de agentes.
- **Modo compacto** del panel, para un tab angosto o un split.

## Preguntas abiertas

- ¿La lista del manager se agrupa por target o se ordena por actividad y atención?
- ¿"Te esperan" va como panel propio en el manager?
- ¿Recursos sale del todo? Según el usuario, probablemente no sea tan útil.
- ¿Inbox como panel o como línea en actividad?
- ¿Nerd Fonts para íconos como los de yazi, o solo Unicode básico?
- ¿Tema claro?
- ¿Mouse desde la primera versión?
- Bubble Tea v1 frente a v2: las pruebas usan v1 porque estaba a mano. La elección no está evaluada.

## Cómo ver las pruebas

Las pruebas son un módulo Go aparte (con su propio `go.mod`): no entran en el build ni en los tests de yoby. Usan datos falsos y no llaman a ningún comando real. Se corren en una pestaña de kitty:

```sh
cd docs/exploraciones/tui/prototipos
go run ./v2          # manager
go run ./v2 panel    # panel de yoby-main
go run ./v2 vacio    # manager sin workspaces
go run ./v1          # la prueba rechazada
cd v3                # módulo aparte (Bubble Tea v2)
go run .             # prueba 3
go run . v4          # prueba 4; v alterna entre las dos
go run . v5          # prueba 5; f filtra, p gestiona proyectos
```

Para regenerar una captura: `go run ./v2 dump panel 120 34 | python3 capturar.py > panel.svg` y luego `rsvg-convert panel.svg -o panel.png`. Las pantallas disponibles son `manager`, `crear`, `borrar`, `caido`, `panel`, `panel-prod` y `vacio`.
