# Revisión del prototipo elegido

El usuario eligió este diseño para el manager de yoby, con partes de tres autores: Claude (mezclas A y B), Codex (pruebas 4 y 5) y Agy (modelos A, B y C). Antes de proponer el primer cambio, Codex y Agy lo revisan **por separado y a la vez**, cada uno con su enfoque.

## Para los dos

**Leer primero:** `AGENTS.md` (sobre todo §3.5 y §3.8), el [README](README.md) de esta carpeta y la [exploración](../../README.md).

**Probarlo:**

```sh
cd docs/exploraciones/tui/prototipos/elegido
go run .                                  # en kitty o ghostty, fuera de zellij
go run . dump "j right right j" 120 30    # la pantalla tras esas teclas, sin terminal
go run . dump "j space +puertos enter" 80 24
go test .
```

En `dump`, las teclas van separadas por espacios (`enter`, `esc`, `tab`, `space`, `up`, `down`, `left`, `right`, `ctrl+s`) y `+texto` escribe letra a letra. Las capturas están en `docs/exploraciones/tui/capturas/elegido-*.png`.

**Decidido por el usuario.** No reabrirlo, salvo un problema grave:

- Dos modalidades: el día a día (encendidos y últimos, con vista previa) y administrar (entidades, lista y ficha).
- `→` convierte la vista previa en la ficha sin salir del día a día. `p` va al proyecto. `esc` vuelve un paso.
- `espacio` abre el menú y se escribe para filtrar. Apagar y borrar solo están ahí.
- El panel de entidades va agrupado, sin números ni cantidades.
- Las labels son del proyecto. Con una elegida no se nombra nada de las demás. Es un filtro común: no proponer funciones para esconder clientes.
- Cambiar de cuenta avisa en qué otros workspaces cambia, pero no pide confirmación.
- El ícono del proyecto también va en las listas. Lanes, en pausa.

**Qué cuenta como hallazgo:** algo que haría daño, confundiría en el uso diario o no se podría construir. El estilo del código no: es desechable. Los datos son falsos.

**Reglas:**

- No modificar el prototipo ni otro archivo, ni hacer commits. Cada uno escribe solo en su archivo.
- No leer la revisión del otro antes de terminar la propia: interesan dos miradas independientes.
- Máximo 8 hallazgos, ordenados por gravedad (alta, media o baja). Cada uno: qué pasa, las teclas para verlo, y qué se propone. Si algo está bien, no rellenar.
- En español, con frases directas.

**Al final, en los dos:**

1. **Lo que se perdió:** hasta 3 cosas de tus propias versiones que valga la pena rescatar, y por qué.
2. **Veredicto:** «listo para proponer» o «requiere cambios antes».

## Codex: que se pueda construir y no haga daño

Archivo: `docs/exploraciones/tui/prototipos/elegido/revision-codex.md`

1. **Contra los comandos reales.** Comparar cada dato y cada acción con `internal/commands` y `openspec/specs`. ¿La tabla «Qué existe hoy en yoby» del README es exacta? ¿Qué falta, qué es lento, y qué necesita un estado que nadie guarda? En especial: cuentas (`agent account`), experiencia (`upgrade` y `rollback`), y puertos (`forward` corre en primer plano).
2. **Acciones de varios a la vez:** apagar todos y actualizar la experiencia de todos. Qué pasa si una falla a la mitad, o si un servidor no responde.
3. **Fugas del filtro** en las pantallas nuevas: menú de `espacio`, cuentas, agentes, avisos y formularios.
4. **Recorridos que rompen algo:** estados que no vuelven, una acción que cae sobre otro workspace, `esc` que lleva a otro lugar.
5. **El primer cambio.** Proponer qué entraría en la primera entrega, solo el día a día, para usarla de verdad cuanto antes, y en qué orden irían las demás. Decir qué comandos hay que crear antes.

## Agy: que se entienda y se sienta bien

Archivo: `docs/exploraciones/tui/prototipos/elegido/revision-agy.md`

1. **Primer uso.** Alguien que conoce yoby pero no esta pantalla: ¿descubre qué hacer solo con lo que ve? ¿Dónde se traba?
2. **Los recorridos de todos los días,** contando teclas: volver a lo último, abrir otro por nombre, pasar a la otra cuenta cuando una se queda sin cuota, ver solo un cliente, apagar al final del día. ¿Sobra algún paso?
3. **Coherencia entre las dos modalidades:** que la misma tecla haga lo mismo, que los nombres sean los mismos, y que `enter` y `esc` nunca sorprendan. ¿Choca algo con vi, lazygit, o los atajos por defecto de kitty y ghostty?
4. **Lo visual:** jerarquía, colores, íconos chicos, espacios vacíos, textos cortados a 80×24, y si se ve hecho a mano o genérico.
5. **Lo que viene.** Ubicar servicios, túneles, tareas y estado de los agentes con la regla del README («solo lo que tiene vida propia»). ¿Aguanta, o hay algo que no entra?

## Después

Claude lee las dos, reproduce los hallazgos, corrige los que correspondan y responde cada uno en `revision-respuesta.md`. Donde Codex y Agy se contradigan, decide el usuario. No hay segunda ronda, salvo un hallazgo alto.
