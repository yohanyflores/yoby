# ADR-0011: Configuración SSH generada para actuar en nombre de un perfil

- **Estado:** Propuesto
- **Fecha:** 2026-11-29

## Contexto

El [ADR-0008](./0008-clonado-de-repositorios.md) exige clonar "solo con el agente SSH del perfil", para que un repositorio de un cliente nunca se clone con una llave personal. Apuntar `SSH_AUTH_SOCK` al agente del perfil no alcanza, porque `ssh` también prueba llaves en archivos: las llaves por defecto (`~/.ssh/id_*`), aunque `~/.ssh/config` no diga nada, y los `IdentityFile` de `~/.ssh/config`, que se acumulan. Con `ssh -G` (OpenSSH 10.6) se comprobó que ni `-o IdentityFile=none` ni `-o IdentitiesOnly=yes` los quitan. Si la llave del perfil no está registrada en el servidor git, `ssh` sigue probando y entra con la llave personal.

## Opciones Consideradas

1. **Solo `SSH_AUTH_SOCK`** — Simple y respeta toda la configuración del usuario / deja pasar las llaves en archivos y no cumple el ADR-0008.
2. **`-o IdentitiesOnly=yes` con la llave pública del perfil** — Mantiene `~/.ssh/config` / los `IdentityFile` de la configuración del usuario siguen en la lista.
3. **Una configuración SSH generada por yoby, pasada con `ssh -F`** — Solo se usa el agente del perfil / se pierde la configuración SSH del usuario para esas conexiones.

## Decisión

Elegimos la **opción 3**.

- Las conexiones SSH que yoby hace en nombre de un perfil, empezando por el clonado, usan `ssh -F <config generado>`. Su base de aislamiento es `IdentityFile none` e `IdentityAgent <socket del agente del perfil>`. Las capacidades que lo necesiten pueden sumar opciones propias (por ejemplo, las de un bastión para los túneles del [ADR-0006](./0006-interaccion-entre-host-y-workspace.md)), pero nunca quitar esa base.
- Git la recibe por `GIT_SSH_COMMAND`, que además tiene prioridad sobre un `core.sshCommand` del usuario.
- La verificación de host keys no cambia: se usa el `known_hosts` del usuario y `StrictHostKeyChecking` queda en su valor por defecto (`ask`). Como `-F` reemplaza la configuración, el config generado declara `UserKnownHostsFile` con la ruta absoluta del home del usuario.
- Las URLs de los repositorios usan el host real (`git@github.com:…`), no alias de `~/.ssh/config`. Esos alias son justamente el truco que el perfil reemplaza, y además no existen en el target donde corre el clonado.

## Consecuencias

- **Positivas:** Un perfil solo puede autenticarse con sus llaves, sin importar qué llaves o qué configuración tenga el usuario. El comportamiento es el mismo en local y en remoto.
- **Negativas / Trade-offs:** Los alias de `~/.ssh/config` para servidores git no funcionan al clonar con yoby. Un servidor git que solo se alcanza con `ProxyJump` u otra opción SSH no funciona por ahora; queda como "no impedir", con una opción SSH por repositorio más adelante. Los agentes externos sin archivos de llaves (1Password, gpg-agent) quedan fuera hasta que exista un modo para ellos.
