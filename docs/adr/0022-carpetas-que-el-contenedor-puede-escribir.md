# ADR-0022: Carpetas que el contenedor puede escribir

- **Estado:** Propuesto
- **Fecha:** 2026-12-17

## Contexto

El contenedor del workspace monta con escritura `repositories/`, `lanes/`, `inbox/`, `sandbox/`, `state/`, `user/mise/` y `user/identities/<perfil>/` ([ADR-0004](./0004-persistencia-y-montaje.md), [ADR-0015](./0015-agentes-de-codigo-en-el-target.md)). Dentro de esas carpetas puede dejar enlaces simbólicos. El [ADR-0004](./0004-persistencia-y-montaje.md) puso la carpeta del agente SSH en `user/identities/<perfil>/agent/`, dentro de una de ellas, y la montó con escritura en `/run/yoby/agent`. Con eso, el contenedor puede:

- **Reemplazar `agent/` por un enlace.** Al montar `/run/yoby/agent`, Docker sigue el enlace. Se comprobó el 2026-12-17 con `docker run -v`: el contenedor leyó y escribió la carpeta de destino. En el siguiente `open`, el contenedor recibe con escritura cualquier carpeta del target, y yoby borra y crea los archivos del agente en ella.
- **Cambiar `agent.sock` mientras yoby carga las llaves.** `ssh-add` le mandaría las llaves privadas a un agente del contenedor. Esto sale del análisis y no se probó.

Las dos cosas le dan al contenedor un poder que no tiene. El roadmap preveía anclar también las escrituras de `.yoby/`, `experience upgrade`/`rollback` y la preparación de `open`. Ninguna de esas carpetas está montada, y la carpeta que las contiene tampoco, así que el contenedor no puede dejar ahí un enlace.

## Opciones consideradas

1. **Anclar las escrituras del agente a la raíz, sin seguir enlaces.** Ventaja: no cambia la estructura. Desventaja: Docker sigue el enlace igual al montar, y entre la comprobación y el montaje hay una carrera con los otros workspaces del perfil, que siguen en marcha.
2. **Sacar la carpeta del agente de la del perfil y montarla en solo lectura.** Ventaja: el contenedor no puede reemplazar la carpeta, porque su madre no está montada, ni nada dentro de ella, porque es de solo lectura. Un socket se puede usar desde un montaje de solo lectura (comprobado el 2026-12-17: `ssh-add -l` responde, y `touch` y `ln` fallan). Desventaja: cambia una ruta, y los contenedores que ya existen se recrean.
3. **Anclar todas las escrituras de yoby en el target**, como preveía el roadmap. Desventaja: no resuelve el montaje y protege carpetas a las que el contenedor no llega.

## Decisión

Elegimos la **opción 2**.

- **Carpeta del agente.** La carpeta del agente SSH del perfil es `user/ssh-agents/<perfil>/`, creada con `700`. Se monta en `/run/yoby/agent` en **solo lectura**. `user/identities/<perfil>/` queda solo para la sesión de los agentes de código. yoby no usa ni borra la carpeta vieja `user/identities/<perfil>/agent/`.
- **Regla de montajes.** Ninguna carpeta que yoby monta en un contenedor está dentro de otra que ese contenedor monta con escritura. Así, el contenedor no puede reemplazar por un enlace la fuente de un montaje.
- **Regla de escrituras.** Dentro de una carpeta que el contenedor monta con escritura, yoby no crea, escribe, borra ni enlaza por ruta. Solo puede hacerlo con pasos anclados que no siguen enlaces, o con operaciones que no reemplazan lo que encuentran, como la publicación de un clon ([ADR-0021](./0021-git-del-workspace-en-un-contenedor-desechable.md)). Crear el propio punto de montaje está permitido, porque su carpeta madre no se monta.
- **Contenedores con montajes anidados.** Un contenedor creado antes de esta regla tiene montajes anidados. Si se arranca, Docker vuelve a resolver la fuente que el contenedor pudo reemplazar. `open` y `lane open`, los únicos comandos que arrancan el contenedor del workspace, no usan ni arrancan uno cuyos montajes estén anidados, ni en marcha ni detenido. Piden `open --recreate`, que lo reemplaza sin arrancarlo (comprobado el 2026-12-17: `compose up --force-recreate` no arranca el contenedor detenido). Esto prevalece sobre el arranque y el aviso de desactualizado del [ADR-0013](./0013-motor-con-docker-compose.md).
- **Alcance.** Una escritura de yoby fuera de esas carpetas no necesita anclarse. El contenedor no la alcanza, y protegerla de otros procesos del mismo usuario queda fuera del modelo de amenaza.
- **Control.** Un test recorre la configuración de compose y los planes que genera yoby y falla si alguna fuente de montaje, o alguna escritura por ruta, queda dentro de una carpeta que el contenedor monta con escritura. La misma comprobación de montajes se aplica a los contenedores que observa yoby.

## Consecuencias

- **Positivas:**
  - El contenedor no puede montarse carpetas del target ni recibir las llaves que carga yoby.
  - La regla se comprueba en cada test, sin listas de carpetas que mantener a mano.
  - La entrega de la configuración a Compose sigue igual.
- **Negativas / Trade-offs:**
  - Cambia la configuración generada de todos los workspaces. `open` y `lane open` se niegan a usar los contenedores que ya existen hasta un `open --recreate`, una vez por workspace.
  - En las máquinas que ya existían queda la carpeta vieja `user/identities/<perfil>/agent/`. Por eso `agent` sigue reservado como identificador de agente.
  - El modo `memory` de las credenciales y la publicación del agente por `ssh -R` en un target remoto ([ADR-0006](./0006-interaccion-entre-host-y-workspace.md)) tienen que seguir esta regla cuando lleguen.
  - Reemplaza en parte al [ADR-0004](./0004-persistencia-y-montaje.md), al [ADR-0006](./0006-interaccion-entre-host-y-workspace.md) y al [ADR-0008](./0008-clonado-de-repositorios.md) en la ruta del agente.
