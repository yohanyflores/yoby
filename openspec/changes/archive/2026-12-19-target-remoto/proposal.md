# Propuesta

## Por qué

yoby promete la misma experiencia en local y en remoto, pero hoy todo comando sobre un target remoto falla con `target.remote_unsupported`. Sin targets remotos no se puede trabajar en un servidor, y los hitos de identidades, servicios y túneles no tienen dónde apoyarse.

## Qué cambia

- `workspace create`, `open`, `attach`, `agent list|install|upgrade`, `experience upgrade|rollback` y `project import-mise` funcionan sobre targets remotos, con el mismo resultado y los mismos errores que en local.
- yoby lleva su propio binario a `~/.cache/yoby/bin/` del target, fuera de la raíz (una raíz que se superpone con `~/.cache/yoby/` se rechaza), y lo ejecuta por SSH como servidor: el host sigue leyendo el catálogo y armando los planes, y el binario del target observa y ejecuta con el mismo ejecutor que en local ([ADR-0023](../../../docs/adr/0023-yoby-en-el-target-remoto.md)).
- **BREAKING:** el target puede recibir el binario de yoby; deja de valer "no instalar en el target ninguna herramienta propia".
- El clonado remoto usa el agente del perfil del host, reenviado solo mientras dura el clonado a un socket privado que el contenedor no ve. Un origen local relativo se rechaza en un target remoto cuando hay que clonar ese repositorio.
- `agent` y `experience` aceptan `--target <id>`; sin la opción, usan la máquina actual.
- La raíz del target declara la versión de su formato, y los candados de yoby se toman en una ruta fija del target.

## Capacidades

### Nuevas

Ninguna.

### Modificadas

- `targets`: targets remotos soportados, binario en el target, misma arquitectura, formato de la raíz y candados.
- `workspaces`: creación, apertura y conexión en un target remoto; una creación remota cortada después del commit deja el workspace registrado.
- `identidades`: agente del perfil reenviado para clonar en un target remoto.
- `agentes`: comandos de agentes sobre un target elegido.
- `experiencia`: actualización y vuelta atrás sobre un target elegido.
- `capas`: importación de mise desde un workspace remoto.

## Fuera de alcance

- Las lanes: siguen rechazando targets remotos (están congeladas).
- El agente SSH dentro del workspace remoto y su publicación persistente (hito de identidades). En local tampoco persiste hoy.
- Targets de otra arquitectura que el host, y la publicación de binarios de yoby.
- Docker rootless y Podman: solo se detectan y se rechazan con un error claro.

## Impacto

Cambia la capa de comandos, que pasa a hablar con el target por un puerto con una versión local y otra remota. Se agregan un adaptador SSH en `internal/sys`, un subcomando oculto del servidor y su protocolo, y se mueven los candados. El ejecutor local gana la aplicación retenida.
