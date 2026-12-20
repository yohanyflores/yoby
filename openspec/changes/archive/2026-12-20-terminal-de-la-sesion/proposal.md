# Proposal: terminal-de-la-sesion

## Why

Al conectarse a la sesión de zellij, yoby corre `docker exec -it` sin pasar el entorno de la terminal. Docker pone `TERM=xterm`, que declara 8 colores, y no hay `COLORTERM`. Los paneles heredan eso: micro reduce su tema a 8 colores (los números de línea quedan en negro, invisibles) y yazi, lazygit y starship se ven peor. La imagen ya trae las descripciones de `xterm-kitty` y `xterm-ghostty`, pero nunca llegan a usarse.

## What Changes

- Al conectarse a la sesión del workspace (`open`, `open --here` y `attach`, en local y en remoto), yoby pasa al `docker exec` el `TERM` y el `COLORTERM` de la terminal desde la que se conecta, leídos en el host.
- Un `TERM` vacío, `dumb` o con caracteres fuera de `[A-Za-z0-9._+-]` se reemplaza por `xterm-256color`. `COLORTERM` se pasa solo si vale `truecolor` o `24bit`.
- En remoto, los valores viajan dentro del paso de conexión que el host envía al yoby del target, así que no dependen de que SSH reenvíe `COLORTERM`.

## Capabilities

### New Capabilities

(ninguna)

### Modified Capabilities

- `workspaces`: requisito nuevo «Entorno de la terminal en la sesión».

## Non-goals

- Lanes: están congeladas; sus sesiones se crean en segundo plano y no reciben este entorno.
- Las sesiones ya creadas conservan el entorno con el que nacieron: el cambio se ve en una sesión nueva (cerrar la sesión de zellij o recrear el contenedor).
- No se comprueba que la imagen tenga la descripción del `TERM` recibido: trae `ncurses-term`, que cubre las terminales comunes.

## Impact

- `internal/workspace` (`PlanAttach` y un parser puro del entorno de terminal), `internal/commands` (lectura en el borde, `open` y `attach`).
- Sin cambios en la imagen, el formato del catálogo ni el protocolo remoto (el paso ya lleva `Env`).
