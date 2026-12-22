# Agente SSH en el workspace

## Why

Dentro del workspace, `git push` y `git pull` por SSH no funcionan. yoby usa el agente del perfil solo para clonar y lo apaga al terminar, en local y en remoto. Además, el contenedor no tiene `known_hosts`, así que sin terminal `ssh` rechaza a GitHub aunque haya agente.

## What Changes

- `yoby open` deja vivo el agente del perfil, sin vencimiento, y pide la passphrase solo si lo arranca.
- El agente vive mientras haya una ventana conectada a un workspace de ese perfil en ese target. Cerrar una ventana no corta a las demás; al cerrar la última, yoby lo apaga. Si una ventana muere de golpe, el próximo `open` limpia lo que quedó. `open` sostiene el agente hasta que la ventana que lanzó se conecta, con un plazo de 30 s.
- En remoto, cada ventana reenvía el agente por su propia conexión SSH, con detección de cortes (15 s × 3) y reconexión mientras siga abierta, sin repetir la passphrase.
- `open` copia, del `known_hosts` del usuario en el target, solo las claves de los servidores Git del proyecto, y las monta en solo lectura en `/etc/ssh/ssh_config.d`.
- El montaje nuevo hace que cada contenedor quede desactualizado: se recrea una vez con `open --recreate`. No hace falta una imagen nueva.

## Non-goals

- El modo `memory` de las credenciales.
- Los túneles de salida.
- La reconexión de la ventana remota, que es otro cambio.
- Las ventanas de lanes (`attach --lane`): usan el agente si está vivo, pero no lo sostienen.
- Agregar hosts a `known_hosts` o aceptar claves nuevas por el usuario.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `identidades`: vida del agente atada a las ventanas, publicación en el workspace (local y remoto), passphrase una vez, limpieza tras un corte.
- `workspaces`: claves de los servidores Git y su montaje.

## Impact

- `internal/identity`, `internal/sys/sshagent`, `internal/sys/remote`, `internal/sys/local`, `internal/workspace`, `internal/plan` e `internal/commands` (`open`, `attach`, servidor del target).
- ADR-0035, que reemplaza en parte a los ADR 0006 y 0023.
