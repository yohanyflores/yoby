# Design

## Context

La decisión, sus alternativas, la forma de los datos y las reglas que siguen vigentes están en el [ADR-0036](../../../../docs/adr/0036-cuentas-de-los-agentes.md). Aquí va solo lo que importa para construirlo.

## Goals / Non-Goals

**Goals:**
- Que decidir qué hacer sea puro y se pruebe con una tabla, sin archivos ni Docker.
- Reusar los pasos anclados, el puerto del target y los candados que ya existen.

**Non-Goals:**
- Una abstracción de cuentas para cualquier agente. Son dos casos conocidos.

## Decisions

**1. Reparto**, según los límites de `internal/archtest`:
- `internal/sys/local`: todo lo que ve una credencial. Leer, reconocer la sesión, calcular su huella, extraer y combinar claves, y los pasos.
- `internal/agent`: el núcleo. De lo observado y el pedido, el plan o el error. Nunca recibe contenido.
- `internal/commands`: puerto, candado, resultado y avisos. `internal/cli`: el grupo `agent account`.

**2. Observación.** Una operación nueva del puerto devuelve, por agente, la sesión en uso (ninguna, completa con su huella, no admitida o inválida) y, por cuenta, su nombre y si está completa, con su huella, o dañada.

**3. Pasos nuevos**, con la raíz del target, el perfil, el agente, la cuenta y las huellas esperadas:
- *guardar*: de la credencial en uso a la cuenta, con su etiqueta;
- *renombrar* una cuenta guardada, sin reemplazar nada (`RENAME_NOREPLACE`);
- *activar*: de la cuenta a la credencial en uso;
- *quitar la sesión*: borra las claves de la cuenta de la credencial en uso;
- *etiqueta*: repone `oauthAccount` en `.claude.json`.

Cada paso vuelve a leer y a comprobar la huella antes de escribir. Alternativa descartada: pasos genéricos de escritura con los bytes, porque llevarían los tokens al host.

**4. Casos.** A y B son cuentas guardadas distintas. Con una sesión en uso inválida o no admitida, `save` y `use` fallan con `_invalid` o `_unsupported`.

| Sesión en uso | `use B` | `use N --new` | `save N` |
| :--- | :--- | :--- | :--- |
| guardada como A | guardar A, activar B, etiqueta de B | guardar A, quitar la sesión, esperar | N es A: guardar. N libre: renombrar A a N y guardar. N es otra: `_exists` |
| guardada como B | guardar B, etiqueta de B (`unchanged`) | guardar B, quitar la sesión, esperar | igual que la fila anterior |
| no guardada | `_unsaved` | `_unsaved` | N libre: guardar. N es otra: `_exists` |
| ninguna | activar B, etiqueta de B | esperar | `_no_session` |

Antes de mirar la sesión: B no existe, `_not_found`; B o N está dañada, `_invalid`, con la ruta del archivo; N ya existe con `--new`, `_exists`. «Esperar» es solo con terminal y sin `--json`; si no, termina con `signed_out` e indica `save N`. Un corte entre dos pasos deja siempre una fila de esta tabla: repetir `save` o `use B` termina el trabajo, y `use --new` se recupera como dice la decisión 5.

**5. La espera de `--new`.** Después de quitar la sesión, el comando suelta el candado y observa cada pocos segundos, sin plazo. Cuando aparece una sesión completa, toma el candado, vuelve a observar y decide como `save N`, salvo que esa cuenta ya esté guardada: ahí falla con `_exists`, sin renombrarla. Una sesión inválida cuenta como un inicio a medias y se sigue esperando; una no admitida termina con `_unsupported`. No se anota nada, así que después de una interrupción o un corte de SSH (`target.ssh_failed`) manda lo que haya en el target:

| Estado | Cómo sigue |
| :--- | :--- |
| Sin sesión | repetir `use N --new`, o volver con `use A` |
| Inicio a medias | terminar el login; hasta entonces, `save` y `use` dan `_invalid` y no escriben |
| Sesión completa sin guardar | `save N`; `use N --new` da `_unsaved` y lo sugiere |
| N ya guardada (se perdió la respuesta) | nada: `list` la muestra activa; `use N --new` da `_exists` |

Dos esperas a la vez para el mismo agente y perfil ven el mismo login: la primera que toma el candado pone el nombre, y la otra termina con `_exists` y ese nombre.

Alternativa descartada en la ronda 1: anotar una cuenta sin sesión, que podía quedarse con la cuenta equivocada.

**6. La etiqueta va en un segundo plan.** Se aplica después de activar; si falla, el comando termina bien con un aviso. Así no hace falta que `Apply` devuelva avisos. Un corte de SSH ahí da `target.ssh_failed`, como en el resto del puerto, y repetir `use` la repone.

**7. `--workspace` obligatorio.** Da el perfil y el target sin otra forma de nombrarlos. No hace falta que el workspace esté en marcha.

**8. Códigos.** `agent.account_no_session`, `_exists`, `_not_found`, `_unsaved`, `_invalid`, `_unsupported` y `_failed` (un paso que no se pudo aplicar). Estados: `saved`, `updated`, `renamed`, `activated`, `unchanged`, `signed_out`.

## Risks / Trade-offs

- [El proveedor cambia la forma del archivo] → la sesión pasa a ser inválida: `agent.account_invalid`, y nada cambia.
- [Se filtra un token] → tests que siembran tokens reconocibles en cada campo, también en los de identidad, y los buscan en la salida, en `--json`, en los errores y en los mensajes del protocolo en los dos sentidos.
- [`user/agent-accounts/` y el perfil en sistemas de archivos distintos] → el renombrado falla con `_failed` y la sesión no cambia.
- [Codex cierra una cuenta al iniciar otra] → `--new` quita la sesión antes del login, así que Codex no la ve. Se comprueba en vivo.
- [Codex termina su propio cambio de cuentas, hoy apagado] → la parte de Codex se puede retirar sin tocar Claude.
- [Conflictos con `agente-ssh-en-el-workspace`] → se empieza después de integrarlo.
