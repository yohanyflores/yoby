## ADDED Requirements

### Requirement: Cuándo administrar usa dos líneas
En administrar, las listas de workspaces y de proyectos SHALL usar filas de dos líneas cuando la lista, con todos sus elementos a la vista, entra entera así, o cuando la terminal tiene 36 filas o más; si no, SHALL usar una línea por fila. Cuentan los elementos a la vista con el filtro de labels: buscar MUST NOT cambiar la forma. Servidores, agentes, identidades y el día a día SHALL seguir en una línea.

#### Scenario: Terminal alta
- **WHEN** a 120×36 hay 12 proyectos a la vista y el usuario elige proyectos en administrar
- **THEN** cada proyecto ocupa dos líneas y la lista no se desplaza

#### Scenario: Terminal baja con una lista larga
- **WHEN** a 80×24 hay 12 proyectos a la vista
- **THEN** cada proyecto ocupa una línea, como antes

#### Scenario: Terminal baja con una lista corta
- **WHEN** a 80×24 hay 5 workspaces a la vista
- **THEN** cada workspace ocupa dos líneas

#### Scenario: Buscar no cambia la forma
- **WHEN** a 80×24 hay 12 proyectos a la vista, la lista está en una línea y el usuario busca `pa`, que deja 2
- **THEN** la lista sigue en una línea

#### Scenario: Servidores en una línea
- **WHEN** a 120×36 hay 4 servidores y el usuario elige servidores en administrar
- **THEN** cada servidor ocupa una línea

### Requirement: Filas de dos líneas
Una fila de dos líneas SHALL llevar el ícono intermedio, de 4×2 celdas, en vez del chico; sin imágenes, un bloque de su color. Un workspace SHALL decir arriba su estado, su nombre y `▣` si tiene ventana, y abajo su proyecto y su target; un proyecto, arriba su nombre y sus workspaces a la vista, y abajo sus labels a la vista y sus repositorios. Lo que no entra SHALL cortarse con «…». La fila elegida SHALL marcarse en las dos líneas, y el mouse SHALL actuar igual sobre las dos.

#### Scenario: Datos de un workspace
- **WHEN** en dos líneas, `api`, de `pagos` en `laptop`, está en marcha y tiene ventana
- **THEN** su fila dice `● api ▣` arriba y `pagos · laptop` abajo

#### Scenario: Datos de un proyecto
- **WHEN** en dos líneas, `pagos` tiene las labels `acme` y `globex`, 2 workspaces a la vista y 2 repositorios, sin filtro
- **THEN** su fila dice `pagos` y `2 ws` arriba, y `acme, globex · 2 repos` abajo, o cortado con «…» si no entra

#### Scenario: Labels con un filtro
- **WHEN** con el filtro `acme` y en dos líneas, el usuario mira la fila de `pagos`, con las labels `acme` y `globex`
- **THEN** la fila muestra `acme` y no nombra `globex`

#### Scenario: Clic en la segunda línea
- **WHEN** en dos líneas el usuario hace clic en la línea de abajo de `web` y después doble clic en ella
- **THEN** queda elegido `web` y se abre su ficha, como con la línea de arriba

#### Scenario: Ícono intermedio sin imágenes
- **WHEN** en una terminal que no dibuja imágenes la lista de proyectos está en dos líneas
- **THEN** cada proyecto lleva un bloque de 4×2 celdas del color de su ícono

## MODIFIED Requirements

### Requirement: Lista de proyectos
La entidad `proyectos` SHALL listar los proyectos a la vista, por identificador, cada uno con su ícono, sus labels a la vista y cuántos workspaces tiene a la vista; en dos líneas, también cuántos repositorios tiene. Sin proyectos, SHALL ofrecer `n` para crear el primero.

#### Scenario: Proyecto sin workspaces
- **WHEN** sin filtro, `facturas` no tiene workspaces y el usuario elige proyectos
- **THEN** la lista muestra `facturas` sin workspaces

#### Scenario: Proyecto sin repositorios
- **WHEN** en dos líneas, `notas` no tiene repositorios
- **THEN** su fila dice que no tiene repositorios
