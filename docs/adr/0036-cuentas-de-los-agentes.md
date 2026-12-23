# ADR-0036: Cuentas de los agentes

- **Estado:** Aceptado
- **Fecha:** 2026-12-22

## Contexto

Cada agente guarda su sesión en `user/identities/<perfil>/<agente>/`, junto a sus conversaciones y su configuración ([ADR-0015](./0015-agentes-de-codigo-en-el-target.md)). El usuario tiene más de una cuenta por agente y quiere pasar de una a otra, sobre todo cuando se acaba la cuota, **sin perder la conversación** ni volver a iniciar sesión. Otro perfil de identidad no sirve: separa también las conversaciones, las llaves SSH y git.

Pruebas del 2026-12-22, con dos cuentas reales de cada agente dentro de un workspace:

- Claude (2.1.353) y Codex (0.179.0) retoman una conversación empezada con la otra cuenta. En Codex hay que hacerlo por ID (`codex resume <ID>`, que muestra al salir) o por el nombre que se le puso con `/rename`: la lista de `codex resume`, también con `--all`, y `--last` solo traen las creadas con la cuenta en uso.
- Claude abierto toma la credencial nueva en el mensaje siguiente. La primera vez en cada sentido pide confirmar que la conversación pasa a otra organización.
- Codex, según su código, no adopta otra cuenta con el proceso abierto. Si le toca renovar, da error y no pisa el archivo.

## Opciones Consideradas

1. **Una carpeta por cuenta, con enlaces a lo compartido** — Cada proceso queda atado a su cuenta, y se podrían usar dos a la vez / hay que mantener la lista de lo que se comparte de cada agente, y siempre hay que reiniciarlo.
2. **Cambiar solo la credencial en la carpeta de siempre** — Nada que compartir ni enlazar, y Claude cambia en caliente / una sola cuenta activa por perfil, y yoby tiene que conocer el archivo de credenciales de cada agente.
3. **Cerrar e iniciar sesión con el propio agente** — Nada que mantener / un login en cada cambio, y cerrar la sesión puede revocarla en el proveedor.

## Decisión

Elegimos la **opción 2**, para `claude` y `codex`.

- **Dónde se guardan:** `<raíz>/user/agent-accounts/<perfil>/<agente>/<cuenta>.json`, con carpetas `0700` y archivos `0600`. `user/agent-accounts/` no se monta en ningún contenedor. El nombre de la cuenta sigue las reglas de los identificadores del catálogo.
- **Qué se cambia:** solo las claves de la cuenta; una que la cuenta nueva no tiene se quita, para no mezclar las dos. En Claude, el resto del archivo se conserva tal cual, también lo que yoby no conoce. El `auth.json` de Codex es entero de la cuenta: sus claves desconocidas viajan con ella.

| | `claude` | `codex` |
| :--- | :--- | :--- |
| Archivo | `.credentials.json` | `auth.json` |
| Claves de la cuenta | `claudeAiOauth`, `trustedDeviceToken` | todo el archivo |
| Identidad | `accountUuid` y `organizationUuid` de `claudeAiOauth` | `tokens.account_id` y `chatgpt_user_id` (o `user_id`) del bloque `https://api.openai.com/auth` de `tokens.id_token` |
| Sesión completa | además, `accessToken` y `refreshToken` | además, `tokens.access_token` y `tokens.refresh_token` |
| Sin sesión | falta el archivo o `claudeAiOauth` | falta el archivo, o no tiene ninguna credencial |
| No admitida | — | cualquier otra credencial (clave de API, token personal, nube) sin `tokens` |

Los campos de la tabla son textos no vacíos. Una sesión que no encaja en ninguna fila es inválida: yoby no la copia ni la reemplaza.

- **Cuál está activa** no se guarda: se deduce comparando la identidad de la credencial en uso con la de cada cuenta guardada. Así, un inicio de sesión a mano dentro del agente no confunde a yoby, y no hay estados intermedios que recuperar: para agregar una cuenta, el comando deja al agente sin sesión, espera la que inicia el usuario y la guarda, sin anotar nada mientras tanto. El correo no sirve de identidad, porque una persona puede tener el mismo en dos organizaciones.
- **Orden de un cambio:** se comprueba que la cuenta pedida y la credencial en uso, si la hay, están completas, se actualiza lo guardado de la cuenta en uso y recién entonces se reemplaza la credencial. Cada archivo se escribe completo en un temporal dentro de `user/agent-accounts/` y se renombra a su destino, así que un corte no deja una cuenta inactiva a la vista del contenedor. Un corte de `save` o `use` se recupera repitiendo el comando; uno de `use --new`, según lo que muestre `list`. Una cuenta guardada que yoby no puede leer nunca se reemplaza: puede ser la única copia. Una sesión que no corresponde a ninguna cuenta guardada detiene el cambio.
- **yoby no inicia, renueva ni cierra sesiones.** Eso lo sigue haciendo el agente ([ADR-0001](./0001-proposito-y-alcance.md)).
- **Etiqueta de Claude:** `oauthAccount`, en `.claude.json`, es lo que Claude muestra como cuenta. Se guarda con la cuenta solo si su cuenta y su organización son las de la credencial; si no, se conserva la que ya estaba guardada. Se repone después de activar. Un Claude abierto la vuelve a pisar con la anterior; repetir `use` con Claude cerrado la corrige. Fallar al reponerla es un aviso, no un error.
- **Las credenciales no salen del target.** El target convierte la identidad en una huella (SHA-256), y el host decide solo con huellas, estados y nombres de cuenta. Ningún otro dato del archivo viaja, tampoco el nombre de la organización: lo puede escribir el contenedor. El plan lleva rutas y huellas esperadas; la copia de yoby en el target lee, compara y escribe ([ADR-0023](./0023-yoby-en-el-target-remoto.md)), y sus errores son mensajes fijos, sin la causa original.
- **Carpeta que escribe el contenedor:** la credencial en uso y `.claude.json` se leen y se reemplazan con pasos anclados desde la raíz del target, sin seguir enlaces, y deben ser archivos regulares que se leen con un tope de tamaño; el resultado también lo respeta, o no se publica ([ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)).
- **Exclusión:** un candado por raíz, que espera, cubre desde observar hasta terminar, como el de los agentes instalados. Se suelta mientras se espera un inicio de sesión. No se toma la exclusión del workspace: `--workspace` solo indica el perfil y el target, y las cuentas son compartidas por todos sus workspaces.

## Consecuencias

- **Positivas:**
  - La misma conversación sigue con otra cuenta, sin login y, en Claude, sin reiniciar.
  - Las cuentas inactivas dejan de estar al alcance del contenedor.
  - No cambian los montajes ni la imagen.
- **Negativas / Trade-offs:**
  - Una sola cuenta activa por agente, perfil y target: el cambio alcanza a todas las sesiones abiertas de Claude de ese perfil.
  - yoby depende de archivos que los proveedores no documentan como contrato. Si no reconoce la forma, falla sin tocar nada.
  - Las credenciales inactivas quedan en texto plano en el disco del target, como las activas, y por ahora se borran a mano.
  - Al seguir una conversación, su contenido pasa a la otra cuenta u organización. yoby no apaga la confirmación de Claude; Codex no pregunta.
  - Seguir una conversación con otra cuenta depende de que el proveedor lo permita. Codex ya tiene un bloqueo que también impediría retomarla por ID (`cli_resume_account_check`), en desarrollo y apagado por defecto en la 0.179.0. Si lo enciende, el cambio de cuenta sigue sirviendo, pero solo para conversaciones propias de cada cuenta. yoby no modifica las conversaciones para evitarlo.
  - Después de cambiar, algún servidor MCP puede pedir que se lo reconecte.
  - `/status` de un Claude abierto puede mostrar la organización anterior; `/usage` muestra la real.
  - Si el agente escribe su credencial o `.claude.json` mientras corre el comando, una de las dos escrituras se pierde; si era una renovación, esa cuenta puede pedir un login. Queda fuera del alcance ([ADR-0024](./0024-modelo-de-uso-y-concurrencia.md)).
