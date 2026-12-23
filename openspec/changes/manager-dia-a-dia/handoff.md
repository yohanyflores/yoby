# Handoff: manager-dia-a-dia

## Estado
- **Tarea:** planificación terminada, sin código. Espera la revisión del usuario.
- **Agente y fecha:** Claude Code/Opus 5.6:planificador, 2026-12-23

## Roles
- **Planificador:** Claude Code/Opus 5.6
- **Implementador:** pendiente de asignar
- **Revisor:** pendiente de asignar

## Próximo paso
Con el visto bueno del usuario, pasar los ADR-0038 y 0039 a Aceptado y, donde él elija (`main` o un worktree), tarea 1.1: el estado del host.

## Hallazgos
- Un `Ctrl+C` con la terminal cedida cancela el contexto de `cmd/yoby/main.go` → ADR-0038
- Bubble Tea 2.4.1 ya dibuja imágenes, con detección y respaldo: el código del protocolo de kitty del prototipo no hace falta → ADR-0039
- `ssh-add` recibe la terminal según la entrada estándar del proceso (`internal/sys/local/executor.go`, `newState`), así que dentro del manager preguntaría encima de la pantalla → tarea 2.1
- Sin nada que clonar, `openAt` convierte un fallo del agente en un aviso y abre la ventana sin él (`ensureAgent` en `internal/commands/open.go`) → tarea 2.2
- El clonado remoto usa una conexión propia, con `ControlPath=none`: autenticar la maestra no le sirve. Por eso se repite el comando entero con la terminal cedida → ADR-0038

## Decisiones menores
- `encendidos` y `últimos` llevan los mismos nombres que en el prototipo.
- El manager consulta cada 20 s: menos que los 30 s que dura la conexión maestra de SSH.
- La última apertura no se comparte entre hosts — un commit por apertura ensuciaría el catálogo.
- Apagar está solo en el menú, sin tecla directa: `espacio`, `x`, `enter`, `enter`.

## Descartado
- Dibujar el SVG en Go puro — comparado en el ADR-0039; ni `shapes`, el estilo por defecto, sale bien.
- Clasificar el error de `ssh` para saber si pedía algo — los mensajes cambian entre versiones; se ofrece `t` siempre.

## Preguntas para el usuario
- Ninguna.
