# ADR-0042: Ícono de cada workspace

- **Estado:** Aceptado
- **Fecha:** 2026-12-25

## Contexto

El [ADR-0037](./0037-labels-e-icono-de-los-proyectos.md) le da el ícono al proyecto, y sus workspaces lo heredan. El [ADR-0041](./0041-ir-a-la-ventana-y-su-icono.md) pone «su ícono» en la ventana de cada workspace, que hasta ahora es el de su proyecto. Así, dos workspaces del mismo proyecto (por ejemplo, uno en el portátil y otro en un servidor) tienen la misma imagen en la barra del escritorio, y para encontrar la ventana hay que leer su título. El ícono existe para reconocerla al instante. Hay que decidir de quién es el ícono de la ventana, cómo se guarda y qué valor tiene sin declararlo.

## Opciones Consideradas

1. **Marcar el ícono del proyecto** con un marco, una bolita o un rombo de color por workspace. No cambia el catálogo / se comparó con los íconos reales a 24, 32 y 48 px: la marca ocupa poca superficie, y dos colores parecidos se confunden.
2. **Un ícono propio por workspace**, `estilo:semilla` como el del proyecto, y por defecto **el estilo del proyecto con el nombre del workspace como semilla**. Cada ventana tiene otra semilla, y en la práctica otra imagen, de la misma familia que las de su proyecto / el ícono del proyecto ya no está en la ventana.
3. **Igual que la 2, con un valor por defecto fijo** (por ejemplo `shapes:<workspace>`). No depende del proyecto / pierde el parecido con su proyecto, que el usuario quiere conservar.

## Decisión

Elegimos la **opción 2**.

- **`icon`** en `workspaces/<id>.toml` es opcional y tiene la forma y las reglas del ícono de un proyecto (ADR-0037). El ícono de un workspace es solo suyo: lo usan su ventana y el manager.
- **Sin declararlo**, el ícono es el estilo del ícono del proyecto con el identificador del workspace como semilla. Es un valor calculado, no escrito: sigue al proyecto si este cambia de estilo, y los workspaces anteriores lo toman sin cambiar su archivo. Un workspace que se llama como su proyecto tiene el mismo ícono que él si el proyecto usa su nombre como semilla.
- **No se escribe el valor por defecto.** Cuando yoby escribe el ícono (al crear o editar) y coincide con él, el archivo no declara `icon`, para que siga al proyecto. Al leer, uno declarado se acepta aunque coincida, y ya no sigue al proyecto.
- **La semilla no tiene largo máximo**, ni en el proyecto ni en el workspace: va en kebab-case, como un identificador, y DiceBear acepta cualquier largo. Así la semilla por defecto es siempre el nombre, sin casos especiales. Esto quita el límite de 64 caracteres que la spec del catálogo le ponía a la semilla del proyecto; ningún catálogo válido deja de serlo.
- **La familia sale siempre del proyecto.** Si más adelante un proyecto puede tener una imagen propia en vez de un ícono de DiceBear, igual declarará un estilo de DiceBear, que es el que heredan sus workspaces. yoby no inventa una familia de reserva.
- **El ícono del proyecto se queda** para mostrarlo junto al proyecto: en el manager, y en la ventana de nadie.
- **El color de un workspace** sale de su ícono, con la regla del ADR-0037.
- **El SVG de la ventana cambia de ruta cuando cambia el ícono.** Va en `$XDG_DATA_HOME/yoby/icons/dev.yoby.ws-<ws>/<hash>.svg`, con un nombre que sale de su contenido, y al dejarlo yoby vacía esa carpeta y quita el `dev.yoby.ws-<ws>.svg` suelto de antes. Un escritorio que guarda la imagen según su ruta (la barra de DMS lo hace) no muestra un ícono nuevo escrito en el mismo archivo, ni al volver a abrir la ventana; con otra ruta, la `.desktop` reescrita lo lleva a leerla.
- **La versión de formato no cambia.** Un yoby anterior rechaza el workspace que declare `icon`, como con cada campo nuevo.

Esto reemplaza la parte del ADR-0037 que hace heredar el ícono a los workspaces y, del ADR-0041, la ruta del SVG de la ventana; lo demás de los dos sigue vigente. En el ADR-0041, «su ícono» pasa a ser el del workspace.

## Consecuencias

- **Positivas:** cada ventana tiene su propia semilla, así que en la práctica se distingue en la barra sin leer su título, y se parece a las de su proyecto. DiceBear no garantiza que dos semillas den imágenes distintas. Ningún archivo del catálogo cambia por esto, ni los workspaces que ya existen.
- **Negativas / Trade-offs:** cambiar el estilo del proyecto cambia el ícono de cada workspace que no declara uno, y con él su ventana. Un workspace con ícono declarado no se entera de que su proyecto cambió de estilo.
