# ADR-0038: Manager de la TUI

- **Estado:** Propuesto
- **Fecha:** 2026-12-23

## Contexto

El [ADR-0002](./0002-lenguaje-y-runtime-del-launcher.md) eligió Bubble Tea y fijó que la TUI llama, en el mismo proceso, a la capa de comandos del CLI. Hasta ahora cada proceso de yoby hacía una sola cosa y era dueño de la terminal: podía preguntar una passphrase, y `Ctrl+C` lo terminaba. El manager queda abierto todo el día, hace varias cosas a la vez y ocupa la terminal. Hay que decidir cómo conviven, y dónde se guarda lo que recuerda de un uso al otro.

## Opciones Consideradas

**Preguntas de `ssh` y `ssh-add` con el manager en pantalla**

1. **Pedir la passphrase dentro del manager** — Todo en la misma pantalla / yoby pasa a manejar secretos, y hay que imitar cada pregunta de `ssh`.
2. **Un programa `SSH_ASKPASS`** — Lo previsto por OpenSSH / otra ventana u otro proceso, y el mismo problema de los secretos.
3. **Probar sin preguntar y, si hace falta, ceder la terminal** — Pregunta el programa de siempre y yoby no ve el secreto / la pantalla se interrumpe un momento.

**Dónde se guardan la última apertura y el último filtro**

1. **Catálogo** — Se comparte entre hosts / un commit por cada apertura.
2. **`local.toml`** — Ya existe / es configuración que el usuario edita a mano.
3. **Carpeta de estado del host** (`$XDG_STATE_HOME/yoby`) — Es para esto / no se comparte entre hosts.

## Decisión

Elegimos la **opción 3** en las dos.

- **Librerías:** Bubble Tea v2 y Lip Gloss v2, sin Bubbles: la lista, el menú y la búsqueda son propios.
- **Fronteras:** `internal/tui` solo importa `internal/commands`. `cmd/yoby` arma los dos drivers y le pasa el manager al CLI; `internal/cli` no conoce `internal/tui`.
- **Sin preguntas:** todo lo que el manager lanza lleva en el contexto la marca «sin preguntas». Con ella, `ssh` corre con `BatchMode=yes` y `ssh-add` y `git`, sin terminal. Una llave con passphrase es entonces un error (`identity.passphrase_required`), también cuando sin la marca la ventana se abriría sin agente.
- **Ceder la terminal:** ante ese error, el manager repite **el mismo comando** sin la marca y con la terminal cedida. No hay un segundo camino para abrir.
- **Señales:** el manager no usa el contexto que cancelan las señales del proceso. Con la terminal cedida, `Ctrl+C` cancela solo lo que preguntaba. `SIGHUP` y `SIGTERM` cancelan lo que esté en curso y esperan a que se deshaga.
- **Estado del host:** un archivo por workspace en `opened/<workspace>`, con la hora, para que dos aperturas a la vez no se pisen; y `manager.json`, con el filtro. Perderlos no rompe nada: se leen como vacíos, también si están dañados. Van en texto plano y no llevan secretos.

## Consecuencias

- **Positivas:** yoby sigue sin tocar secretos. El CLI y el manager comparten cada caso de uso, también la última apertura. Un comando nuevo queda listo para el manager si respeta la marca.
- **Negativas / Trade-offs:** Todo comando que use el manager tiene que poder correr sin preguntar y junto a otros en el mismo proceso: nada de `os.Chdir`, variables de entorno ni escrituras directas en la terminal. La última apertura es de cada host. Un `Ctrl+C` con la terminal cedida llega también a los procesos de otra apertura en curso, que queda con su error y se reintenta.
