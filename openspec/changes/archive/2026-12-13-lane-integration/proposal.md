# Propuesta

## Por qué

Traer el trabajo de una lane a la copia principal se hace hoy a mano, repo por repo. Además, yoby no anota de dónde partió cada lane, así que una lane creada con `--from` arrastraría commits ajenos.

## Qué cambia

- `lane open` registra en Git la base de cada rama nueva.
- `lane diff` resume por repo qué trae la lane, su destino, los conflictos predichos y su estado, sin tocar nada y con la lane abierta o cerrada.
- `lane apply` crea un commit por repo, con la marca `Yoby-Lane`. Lo comprueba todo antes de empezar, verifica cada checkout sin sobrescribir archivos ignorados, avisa si el destino avanzó (`--strict` lo impide) y se puede repetir tras un fallo parcial.
- `lane list` muestra la integración de cada lane.

## Capacidades

### Nuevas

Ninguna.

### Modificadas

- `lanes` — base registrada, consulta e integración.

## Fuera de alcance

- Publicar una lane en el remoto (`lane push`, L2b), PRs, push, fetch y pull.
- Borrar las ramas de las lanes integradas (`lane close --prune`): un borrado seguro frente a otras operaciones de Git queda para un hito posterior. Mientras tanto, el usuario las borra con Git.
- Resolver conflictos en la copia principal o mostrar el parche completo.
- Submódulos, integrar desde el contenedor y targets remotos (H4).
- Merges en una lane creada desde una rama que el destino no contiene, como un hotfix desde release: después de su base o de lo ya integrado, debe ser lineal.

## Riesgo conocido, fuera de L2

La configuración local de un repo se puede escribir desde el contenedor y puede hacer que Git ejecute comandos en el target. Ya pasa en L1, y L2 agrega operaciones de Git. El usuario decidió tratarlo en un hito propio para todo el Git que yoby corre en el target (H9 en el roadmap); L2 usa `runGitSafe` como está.

## Impacto

Adaptador de Git, slice `workspace`, pasos del plan, comandos y CLI. Las reglas durables están en el [ADR-0020](../../../docs/adr/0020-integracion-de-lanes.md).
