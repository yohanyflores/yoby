# Mezclas: día a día y administrar

> Pruebas desechables, con datos falsos. No deciden nada; ver la [exploración](../../README.md).

Dos versiones del manager que separan dos momentos: **día a día** (entrar a un workspace, a los encendidos o a los últimos) y **administrar** (crear, editar y borrar cualquier entidad, sin el CLI ni los TOML). `tab` cambia de una a otra. Comparten los datos, las acciones, los formularios y las confirmaciones: solo cambia cómo se llega a ellas.

| | A · Mesa | B · Lanzador |
| :--- | :--- | :--- |
| Día a día | Lista con vista previa (gh-dash) | Un buscador: se escribe directo, y también encuentra acciones |
| Administrar | Una tabla por entidad y su ficha (k9s) | Tres columnas (yazi) y el detalle en pestañas (lazydocker) |
| Acciones | `espacio` abre un menú con todas y su tecla (helix) | Igual al administrar; en el día a día, `ctrl` más la tecla |

```sh
go run . a
go run . b
go run . dump a "tab space p j space" 120 30   # imprime la pantalla tras esas teclas
go test .
```

Capturas, en `../../capturas/`: [A día](../../capturas/mezcla-a-dia.png), [A proyectos](../../capturas/mezcla-a-proyectos.png), [A menú](../../capturas/mezcla-a-menu.png), [A ficha](../../capturas/mezcla-a-ficha.png), [A servidor nuevo](../../capturas/mezcla-a-servidor-nuevo.png), [A borrar algo en uso](../../capturas/mezcla-a-borrar.png), [A labels](../../capturas/mezcla-a-labels.png), [A filtrado](../../capturas/mezcla-a-filtrado.png), [A 80×24](../../capturas/mezcla-a-80x24.png), [B día](../../capturas/mezcla-b-dia.png), [B buscar](../../capturas/mezcla-b-buscar.png), [B acciones](../../capturas/mezcla-b-acciones.png), [B proyectos](../../capturas/mezcla-b-proyectos.png), [B servidores](../../capturas/mezcla-b-servidores.png), [B 80×24](../../capturas/mezcla-b-80x24.png).

## Lo que suponen y hoy no existe

- **Servidores e identidades:** listar, editar y borrar. Solo se pueden crear.
- **Proyectos:** borrar, y editar repositorios e identidades.
- **Probar la conexión de un servidor** al guardarlo, y elegir su alias de los que hay en `~/.ssh/config`.
- Último uso, trabajo sin subir y ventanas abiertas, como en las otras pruebas.

Una entidad en uso no se puede borrar: dice quién la usa. Con una label elegida, lo que queda fuera del filtro se cuenta sin nombrarlo.
