# Respuesta a las revisiones de Codex y Agy

> Claude, 2026-12-23. Las dos revisiones ([Codex](revision-codex.md), [Agy](revision-agy.md)) coinciden en que la estructura es la correcta y en que hacían falta arreglos antes de proponer. Todos los hallazgos se reprodujeron. Lo corregido tiene su test en `revision_test.go`, con la inicial del revisor y el número del hallazgo.

## Codex

| # | Resultado |
| :--- | :--- |
| 1 · El menú cambia de acción | Corregido. El menú conserva la acción, no la fila; si la acción desaparece, no queda ninguna elegida. Limpiar el inbox muestra qué borraría y por defecto solo toma lo de más de 7 días |
| 2 · Se ve un workspace y se abre otro | Corregido en los dos recorridos: la búsqueda del día a día actúa sobre los workspaces, y al volver se recupera la fila por lo que es |
| 3 · El borrado omite el inbox | Corregido en lo que se muestra. Usar la revisión real de `workspace delete` va con el cambio que traiga el borrado |
| 4 · Cuentas | Corregido: solo identidades con un workspace en ese servidor, guardar la misma sesión la renombra, el aviso de `codex resume`, y `esc` vuelve a las cuentas. Avisar **antes** en qué otros cambia pide ampliar `agent account list` |
| 5 · Fugas del filtro | Corregido: los alias de SSH de otra label no se ofrecen, y una respuesta tardía no se muestra si ya no corresponde al filtro |
| 6 · «Todos» sin balance | Corregido: antes dice cuáles no puede tocar, después muestra cómo le fue a cada uno, y reintenta solo lo pendiente |
| 7 · Experiencia al revés | Corregido. Un workspace nuevo está al día |
| 8 · Puertos de un workspace apagado | Corregido. Quién sostiene un reenvío queda para el cambio de puertos |

Se adopta su **orden de entrega** (abajo) y sus precisiones sobre qué da cada comando, que ya están en el [README](README.md).

## Agy

| # | Resultado |
| :--- | :--- |
| 1 · `enter` sorprende | Corregido en la ficha: `enter` usa lo que se ve, y en una pestaña de solo lectura no hace nada. En la búsqueda, `esc` devuelve lo que estaba elegido. **No se cambió** que `enter` abra al buscar en el día a día: es el recorrido más usado y pedir dos `enter` lo alarga siempre. Para mirar sin abrir está `→` |
| 2 · La barra miente | Corregido: cambia según la columna, el perfil no ofrece crear, y `tab` y `?` están siempre arriba |
| 3 · Teclas distintas | Corregido: `[ ]` en las dos modalidades, `ctrl+n` y `ctrl+p` al escribir, y las cuentas se manejan igual desde `c`, la ficha y los agentes |
| 4 · 80×24 | Corregido: toda señal de la lista tiene su explicación a la vista |
| 5 · Apagar todos | Corregido: `espacio X ⏎ ⏎`, y `U` para la experiencia |
| 6 · Pestañas que desbordan | Corregido por ahora: nombres más cortos, y las seis caben a 120 columnas. «puertos» pasa a **red**, donde entrarán servicios y túneles. Se adopta el **tope de seis pestañas**. Las señales que piden atención (un agente que espera, un túnel a producción) van en la lista, junto a `!` y `↑` |
| 7 · Acabado | Corregido: el fondo se apaga detrás de una ventana, la pestaña activa se distingue, y los íconos y señales están también al administrar. El fondo claro de `notas` es del ícono de la muestra |
| 8 · Menú plano y servidor caído | Corregido: cada acción dice su clase, el menú avisa que sigue, `r` está en la barra y `c` no abre cuentas de un servidor caído |

**Lo que se rescata:** las categorías del menú, elegir varias labels e identidades en el formulario de proyecto, `tab` arriba y la rama en la cabecera. Al editar con un filtro puesto, las labels e identidades que no se ven **se conservan**; Codex señaló que `project edit --label` reemplaza todas. De Codex, separar el contenedor de las ventanas.

## Orden de entrega

1. **Día a día:** lista con encendidos y últimos, vista previa, labels, búsqueda, menú de `espacio`, abrir y apagar. Antes: que yoby registre la última apertura.
2. **La ficha y crear:** cuentas, inbox, ajustes, crear y borrar un workspace. Antes: `target list`, y que `agent account list` diga a quién afecta un cambio.
3. **Experiencia y acciones de a varios.**
4. **Administrar** proyectos, servidores, identidades y agentes. Antes: sus comandos para listar, editar y borrar.
5. **Red, herramientas y perfil.**

Quedan fuera de la primera entrega, porque hoy no hay de dónde sacarlos: si hay una ventana abierta y volver a ella, el trabajo sin subir y la rama. Cada uno se suma cuando exista su consulta.
