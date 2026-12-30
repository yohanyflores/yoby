# ADR-0045: El control del workspace

- **Estado:** Aceptado
- **Fecha:** 2026-12-27

## Contexto

El manager ([ADR-0038](./0038-manager-de-la-tui.md)) sirve para elegir y abrir un workspace, y después se cierra. Lo que pasa dentro de un workspace abierto no tiene dónde vivir en el host. Cada reenvío tiene su pestaña suelta ([ADR-0043](./0043-reenvios-en-la-ventana-del-workspace.md)). «Al aparecer» solo funciona con la ficha abierta en red ([ADR-0044](./0044-puertos-del-workspace.md)). Y no hay dónde correr una tarea ni abrir otra copia de los repos. Los servicios y los túneles, que vienen después, también necesitan un dueño en el host. La exploración de la TUI ya lo llamaba el tab de control: siempre abierto, en la ventana de cada workspace.

## Opciones Consideradas

1. **Un tab de kitty en la ventana del workspace** — Está donde se trabaja y vive lo mismo que la ventana / solo con kitty, que tiene control remoto; ghostty en Linux no lo tiene.
2. **Una ventana aparte por workspace** — Sirve con cualquier terminal / duplica las ventanas, y el usuario ya rechazó una ventana por proceso.
3. **Un proceso en segundo plano, con el manager como vista** — No depende de la terminal / hay que decidir cuándo termina, y lo que muestra queda lejos de la ventana.
4. **Un panel de zellij dentro del contenedor** — Igual en local y en remoto / no puede escuchar en el host (los reenvíos) ni abrir tabs o el navegador del host.

## Decisión

Elegimos la **opción 1**.

- **Quién es.** `yoby control <ws>` es un programa de la TUI. Como el manager, presenta lo que dan los comandos de yoby y no tiene lógica propia. Es el dueño de lo que el workspace tiene corriendo, y los hitos de servicios y túneles se montan sobre él.
- **Dónde nace.** Con kitty y el socket de la ventana, la sesión de kitty que lanza `yoby open` trae dos tabs: `control` y el del workspace, con el foco en el segundo. Sin socket, o con ghostty, la ventana se abre como antes.
- **Emoji en los tabs.** Cada tab de kitty que abre yoby lleva un emoji delante de su título: ⚙️ el control, 💻 el del workspace, 🌿 un worktree y 🔌 el de los reenvíos. kitty no admite imágenes en los tabs (el ícono del workspace va en la ventana), y un emoji se ve en color sin depender de la fuente. yoby nunca reconoce un tab por su título, sino por sus variables de kitty.
- **Reenvíos como paneles.** Reemplaza la pestaña por reenvío del [ADR-0043](./0043-reenvios-en-la-ventana-del-workspace.md): la ventana tiene una sola pestaña `🔌 reenvíos`, que se abre con el primero, y cada reenvío es un panel de kitty dentro de ella, titulado `reenvío <puertos>`. Cada panel lleva `yoby_tab=forwards` (así la pestaña se reconoce mientras le quede uno) y las marcas del reenvío, que antes iban en su pestaña; yoby enfoca el panel con `focus-window` por esas marcas. Al cerrarse el último panel, la pestaña desaparece. Con ghostty no cambia nada. Cuántos paneles caben y cómo se reparten lo decide el layout de kitty del usuario.
- **Apagar cierra las ventanas.** Apagar un workspace (también desde el manager) y borrarlo cierran después sus ventanas en este host: con el contenedor detenido, el control y los reenvíos no tienen nada que hacer. Las de kitty se cierran por su socket de control remoto, solo las de una ventana del SO de la clase `dev.yoby.ws-<ws>`: una ventana del SO que el usuario abrió desde esa instancia tiene otra clase y queda. Con Hyprland, las demás de esa clase (ghostty) se cierran terminando su proceso, solo si es su única ventana y su entorno dice que yoby lo lanzó para ese workspace (`YOBY_WORKSPACE`, que también descarta un PID reutilizado), y nunca la terminal desde la que corre el comando: una ventana nueva de ghostty hereda la clase ([ADR-0041](./0041-ir-a-la-ventana-y-su-icono.md)), así que un proceso con varias queda abierto, con un aviso. Sin Hyprland, las de ghostty quedan. Las de otro host quedan: allá se cierran solos los tabs de zellij, y el control y los reenvíos esperan a que el usuario los cierre. Cerrar es lo último y no hace fallar el comando: si no puede, lo avisa.
- **Uno por workspace.** El control vivo tiene tomado un candado de este host, en una ruta fija por usuario y host, `/tmp/yoby-<uid>/control/<ws>.lock` (la carpeta, en `0700` y del usuario), que no depende del entorno de cada proceso. Lo suelta al terminar de cualquier forma. `open` lo consulta: si está tomado, la ventana nace sin tab de control. Un segundo `yoby control` falla con `control.already_running`. El candado es del host porque el control usa la terminal y el navegador de ese host. `yoby control` exige kitty (`control.kitty_required`) y una terminal.
- **El atajo.** Solo en una ventana con socket, `ctrl+alt+y` corre en segundo plano `yoby control --toggle`, que usa el socket de su propia ventana (la del PID de kitty que lo lanzó). Enfoca el control, vuelve al tab anterior si ya estaba en él, o abre el control en un tab nuevo si no existe y el workspace no tiene otro vivo. Si el control vive en otra ventana, lo avisa con una notificación. Se configura como `control` en `[interaction.keys]`. La ventana conserva el título `yoby · <ws>` con cualquier tab enfocado, porque así la reconoce `open` para ir a ella ([ADR-0041](./0041-ir-a-la-ventana-y-su-icono.md)).
- **Ventana con solo el control.** El control sobrevive a que se cierre el tab del workspace o se detenga el contenedor. Entonces `open`, además de enfocar la ventana, le abre por su socket un tab del workspace con el arranque normal, con su candado y el agente del perfil. Si el socket no responde, solo la enfoca, como antes. Así `yoby open <ws>` sigue siendo la vía para volver a arrancar y conectarse. Esto cambia en parte el ADR-0041, en el que `open` enfocaba sin consultar nada más.
- **Qué corre dónde.** Lo que es del contenedor corre en un tab de su sesión de zellij: las tareas ([ADR-0047](./0047-tareas-en-tabs-de-zellij.md)) y, cuando lleguen, los túneles. Lo que es del host corre en la ventana de kitty: los reenvíos, que escuchan en 127.0.0.1 del host, y los tabs de los worktrees ([ADR-0046](./0046-worktrees-del-workspace.md)). El control lanza y vigila las dos cosas.
- **Los reenvíos siguen fuera del control.** El control los lista, los lanza con `forward --window`, los abre y los corta con los comandos que ya existen. Del [ADR-0043](./0043-reenvios-en-la-ventana-del-workspace.md) sigue vigente todo salvo la pestaña por reenvío, que pasa a ser un panel (ver «Reenvíos como paneles»).
- **Vigila los puertos.** Mientras está abierto, consulta los puertos cada 5 s y aplica «al aparecer», aunque muestre otra sección o el usuario esté en otro tab. Esto reemplaza la parte del [ADR-0044](./0044-puertos-del-workspace.md) que dejaba la vigilancia a la ficha. Con un control vivo, la ficha del manager no aplica «al aparecer», para no abrir dos veces lo mismo: solo marca el puerto como nuevo.
- **Los repos no se consultan solos.** Cada lectura arranca el contenedor desechable de Git, así que el control los lee al abrirse, con una tecla y después de cambiar los worktrees.

### Análisis pendiente: los reenvíos dentro del control

El reenvío ya corre dentro del proceso de yoby y observa los puertos cada 3 s sobre su propia sesión ([ADR-0030](./0030-reenvio-de-puertos.md)). El control podría sostenerlos en su propio proceso: sin una pestaña por reenvío y con una sola conexión para vigilar y reenviar. Para eso hace falta:

- otra forma de cortarlos, porque hoy `--stop` le manda SIGTERM al PID del registro, que sería el control mismo;
- una vía para que el manager y el CLI le pidan un reenvío al control;
- decidir qué pasa con un reenvío pedido sin un control vivo.

**Disparador:** que las pestañas de reenvío ensucien la barra de kitty. Para el usuario no cambia nada más, porque el control ya los muestra.

## Consecuencias

- **Positivas:** cada workspace abierto tiene un lugar fijo en el host, con su estado y sus procesos. «Al aparecer» funciona sin la ficha abierta. Los servicios y los túneles ya tienen dónde montarse.
- **Negativas / Trade-offs:** solo con kitty. Las ventanas abiertas antes de esta versión no tienen tab ni atajo, y se reabren una vez. En remoto, vigilar los puertos es una conexión cada 5 s mientras la ventana está abierta, como hoy la ficha. Cerrar la ventana cierra el control y los reenvíos, y no las tareas, que siguen en zellij.
