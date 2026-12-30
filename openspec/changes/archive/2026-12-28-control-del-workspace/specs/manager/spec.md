## MODIFIED Requirements

### Requirement: Puertos que aparecen
Mientras la pestaña `red` vuelve a consultar, un puerto que empieza a escuchar SHALL tratarse según su `on_appear`: `notify` lo marca como nuevo y avisa, `silent` solo lo lista, `forward` lo reenvía como `⏎`, `open` lo reenvía y abre el navegador cuando está listo (si ya estaba reenviado, solo abre el navegador), e `ignore` no lo lista. Los puertos que ya escuchaban en la primera consulta de la pestaña MUST NOT disparar nada, ni una respuesta que llega con otra pestaña a la vista. Los avisos de los que aparecen juntos SHALL mostrarse todos. Si el workspace tiene un control vivo en este host, `forward` y `open` SHALL solo marcar el puerto como nuevo, porque los aplica el control; `notify`, `silent` e `ignore` no cambian.

#### Scenario: Abrir al aparecer
- **WHEN** el 5173 de `api` tiene `on_appear = "open"`, la pestaña `red` está a la vista, y la aplicación empieza a escuchar en el 5173
- **THEN** dentro de 5 s se abre el panel del reenvío y, cuando está listo, el navegador

#### Scenario: Ya escuchaba
- **WHEN** el 5173 tiene `on_appear = "forward"` y ya escuchaba cuando el usuario abrió la pestaña `red`
- **THEN** no se reenvía solo, y `⏎` lo reenvía

#### Scenario: Con el control abierto
- **WHEN** el 5173 de `api` tiene `on_appear = "open"`, el control de `api` está abierto, la pestaña `red` de la ficha está a la vista, y la aplicación empieza a escuchar en el 5173
- **THEN** se abre un solo panel del reenvío y una sola vez el navegador, y la ficha marca el 5173 como nuevo

#### Scenario: Reenviar a mano con el control abierto
- **WHEN** el control de `api` está abierto y el usuario reenvía el 3000 desde la pestaña `red` de la ficha
- **THEN** el reenvío se abre en un panel de la pestaña de reenvíos de la ventana de `api`, como sin el control

### Requirement: Reenviar desde la ficha
En la pestaña `red`, `⏎` sobre un puerto alcanzable sin reenviar SHALL reenviarlo como `yoby forward --window`, y sobre uno reenviado SHALL abrirlo en el navegador, sin bloquear el manager. `espacio` SHALL ofrecer, según el puerto: reenviar, reenviar en otro puerto local (con una entrada que propone el configurado o el mismo número), detener el reenvío y abrirlo en el navegador. El manager SHALL decir dónde quedó el reenvío (un panel de la pestaña de reenvíos de la ventana del workspace, o una ventana aparte en ghostty), o mostrar el error si no se pudo, incluido `forward.no_window` con lo que hay que hacer. El reenvío MUST NOT depender de que el manager siga abierto.

#### Scenario: Reenviar un puerto
- **WHEN** en la pestaña `red` de `api` el usuario elige el 5173 y pulsa `⏎`
- **THEN** la pestaña de reenvíos de la ventana de `api` tiene un panel que reenvía el 5173, el manager lo dice y sigue respondiendo, y al salir del manager el reenvío sigue

#### Scenario: Otro puerto local
- **WHEN** el usuario elige el 5173, pulsa `espacio`, elige reenviar en otro puerto local y escribe 9000
- **THEN** el panel reenvía el 5173 en `127.0.0.1:9000`

#### Scenario: Detener y abrir
- **WHEN** el 5173 está reenviado en el 5174
- **THEN** `⏎` abre `http://127.0.0.1:5174` en el navegador, y `espacio` → detener termina el reenvío y cierra su panel

#### Scenario: Sin terminal configurada
- **WHEN** no hay ninguna terminal disponible para abrir ventanas y el usuario pulsa `⏎` sobre el 5173
- **THEN** la pestaña muestra el error de la terminal y no se abre nada

### Requirement: Red en la ficha
La pestaña `red` SHALL mostrar lo que da `yoby forward --list`: los puertos que escuchan en el contenedor, los reenviados y los configurados, salvo los de `on_appear = "ignore"`, que SHALL contarse sin listarse; uno de esos que está reenviado SHALL listarse, para poder detenerlo. Cada puerto SHALL mostrar su nombre si lo tiene, su alcance o que no escucha, y si está reenviado, su dirección local y su estado, en el color del reenvío ([ADR-0044](../../../docs/adr/0044-puertos-del-workspace.md)). Cada fila SHALL leerse como el reenvío, bajo una leyenda `contenedor → este host`: el punto del origen, el puerto, su nombre y dónde escucha; una flecha, y el punto del reenvío con su dirección local y su estado. Cada punto tiene una forma y un color, para distinguirlos también sin el color. El del origen, en el contenedor:
- `●` verde: escucha donde `forward` llega;
- `◐` amarillo: escucha en otra dirección, adonde `forward` no llega;
- `○` gris: no escucha.

El del reenvío, en este host:
- `●` verde: reenviado, con una aplicación escuchando detrás;
- `◐` amarillo: reenviado, pero sin aplicación detrás, o reintentando;
- `✕` rojo: definido en el proyecto o el workspace y sin reenviar, escuche o no; o reenviado, pero la aplicación escucha donde `forward` no llega;
- `○` gris: sin definir ni reenviar.

El puerto elegido SHALL mostrar su detalle: el puerto local configurado, qué hace al aparecer, de dónde sale cada campo (proyecto o workspace) y, si está reenviado, su PID. Si el último estado que conoce el manager es apagado (detenido o sin crear), SHALL decirlo sin conectarse, y `r` SHALL consultar igual. Si la consulta responde que el contenedor no está en marcha y listo, SHALL decir eso, sin llamarlo apagado, porque puede estar arrancando, y `r` SHALL volver a consultar. Si no hay ningún puerto, SHALL decirlo. Mientras la pestaña está a la vista y el workspace no figura apagado, SHALL volver a consultar cada 5 s, sin bloquear el manager.

#### Scenario: Puertos de un workspace encendido
- **WHEN** en el contenedor de `api` escuchan el 8000 en todas las interfaces y el 5173 solo en `localhost`, y el usuario abre la pestaña `red`
- **THEN** la pestaña muestra los dos puertos con su alcance, el origen `●` verde y el reenvío `○` gris, y `⏎` se ofrece en los dos

#### Scenario: Puerto definido sin reenviar
- **WHEN** el workspace `api` define el 3000, nada escucha en él y ningún `forward` lo reenvía
- **THEN** la pestaña muestra el 3000 con el origen `○` gris y el reenvío `✕` rojo, definido y sin reenviar, y `⏎` lo reenvía; el reenvío espera a que escuche

#### Scenario: Reenvío vivo y aplicación caída
- **WHEN** un panel reenvía el 5173 de `api` en el 5174 y la aplicación del 5173 se detiene
- **THEN** dentro de 5 s el 5173 figura con el origen `○` gris y el reenvío `◐` amarillo, reenviado a `127.0.0.1:5174` y sin aplicación detrás

#### Scenario: Workspace apagado
- **WHEN** `api` está apagado y el usuario abre su pestaña `red`
- **THEN** la pestaña dice que `api` está apagado y no hay puertos que ver, sin conectarse al target

#### Scenario: Contenedor que todavía no está listo
- **WHEN** `api` figura encendido pero su healthcheck sigue en `starting`, y el usuario abre su pestaña `red`
- **THEN** la pestaña dice que el contenedor no está en marcha y listo, y `r` vuelve a consultar

#### Scenario: Puerto que no se alcanza
- **WHEN** en el contenedor de `api` una app escucha en `127.0.0.2:9000` y el usuario elige ese puerto
- **THEN** la pestaña dice que `forward` no llega a esa dirección, y `⏎` no hace nada
