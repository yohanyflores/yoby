# Revisión del prototipo elegido — Agy

Probado con `go test .`, `go run . dump` (a 120×30 y 80×24) y revisando las capturas `elegido-*.png`. La base elegida funciona bien: el reparto entre **día a día** y **administrar** se entiende rápido, la identidad visual se siente propia y varios recorridos diarios son muy cortos. Los hallazgos abajo se concentran en fricciones concretas de uso diario, coherencia de teclas, 80×24 y lo que viene.

## Recorridos diarios (contando teclas)

| Recorrido | Teclas | Total | Lectura |
| :--- | :--- | :---: | :--- |
| Volver a lo último | `⏎` | 1 | Óptimo. |
| Rotar cuenta sin cuota | `c` `⏎` | 2 | Muy bien: preselecciona la inactiva y avisa dónde cambia. |
| Ver solo un cliente (label) | `f` `↓` `⏎` | 3 | Bien. Reabrir `f` deja el cursor en `todas`: `f` `⏎` limpia rápido, aunque puede sorprender si solo se miraba. |
| Abrir otro por nombre | `/` `+web` `⏎` | 5 | Corto, pero `⏎` abre de golpe sin dejar inspeccionar; en `espacio` (`space +web ⏎`) solo selecciona (6 teclas para abrir). |
| Apagar al final del día | `space` `+x` `⏎` `⏎` (uno) / `space` `+apagar` `↓` `⏎` `⏎` (todos) | 4 / 10 | Apagar uno depende de descubrir `x`; apagar todos obliga a escribir y bajar con `↓`. |

## Hallazgos

### 1. [Alta] `enter` sorprende en la búsqueda (`/`) y dentro de las pestañas de la ficha

**Qué pasa:** `enter` dispara acciones distintas —y a veces costosas— en situaciones casi idénticas:

- **Buscar con `/` frente a `espacio`:** en *día a día*, `/` + `enter` arranca y abre el workspace de inmediato (impide buscar un workspace para mirar sus repos, cambiar cuenta o apagarlo; si el usuario pulsa `esc` esperando cancelar, en realidad **no** vuelve al workspace anterior sino que queda parado en el resultado). En *administrar*, `/` + `enter` solo deja seleccionado el ítem (`listo`), y en `espacio` buscar un workspace por nombre + `enter` también solo lo selecciona.
- **Dentro de la ficha (`→`):** en las pestañas con filas elegibles (`cuentas`, `puertos`) `enter` actúa sobre la fila, pero en las pestañas sin filas (`repositorios`, `experiencia`, `inbox`, `ajustes`) pulsar `enter` **abre una ventana del workspace** —incluso parado en `experiencia` leyendo `↑ v6 disponible` o en `ajustes`. En *administrar*, pulsar `enter` dentro de la ficha de un proyecto en `repositorios` o `herramientas` salta de golpe a la pestaña `workspaces`.

**Teclas para verlo:**
- `/ +web enter` frente a `space +web enter` y `tab / +web enter` (y `/ +web esc`, que no restaura `yoby-main`).
- `j right right right enter` (en la pestaña `experiencia` de `api-pagos` abre el workspace) y `tab J right right right enter` (en `herramientas` de `yoby` salta a `workspaces`).

**Qué se propone:**
- Unificar `/`: `enter` confirma la selección y sale de la búsqueda (en las dos modalidades) y `esc` restaura la selección anterior. Para abrir desde `/` son dos `enter` seguidos, sin arranques por accidente.
- En la ficha, que `enter` actúe sobre la pestaña visible cuando tenga acción natural (`experiencia` → revisar/actualizar, `ajustes` → editar) y no haga nada en pestañas de solo lectura, en vez de abrir el workspace por detrás.

---

### 2. [Alta] La barra inferior miente en `administrar` (entidades y `perfil`) y pierde la orientación a 80×24

**Qué pasa:** La barra inferior es la única guía en el primer uso, pero hoy anuncia acciones falsas y oculta salidas clave a 80×24:

- Cuando el foco está en el panel izquierdo de **entidades** (`col == 0`, ver `elegido-entidades.png`), la barra dice `⏎ sus workspaces  → ficha`, pero ni `enter` entra a los workspaces ni `→` va a la ficha: ambas solo pasan el foco a la lista del medio.
- En **`perfil`**, la barra anuncia `n crear`, pero pulsar `n` no hace nada.
- En **80×24**, en *día a día* (`elegido-80x24.png`) desaparece `tab administrar` y la barra superior tampoco muestra la tecla `tab`. En *administrar* (`elegido-80x24-agentes.png`) desaparecen `esc volver`, `J K entidad` y `/`, y nunca aparece `tab`: quien entra a administrar en una terminal chica no ve ninguna pista de cómo volver al día a día ni cómo volver al panel izquierdo.
- `? ayuda` no se anuncia en ninguna pantalla (ni a 120×30), y dentro de `espacio` queda al final de 22 filas, fuera de vista.

**Teclas para verlo:**
- `tab left` y `tab left j` a `120 30` (mirar la barra y pulsar `enter` o `right`).
- `tab J J J J J n` (en `perfil`).
- `""` y `tab J J J right` a `80 24`.

**Qué se propone:**
- Ajustar la barra de `administrar` según la columna y la entidad activas (`col == 0` → `⏎ lista  → lista`; en `perfil` omitir `n crear`).
- Mostrar el atajo `tab` directamente junto al conmutador de la barra superior (`día a día  administrar · tab`) para que no dependa del ancho de la barra inferior y siempre se vea cómo cambiar de modalidad a 80×24.
- Dejar una pista mínima de `?` (por ejemplo al final de la barra superior o junto a `espacio`).

---

### 3. [Media] Teclas asimétricas entre modalidades y fricción en listas con filtro

**Qué pasa:** Aunque el prototipo no choca con los atajos por defecto de kitty ni ghostty (que usan `ctrl+shift+…`), sí hay inconsistencias internas y con hábitos de `vi`/`lazygit`:

- **`[` y `]` solo funcionan en `administrar`:** cambian de pestaña en la ficha al estilo `lazygit`, pero en la ficha del *día a día* (`→`) no hacen nada.
- **`tab` en `administrar`:** con tres columnas visibles, `tab` no avanza de panel sino que saca de *administrar* y descarta el historial de `esc`.
- **`cuentas` se comporta distinto según por dónde se entre:** con `c` preselecciona la cuenta inactiva y ofrece `s` (guardar) y `+` (agregar); en la pestaña `cuentas` de la ficha (`→ →`), en cambio, selecciona la cuenta *ya activa* y `s` / `+` no responden (aunque sí funcionan en `administrar → agentes → cuentas`).
- **Paleta y búsqueda obligan a usar flechas:** en `espacio` y `/`, `j`/`k` escriben (correcto), pero `ctrl+n`/`ctrl+p` (o `ctrl+j`/`ctrl+k`) no mueven la selección, obligando a salir de la fila base cada vez que hay más de un resultado.

**Teclas para verlo:**
- `j right ]` frente a `tab right ]`.
- `tab right tab` (sale de administrar y pierde el camino).
- `j right right s` y `j right right +` frente a `j c` y `tab J J J right s`.

**Qué se propone:**
- Habilitar `[` y `]` también en la ficha del *día a día*, y `ctrl+n`/`ctrl+p` en `espacio` y `/`.
- Igualar la pestaña `cuentas` del workspace con el modal `c` y con `agentes` (soportar `s` y `+` y anunciarlos en la barra; al entrar por primera vez, posicionar el cursor en la cuenta inactiva si hay una).
- Con `tab` visible en el conmutador superior (hallazgo 2) queda claro que es de modalidad y no de columnas.

---

### 4. [Media] A 80×24 la vista previa recorta el aviso de experiencia nueva (`↑`) y trunca la cabecera

**Qué pasa:** En `elegido-80x24.png`, el panel derecho de `vista previa` apila las secciones sin scroll y corta por abajo:

- En `api-pagos`, `experiencia` queda cortada justo tras `en uso v5`: desaparece `↑ v6 disponible  u la revisa`. El usuario ve un `↑` naranja en la lista, mira la vista previa para saber qué es y no encuentra explicación ni tecla.
- En `yoby-main` a 80×24, el ícono grande (`8×4`) deja 24 celdas de texto y la cabecera trunca el estado de ventana a `● en marcha  ▣ con ve…`.
- En la lista a 80×24, el servidor queda pegado contra el borde derecho (`srv-casa│`), sin margen de una celda.

**Teclas para verlo:**
- `""` y `j` a `80 24` (también visible en `elegido-80x24.png`).

**Qué se propone:**
- Compactar `experiencia` en una sola línea cuando hay actualización (`v5 → ↑ v6 (u)`) y reducir líneas en blanco en alturas chicas (`h <= 25`) para que toda señal pintada en la lista (`!`, `▣`, `↑`) tenga su explicación visible sin abrir la ficha.
- En anchos chicos (`rw < 40`), abreviar `▣ con ventana` a `▣ ventana` (o bajarlo a otra línea) y reservar 1 espacio de margen derecho en la lista.

---

### 5. [Media] «Apagar todos al final del día» cuesta 9–10 teclas y no tiene atajo dentro de `espacio`

**Qué pasa:** Apagar un workspace desde `espacio` toma 4 teclas (`space x ⏎ ⏎`) porque `x` sube la acción al primer puesto. En cambio, **apagar todos los encendidos** no tiene tecla en `espacio` y pierde el primer lugar al escribir cualquier palabra obvia: con `+apagar` gana `apagar` individual; con `+todos` gana `actualizar la experiencia de todos (2)`. Eso obliga a escribir 5–6 letras y luego mover con `↓` para confirmar (`space +apagar ↓ ⏎ ⏎`, 10 teclas).

**Teclas para verlo:**
- `j space +apagar` y `j space +todos`.

**Qué se propone:**
- Asignar tecla propia dentro de `espacio` a las dos acciones masivas (por ejemplo `X` para `apagar todos los encendidos` y `U` para `actualizar la experiencia de todos`). Así apagar al final del día pasa a `space X ⏎ ⏎` (4 teclas), manteniendo la decisión de que apagar solo exista dentro de `espacio`.

---

### 6. [Media] «Lo que viene» desborda las pestañas del workspace y deja sin hogar a las señales vivas

**Qué pasa:** La regla del panel izquierdo («solo lo que tiene vida propia») aguanta muy bien para el catálogo en `proyecto` (servicios declarados, túneles declarados y tareas encajan como pestañas suyas). Pero falla en dos puntos para el **workspace**:

- **Carrusel ciego de pestañas:** con las 6 pestañas actuales ya no caben todas ni a 120×30 (`elegido-ficha.png` oculta `repositorios` y `j right` corta `inbox` como `inb ›`), y a 80×24 solo caben 2 y media (`elegido-80x24-puertos.png`). Sumar `servicios en marcha`, `túneles activos`, `tareas` y `estado de los agentes` llevaría la ficha a 9–10 pestañas recorridas una a una con `→`.
- **Señales que piden atención transversal:** en la exploración (`docs/exploraciones/tui/README.md` y `ROADMAP.md`), el estado de los agentes («te esperan») y un túnel a producción abierto son avisos de primera mirada sobre *todos* los workspaces al abrir el manager. Metidos como pestañas de un workspace concreto, nadie los ve hasta entrar uno por uno.

**Teclas para verlo:**
- `j right` a `120 30` y a `80 24`.

**Qué se propone:**
- Mantener la regla del panel izquierdo (no agregar filas nuevas), pero fijar un tope práctico de 5–6 pestañas por workspace agrupando por afinidad: por ejemplo `red` (puertos, servicios y túneles en marcha) y `estado` (repositorios y agentes vivos), junto a `cuentas`, `experiencia`, `inbox` y `ajustes`.
- Reservar desde ya en la lista del *día a día* y en la cabecera de la vista previa el lugar para señales transversales (agente esperando/terminado, túnel a producción), igual que hoy aparecen `!` y `↑`.

---

### 7. [Baja] Acabado visual: modales sin contraste de fondo, pestañas planas e íconos omitidos en `administrar`

**Qué pasa:** El prototipo tiene identidad clara y se ve hecho a mano (paleta naranja `#FF8F5A`, borde de vista previa teñido con el color del proyecto, ícono grande en la cabecera). Cuatro detalles rebajan el conjunto:

- **Modales sobre fondo brillante:** en `elegido-cuentas.png` y `elegido-experiencia.png`, el texto brillante y las líneas de `vista previa` se asoman pegados a los bordes del diálogo (`mitear`, `✓ al día`, `p`) y compiten con el modal.
- **Lista de `workspaces` en `administrar` empobrecida:** pierde el ícono chico del proyecto, el `!` de trabajo sin subir y el `▣` de ventana que sí están en *día a día*, y en `identidades → proyectos` todavía dibuja `■` en lugar del ícono chico decidido por el usuario.
- **Barra de pestañas poco diferenciada:** en `elegido-proyecto.png` y `elegido-agentes.png`, la pestaña activa es solo texto naranja sobre negro (a veces se lee como un subtítulo suelto) y deja mucho espacio vacío debajo.
- **Íconos chicos con fondo claro:** los geométricos (`yoby`, `pagos`, `facturas`, `landing`) funcionan bien a 2 celdas, pero uno de fondo blanco con detalle fino (`notas`) produce un parche claro que rompe el tema oscuro.

**Teclas para verlo:**
- Ver `elegido-cuentas.png`, `elegido-proyecto.png`, `elegido-dia.png`, y correr `tab` y `tab J J J J enter`.

**Qué se propone:**
- Atenuar el fondo (dim ANSI o `cMuted`) mientras haya un modal abierto.
- Mostrar el ícono chico (y `!` / `▣`) también en `administrar → workspaces` y en `identidades → proyectos`.
- Dar a la pestaña activa de la ficha un fondo `cSel` (como píldora) o una línea divisoria fina debajo para separarla del contenido.

---

### 8. [Baja] `espacio` es una lista plana sin grupos, y en un servidor caído falta `r` y sobra `c`

**Qué pasa:**
- Al abrir `espacio` sin escribir (`elegido-espacio.png`), salen ~22 acciones del mismo peso mezclando operaciones del workspace, creación de otras entidades, acciones masivas y navegación; a 80×24 se cortan las últimas sin indicador de que la lista sigue abajo.
- Cuando se selecciona `infra-prod` (en `vps-1`, caído), el hueco de `enter` en la barra inferior queda vacío en lugar de ofrecer `r volver a consultar` (que sí existe en `espacio`), mientras que `c` abre igualmente el modal de cuentas de un servidor inaccesible y ofrece `enter usar`.

**Teclas para verlo:**
- `j space` a `120 30` y `80 24`.
- `j j j j j j` (ver la barra inferior) y luego `c`.

**Qué se propone:**
- Cuando el filtro de `espacio` esté vacío, mostrar una columna tenue de categoría a la izquierda (`workspace`, `crear`, `todos`, `ir a`) y un indicador cuando haya más filas debajo.
- En un workspace cuyo servidor no responde, poner `r reintentar` en el lugar primario de la barra inferior y avisar/bloquear `c` hasta que el servidor responda.

---

## Lo que se perdió

1. **Categorías a la izquierda y pista del comando en la paleta (`espacio`)** *(de Modelo C)*: hace escaneable un menú de 20+ acciones al abrirlo por primera vez y enseña de paso los comandos reales del CLI sin ocupar espacio en la pantalla principal.
2. **Selectores multi-opción para `labels` e `identidades` en el formulario de proyecto** *(de Modelos A/B/C)*: en `elegido`, `label` es texto libre único e `identidad` es un selector simple, aunque yoby admite varias labels y varias identidades por proyecto (como el propio `facturas` de la muestra). Mostrar las existentes para marcar con espacio evita errores de escritura y duplicados.
3. **La tecla `Tab` integrada en el conmutador superior y la rama visible en el encabezado del workspace** *(de Modelos A y C)*: lo primero evita quedarse perdido en 80×24; lo segundo distingue de un vistazo varios workspaces del mismo proyecto (`develop` frente a `fix-iva`) sin bajar a `repositorios`.

## Veredicto

**Requiere cambios antes.** La estructura de dos modalidades y la identidad visual son las correctas, pero conviene corregir los dos hallazgos altos (`enter` en `/` y en pestañas de ficha, y las inconsistencias/recortes de la barra inferior en `administrar` y a 80×24) y definir el límite de pestañas para lo que viene antes de pasarlo a una propuesta de OpenSpec.
