## MODIFIED Requirements

### Requirement: Abrir sin bloquear
`enter` SHALL ir a la ventana del workspace elegido o, si no tiene, abrirla, como `yoby open`, sin cerrar el manager ni bloquearlo: mientras tanto se SHALL poder mover, buscar y abrir otros. `o` SHALL abrir otra ventana, como `yoby open --new-window`. Las ventanas abiertas MUST NOT depender del manager. Los avisos de la apertura SHALL quedar en la vista previa.

#### Scenario: Dos a la vez
- **WHEN** el usuario abre `api`, que tarda, y mientras tanto abre `web`
- **THEN** los dos se abren, cada fila muestra su avance, y el manager sigue respondiendo

#### Scenario: Cerrar el manager
- **WHEN** el usuario abrió `api` desde el manager y sale con `q`
- **THEN** la ventana de `api` sigue abierta

#### Scenario: Ir a la ventana
- **WHEN** en Hyprland `api` ya tiene una ventana y el usuario la elige y pulsa `enter`
- **THEN** esa ventana queda enfocada, no se abre otra, y el manager sigue abierto

#### Scenario: Otra ventana
- **WHEN** `api` ya tiene una ventana y el usuario la elige y pulsa `o`
- **THEN** se abre una segunda ventana de `api`

## ADDED Requirements

### Requirement: Señal de ventana
La fila y la vista previa de un workspace con una ventana abierta en este host SHALL mostrar `▣`, aparte de su estado. El manager SHALL tomarlo de `workspace list` y de una apertura que terminó bien, y quitarlo cuando una consulta posterior diga que ya no la tiene.

#### Scenario: Con ventana
- **WHEN** en Hyprland `api` tiene una ventana abierta y `web` no, y el usuario abre el manager
- **THEN** la fila de `api` tiene `▣` y la de `web` no, y la vista previa de `api` dice que tiene ventana

#### Scenario: La ventana se cerró afuera
- **WHEN** el usuario cierra la ventana de `api` con el manager abierto
- **THEN** al volver a consultar, la fila de `api` ya no tiene `▣`
