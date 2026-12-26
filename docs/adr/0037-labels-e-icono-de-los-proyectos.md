# ADR-0037: Labels e ícono de los proyectos

- **Estado:** Reemplazado en parte por [ADR-0042](./0042-icono-de-cada-workspace.md)
- **Fecha:** 2026-12-23

## Contexto

El manager de la TUI ([exploración](../exploraciones/tui/README.md)) agrupa los workspaces por cliente y muestra un ícono por proyecto. El usuario trabaja para varios clientes y comparte pantalla con ellos, así que filtrar por uno no puede dejar a la vista el nombre de otro. El [ADR-0007](./0007-formato-del-catalogo.md) reserva la identidad visual para `project.toml`, sin definirla. Hay que decidir dónde viven las labels, cómo se guarda el ícono y de dónde sale el color.

## Opciones Consideradas

**Labels**

1. **En cada workspace** — Máxima libertad / hay que ponerlas en cada uno, y el que se olvida queda sin cliente.
2. **Derivarlas del perfil de identidad** — Nada que declarar / un perfil puede servir a varios clientes, y agrupar no tiene por qué cambiar con qué llaves se trabaja.
3. **En el proyecto, heredadas por sus workspaces** — Se declaran una vez / un workspace no puede apartarse de su proyecto.

**Ícono**

1. **Un archivo de imagen en el catálogo** — Cualquier imagen / binarios en git, tamaños y licencias a cargo del usuario.
2. **Un emoji o un glifo** — Trivial / depende de la fuente y se ve distinto en cada terminal.
3. **Estilo y semilla de [DiceBear](https://www.dicebear.com/)** — Una línea de texto que da siempre la misma imagen, sin red, con una librería oficial en Go / la imagen depende de la versión de la librería.

## Decisión

Elegimos la **opción 3** en las dos.

- **`labels`** es una lista de nombres en kebab-case en `project.toml`. Un workspace no las declara: tiene las de su proyecto. Todo filtro es "al menos una de estas", y lo que queda fuera no se nombra: ni sus proyectos, ni sus targets, ni las otras labels de lo que sí se muestra.
- **`icon`** es `"<estilo>:<semilla>"`, la misma forma en el archivo y en el CLI. Sin declararlo es `shapes:<id>`, que no se escribe: los proyectos anteriores tienen ícono sin cambiar su archivo.
- **Estilos admitidos:** todos los que trae el módulo oficial de estilos de DiceBear, sin distinguir su licencia, en una lista propia de yoby. La mayoría es CC0 1.0; los CC BY 4.0 piden atribución, que irá en los créditos de yoby cuando incluya la librería. Agregar uno es agregarlo a la lista; quitar uno invalidaría catálogos, así que no se quita.
- **El color no se guarda:** sale del ícono, para que siempre combinen y haya una sola cosa que elegir. Quien lo dibuje define cómo.
- **La librería entra con lo primero que dibuje el ícono.** Hasta entonces el catálogo solo valida la elección.
- **La versión de formato no cambia.** Como con cada campo nuevo, un yoby anterior rechaza el catálogo que lo use.

## Consecuencias

- **Positivas:** Un proyecto se marca una vez y todos sus workspaces, también los futuros, quedan en su cliente. El catálogo sigue siendo texto que se revisa como diff. El manager y otras vistas comparten la misma fuente.
- **Negativas / Trade-offs:** Un workspace no puede tener su propia label ni ícono hasta que haga falta. Actualizar DiceBear puede cambiar cómo se ve un ícono ya elegido. Elegir uno desde el CLI es a ciegas, hasta que el manager lo muestre.
