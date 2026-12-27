# Maqueta: filas de dos líneas en las listas de administrar

Compara la fila de hoy (una línea) con una de dos líneas, en 80×24 y 120×36, para las cinco entidades de administrar. Es la maqueta que pide el roadmap antes del cambio.

- `maqueta.html`: autocontenida; botones para elegir la entidad y el tamaño (también `?kind=proyectos&size=80x24`).
- `generar.py`: la genera (`python3 generar.py > maqueta.html`), con los colores de `internal/tui/styles.go` y los anchos de `adminWidths` (lista de 24 columnas en 80×24 y de 30 en 120×36).
- `iconos.json`: los íconos de muestra, generados con `internal/icon` (DiceBear, el mismo motor de yoby). Los datos son inventados.
- Capturas: `../../capturas/filas-<entidad>-<tamaño>.png`.

## Qué propone

- **Ícono intermedio** de 4×2 celdas en workspaces y proyectos (entre el chico de 2×1 y el grande de 8×4).
- **workspaces**: estado, nombre y `▣` arriba; proyecto · servidor abajo.
- **proyectos**: nombre y cantidad de workspaces arriba; labels · repositorios abajo.
- **servidores**, **agentes** e **identidades** no tienen ícono: la segunda línea solo suma datos (alias o «esta máquina», en cuántos servidores está el agente, el correo de git).
- **Regla para elegir**: dos líneas si la lista entra entera así o si la terminal tiene 36 filas o más; si no, una línea.

## Lo que se ve en las capturas

- En 80×24 la lista tiene 22 columnas útiles: con el ícono de 4×2 quedan 15 para el texto, y la segunda línea se corta con «…» seguido (`personal · sin…`, `portal-clientes · vp…`).
- Con 12 proyectos o workspaces, en 80×24 caben 10 filas de dos líneas: la regla vuelve a una línea. En 120×36 entran las 12.
- En las entidades sin ícono, las dos líneas valen menos: en 80×24 la segunda línea de identidades y servidores casi siempre se corta.

## Decisión del usuario (2026-12-27)

Dos líneas **solo en workspaces y proyectos**. Servidores, agentes e identidades quedan en una línea. La maqueta sigue mostrando las dos variantes de esas tres entidades, como registro de lo que se comparó.
