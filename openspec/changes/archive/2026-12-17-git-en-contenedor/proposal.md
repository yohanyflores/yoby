# Propuesta

## Por qué

Desde el contenedor se puede escribir la configuración local, los atributos y los `.git` de los repos del workspace. Cuando yoby corre Git sobre esos repos en el target, un filtro, un *merge driver* o una redirección de `.git` plantados desde adentro se ejecutan como el usuario del target. Y cuando yoby lee o borra en el target archivos de esos repos, un `.git` reescrito lo dirige fuera de ellos. Esto rompe el aislamiento del que depende el [ADR-0015](../../../docs/adr/0015-agentes-de-codigo-en-el-target.md), y ya ocurre con L1 y L2.

## Qué cambia

- El Git que yoby corre sobre repos ya expuestos al contenedor, y lo que yoby lee o escribe dentro de ellos, pasa a un contenedor desechable con la imagen del workspace, sin red y montando solo `repositories/` y `lanes/` en sus mismas rutas. Esto incluye `lane open`, `list`, `diff`, `apply` y `close`, y `attach --lane`.
- **BREAKING:** `lane list`, `lane diff` y `lane apply` necesitan Docker y la imagen del workspace en Docker, aunque el contenedor del workspace siga apagado. Un fallo de Docker o del contenedor de Git hace fallar el comando.
- El clonado, la rama inicial y la lectura de esa rama, en `workspace create`, `open` y `lane open`, se hacen en una carpeta privada que no se monta. Después el repo se mueve a `repositories/` sin reemplazar nada.
- La compatibilidad de lanes deja de exigir Git 2.48 en el target y pasa a exigirlo solo en la imagen.

## Capacidades

### Nuevas

Ninguna.

### Modificadas

- `lanes`: el Git de las lanes corre aislado del target, con Docker y la imagen como requisitos.
- `workspaces`: el clonado se aísla del contenedor y la compatibilidad depende de la imagen.
- `experiencia`: los comandos de lanes usan la experiencia del workspace y solo le exigen la capacidad de worktrees relativos.

## Fuera de alcance

- El Git que el usuario o su IDE corren en el host sobre esos repos.
- Las escrituras de yoby en `.yoby/` (H3e) y la llegada de `user/bin/` a un target remoto (H4).
- LFS dentro del contenedor desechable y la firma de los commits de integración.

## Impacto

Afecta el adaptador de Git, un relevo nuevo en `internal/sys`, un subcomando interno oculto, los pasos del plan de clonado, los comandos de lanes, `open` y `create`, y el harness de los testscripts. Las reglas que duran están en el [ADR-0021](../../../docs/adr/0021-git-del-workspace-en-un-contenedor-desechable.md).
