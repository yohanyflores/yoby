# Design

Las decisiones que siguen vigentes están en el [ADR-0038](../../../docs/adr/0038-manager-de-la-tui.md) (librerías, preguntas, señales, estado del host) y el [ADR-0039](../../../docs/adr/0039-dibujo-de-los-iconos.md) (íconos). La referencia visual es el [prototipo elegido](../../../docs/exploraciones/tui/prototipos/elegido/README.md): se toma cómo se ve y sus teclas, no su código, que no tiene detrás comandos reales.

## Decisiones

1. **Primero los comandos, después la pantalla.** Los bloques 1 y 2 de `tasks.md` sirven solos y se prueban desde el CLI.
2. **Cómo se llena la lista.** `ProjectList` y `WorkspaceList` con `--no-state` dan la primera pantalla. Después, un `WorkspaceList` con `--target` por cada target a la vista, en paralelo. Se repite cada 20 s y con `r`, sin superponer dos consultas del mismo target; la conexión maestra de SSH dura 30 s, así que se reutiliza.
3. **Respuestas que llegan tarde.** Cada consulta y cada acción llevan el workspace o el target al que pertenecen, nunca una posición de la lista. Una consulta que empezó antes de una acción sobre el mismo workspace no pisa su resultado. Lo que el filtro deja fuera se guarda, pero no se muestra.
4. **La selección es un identificador**, en la lista y en el menú. Los tests del prototipo que reproducen los hallazgos de Codex y Agy (`revision_test.go`) se traducen a la pantalla real donde aplican.
5. **`t` repite lo que falló, con la terminal cedida:** la apertura, si fue lo último que falló en ese workspace, o la consulta de su target. Se ofrece ante cualquier `target.ssh_failed`, sin intentar adivinar por el mensaje de `ssh` si era una contraseña, una huella nueva o la red.
6. **Los comandos entran como funciones** en un valor que recibe el modelo, para probar la pantalla con respuestas demoradas o fallidas. Lo que depende de una terminal real (ceder, `Ctrl+C`, salir) se prueba con una pseudo-terminal.

## Riesgos

- **Dos aperturas en un mismo proceso** es algo que yoby nunca hizo. Se revisó: los candados son `flock` por descriptor, que también se excluyen dentro de un proceso, y ningún comando cambia el directorio, el entorno ni la máscara. Falta probarlo de punta a punta: tarea 2.3.
- **Un comando que escriba en la terminal** rompería la pantalla. Al abrir, lo que se informa va por `Progress`; la tarea 2.3 comprueba que nada más llegue a la salida.
- **Dentro de zellij** no se probó qué imágenes detecta Bubble Tea. Es parte de la validación en vivo.

## Comprobado al planificar

En una pseudo-terminal, con Bubble Tea 2.4.1: dibuja con el protocolo de kitty si la terminal responde que lo admite, y con bloques si no; al ceder la terminal borra las imágenes y sale de la pantalla alterna antes de que se pregunte nada; y `Ctrl+C` en esa pregunta corta el proceso hijo y el manager vuelve. Ese mismo `Ctrl+C` cancela el contexto que arma `cmd/yoby/main.go`: por eso el manager no lo usa.
