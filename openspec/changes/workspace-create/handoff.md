# Handoff: workspace-create

## Estado
- **Tarea:** planificación y ADR-0010/0011 aprobados en tercera revisión; 1.1 hecha
- **Agente y fecha:** antigravity/gemini:revisor, 2026-11-29

## Roles
- **Planificador:** claude-code/opus
- **Revisor de la planificación:** antigravity/gemini (propuesta, specs, diseño, tareas y ADR-0010/0011)
- **Implementador:** antigravity/gemini
- **Revisor de la implementación:** claude-code/opus

## Próximo paso
El usuario revisa y commitea la planificación y los ADR-0010/0011 en `main`. Con eso hecho, el implementador empieza por la tarea 1.2 (`internal/target`, `internal/identity`, `internal/workspace`, `internal/sys/sshagent` y tabla de `archtest`).

## Hallazgos
- `ssh` acumula los `IdentityFile`: ni `-o IdentityFile=none` ni `-o IdentitiesOnly=yes` quitan los de `~/.ssh/config`, y sin configuración prueba igual `~/.ssh/id_*`. Solo `-F` con un config propio los anula. Verificado con `ssh -G` (OpenSSH 10.6), sin conexión real; la tarea 9.1 lo prueba de verdad → pendiente (ADR-0011).
- Un proceso hijo de `go test` lanzado desde una terminal hereda la terminal de control: `ssh-add` y `ssh` piden por `/dev/tty` aunque la entrada estándar no sea una terminal, y el test se cuelga → pendiente (`design.md`, "Terminal y passphrases"; test de la tarea 6.3).

- OpenSSH resuelve el `UserKnownHostsFile` por defecto, y un `~` dentro del config, con el home de `/etc/passwd`, no con `$HOME`. Comprobado con OpenSSH 10.6 → el config generado declara la ruta absoluta (`design.md` y ADR-0011).
- Después de `git clone`, la rama por defecto ya existe localmente: `git switch -c main --track origin/main` falla (salida 128, git 2.56) → `design.md`, "Rama inicial".

## Decisiones menores
- H2 se divide en H2a (este cambio) y H2b (`open`). Si H2b resulta grande, se parte en `up` y `open` — decisión del usuario en la exploración.
- H2b usa el runtime fijado del ADR-0003 también en local, no el CLI de devcontainer del sistema: CachyOS es *rolling* y lo cambiaría sin que el usuario lo decida.
- La experiencia la construye `experience/build.sh` en H2b, y el CI la publica en H3. El binario nunca construye la imagen; va en un ADR corto en H3.
- Los tests con Docker o `sshd` solo corren con `YOBY_INTEGRATION=1`.
- El cambio se trabaja en `main`, por decisión del usuario: el agente no commitea; el usuario commitea cada punto que quiera conservar.
- Todo error de `local.toml` es código 1 (`config.local_invalid`), también las referencias rotas al catálogo: el código 3 queda para el catálogo.
- El campo `terminal` de `local.toml` (ADR-0007) llega con `open` en H2b; los tests de H1 que lo usan como ejemplo se cambian en la tarea 2.1.
- Los ADR-0010 y ADR-0011 son nuevos y se pueden editar mientras el cambio esté activo. Al archivar pasan a *Aceptado* y quedan inmutables.
- El repositorio principal es el primero de `[[repositories]]`, sin un campo `primary`: no hace falta validar "exactamente uno".
- `target add` e `identity add` registran algo que ya existe; `project create` y `workspace create` crean algo nuevo.
- Un fallo de clonado deshace todo el `workspace create`, como `yoby init` en H1. El reintento de clonados faltantes al abrir (ADR-0008) es de H2b.

## Revisión de la planificación
- **Ronda 1** (antigravity/gemini → claude-code/opus, 2026-11-29): 5 bloqueantes y 6 huecos corregidos (`UserKnownHostsFile` absoluto con rutas entre comillas en ADR-0011/`design.md`; `refs/heads/<rama>` antes de `git switch -c`; tope de 107 bytes sobre `agent-local.sock`; lista blanca completa de `archtest` y `PID` del agente en memoria del ejecutor; rechazo de rutas relativas en `--key`, `CheckGitIdentity` previo y atomicidad catálogo + `local.toml`; código 1 para todo error de `local.toml`, fixtures de H1, casos borde de URLs/SCP, proyecto sin identidades, `os.Stat` en raíz y tareas 10.2/10.3 con casilla).
- **Ronda 2** (antigravity/gemini → claude-code/opus, 2026-11-29): 4 ajustes introducidos por las correcciones, todos resueltos (escenario de nombres derivados con dos proyectos distintos; pasos *siempre* ejecutados antes de deshacer `Mkdir` para evitar `ENOTEMPTY`; orden invertido `catalog.Load` → `local.toml` con validación de referencias fuera de `catalog.Load`; borrado de `local.toml` al deshacer si no existía antes).
- **Tercera revisión y aprobación** (antigravity/gemini, 2026-11-29): verificados los 4 ajustes en `specs/catalogo/spec.md`, `design.md` y `tasks.md`, enlaces de ADRs/artefactos y `mise exec -- openspec validate workspace-create --strict` + `--all` (3/3). **Planificación aprobada sin observaciones pendientes.**

## Descartado
- `local` como target implícito: no es portable, porque cada PC que comparte el catálogo entendería "local" como sí misma.
- Usar solo `SSH_AUTH_SOCK` para el clonado: deja pasar las llaves en archivos del usuario.
- Que el binario construya y publique la experiencia: con la receta embebida, el usuario solo controla cuándo se publica, y cada uno tendría que construir, hacer `docker login` y resolver las arquitecturas.

## Preguntas para el usuario
- Ninguna por ahora.
