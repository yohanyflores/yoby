# ADR-0017: Lanes dentro de un workspace

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0021](0021-git-del-workspace-en-un-contenedor-desechable.md)
- **Fecha:** 2026-12-10

## Contexto

Un workspace puede alojar varios frentes del mismo proyecto. Cada frente necesita su propio checkout de los repositorios y una terminal que se pueda retomar. El [ADR-0001](0001-proposito-y-alcance.md) anticipó el uso de worktrees relativos para agentes. Esta decisión amplía su alcance para incluir lanes manuales. El [ADR-0013](0013-motor-con-docker-compose.md) mantiene el proyecto de Compose como unidad de ejecución del workspace.

## Opciones consideradas

1. **Worktree y sesión por lane, un ambiente por workspace.** Comparte imagen, red, servicios y perfil, con una copia de trabajo por frente. Las pruebas que mutan un servicio compartido requieren coordinación.
2. **Workspace completo por frente.** Aísla servicios y puertos, con un ciclo de vida y un entorno por frente. Encaja cuando se necesitan ambientes independientes.
3. **Rutas absolutas para los worktrees.** Son sencillas en un solo entorno. El registro de Git apuntaría a rutas diferentes según se opere desde el target o desde el contenedor.

## Decisión

- **Unidad de trabajo.** La lane principal sigue siendo `repositories/`. Las demás viven en `lanes/<nombre>/`, con repositorios hermanos y la rama local `lane/<nombre>` en cada uno. Cada rama parte del commit del checkout principal de su repositorio. `--from <revisión>` fija otra base para el repo principal a partir de una referencia ya presente en el clon. La revisión remota se trata como punto de partida, sin seguimiento automático.
- **Persistencia y descubrimiento.** Git es la fuente de verdad para las ramas y los worktrees. Una lane descubierta agrupa únicamente los worktrees registrados en las rutas esperadas. Se muestran también las lanes manuales, parciales o con ramas cambiadas. Las operaciones automáticas de apertura y cierre requieren comprobar la ruta y la rama esperadas. No se registra ninguna lane en el catálogo. La existencia de una rama por sí sola indica que hay trabajo recuperable, no un worktree activo.
- **Acceso desde ambos entornos.** El montaje escribible de `lanes/` en `/workspace/lanes` conserva su posición relativa respecto de `repositories/`, según el [ADR-0004](0004-persistencia-y-montaje.md). Las lanes habilitan `worktree.useRelativePaths` por repositorio al adoptar el formato. Lo mismo se requiere para los worktrees manuales que deban funcionar en ambos lados. Git 2.48 o posterior es requisito del target y del contenedor antes de activar `extensions.relativeWorktrees`. En el target local, yoby opera Git en el target, incluso para consultar con el contenedor apagado.
- **Compatibilidad de la experiencia.** La imagen declara `dev.yoby.experience.relative-worktrees=true` para que yoby pueda comprobarla antes de arrancar. Al reutilizar un contenedor comprueba su imagen real. En `upgrade` y `rollback` rechaza destinos incompatibles con el formato del repositorio antes de tocar el registro o el contenedor. El requisito sigue después de retirar todos los worktrees relativos mientras la extensión permanezca activa. Se conserva la compatibilidad de las experiencias anteriores con los repositorios sin ese formato, según el [ADR-0018](0018-experiencia-de-cada-workspace.md).
- **Sesión y ambiente.** Cada lane tiene su sesión de zellij con un nombre estable `lane--<nombre>` y un directorio de sockets reservado para cada instancia. `lane open` arranca el workspace cuando hace falta y prepara la sesión en el repo principal de la lane. Zellij aplica su configuración y layout. Los clientes, incluida la ventana que ejecuta `attach --lane`, se conectan solo a la sesión viva que les corresponde. Todas las lanes comparten puertos, servicios, identidad y capas. La lane principal coordina su uso. Las tareas importadas de mise conservan el checkout aprobado por el [ADR-0019](0019-importacion-mise-al-catalogo.md).
- **Cierre y recuperación.** Desconectar el cliente de zellij deja el trabajo en marcha. `lane close` verifica los worktrees y la sesión antes de retirar checkouts, y conserva siempre las ramas. Al crear una lane o reabrirla con `--resume`, yoby descarta el registro de la sesión anterior antes de crear los worktrees, aunque se haya cerrado con el contenedor apagado. Si una sesión viva carece de esos worktrees, la apertura falla y conserva la sesión. Cerrar y reabrir lanes es independiente de integrar o publicar su código.

## Consecuencias

- **Positivas.** El usuario y los agentes pueden trabajar sobre los mismos repositorios desde el target o el contenedor y los worktrees sobreviven a recrear la experiencia. Se puede reabrir trabajo commiteado después de cerrar una lane.
- **Costos.** Git antiguo puede rechazar incluso el checkout principal de un repo que use el formato relativo. Un workspace con esa extensión requiere una experiencia compatible al abrir o conectar su terminal. Un ambiente que necesite puertos o datos independientes sigue requiriendo otro workspace. Zellij decide qué comandos lanza su layout.
