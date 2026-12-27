## 1. Ícono intermedio

- [x] 1.1 Agregar el tamaño intermedio (4×2) en `internal/tui/icon.go`: imagen nítida, recortada con `cut` generalizado al tamaño, o un bloque de su color en las dos líneas sin imágenes o sin `rsvg-convert`. Verifica: tests del ícono intermedio con imagen, recortado y sin imágenes.
- [x] Tests: internal/tui/icon_test.go

## 2. Filas de dos líneas

- [x] 2.1 Decidir la forma de la lista en `adminList` (`internal/tui/admin_view.go`): dos líneas solo en workspaces y proyectos, si `2·len(adminAll)` entra en el alto útil o la terminal tiene 36 filas o más; buscar no la cambia. Verifica: tests de 120×36 con 12 proyectos, 80×24 con 12 y con 5, búsqueda que reduce la lista, y servidores siempre en una línea.
- [x] 2.2 Armar las dos líneas de un workspace (estado, nombre, `▣` / proyecto · target) y de un proyecto (nombre, `N ws` / labels · `N repos` o «sin repos»), con «…» en lo que no entra y la cuenta al final de la segunda si no cabe junto al nombre; con un filtro, solo las labels a la vista. Verifica: tests de los datos de `pagos`, de `notas` sin repositorios, de un nombre largo en 80 columnas y de `pagos` con el filtro `acme`, que no nombra `globex`.
- [x] 2.3 Desplazar con `scroll` en filas lógicas (`room/2`, con las líneas de «más» reservadas), marcar la fila elegida en sus dos líneas y registrar una zona del mouse de dos líneas por fila. Verifica: tests del elegido siempre a la vista al bajar hasta el último, y de clic y doble clic en la segunda línea.
- [x] Tests: internal/tui/admin_rows_test.go

## 3. Cierre

- [x] 3.1 `go test ./...`, `go vet ./...` y `gofmt -l` sin archivos; build con `CGO_ENABLED=0 go build ./...`.
- [x] 3.2 Validación en vivo (la hace el usuario): administrar en kitty a 80×24 y a 120×36, con los workspaces y proyectos de su catálogo, y en una terminal sin imágenes.
- [x] Arquitectura: ¿este cambio altera módulos, límites o flujos? No: solo cambia cómo dibuja la lista de administrar, dentro de `internal/tui`
- [x] Handoff: hallazgos durables de handoff.md promovidos a AGENTS.md §4, a un ADR o a docs/ARCHITECTURE.md antes de archivar
- [x] Roadmap: si este cambio cierra o altera un hito, actualizar su estado en docs/ROADMAP.md
- [x] Revisión independiente: hecha por el revisor asignado en handoff.md (no por el implementador), con su resultado registrado allí
