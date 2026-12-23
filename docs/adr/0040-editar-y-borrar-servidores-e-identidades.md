# ADR-0040: Editar y borrar servidores e identidades

- **Estado:** Aceptado
- **Fecha:** 2026-12-23

## Contexto

Un target está referenciado por los workspaces y por el `this_target` del `local.toml` de su máquina. Una identidad, por los proyectos que la permiten, por los workspaces que la eligen y por `[identities.<id>]` en el `local.toml` de cada host. Además, en cada máquina quedan cosas de los dos: la raíz de yoby y la copia del binario en `~/.cache/yoby/bin/`; y, por identidad, sus sesiones (`user/identities/<p>/`), sus carpetas persistentes (`user/identity-home/<p>/`), sus cuentas guardadas (`user/agent-accounts/<p>/`) y sus sockets (`user/ssh-agents/<p>/`). El catálogo viaja por git entre hosts, y el `local.toml` de cada uno, no ([ADR-0007](./0007-formato-del-catalogo.md), [ADR-0010](./0010-un-target-es-una-maquina.md)). Hay que decidir qué se puede cambiar, qué pasa con las referencias y qué queda en las máquinas.

## Opciones Consideradas

**Borrar algo en uso**

1. **En cascada** — Un solo comando / salta la revisión del trabajo en riesgo de cada workspace, o la repite contra servidores quizás apagados.
2. **Rechazarlo, nombrando lo que lo usa** — Nada se pierde sin pasar por `workspace delete` / borrar una identidad que permite un proyecto exige editar ese proyecto antes.

**Lo que queda en las máquinas**

1. **Limpiarlo al borrar** — No quedan credenciales / una operación remota sobre cada target, con fallas parciales, y que no funciona con un servidor apagado, el caso típico de retirarlo.
2. **Borrar solo el catálogo y el `local.toml` de este host, e informar lo que queda** — Sin red y sin estados a medias / las sesiones y cuentas quedan en disco hasta que el usuario las borra.

**Cambiar el id**

1. **Renombrar en todas partes** — Cómodo / reescribe proyectos, workspaces y `local.toml`, mueve carpetas en cada target y deja apuntando al nombre viejo el `local.toml` de los otros hosts, sin aviso.
2. **No se renombra** — Nada que coordinar / renombrar es borrar y crear, y solo se puede sin uso.

## Decisión

Elegimos la **opción 2** en las tres.

- **El id no cambia.** Se editan los demás campos. La raíz de un target solo cambia si no tiene workspaces, porque sus carpetas quedarían en la raíz vieja.
- **Lo que está en uso no se borra.** Un target con workspaces, o una identidad que permite un proyecto o elige un workspace, se rechaza nombrando lo que lo usa.
- **Borrar toca solo el catálogo y el `local.toml` de este host**, sin conectarse a ningún target: el archivo de la entidad, con su commit, y su `this_target` o su `[identities.<id>]`. El resultado enumera lo que queda en cada máquina y avisa que una identidad nueva con el mismo id vuelve a usar las sesiones y cuentas que encuentre.
- **Solo se borra lo registrado.** Si el archivo de la entidad no está en el último commit, o las carpetas que pueden referenciarla (`workspaces/` y, para una identidad, `projects/`) tienen cambios sin registrar, el borrado se rechaza sin tocar nada y pide commitearlos antes. Así el commit del borrado deja un catálogo válido para los otros hosts, y un borrado cortado se completa repitiéndolo.
- **Referencias huérfanas de `local.toml`:** un `this_target` o una tabla `[identities.<id>]` válidos que ya no están en el catálogo se ignoran, porque pudieron borrarse desde otro host, como pasa con `[interaction.workspaces.<ws>]`. Un `this_target` huérfano cuenta como no declarado. `yoby catalog validate` los informa como aviso, sin fallar.

## Consecuencias

- **Positivas:** Borrar y editar funcionan con un servidor apagado y nunca pierden trabajo. Un `pull` del catálogo no deja inutilizable otro host. No hay operaciones remotas nuevas ni estados a medias que recuperar.
- **Negativas / Trade-offs:** Las credenciales de los agentes de una identidad borrada quedan en cada target hasta que el usuario las borra; una limpieza con yoby puede venir después. Renombrar exige borrar y crear. Borrar exige tener commiteadas las ediciones a mano del catálogo. Un `this_target` mal escrito ya no falla: queda como no declarado, con un aviso en `catalog validate`.
