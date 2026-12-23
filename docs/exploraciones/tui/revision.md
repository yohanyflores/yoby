# Revisión del manager · prueba 3

Los dos riesgos más inmediatos son **borrar al intentar apagar** y **mostrar nombres ajenos al filtro activo**. Para el uso diario, la dependencia principal es poder encontrar y enfocar una ventana real desde la capa de comandos.

Revisé las 16 capturas `v3-*.png`, probé recorridos con teclado y comprobé pantallas a 80×24. `go test .` pasa en `prototipos/v3`. Las secuencias parten de «todos», sin filtro guardado y con foco en workspaces, salvo indicación contraria.

## Gravedad alta

### 1. `d` y luego `s` borra en vez de apagar

- **Reproducción:** en `yoby-main`, pulsa `d` por error y corrige con `s`. Aparece «yoby-main borrado» sin pulsar Enter. Compara con `s`, Enter y con la captura [borrar](capturas/v3-borrar.png).
- **Qué pasa:** dos teclas contiguas bastan. Además, la confirmación decide el riesgo con los contadores del detalle. Omite, por ejemplo, repositorios sin revisar, archivos ignorados y contenido de `sandbox/`. Un `.env` ignorado se pierde aunque Git esté limpio.
- **Propuesta:** que `s` nunca ejecute el borrado. Pedir la [revisión de `WorkspaceDelete`](../../../internal/commands/workspace_delete.go) en modo JSON sin `Yes`; mostrar el inventario y usar `at_risk` para pedir el nombre exacto o un sí explícito seguido de Enter. Ante `workspace.unsaved_work`, mostrar la nueva revisión. Retirar la fila solo con `deleted: true`.

### 2. El último filtro puede impedir que el manager vuelva a abrir

- **Reproducción:** `1`, `/fac`, Enter, `n`, `Ctrl+S`. Espera a que se cree `facturas` en `laptop`, pulsa `2`, `j`, `q` y vuelve a abrir el prototipo con la misma caché.
- **Qué pasa:** se recuerda `facturas` en `laptop`, pero los datos de prueba vuelven a arrancar sin ese workspace. Al dibujar el servidor inexistente, el manager falla antes de poder pulsar `f`. En un catálogo real basta con que desaparezca el último workspace de esa combinación.
- **Propuesta:** al restaurar, resolver en orden labels, proyecto y servidor. Quitar solo la selección que ya no existe y sus dependientes. Si desapareció la única label guardada, indicar «filtro sin coincidencias» y ofrecer `f` en vez de mostrar todas.

### 3. El formulario ofrece servidores de otra label

- **Reproducción:** `f`, `j`, Enter selecciona `acme`. Pulsa `3`, `n`, Tab, `←`. El servidor pasa de `laptop` a `vps-1`, exclusivo de `globex`. Con `Ctrl+S` aparece incluso el aviso de ese servidor bajo `acme`.
- **Qué pasa:** la cascada filtra los servidores; el formulario recorre el catálogo completo. También se llega a `personal` desde `1`, `n`, Tab, Tab, `→`: en la muestra ese nombre coincide con otra label y es además una identidad permitida en `facturas`.
- **Propuesta:** obtener opciones y valores iniciales del mismo conjunto filtrado. Para el primer workspace de `facturas`, usar los servidores disponibles para `acme`, aunque `facturas` aún no tenga ninguno. Probar con nombres distintos para identidades compartidas y labels, y comprobar que el formulario no enumere perfiles ajenos.

### 4. La búsqueda y los avisos sobreviven al cambio de label

- **Reproducción:** `/infra`, Enter, `f`, `j`, Enter. Bajo `acme` siguen el título `/ infra` y «nada coincide con “infra”». En otro arranque, `/web`, Enter, Esc y enseguida `f`, `j`, `j`, Enter. Ya en `globex` aparece «no se pudo abrir web-landing».
- **Qué pasa:** se filtran las filas, pero se conserva la consulta anterior y se imprime el resultado de una operación aunque su proyecto ya no esté incluido.
- **Propuesta:** limpiar la búsqueda al cambiar de label y asociar cada aviso a su origen para comprobarlo al mostrarlo. `WorkspaceList` entrega `warnings` como texto; hace falta el target estructurado para filtrar esos avisos sin interpretar frases.

### 5. El filtro se amplía sin aplicar el cambio en `f`

- **Reproducción:** con `acme` activa, pulsa `f`, `j`, Espacio, Esc. Se muestran y se guardan todas. También ocurre al crear un proyecto con `1`, `n`, escribir el nombre, Tab, borrar `acme` y guardar con `Ctrl+S`.
- **Qué pasa:** «aplicar» llega tarde: Espacio ya guardó el cambio. Y al guardar un proyecto sin label se desactiva el filtro para que quede visible. En sentido contrario, con `acme` activa, `f`, `j`, `j`, Enter no cambia a `globex`.
- **Propuesta:** editar una selección provisional en `f`; Enter aplica, Esc descarta. Sin marcas nuevas, Enter elige la fila. Guardar un proyecto nunca debe ampliar el filtro: basta con avisar que quedó fuera de la vista.

### 6. La apertura en segundo plano puede competir por el teclado

- **Reproducción:** contrasta [abriendo](capturas/v3-abriendo.png) con la primera apertura de un perfil con llave protegida, sin agente cargado y con un repositorio por clonar. El prototipo permite seguir escribiendo, por ejemplo en `/`.
- **Qué pasa:** la [spec de identidades](../../../openspec/specs/identidades/spec.md#L67) exige que `ssh-add` pida la passphrase en la terminal. Si Bubble Tea sigue leyendo la misma terminal, parte de la entrada puede acabar en la búsqueda o activar atajos.
- **Propuesta:** prever una cesión exclusiva de la terminal durante la pregunta, con vuelta al mismo workspace al terminar o cancelar. Probarlo con el agente frío antes de prometer apertura y creación siempre en segundo plano.

## Gravedad media

### 7. Cancelar una búsqueda cambia el destino de la próxima acción

- **Reproducción:** `1`, `j`, `j`, `2`, `j`, `j`, Enter deja `api-pagos` en `srv-casa`. Pulsa `/api`, Esc. Ahora Enter va a `yoby-main`. Incluso sin búsqueda, `j`, Esc vuelve a la primera fila.
- **Qué pasa:** `/` descarta proyecto y servidor; Esc no los recupera. Tras `/pag`, Enter, la consulta queda visible, pero `n` abre «workspace nuevo» en vez de avanzar a la siguiente coincidencia como en vi y lazygit.
- **Propuesta:** restaurar panel, filtros y selección por nombre al cancelar. Al aceptar, terminar la búsqueda y mantener el resultado elegido a la vista. Esc en modo normal sin filtro de texto no debería mover el cursor.

### 8. `Enter` promete enfocar una ventana que `open` no puede localizar

- **Reproducción:** en `yoby-main`, pulsa `o`, espera y pulsa Enter. Hay dos ventanas: ¿a cuál se vuelve? En [ayuda](capturas/v3-ayuda.png), prueba también `Ctrl+Enter` en Ghostty.
- **Qué pasa:** [`Open`](../../../internal/commands/open.go) lanza una ventana independiente. Devuelve la terminal, no un identificador vivo, recuento ni acción de foco. La [spec de terminal](../../../openspec/specs/terminal/spec.md#L31) fija su identidad, pero cerrar la ventana no apaga el contenedor. En Linux, `ghostty +list-keybinds --default` asigna `Ctrl+Enter` a pantalla completa; kitty usa `Ctrl+Shift+Enter` para otra ventana.
- **Propuesta:** probar primero en kitty un comando que localice y enfoque la última ventana usada en este host y distinga «no existe» de «no pude comprobarlo». Mantener `o` para abrir otra y quitar el alias conflictivo.

### 9. `r` no recupera el servidor y una actualización global puede tardar

- **Reproducción:** selecciona `infra` y pulsa `r` en [caído](capturas/v3-caido.png). No hay transición. En `api-pagos`, `r` solo renueva la hora de revisión.
- **Qué pasa:** [`WorkspaceList`](../../../internal/commands/workspace_list.go) consulta los targets en paralelo, pero espera a todos. Los 10 segundos limitan la conexión, no la subida inicial del binario. `unknown` también puede ser Docker; faltan `foreign` y `not_created`. Calcular cada `!` mediante `delete --json` añadiría por workspace conexión, exclusión y, para repos revisables, un contenedor de Git. Tampoco devuelve siempre la rama actual.
- **Propuesta:** mostrar primero el catálogo local y pedir estados por target visible, con «consultando», causa y reintento. Distinguir los cinco estados de la [spec](../../../openspec/specs/workspaces/spec.md#L734). Dejar Git bajo demanda en el detalle; sin revisión, indicar «sin revisar».

### 10. La cascada necesita proyectos que no aparecen en `workspace list`

- **Reproducción:** `1`, `/fac`, Enter, `n`. [Facturas](capturas/v3-buscar-proyecto.png) no tiene workspaces y permite dos identidades. Prueba `Ctrl+S` sin elegir una.
- **Qué pasa:** `ValidateCatalog` da cantidades y `WorkspaceList` solo filas de workspaces. Faltan una consulta de proyectos con sus repositorios e identidades, los destinos disponibles y la máquina actual. [`ProjectCreate`](../../../internal/commands/entities.go#L69) no admite label ni ícono y falta edición. El formulario elige la primera identidad aunque haya varias.
- **Propuesta:** añadir la lectura local estructurada y la label del proyecto. Pedir elegir identidad cuando haya varias; con cero, explicar qué falta. Distinguir catálogo vacío, catálogo inválido y proyecto sin workspaces, con la siguiente acción correcta en cada caso.

### 11. Una creación fallida parece un workspace que se puede borrar

- **Reproducción:** desde «todos», `n`, Tab, `←`, `Ctrl+S` elige `vps-1`. Espera el fallo y pulsa `d`: ofrece borrar algo que «no se creó». Además, usa `acme/inventario-api` de [crear proyecto](capturas/v3-crear-proyecto.png) con `srv-casa`: es una ruta local relativa que el comando real rechaza en remoto.
- **Qué pasa:** el prototipo siempre ofrece repetir la creación. Tras un corte SSH, [el commit decide](../../../openspec/specs/workspaces/spec.md#L544): si quedó registrado, corresponde abrirlo. Los pasos simulados tampoco son eventos estructurados de `create` ni de `open`.
- **Propuesta:** mostrar un ejemplo de URL clonable. Conservar el formulario editable tras fallar y consultar el registro antes de ofrecer «reintentar» o «abrir». Mostrar `workspace.busy` sin cambiar la fila. Hasta tener pasos reales, basta con «creando» o «abriendo» y el resultado.

### 12. A 80×24 se recorta información para decidir

- **Reproducción:** `go run . dump borrar 80 24` corta «su carpe…» y «3 archivos sin comm…». A ese tamaño, escribe `/abcdefghijklmnopqrstuvwx`: la vista mide 84 columnas. En un proyecto nuevo, añade diez repositorios con Enter y sigue al ícono.
- **Qué pasa:** el título empuja el detalle fuera del ancho disponible y el formulario deja el campo activo fuera de la vista. En [80×24](capturas/v3-80x24.png) también desaparece `?` de la barra.
- **Propuesta:** limitar el título al ancho del panel, desplazar el contenido para seguir al foco y reservar espacio para la confirmación. En acciones destructivas, ajustar a varias líneas el nombre completo, el servidor y lo que se perdería.

## Los 3 cambios que haría antes de escribir la propuesta

1. **Cerrar el recorrido del filtro.** Probar juntos `f`, búsqueda, formularios, avisos tardíos y reapertura con datos distintos, incluido un proyecto sin workspaces.
2. **Validar el recorrido diario con kitty y un servidor real.** Leer el catálogo, abrir con una llave protegida, volver a la ventana correcta con Enter, abrir otra con `o` y recuperar un target caído sin perder la selección.
3. **Recortar la primera entrega a elegir, buscar, abrir y apagar con confirmación.** Dejar en el CLI las altas, la edición y el borrado hasta resolver sus estados. Posponer íconos configurables, pasos detallados, último uso y `!` global; empezar con el orden por identificador que ya entrega el comando.

---

# Respuesta del implementador · 2026-12-23

Reproducidos con `prototipos/v3/revision_test.go`, que lleva el número de cada hallazgo.

| # | Resultado |
| :--- | :--- |
| 1 | Corregido. Sin trabajo en riesgo se elige entre `cancelar`, que viene puesto, y `borrar`; con riesgo se escribe el nombre. La revisión real de `workspace delete` queda para la propuesta |
| 2 | Corregido. Al arrancar, y después de cada cambio, se quita lo que ya no existe. Si la label guardada ya no existe, no se muestra nada hasta elegir otra |
| 3 | Corregido. Con un filtro, el formulario ofrece esta máquina, los servidores que ya usan esos proyectos y sus identidades. Para usar uno nuevo hay que quitar el filtro |
| 4 | Corregido en el prototipo. En los comandos falta que el aviso diga su target |
| 5 | Corregido. `enter` aplica y `esc` descarta; guardar un proyecto no cambia el filtro |
| 6 | De acuerdo. No se puede probar con datos falsos: va a la propuesta del manager, con prueba en vivo |
| 7 | Corregido. `esc` devuelve panel, filtros y selección |
| 8 | De acuerdo en probar primero el enfoque de la ventana. `ctrl+enter` lo pidió el usuario: se conserva donde llega, pero la ayuda solo nombra `o` |
| 9 | `r` corregido. La carga por servidor y la marca `!` solo de lo ya revisado van a la propuesta |
| 10 | Corregida la identidad sin elegir. Falta en los comandos: leer proyectos, labels, ícono y edición |
| 11 | Corregido: lo que no se creó se reintenta, se corrige o se descarta. `open` ya informa su avance como texto (`OpenOptions.Progress`), así que la primera versión puede mostrarlo sin eventos nuevos |
| 12 | Corregido |
