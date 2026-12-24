---
name: subagente-externo
description: Delega una tarea en un agente externo por su CLI, como un subagente, con el cliente, el modelo y el esfuerzo que elige el usuario. Los clientes son Codex, OpenCode, Pi, Claude y Agy. La tarea puede ser una revisión independiente (de una propuesta, código, un diff o un documento), una investigación, un spike o una segunda opinión. Corre en una sesión nueva, trae la respuesta y resume los tokens usados. Úsalo siempre que el usuario pida revisar, consultar o delegar algo con otro agente o modelo («con Codex», «con OpenCode», «con Pi», «con Agy», «con otro Claude», con GPT, Gemini o Claude), o pida varios revisores o subagentes, aunque no nombre este skill.
---

# subagente-externo

Un subagente externo es otro agente, lanzado por su CLI: recibe un prompt, trabaja en el repo en una sesión nueva y responde. Empieza sin contexto, así que todo lo que necesita va en el prompt. Este skill le hace elegir al usuario el cliente, el modelo y el esfuerzo, lo lanza y trae la respuesta con sus tokens. Qué hacer con la respuesta lo decide quien lo lanzó.

El script `scripts/subagente.py` hace las partes mecánicas. Córrelo con `python3` desde la raíz del repo. Los clientes usan la sesión del usuario y escriben en sus carpetas del home: si tu entorno tiene un sandbox, el script corre fuera de él, y se lo dices al usuario.

## 1. Cliente, modelo y esfuerzo

1. `python3 .agents/skills/subagente-externo/scripts/subagente.py clientes` da los cinco clientes, si están instalados (`instalado`) y cuál fue el último elegido (`ultimo`). Pregúntale al usuario cuál usar, entre los instalados, con el último primero.
2. `… subagente.py modelos --cliente <cliente>` comprueba la sesión y da los modelos con sus esfuerzos. Pregúntale el **modelo**, con el último de ese cliente primero y marcado, y después el **esfuerzo**, entre los que tiene ese modelo, con el último primero. Un modelo sin esfuerzos no lleva esa pregunta ni `--esfuerzo`. En Claude, la lista son los alias de cada familia; también acepta el nombre completo de un modelo. En Pi y en Claude, la lista de esfuerzos es la general: si el modelo no admite el elegido, el cliente usa otro cercano sin avisar.
3. Si el pedido ya nombra el cliente, el modelo o el esfuerzo (por ejemplo, «con OpenCode, Astra 6.3 alto»), úsalos sin volver a preguntar, siempre que estén en la lista.

Si `modelos` responde `login_requerido`, **detente**. No inicies sesión ni lo intentes de otra forma: la sesión es del usuario. Dile que corra el `comando` que devuelve, en una terminal (en Claude Code, con `!` delante), y que vuelva a pedirlo. En Pi, `proveedores_sin_sesion` lista los proveedores sin sesión, cuyos modelos no aparecen: menciónaselo si el que busca no está. Si responde `error`, muéstraselo: no es un problema de sesión.

El script recuerda lo elegido fuera del repo, en `~/.local/state/subagente-externo/`.

## 2. El prompt

Escríbelo en un archivo temporal, fuera del repo, con lo que el subagente necesita: qué hacer, qué leer (con rutas), qué verificar o responder, y en qué forma. Referencia los archivos por su ruta en vez de pegarlos: el subagente los lee.

**Si es una revisión**, agrega los criterios que acotan la severidad (por ejemplo, que solo bloquean los hallazgos altos y medios) y pide un veredicto y una tabla de hallazgos con severidad, dónde está cada uno, la evidencia y una propuesta. En una segunda ronda, pide que diga si cada hallazgo anterior quedó resuelto y que no reabra lo decidido.

El script copia el prompt a un archivo de la tarea y al cliente le pasa una sola línea, que le pide leerlo y seguirlo: así el tamaño del prompt no importa. Al final del archivo agrega la ruta de una carpeta temporal propia del subagente, que también es su `TMPDIR`, para archivos de trabajo, spikes y pruebas. Con `--solo-lectura` agrega además la regla: no escribe nada fuera de esa carpeta, y su resultado va en la respuesta final. Es una regla para el agente, no un bloqueo del cliente.

## 3. Lanzar

```bash
python3 .agents/skills/subagente-externo/scripts/subagente.py lanzar --cliente <cliente> \
  --modelo <modelo> --esfuerzo <esfuerzo> --titulo "<tarea corta>" --prompt-file <prompt> [--solo-lectura]
```

- **Una revisión va siempre con `--solo-lectura`**: el subagente puede leer, probar y hacer spikes en su carpeta temporal, pero no toca el repo.
- Sin `--solo-lectura`, el subagente puede editar el repo: úsalo solo si el usuario pidió que el subagente haga cambios.
- Córrelo en segundo plano y avísale al usuario qué lanzaste, con qué cliente, modelo y esfuerzo. Siempre es una sesión nueva. No consultes el avance: el aviso de que terminó llega solo. El plazo por defecto es de una hora (`--plazo`, en segundos); al vencer, el script le pide al cliente que termine y, si no lo hace, lo corta con todos sus procesos.
- **Varios a la vez:** lánzalos en el mismo turno. Cada tarea tiene su carpeta y su sesión. Sobre un mismo repo, las de solo lectura corren juntas; una que puede escribir necesita el repo para ella sola. Si no puede tenerlo, el script falla en el acto con `repo_ocupado`: díselo al usuario y no la relances hasta que termine la otra.

## 4. Al terminar

El script imprime un JSON (también en `resumen.json`, en su carpeta) con `completa`, `respuesta`, `parcial`, `tokens`, `costo`, `costo_nota`, `errores`, `login_requerido`, `sesion`, `segundos` y `carpeta`. Si falló antes de lanzar, en cambio, imprime solo `error` (o `repo_ocupado`, o `login_requerido`): muéstraselo al usuario.

1. Si `login_requerido` es verdadero, detente como en el paso 1.
2. Si `completa` es falso, la tarea no terminó: muestra los `errores` y, si hay, el texto `parcial` que alcanzó a escribir, y no presentes nada como resultado.
3. Si es completa, la respuesta está en `respuesta` (y en `respuesta.md`). Cuéntale al usuario lo que importa (en una revisión, el veredicto y los hallazgos por severidad, con tu lectura) y, si hay una bitácora del trabajo en curso, anota ahí lo que corresponda.
4. Siempre, el **resumen de tokens**, con los campos que el cliente informó:

```text
<Cliente> · <modelo> (<esfuerzo>) · <segundos> s · sesión <sesion>
Tokens: entrada <n>, salida <n>, razonamiento <n>, caché leída <n>, caché escrita <n>; total <n>
Costo: US$ <costo> (<costo_nota>) | no lo informa el cliente
```

No estimes el costo: muestra el que dio el cliente, con su nota (algunos lo estiman con sus precios), o di que no lo informa.

## Lo que este skill no hace

- No inicia sesión en ningún cliente ni toca su configuración.
- No reutiliza sesiones.
- No commitea ni aplica lo que responde el subagente por su cuenta.
