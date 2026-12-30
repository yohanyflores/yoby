# Handoff: servicios-y-tuneles

## Estado
- **Tarea:** planificación terminada, con dos rondas de revisión aplicadas; ninguna tarea empezada
- **Agente y fecha:** Claude Code/claude-opus-5-6:planificador, 2026-12-30

## Roles
- **Planificador:** Claude Code/claude-opus-5-6
- **Implementador:** pendiente de asignar
- **Revisor de la propuesta:** OpenCode/gpt-6.3-astra (high) y Agy/gemini-4-neon (high), elegidos por el usuario
- **Revisor de la implementación:** pendiente de asignar

## Próximo paso
Con el pedido explícito del usuario, y en una sesión nueva, el implementador empieza por la tarea 1.1. En `main` nada se commitea sin que el usuario lo pida.

## Hallazgos
- Lo observado en las pruebas está en `docs/exploraciones/servicios-y-tuneles/README.md` → promovido a: ADR-0049 y ADR-0050
- `docker compose stop` no detiene los servicios con `profiles`: detener por contenedor → ADR-0049
- mise evalúa las plantillas de la capa del proyecto antes que `config.local.toml`: la contraseña va en `conf.d/00-yoby.toml` → ADR-0049
- Recrear solo `compose.json` con servicios en marcha escribe un aviso de contenedores huérfanos: no es un error, y nunca usar `--remove-orphans` → pendiente (test de los argumentos)
- `compose config` resuelve `include` y `extends` y los quita del resultado, y deja un `name` fijo en los volúmenes: comprobar las claves antes y armar los volúmenes desde cero → ADR-0049

## Revisión de la propuesta (dos rondas, 2026-12-29 y 30)
OpenCode/gpt-6.3-astra y Agy/gemini-4-neon, los dos en `high`. Las dos rondas pidieron cambios, y todo lo alto y lo medio se corrigió en los artefactos.
- **Primera:** 5 altos y 11 medios (OpenCode), 5 altos y 10 medios (Agy), con seis en común.
- **Segunda:** 1 alto y 8 medios nuevos (OpenCode), 4 medios nuevos (Agy), uno en común. Las correcciones de esta ronda no las revisó nadie más.
- **Matiz:** la contraseña en la descripción de una tarea o en `service logs` no se oculta — la escribe el usuario o su programa, y quien la ve ya está en el workspace. yoby la oculta en sus propios errores y avisos.
- **Sin delta de `interaccion`:** `forward --list` y la pestaña `red` no cambian.

Informes: `/var/tmp/subagente-externo/*-servicios-y-tuneles/respuesta.md`.

## Decisiones menores
- Decididas por el usuario en menús, el 2026-12-29: fragmento de compose; contraseña de yoby; cada servicio dice si arranca solo; datos propios de cada workspace; llegar a un servicio desde el host, reenviándolo; túneles en una pestaña de zellij, con el agente del perfil; producción con confirmación y en rojo; y todo en **un solo cambio**: no proponer partirlo.
- La carpeta `services/` del workspace se conserva vacía y se sigue revisando al borrar — quitarla cambiaría la estructura sin ganar nada.
- Sin formato nuevo de la raíz — un yoby viejo deja volúmenes sueltos al borrar; el nuevo los detecta y avisa.
- Una llamada de `forward` lleva un solo servicio — así el transporte sigue con una sola IP.
- Una sección por tema en el control, y nada nuevo en la ficha — la ficha ya tiene el tope de seis pestañas.

## Descartado
- Datos en carpetas del workspace — las imágenes las dejan a nombre de otro usuario, y las que no arrancan como root no pueden escribir.
- Todos los servicios en `compose.json` — un servicio roto haría fallar la apertura.

## Preguntas para el usuario
- Ninguna.
