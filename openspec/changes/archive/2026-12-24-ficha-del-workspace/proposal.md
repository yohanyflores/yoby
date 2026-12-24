## Why

El manager abre y apaga workspaces, pero para cambiar la cuenta de un agente, limpiar el inbox o ajustar dónde se abren las rutas hay que salir al CLI. Es la primera parte de la segunda entrega del manager, hacia la meta de manejar todo desde la TUI.

## What Changes

- `→` convierte la vista previa del workspace elegido en su **ficha**, con pestañas: `cuentas`, `inbox` y `ajustes`. `←` y `esc` vuelven a la lista.
- **Cuentas:** las de cada agente, la activa, las dañadas y la sesión sin guardar. `⏎` usa la elegida, `s` guarda una sesión sin guardar y `+` agrega otra cuenta, esperando el inicio de sesión dentro del workspace. Antes de cambiar, la ficha dice en qué otros workspaces cambia. `c` lleva a esta pestaña desde la lista.
- **Inbox:** sus archivos, y `⏎` para borrar los de más de 7 días o todos, con confirmación. Se borra exactamente lo confirmado.
- **Ajustes:** dónde se abren las rutas y la carpeta de descargas, con su origen, para cambiarlos o volver a heredar.
- **Selector de carpetas** del manager, al estilo de yazi: navegar, crear una carpeta y elegirla, o escribir la ruta. Lo usa la carpeta de descargas, y queda para los formularios que vienen.
- `yoby agent account list` dice qué otros workspaces usan las mismas cuentas (`shared_with` en `--json`).

## Non-goals

- Crear y borrar workspaces y el formulario de proyecto: el cambio siguiente.
- Las pestañas de repos (espera la consulta de Git), experiencia y red.
- Renombrar o borrar una cuenta guardada: siguen en el CLI o no existen.
- Abrir o traer archivos del inbox: siguen en el CLI (`view`, `receive`).

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `manager`: la ficha del workspace y sus pestañas de cuentas, inbox y ajustes.
- `agentes`: `agent account list` informa los workspaces que comparten las cuentas.

## Impact

- `internal/commands`: el resultado de `agent account list`; opciones para que el manager pida la espera de `use --new` y sepa cuándo empieza, para que `save` no renombre una cuenta ya guardada, y para que `inbox clean` borre una selección dada; exportar el texto de inicio de sesión, el nombre visible de un archivo del inbox y los lugares de `view`; leer una carpeta de este host y crear una.
- `internal/cli`: el test del texto de `agent account list` (el texto vive en `internal/commands`).
- `internal/tui`: la ficha, sus pestañas, teclas, mouse y ayuda, y el selector de carpetas.
- Sin ADR nuevo: sigue el [ADR-0038](../../../docs/adr/0038-manager-de-la-tui.md).
