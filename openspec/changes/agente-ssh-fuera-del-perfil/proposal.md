# Propuesta

## Por qué

La carpeta del agente SSH del perfil, `user/identities/<perfil>/agent/`, está dentro de `user/identities/<perfil>/`, que el contenedor monta con escritura para la sesión de los agentes de código. Desde adentro se puede reemplazar `agent/` por un enlace simbólico. En el siguiente `open`, Docker sigue ese enlace al montar `/run/yoby/agent`, así que el contenedor recibe con escritura cualquier carpeta del target, por ejemplo el home del usuario. Además, como hoy `/run/yoby/agent` también se monta con escritura, el contenedor puede cambiar `agent.sock` mientras yoby carga las llaves, y `ssh-add` le enviaría las llaves privadas a un agente suyo. Las dos cosas le dan al contenedor poderes que hoy no tiene.

## Qué cambia

- La carpeta del agente SSH pasa a `user/ssh-agents/<perfil>/` y se monta en `/run/yoby/agent` en **solo lectura**.
- Regla nueva: ninguna carpeta que se monta en el contenedor está dentro de una carpeta que el contenedor puede escribir, y yoby no escribe por ruta dentro de ellas. Un test la comprueba sobre la configuración y los planes que genera yoby.
- **BREAKING:** `open` y `lane open` se niegan a usar o arrancar un contenedor con montajes anidados, como todos los creados antes de este cambio, con `workspace.unsafe_mounts`, y piden `open --recreate`. Arrancarlo haría que Docker volviera a resolver la fuente reemplazable. La carpeta vieja `user/identities/<perfil>/agent/` no se toca.
- El hito de escrituras ancladas del roadmap se reduce a este cambio. `.yoby/`, `experience upgrade`/`rollback`, la entrega a Compose y la preparación de `open` escriben donde el contenedor no llega.

## Capacidades

### Nuevas

Ninguna.

### Modificadas

- `identidades`: dónde vive el agente del perfil.
- `workspaces`: las carpetas que crea `workspace create`, los montajes del contenedor y el rechazo de un contenedor con montajes anidados.
- `catalogo`: el motivo por el que `agent` sigue reservado como identificador de agente.

## Fuera de alcance

- El modo `memory` de las credenciales y el agente publicado por `ssh -R` en un target remoto, que llegan después y siguen la misma regla.
- Borrar la carpeta vieja del agente en las máquinas que ya la tienen.

## Impacto

Afecta la ruta del agente en `internal/target`, los montajes de `internal/workspace/compose.go`, las carpetas que preparan `open` y `create`, la observación del contenedor existente en `open` y `lane open`, y los tests y *goldens* que las nombran. La regla queda en un ADR nuevo.
