# ADR-0008: Clonado de repositorios

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md) y por [ADR-0023](./0023-yoby-en-el-target-remoto.md)
- **Fecha:** 2026-11-28

## Contexto

El [ADR-0004](./0004-persistencia-y-montaje.md) define `workspaces/<workspace>/repositories/` como el lugar de los repositorios de un workspace, pero ningún ADR dice quién los clona, dónde ni con qué credenciales. Los repositorios suelen ser privados, y cada proyecto declara qué perfiles de identidad puede usar ([ADR-0001](./0001-proposito-y-alcance.md)): un repositorio de un cliente no debe clonarse con una llave personal. El [ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md) ya exige `git` en cada target, y el [ADR-0006](./0006-interaccion-entre-host-y-workspace.md) define un agente SSH por perfil de identidad en el host personal.

## Opciones Consideradas

1. **Clonar dentro del contenedor**, con el git de la experiencia y el agente montado — Usa las herramientas de la experiencia / el contenedor tiene que estar corriendo antes de que existan los repositorios, y el clonado queda atado a su ciclo de vida.
2. **Clonar en el target, fuera del contenedor, con el agente del perfil del workspace** — Independiente del contenedor; los archivos quedan con el UID del usuario del target; usa el `git` que ya exige el ADR-0003 / el target necesita acceso de red al servidor git.
3. **Clonar en el host personal y copiar al target** — No requiere acceso de red desde el target / duplica el código, es lento y contradice que el código viva en el target.

## Decisión

Elegimos la **opción 2**.

- **Cuándo:** al crear el workspace, o al abrirlo si falta algún repositorio declarado. Yoby nunca hace `pull`, `reset` ni cambios de rama sobre un repositorio que ya existe; el repositorio es del usuario.
- **Dónde:** en `workspaces/<workspace>/repositories/<repo>/` del target, fuera del contenedor, con el usuario del target.
- **Con qué credenciales:** solo con el agente SSH del perfil de identidad del workspace, publicado en `identities/<perfil>/agent/` como define el [ADR-0006](./0006-interaccion-entre-host-y-workspace.md). Yoby asegura esa publicación (el clonado suma una referencia mientras dura) y ejecuta `git clone` en el target con `SSH_AUTH_SOCK` apuntando a `identities/<perfil>/agent/agent.sock`. En un target remoto, la conexión SSH al servidor se autentica con la configuración normal del usuario y **nunca** se usa `ssh -A`, de modo que la llave de acceso al servidor y la identidad de git no se mezclan, y el agente principal del usuario nunca se reenvía.
- **Rama:** la rama inicial declarada en el workspace ([ADR-0007](./0007-formato-del-catalogo.md)) aplica al **repositorio principal**; los repositorios auxiliares quedan en su rama base salvo que el workspace indique otra. Si la rama todavía no existe en el remoto (el caso normal al empezar una rama nueva), yoby la crea localmente desde la rama base, sin hacer push. Es una intención de creación; después el usuario cambia de rama con git normalmente.
- **Verificación de host keys:** el servidor git se verifica con el `known_hosts` del usuario en el target. Yoby no la desactiva.

## Consecuencias

- **Positivas:** Los repositorios existen antes del contenedor y sobreviven a recrearlo. Cada repositorio se clona con la identidad que corresponde, sin dejar llaves en el target. Los archivos tienen el dueño correcto desde el inicio.
- **Negativas / Trade-offs:** El target necesita acceso de red al servidor git. En un target remoto, el clonado requiere que el host personal esté conectado, porque usa el agente del perfil publicado desde ahí. Durante el clonado, el target puede pedir firmas al agente del perfil.
