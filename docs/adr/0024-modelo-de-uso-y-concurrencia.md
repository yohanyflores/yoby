# ADR-0024: Modelo de uso y concurrencia

- **Estado:** Aceptado
- **Fecha:** 2026-12-18

## Contexto

yoby es una herramienta personal, no un servicio ([ADR-0001](./0001-proposito-y-alcance.md)). Hasta ahora ningún documento decía quién la usa ni qué comandos pueden correr a la vez. Sin eso, quien planifica o revisa un cambio supone el peor caso, como en un servicio con muchos usuarios. La revisión del target remoto pasó cuatro rondas buscando carreras entre comandos simultáneos, y cada candado nuevo abría casos nuevos. Para la seguridad ya existe un modelo que acota la revisión: el atacante es el contenedor ([ADR-0021](./0021-git-del-workspace-en-un-contenedor-desechable.md), [ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)). Este ADR hace lo mismo para la concurrencia.

## Opciones consideradas

1. **Sin un modelo escrito.** Cada cambio decide. Ventaja: no se fija nada de antemano. Desventaja: las revisiones no terminan, y los planes se llenan de candados para casos que no ocurren.
2. **El modelo de un servicio con muchos usuarios.** Ventaja: cubre cualquier carrera. Desventaja: el costo y la complejidad no guardan proporción con el uso real, y cada mecanismo trae casos propios.
3. **Un modelo personal, con las fuentes de concurrencia enumeradas.** Ventaja: los planes y las revisiones se acotan a lo que ocurre. Desventaja: algunas carreras raras terminan en un error en lugar de resolverse.

## Decisión

Elegimos la **opción 3**.

- **Quién usa yoby.** Una cuenta del sistema es una persona y su catálogo. Los clones del catálogo en sus distintos hosts son el mismo catálogo. Dos personas en el mismo servidor usan cuentas distintas, con raíces separadas por permisos. Una cuenta compartida por dos personas queda fuera.
- **Desde dónde.** La persona usa uno o varios hosts, cada uno con su clon del catálogo, que sincroniza a mano con Git: yoby no hace `push` ni `pull`. Varios hosts pueden actuar a la vez sobre el mismo target y sobre el mismo workspace, igual que el yoby local del target. Los comandos los lanza la persona: no hay scripts ni agentes que lancen yoby en paralelo.
- **Concurrencia cubierta.**
  1. **Un comando que se corta o falla** (la red, la suspensión del host, Ctrl-C o un paso que falla). Deja todo como antes, o en un estado que un comando recupera, y lo dice.
  2. **Dos comandos sobre el mismo workspace,** desde el mismo host, desde dos hosts o desde el yoby local del target. El segundo falla con `workspace.busy`.
  3. **Lo compartido de una raíz que ya tiene candado** (el perfil sincronizado y los agentes instalados) **y el agente del perfil.** El segundo comando espera.

  Las fuentes se consideran **de a una**. Un caso que exige combinarlas en un instante preciso queda fuera, por ejemplo un corte que llega justo mientras otro comando actúa sobre el mismo workspace. Un workspace existe para los demás comandos cuando su creación termina. Mientras tanto lo protegen la exclusión que toma su creación y la reserva exclusiva de su carpeta en el target.

  Los hosts no se ven entre sí, así que las exclusiones de un target se toman en el target, en una ruta que no depende de la sesión.
- **Catálogos desfasados.** Lo que existe en un target lo decide el target, por ejemplo con la reserva exclusiva de la carpeta de un workspace, y no el catálogo de un host. Un host desactualizado puede volver a copiar su perfil al target: gana el último `open`. Mantener los clones al día es tarea de la persona.
- **Fuera de alcance.** Quedan fuera:
  - las carreras entre comandos simultáneos sobre recursos distintos que comparten el catálogo o la raíz (dos altas a la vez, un alta durante una importación);
  - un programa externo que falla después de completar su trabajo (por ejemplo, un `git commit` que devuelve un error después de guardar);
  - las rutas rebuscadas (`..`, enlaces simbólicos entre carpetas de yoby);
  - las cuentas compartidas.

  Ahí solo se exige que no haya corrupción silenciosa: si dos comandos chocan, uno falla con un error.
- **Al planificar y revisar.** Un hallazgo de concurrencia es alto o medio solo si cae en una de las fuentes cubiertas. Los demás se anotan como bajos o como fuera de alcance, sin agregar mecanismos.

## Consecuencias

- **Positivas:** los planes y las revisiones se acotan a lo que ocurre de verdad. Los mecanismos que se agregan son pocos, y cada uno tiene una fuente de concurrencia que lo justifica.
- **Negativas / Trade-offs:** algunas carreras raras terminan en un error y no se previenen. Si yoby pasa a ejecutarse desde scripts o agentes en paralelo, o con cuentas compartidas, hay que reemplazar este ADR por uno nuevo.
