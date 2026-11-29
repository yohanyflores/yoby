# ADR-0010: Un target es una máquina

- **Estado:** Propuesto
- **Fecha:** 2026-11-29

## Contexto

El [ADR-0001](./0001-proposito-y-alcance.md) habla de registrar targets, "el local y remotos por SSH", y el [ADR-0007](./0007-formato-del-catalogo.md) hace portable el catálogo: viaja por git entre las PCs del usuario, y sus workspaces se pueden abrir desde cualquiera. Las dos ideas chocan si "local" es un target del catálogo. El mismo archivo dice "local" en todas las PCs, pero cada una lo entendería como sí misma. Un workspace creado en la laptop se volvería a crear, vacío, en el desktop, sin aviso, y no habría forma de abrir desde el desktop el workspace que vive en la laptop.

## Opciones Consideradas

1. **Un target `local` implícito, sin archivo** — No hay que configurar nada / no es portable: cada PC lo interpreta como sí misma y los workspaces divergen sin aviso.
2. **Un target con `kind = "local"` en el catálogo** — Explícito / el mismo defecto: el archivo viaja por git y cada PC lo lee como "yo".
3. **Un target es una máquina concreta, y `local.toml` declara cuál es la actual** — Portable, y el mismo workspace se abre en local desde su máquina y por SSH desde las demás / hay que declarar la máquina actual una vez en cada PC.

## Decisión

Elegimos la **opción 3**.

- **Cada target nombra una máquina** (`laptop`, `desktop`, `server`) y tiene su archivo en `targets/`, con un alias de SSH opcional.
- **El catálogo no dice si un target es local.** Lo dice el `local.toml` de cada máquina, que no viaja por git, con `this_target = "<id>"`.
- **En cada comando, yoby resuelve el camino:**
  - Si el target es la máquina actual, opera directamente, sin SSH, aunque el target tenga alias.
  - Si es otra máquina y tiene alias, la trata como remota.
  - Si es otra máquina sin alias, es inalcanzable desde esta PC y yoby falla con un error claro.
- **No se usa el hostname** para detectar la máquina actual: los hostnames cambian y se repiten, y una declaración explícita es predecible.

## Consecuencias

- **Positivas:** El mismo workspace se abre con el mismo comando desde cualquier PC, en local o por SSH según dónde estés (ADR-0001, principio 5). Las referencias a targets se validan igual que las demás, sin casos especiales. Una PC nueva queda lista con `yoby init <url>` y la declaración de su target.
- **Negativas / Trade-offs:** Cada PC tiene que declarar su target una vez. Para abrir desde otra PC un workspace de la laptop, la laptop tiene que ser accesible por SSH. Si dos PCs declaran el mismo `this_target` por error, yoby no puede detectarlo.
