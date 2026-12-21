# ADR-0029: Contenido repetido y limpieza de inbox

- **Estado:** Propuesto
- **Fecha:** 2026-12-20

## Contexto

El [ADR-0028](./0028-envio-y-recepcion-de-archivos.md) escribe cada envío en `inbox/` como un archivo nuevo, anclado, sin reemplazar ni seguir enlaces. En la validación aparecieron tres faltas: pegar la misma captura dos veces deja dos copias, `inbox/` crece sin límite, y lo que trae `receive` no queda listo para pegar en otra aplicación. `inbox/` sigue siendo una carpeta que el contenedor escribe ([ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)): sus nombres y su contenido pueden venir del contenedor, y leerla, compararla y borrar en ella tiene las mismas reglas que escribirla.

## Opciones Consideradas

Contenido repetido:

1. **Comparar en el target después de recibir** — Compara lo que de verdad llegó y no cambia el enmarcado ni el flujo de bytes de `__target-send` / Los bytes de un repetido viajan igual.
2. **El host manda el hash antes que los bytes** — Un repetido no viaja / Cambia el protocolo, y un archivo que cambia entre el hash y el envío deja en `inbox/` algo distinto de lo enviado.
3. **Comparar solo con lo reciente, o con el mismo nombre** — Más barato / Se le escapa la captura de ayer, o la que se envió con otro nombre.

Limpieza:

1. **Borrar por antigüedad, con un plazo por defecto** — Un comando corto para el uso habitual, y `--all` para vaciar.
2. **Exigir siempre un criterio** — Nada se borra por omisión / Más largo para el caso de siempre.

## Decisión

### Contenido repetido

Se compara en el target después de recibir (opción 1).

- **Candidatos:** solo archivos regulares de primer nivel de `inbox/` cuyo nombre es uno que yoby podría crear (letras, dígitos, `.`, `_` y `-`, sin `.` inicial). Un nombre con espacios, controles o saltos de línea nunca se reusa: la ruta que se pega es siempre una sola palabra, sin controles.
- **Comparación:** primero por tamaño, y solo entre los del mismo tamaño, por SHA-256 del contenido. Cada candidato se abre por el descriptor de `inbox/`, sin seguir enlaces, y debe ser regular en ese descriptor.
  - Un candidato que no se puede abrir o leer no cuenta como igual: no hace fallar el envío.
- **Elección por contenido para todo el envío:** la primera vez que aparece un contenido, se elige un existente igual. Se prefiere el que tiene el nombre propuesto; si no, el primero por nombre. Las entradas siguientes del mismo envío con ese contenido usan el mismo nombre, también si el primero se creó en ese envío.
- **La copia nueva:** se crea como siempre. La búsqueda de un igual excluye su propio `dev:ino`, así que un primer envío nunca se reusa a sí mismo. Si resulta repetida, se borra solo si en su nombre sigue el mismo `dev:ino`. Un error al observar esa identidad, o al borrar, hace fallar el envío con `send.failed`, como cualquier otro fallo, y la copia sigue contando como creada por el envío. Nunca se anuncia un reuso dejando otra copia.
- **Un envío cuya escritura falla** borra solo lo que ese envío creó, incluido lo que otras entradas del mismo envío reusaron. Un archivo que ya estaba antes del envío nunca se modifica ni se borra. Un corte al pegar las rutas, con la escritura terminada, no borra nada.
- **Respuesta de `__target-send`:** el enmarcado y el flujo de bytes no cambian. El resultado trae, por entrada y en el orden del pedido, el nombre final y si se reusó. El host deja una sola ruta por contenido en la salida y en lo que pega.

### Listado y limpieza

- **Qué cuenta:** solo los archivos regulares de primer nivel de `inbox/`; las carpetas y los enlaces se omiten. La antigüedad se mide por la fecha de modificación.
- **Plazos:** por defecto se borra lo de más de 7 días; `--older-than` cambia el plazo y `--all` borra todo.
- **Reparto entre host y target:**
  - el target lista cada archivo con su nombre, tamaño, fecha y `dev:ino`;
  - el host elige por antigüedad y confirma;
  - el target borra solo las entradas que el host le pasa: valida cada nombre como un único componente, comprueba que en ese nombre sigue el mismo `dev:ino` y borra con `unlinkat` por el descriptor de `inbox/`.
- **Resultado del borrado:** el target devuelve, por entrada, borrado, omitido (ya no es el elegido o ya no está) o fallido con su motivo. Un fallo al observar una entrada cuenta como fallido, no como omitido. La operación entera solo falla, sin resultados por entrada, si no se puede abrir `inbox/` o se corta el transporte.
  - El comando borra lo que puede y, si hubo fallidos, falla con `inbox.clean_failed`, con los tres grupos en `error.details`.
  - Un corte de la conexión es `target.ssh_failed`, como en el resto del puerto.
- **Alcance de la comprobación de `dev:ino`:** detecta un reemplazo por otro archivo visible al comprobar. No cubre el reciclado de un inodo ni un cambio entre la comprobación y el `unlinkat`. Esas carreras quedan fuera del alcance del [ADR-0024](./0024-modelo-de-uso-y-concurrencia.md), y aun así nada sale de `inbox/`.
- **Exclusión y contenedor:** `clean` toma la exclusión del workspace; `list` no. Ninguno necesita el contenedor.
- **Remoto:** las dos operaciones pasan por la copia de yoby del target ([ADR-0023](./0023-yoby-en-el-target-remoto.md)), como el resto del puerto, porque llevan pocos datos.
- **Confirmación:** sin `--yes`, `clean` pregunta en la terminal y, sin terminal o con `--json`, solo informa qué borraría, como `experience upgrade` sin `--yes`. La TUI decide con su propia confirmación y llama con `--yes`.
- **Cómo se muestran los nombres:** en texto (listado y confirmación), un nombre con caracteres de control se muestra escapado; en `--json`, el nombre real.

### Recibir al portapapeles

El archivo se guarda primero, igual que `receive`, y después se deja en el portapapeles del host.

- Una imagen PNG, JPEG, GIF, WebP o BMP, reconocida por su contenido, va con sus bytes y su tipo.
- Cualquier otro archivo va como una `text/uri-list` con la ruta del archivo guardado, igual que al copiar en un gestor de archivos.
- Si el portapapeles falla, el archivo queda guardado y el error dice dónde.

## Consecuencias

- **Positivas:**
  - Pegar la misma captura no llena `inbox/`, y las rutas pegadas siguen siendo una sola palabra.
  - Limpiar es un comando que la TUI reusa sin lógica propia.
  - Todo sigue las reglas de escritura del ADR-0028: nada sigue enlaces ni toca fuera de `inbox/`.
- **Negativas / Trade-offs:**
  - Un repetido viaja entero antes de descartarse.
  - Un archivo igual con un nombre que yoby no crearía se duplica.
  - El contenedor puede cambiar el archivo reusado después del envío, como puede cambiar cualquier archivo de `inbox/`.
  - Leer los candidatos del mismo tamaño cuesta en una `inbox/` con muchos archivos grandes de igual tamaño.
  - La fecha de modificación la puede cambiar el contenedor: un archivo puede borrarse antes o después de lo esperado, siempre dentro de `inbox/`.
