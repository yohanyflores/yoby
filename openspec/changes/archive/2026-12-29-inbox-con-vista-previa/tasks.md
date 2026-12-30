# Tasks

## 1. Leer un archivo del inbox

- [x] 1.1 Lectura anclada en `internal/sys/local`: por el descriptor de `inbox/`, sin seguir enlaces, solo un archivo regular que sigue siendo el listado, hasta un tope. Verificación: tests con un enlace, una carpeta, un archivo reemplazado y uno más grande que el tope.
- [x] 1.2 `ReadInbox` en el puerto del target, en local y por la copia remota. Verificación: los dos targets devuelven lo mismo, y un corte es `target.ssh_failed`.
- [x] 1.3 `commands.InboxPreview` con las clases, los topes y el escape (design.md, decisión 1). Verificación: tests de PNG, JPEG, GIF, SVG, texto con secuencias de escape, texto cortado a mitad de un carácter, binario, imagen dañada, de más de 10 MiB (sin la segunda lectura) y con un encabezado de más de 40 megapíxeles.
- [x] Tests: internal/sys/local/inbox_test.go
- [x] Tests: internal/commands/target_server_test.go
- [x] Tests: internal/commands/inbox_preview_test.go (nuevo)
- [x] Tests: internal/interaction/preview_test.go (nuevo)

- [x] 1.4 SVG, WebP y BMP como imagen (pedido del usuario, 2026-12-29; ADR-0048). Verificación: tests de cada uno, de un SVG sin `rsvg-convert`, roto y de más de 10 MiB, de que uno no lee archivos del host y de que el tope de memoria lo corta.
- [x] Tests: internal/sys/svg/svg_test.go

## 2. Rutas, portapapeles y envío

- [x] 2.1 El `ssh` de las transferencias pasa `BatchMode=yes` con `WithoutPrompts`. Verificación: un test de los argumentos con y sin la marca, que falla antes del cambio.
- [x] 2.2 `commands.InboxCopyPath`: ruta interna, ruta local en un target local y traer en uno remoto; un nombre con caracteres de control y sin portapapeles. Verificación: tests de los escenarios de «Rutas de un archivo del inbox».
- [x] 2.3 `commands.HostClipboard` y las tres opciones nuevas de `Send` (design.md, decisión 3). Verificación: con la lista confirmada no se lee el portapapeles ni se pregunta; un enlace cambiado después de confirmar no se sigue; «solo una imagen» falla ante una lista; «sin entregar» no toca la sesión ni el portapapeles.
- [x] Tests: internal/sys/remote/transfer_test.go
- [x] Tests: internal/commands/inbox_paths_test.go (nuevo)
- [x] Tests: internal/commands/send_test.go
- [x] Tests: internal/commands/receive_test.go

## 3. Vista previa en la TUI

- [x] 3.1 El archivo elegido se sigue por su identidad cuando cambia la lista. Verificación: test de «Llega un archivo nuevo».
- [x] 3.2 Pedido con espera, cancelación, descarte de respuestas viejas y caché de la visita. Verificación: tests de «Recorrer la lista» y «Archivo reemplazado», y de que volver a un archivo no lo pide otra vez.
- [x] 3.3 Panel al lado, debajo o ninguno, en la ficha y en el control, con la imagen sin deformar y quitada cuando la tapa una ventana. Verificación: tests a 80×24, 120×40 y 200×50, con y sin imágenes en la terminal, y clics en la lista con el panel a la vista.
- [x] Tests: internal/tui/inbox_preview_test.go (nuevo)
- [x] Tests: internal/tui/ficha_inbox_test.go
- [x] Tests: internal/tui/control_test.go

## 4. Acciones en la TUI

- [x] 4.1 `⏎`, `y` e `Y`, el menú (`espacio` en la ficha; `m` o `espacio` en el control), la barra, la ayuda y el mouse. Limpiar en el menú y en `c` del control. Verificación: tests de los escenarios de abrir, rutas y limpiar.
- [x] 4.2 `u` con el selector en modo archivo, que solo oculta los `.pub` al elegir una llave SSH. Verificación: tests de «Con el selector» y «Contenido que ya estaba», con el inbox vacío, y de que el formulario de identidades no cambia.
- [x] 4.3 `p` con la ventana de confirmación. Verificación: tests de los escenarios de «Confirmar los archivos del portapapeles en la TUI»; un clic no confirma.
- [x] 4.4 Fallos de una acción, y `t` para repetirla en la terminal, en la ficha y en el control. Verificación: tests de «Subir a un workspace apagado» y «Llave con passphrase».
- [x] Tests: internal/tui/ficha_inbox_test.go
- [x] Tests: internal/tui/picker_test.go
- [x] Tests: internal/tui/control_test.go
- [x] Tests: internal/tui/control_mouse_test.go
- [x] Tests: internal/tui/help_test.go
- [x] Tests: internal/tui/mouse_test.go

## 5. Cierre

- [x] 5.1 Integración: vista previa con el workspace apagado y subir sin escribir en la sesión, con Docker real, y lo mismo en `TestRemoteSSH`. Verificación: las dos corridas en verde, registradas en handoff.md.
- [x] 5.2 Validación en vivo con el usuario, un paso a la vez: vista previa, rutas, abrir y subir, en la ficha y en el control, en local y en remoto. Verificación: lo que confirme, en handoff.md.
- [x] Tests: internal/cli/view_integration_test.go (subtest de open_integration_test.go)
- [x] Tests: internal/cli/inbox_integration_test.go (nuevo, con internal/cli/testdata/inboxtool)
- [x] Tests: internal/cli/remote_integration_test.go
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? Si sí, actualizar docs/ARCHITECTURE.md antes de archivar (y pasar el ADR-0048 a Aceptado, con su fila en la tabla)
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
