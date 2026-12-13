# Spec Delta

## ADDED Requirements

### Requirement: Registrar la base de una lane
Al crear la rama `lane/<nombre>` de un repositorio, `lane open` SHALL registrar en la configuración de Git de ese repo, asociada a la rama, el commit desde el que parte. Al retomar con `--resume` SHALL conservar el registro existente y MUST NOT reemplazarlo. Si la creación se revierte, el registro MUST revertirse con la rama.

#### Scenario: Lane creada desde otra revisión
- **WHEN** el usuario abre `hotfix --from origin/release/1.2` y `origin/release/1.2` apunta a `R2`
- **THEN** la configuración de `api` registra `R2` como base de `lane/hotfix`
- **AND** cada repo auxiliar registra el commit de su propio checkout principal

#### Scenario: Reapertura con base registrada
- **GIVEN** `fix-login` se creó desde `B`, se cerró y la copia principal avanzó a `C`
- **WHEN** el usuario ejecuta `lane open <ws> fix-login --resume`
- **THEN** la base registrada sigue siendo `B`

#### Scenario: Reversión por fallo del segundo repo
- **WHEN** se crea la rama de `api` con su registro y falla la creación del worktree de `shared`
- **THEN** la rama de `api` y su registro de base se eliminan

### Requirement: Base de origen de una lane
Cada repo con rama de lane SHALL tener una base de origen: en orden, la indicada con `--base`, la base registrada o el registro de creación de la rama que conserve Git. Una base de origen que no sea ancestro de la lane MUST rechazarse con `lane.base_invalid`.

#### Scenario: Base registrada que no es ancestro
- **WHEN** la base registrada de `api` no es ancestro de `lane/fix-login`, porque la rama se reescribió
- **THEN** `lane diff` marca `api` con `lane.base_invalid` y `lane apply` falla sin integrar ningún repo

#### Scenario: Lane de L1 con reflog
- **WHEN** `lane/fix-login` de `api` se creó antes de este cambio y su reflog conserva la creación desde `B`
- **THEN** la base de origen de `api` es `B`

### Requirement: Cambios de una lane que se integran
Lo que se integra de un repo SHALL ser lo que la lane cambió respecto de lo que ya recibió de su base de origen, de su destino y de sus integraciones anteriores, incluidas las resoluciones de sus merges, combinado en tres vías con el destino. Si el destino no contiene la base de origen, la lane MUST ser lineal desde esa base o desde el commit de su última marca válida; si tiene merges en ese tramo, MUST fallar con `lane.unsupported` y sugerir rehacerla sobre el destino.

#### Scenario: Lane creada desde una rama de release
- **GIVEN** `lane/hotfix` partió de `R2` en `release/1.2`, contiene `H1` y la copia principal está en `develop`
- **WHEN** el usuario consulta o integra `hotfix`
- **THEN** solo se toman los cambios de `H1`, sin `R1` ni `R2`

#### Scenario: Hotfix integrado que recibe otro commit
- **GIVEN** `release` y `develop` cambiaron la misma línea, `hotfix` partió de `release` y `H1` ya se integró en `develop`
- **WHEN** la lane recibe `H2` y el usuario la integra
- **THEN** solo se integran los cambios de `H2`, sin conflicto, y la línea queda como en `develop`

#### Scenario: Lane desde otra rama con merges
- **GIVEN** `hotfix` partió de `release`, que el destino no contiene, y después incorporó `release` con un merge
- **WHEN** el usuario consulta o integra `hotfix`
- **THEN** `api` aparece `bloqueada` con `lane.unsupported` y la sugerencia de rehacer la lane sobre el destino

#### Scenario: Release incorporada al destino
- **GIVEN** `hotfix` partió de `R2` y después `develop` incorporó `release`
- **WHEN** el usuario consulta `hotfix`
- **THEN** la lane se integra como una lane creada desde su destino, aunque tenga merges

#### Scenario: Lane puesta al día con su destino
- **GIVEN** `lane/fix-login` partió de `B` en `develop` y después incorporó `develop` en `C` con un merge
- **WHEN** el usuario consulta `fix-login`
- **THEN** los cambios de `develop` no se cuentan como cambios de la lane

#### Scenario: Conflicto resuelto al incorporar el destino
- **GIVEN** `L1` de `fix-login` y `develop` cambiaron la misma línea, y la lane incorporó `develop` resolviendo el conflicto
- **WHEN** el usuario integra `fix-login`
- **THEN** se integra sin conflicto y la línea queda como la resolvió la lane

#### Scenario: Conflicto después de una integración anterior
- **GIVEN** `L1` ya se integró, `develop` y `L2` cambiaron después la misma línea, y la lane incorporó `develop` resolviendo el conflicto y recibió `L3`
- **WHEN** el usuario integra `fix-login`
- **THEN** se integran la resolución y `L3`, sin conflicto

#### Scenario: Cambio revertido dentro de la lane
- **GIVEN** la lane cambió una línea y después la devolvió a su valor original, y `develop` hizo ese mismo cambio por su cuenta
- **WHEN** el usuario integra la lane
- **THEN** la línea queda como en `develop`

#### Scenario: Merges cruzados con dos bases
- **GIVEN** la lane y `develop` se incorporaron mutuamente en paralelo, de modo que tienen dos ancestros comunes, y después `develop` borró `a`
- **WHEN** el usuario integra la lane
- **THEN** `a` sigue borrado en el resultado

#### Scenario: Varias integraciones que no se pueden ordenar
- **GIVEN** se integraron por separado los commits `A2`, `X` e `Y` de la lane, ninguno ancestro de otro, y la lane no incorporó esas integraciones
- **WHEN** la lane recibe otro commit y el usuario la integra
- **THEN** solo se integra ese commit

#### Scenario: Lane que incorporó otra rama
- **GIVEN** `lane/fix-login` incorporó con un merge la rama `feature-x`, que el destino no contiene
- **WHEN** el usuario consulta `fix-login`
- **THEN** los cambios de `feature-x` se cuentan como cambios de la lane

#### Scenario: Copia principal en otra rama
- **GIVEN** `lane/fix-login` partió de `B` en `develop`, es lineal y la copia principal se cambió a `feature-x`, que no contiene `B`
- **WHEN** el usuario consulta `fix-login`
- **THEN** solo se cuentan los cambios de los commits de la lane posteriores a `B`

#### Scenario: Integración incremental
- **GIVEN** el commit `L2` de `fix-login` ya está integrado y la lane recibe `L3`
- **WHEN** el usuario integra `fix-login`
- **THEN** solo se integran los cambios de `L3`

### Requirement: Historia ambigua
La historia SHALL ser ambigua si hay integraciones que la lane no incorporó y alguna base de `merge-base --all <destino> <lane>` no es ancestro de la base de origen ni de todas las integraciones pendientes más recientes, o si hay más de una base y alguna marca válida cuyo commit integrado es ancestro de la lane. Entonces `lane diff` SHALL mostrar el repo `bloqueada` con `lane.ambiguous` y `lane apply` MUST fallar con ese código sin integrar ningún repo. yoby MUST bloquear en lugar de adivinar.

#### Scenario: Una integración incorporada y otra no
- **GIVEN** `L1` pone `f=1` y se integró como `S1`, `L2` vuelve a `f=0` y se integró como `S2`, y después `develop` volvió a poner `f=1`
- **WHEN** la lane incorporó `S1` después de `L2`, así que `S1` no es ancestro de `L2`, no incorporó `S2`, recibió `L3` y el usuario la integra
- **THEN** `api` queda `bloqueada` con `lane.ambiguous`, no se integra ningún repo y `f` sigue en `1`

#### Scenario: Integración incorporada a través de una rama lateral
- **GIVEN** la misma historia, pero la lane incorporó `S1` a través de una rama `X` creada desde `S1` e integrada por separado
- **WHEN** el usuario integra la lane
- **THEN** `api` queda `bloqueada` con `lane.ambiguous` y `f` sigue en `1`

#### Scenario: Integración recibida antes del commit siguiente
- **GIVEN** la lane incorporó `S1` antes de crear `L2`, y solo la integración de `L2` está pendiente
- **WHEN** la lane recibe `L3` y el usuario la integra
- **THEN** no hay ambigüedad y solo se integra `L3`

#### Scenario: Rama nacida en la lane unida al destino
- **GIVEN** `L1` pone `f=1` y se integró como `S1`, `L2` vuelve a `f=0` y se integró como `S2`, y la lane incorporó `S2` y recibió `L3`, que solo agrega `g`
- **AND** `develop` volvió a poner `f=1` y unió una rama nacida en `L1` que solo agrega `x`
- **WHEN** el usuario integra la lane
- **THEN** `api` queda `bloqueada` con `lane.ambiguous` y `f` sigue en `1`

#### Scenario: Rama compartida nacida antes de una integración
- **GIVEN** `L1` se integró, la lane incorporó `develop` y después unió una rama `Y`, creada antes de esa integración, que `develop` también unió
- **WHEN** el usuario integra la lane
- **THEN** `api` queda `bloqueada` con `lane.ambiguous`, aunque el resultado habría sido correcto, y sugiere incorporar el `develop` actual

#### Scenario: Sugerencia ante una historia ambigua
- **WHEN** un repo queda `bloqueada` con `lane.ambiguous`
- **THEN** la sugerencia es incorporar el destino actual en la lane y revisar el resultado de ese merge aunque no tenga conflictos

#### Scenario: Revisión del merge que quita la ambigüedad
- **GIVEN** la lane del escenario de la rama nacida en `L1` incorpora `develop`, y ese merge, sin conflictos, deja `f=0`
- **WHEN** el usuario vuelve a poner `f=1` en la lane y la integra
- **THEN** no hay ambigüedad y `develop` queda con `f=1`, `g` y `x`

#### Scenario: Salida de la ambigüedad
- **WHEN** la lane de cualquiera de los escenarios anteriores de este requisito incorpora el `develop` actual
- **THEN** la integración se calcula sin ambigüedad

### Requirement: Base desconocida e indicada por el usuario
Si un repo con rama de lane no tiene base de origen, `lane diff` SHALL marcarlo con base desconocida, y `lane apply` MUST fallar con `lane.base_unknown`. En `lane diff` y `lane apply`, `--base <repo>=<revisión>` SHALL fijar la base de origen de ese repo para esa ejecución, sin registrarla, y puede repetirse una vez por repo.

#### Scenario: Rama creada a mano sin registro
- **WHEN** `lane/manual` de `api` se creó con Git, sin registro de creación, y el usuario ejecuta `lane apply <ws> manual`
- **THEN** falla con `lane.base_unknown`, identifica `api` y sugiere `--base api=<revisión>`

#### Scenario: Base indicada por el usuario
- **WHEN** el usuario repite el comando con `--base api=B`
- **THEN** yoby usa `B` como base de origen de `api` sin modificar la configuración del repo

#### Scenario: Lane rehecha sobre el destino
- **GIVEN** `hotfix` se rehízo sobre `develop` en `D5`, así que su base registrada ya no es ancestro, y sus marcas anteriores tienen la base vieja
- **WHEN** el usuario ejecuta `lane diff <ws> hotfix --base api=D5`
- **THEN** la consulta usa `D5`, no cuenta las marcas anteriores y muestra solo los commits posteriores a `D5`

#### Scenario: Punta reescrita con base inválida
- **WHEN** `lane/fix-login` de `api` se reescribió a un commit de `develop` y su base registrada ya no es ancestro
- **THEN** `lane diff` muestra `api` `bloqueada` con `lane.base_invalid`, no `integrada`

#### Scenario: Argumento mal formado
- **WHEN** `--base` no tiene la forma `<repo>=<revisión>`, nombra un repo que no es del proyecto o repite un repo
- **THEN** el comando falla con código 2 y `cli.usage` antes de tocar ningún repo

#### Scenario: Revisión inexistente
- **WHEN** `--base api=no-existe` no resuelve a un commit en el clon de `api`
- **THEN** falla con código 1 y `lane.base_not_found` sin integrar ningún repo

### Requirement: Marca de integración
Cada commit integrado SHALL llevar, en un párrafo final propio, el trailer `Yoby-Lane: <nombre> <commit de la lane> <base de origen>`. Una marca SHALL ser válida solo si su nombre y su base de origen coinciden con los de la lane actual y su commit es ancestro de la lane. Lo integrado por todas las marcas válidas del destino SHALL contar como ya integrado en el cálculo, sin importar su orden ni si la lane incorporó su commit integrado.

#### Scenario: Lane recreada con el mismo nombre
- **GIVEN** `fix-login` se integró, el usuario borró sus ramas con Git y se volvió a crear desde otra base
- **WHEN** el usuario consulta la nueva `fix-login`
- **THEN** las marcas de la lane anterior no cuentan y la lane aparece `pendiente` si tiene cambios

#### Scenario: Marcas de ramas incomparables
- **GIVEN** el destino tiene marcas válidas de `A1`, de su descendiente `A2` y de `X`, que no es ancestro ni descendiente de `A2`
- **WHEN** el usuario consulta la lane
- **THEN** los cambios ya integrados por `A2` y por `X` no se cuentan como pendientes

#### Scenario: Destino sin historia común con la base
- **WHEN** el destino no tiene ancestro común con la base de origen
- **THEN** las marcas se buscan en toda la historia del destino

#### Scenario: Trailer reservado en el mensaje
- **WHEN** el usuario pasa en `-m` una línea que empieza con `Yoby-Lane:`
- **THEN** el comando falla con código 2 y `cli.usage` antes de tocar ningún repo

#### Scenario: Asunto de la lane con la línea reservada
- **WHEN** un commit de la lane tiene un asunto que empieza con `Yoby-Lane:` y el usuario integra sin `-m`
- **THEN** ninguna línea del mensaje integrado empieza con `Yoby-Lane:`, salvo la marca de esta integración

### Requirement: Consultar la integración de una lane
`yoby lane diff <ws> <nombre>` SHALL informar por repo: destino, base de origen y su procedencia, si el destino contiene esa base, commits que trae (incluidos sus merges), archivos que cambiaría (ruta anterior y nueva en los renombres), conflictos predichos con su tipo, sus rutas y cómo resolverlos, y un estado: `sin_rama`, `sin_cambios`, `pendiente`, `integrada`, `conflicto` o `bloqueada` con su código.

#### Scenario: Lane con un repo cambiado
- **WHEN** `fix-login` tiene dos commits en `api` y ninguno en `shared`
- **THEN** `api` aparece `pendiente` con sus dos commits y sus archivos, y `shared` aparece `sin_cambios`

#### Scenario: Conflicto de contenido
- **WHEN** `develop` y `lane/fix-login` cambian las mismas líneas de `api/login.go`
- **THEN** `api` aparece en `conflicto`, con `login.go` como conflicto de contenido

#### Scenario: Renombre contra borrado
- **WHEN** la lane renombra `auth.go` a `login.go` y el destino borró `auth.go`, aunque el repo tenga `merge.renames=false`
- **THEN** `api` aparece en `conflicto`, con un conflicto de renombre y borrado que indica ambas rutas

#### Scenario: Lane que solo trae la resolución de un merge
- **WHEN** después de su última integración la lane solo tiene un merge del destino cuya resolución cambia `f`
- **THEN** `api` aparece `pendiente`, el merge figura entre los commits que trae y `L1`, ya integrado, no figura

#### Scenario: Punta ya integrada
- **WHEN** la punta de `lane/fix-login` en `api` es el commit de una marca válida
- **THEN** `api` aparece `integrada`, aunque el resultado sea igual al destino

#### Scenario: Salida en JSON
- **WHEN** el usuario ejecuta `lane diff <ws> fix-login --json`
- **THEN** el documento incluye por repo el destino, la base y su procedencia, si el destino la contiene, los commits, los archivos, los conflictos, el estado, su código y si el destino está contenido en la lane

### Requirement: Consulta sin efectos
`lane diff` MUST NOT modificar checkouts, índices, ramas, referencias ni la configuración de Git, ni crear commits de integración. Puede escribir objetos sin referencia. SHALL funcionar con la lane abierta o cerrada mientras existan sus ramas, con el contenedor apagado y sin invocar Docker. Si ningún repo tiene la rama `lane/<nombre>`, MUST fallar con `lane.not_found`.

#### Scenario: Lane cerrada con el contenedor apagado
- **GIVEN** `fix-login` se cerró conservando sus ramas y el workspace está apagado
- **WHEN** el usuario ejecuta `lane diff <ws> fix-login`
- **THEN** recibe el resumen sin que se inicie Docker y sin cambios en ningún repo

#### Scenario: Consulta con conflicto y destino sucio
- **WHEN** `repositories/api` tiene cambios sin commit y el usuario consulta una lane con conflictos en `api`
- **THEN** el resumen se obtiene y las refs, el índice, el checkout y la configuración de `api` quedan iguales

### Requirement: Lanes parciales y repos ausentes
Un repo cuyo clon existe sin la rama `lane/<nombre>` SHALL figurar `sin_rama` y no impedir la integración de los demás. Un repo cuyo clon falta o no se puede observar SHALL figurar `bloqueada` con `lane.repo_unavailable`. Si un worktree registrado en la ruta de la lane está en otra rama o falta su checkout, `lane apply` MUST fallar con `lane.incomplete` antes de modificar nada.

#### Scenario: Lane manual de un solo repo
- **WHEN** solo `api` tiene `lane/manual` y `shared` no tiene la rama
- **THEN** `shared` aparece `sin_rama` y `api` se puede integrar

#### Scenario: Clon ausente
- **WHEN** `repositories/shared` no existe
- **THEN** `shared` aparece `bloqueada` con `lane.repo_unavailable` y `lane apply` falla sin integrar ningún repo

#### Scenario: Worktree en otra rama
- **WHEN** `lanes/fix-login/api` está registrado en la rama `otra`
- **THEN** `lane apply` falla con `lane.incomplete`, identifica `api` y no integra ningún repo

### Requirement: Integrar una lane en la copia principal
`yoby lane apply <ws> <nombre>` SHALL crear, por cada repo `pendiente`, un commit en la rama actual de su checkout de `repositories/`, con el destino más los cambios propios de la lane y con la marca de integración. MUST NOT hacer fetch ni push, ni tocar las ramas de la lane. Sin `-m`, el mensaje SHALL tener el asunto `Integra la lane <nombre>` y una línea `- <asunto>` por cada commit integrado.

#### Scenario: Integración de dos repos
- **WHEN** `fix-login` tiene cambios en `api` y en `shared` y el usuario ejecuta `lane apply <ws> fix-login -m "fix(login): valida el token"`
- **THEN** `api` y `shared` reciben cada uno un commit con ese mensaje y su marca
- **AND** las ramas `lane/fix-login` siguen en los mismos commits

#### Scenario: Mensaje por defecto
- **WHEN** el usuario no indica `-m` y la lane trae un solo commit
- **THEN** el mensaje tiene el asunto `Integra la lane fix-login`, una línea con el asunto de ese commit y la marca

#### Scenario: Repo sin cambios
- **WHEN** la lane no cambia `shared`
- **THEN** `shared` no recibe ningún commit

### Requirement: Comprobaciones antes de integrar
Antes de crear cualquier commit de integración, `lane apply` MUST comprobar en todos los repos: trabajo sin commit u operaciones en curso en la lane (`lane.dirty`) y en el destino (`lane.target_dirty`), incluidos los archivos y directorios ignorados o sin rastrear que la integración reemplazaría, la identidad de autor y de committer (`lane.identity_missing`) y los conflictos (`lane.conflict`). El resultado SHALL listar todos los repos con su estado.

#### Scenario: Conflicto en un repo
- **WHEN** `shared` integraría limpio y `api` tiene un conflicto predicho
- **THEN** falla con `lane.conflict`, identifica `api` y sus archivos, sugiere `git merge develop` en la lane y no crea ningún commit de integración en `shared`

#### Scenario: Conflicto en una lane creada desde otra rama
- **WHEN** `hotfix` partió de `release`, que `develop` no contiene, y tiene un conflicto predicho en `api`
- **THEN** falla con `lane.conflict` y sugiere rehacer los commits de la lane sobre el destino e indicar la nueva base con `--base`

#### Scenario: Destino con trabajo sin commit
- **WHEN** `repositories/api` tiene un archivo modificado sin commit
- **THEN** falla con `lane.target_dirty`, identifica `api` y conserva ese archivo

#### Scenario: Archivo ignorado que la integración sobrescribiría
- **WHEN** `repositories/api` tiene un archivo ignorado `local.log` y la lane agrega un archivo rastreado con esa ruta
- **THEN** falla con `lane.target_dirty`, identifica `local.log` y conserva su contenido

#### Scenario: Archivo que reemplazaría un directorio ignorado
- **WHEN** `repositories/api` tiene el directorio ignorado `slot/` con contenido y la lane agrega un archivo rastreado `slot`
- **THEN** falla con `lane.target_dirty`, identifica `slot` y conserva el directorio

#### Scenario: Directorio existente y archivos ignorados ajenos
- **WHEN** la lane agrega `src/nuevo.go`, `repositories/api` ya tiene el directorio `src/` y tiene ignorado `node_modules/`, que la integración no toca
- **THEN** ninguna de las dos cosas impide la integración

#### Scenario: Configuración que oculta archivos nuevos
- **WHEN** `repositories/api` tiene un archivo sin rastrear y Git tiene `status.showUntrackedFiles=no`
- **THEN** falla con `lane.target_dirty` e identifica ese archivo

#### Scenario: Identidad de autor inválida
- **WHEN** la identidad de committer de `api` es válida pero la de autor no
- **THEN** falla con `lane.identity_missing` antes de crear ningún commit de integración

#### Scenario: Lane con trabajo sin commit
- **WHEN** la lane está abierta y `lanes/fix-login/api` tiene un archivo nuevo sin commit
- **THEN** falla con `lane.dirty` y no integra ningún repo

### Requirement: Precedencia de errores de la integración
Si hay varios problemas, el código de `lane apply` SHALL ser el del primero en este orden: uso del CLI, lane inexistente o incompleta, repo no disponible, base, trabajo en curso en la lane y luego en el destino, destino, cambios no soportados, historia ambigua, identidad, conflicto y, con `--strict`, destino adelantado. Dentro de un mismo nivel, SHALL decidir el primer repo en el orden del proyecto.

#### Scenario: Varios problemas a la vez
- **WHEN** `api` tiene un conflicto y `shared` tiene trabajo sin commit en su destino
- **THEN** el código es `lane.target_dirty` y el resultado lista también el conflicto de `api`

#### Scenario: Mismo problema en dos repos
- **WHEN** `api` y `shared`, en ese orden en el proyecto, tienen conflictos
- **THEN** el código es `lane.conflict` y el mensaje empieza por `api`

#### Scenario: Modo estricto con conflicto
- **WHEN** `api` tiene un conflicto y su destino avanzó, y el usuario usa `--strict`
- **THEN** el código es `lane.conflict`

### Requirement: Cambios no soportados
`lane apply` MUST fallar con `lane.unsupported` antes de integrar nada si la integración agregaría, quitaría o cambiaría en el destino la referencia de un submódulo. `lane diff` SHALL mostrar ese repo `bloqueada` con el mismo código y la ruta del submódulo.

#### Scenario: Lane que mueve un submódulo
- **WHEN** un commit de la lane cambia el commit al que apunta el submódulo `vendor/lib` de `api`
- **THEN** `lane apply` falla con `lane.unsupported`, identifica `api` y `vendor/lib`, y no integra ningún repo

#### Scenario: Submódulo agregado y quitado dentro de la lane
- **WHEN** un commit de la lane agrega el submódulo `vendor/tmp` y otro posterior lo quita
- **THEN** el submódulo no impide la integración

### Requirement: Destino de cada repositorio
El destino de cada repo SHALL ser la rama actual de su checkout en `repositories/`. MUST fallar antes de integrar nada si un checkout con cambios está en HEAD separado (`lane.target_branch`), si un auxiliar con cambios está en la rama por defecto de su remoto (`lane.target_branch`) o si no se puede determinar esa rama (`lane.default_branch_unknown`, indicando cómo fijarla).

#### Scenario: Auxiliar en la rama por defecto
- **WHEN** la lane cambia `shared` y `repositories/shared` está en `main`, la rama por defecto de su remoto
- **THEN** `lane diff` muestra `shared` como `bloqueada` y `lane apply` falla con `lane.target_branch`, sugiriendo crear una rama de trabajo en `repositories/shared`

#### Scenario: Rama por defecto desconocida
- **WHEN** la lane cambia `shared` y `refs/remotes/origin/HEAD` no existe en su clon
- **THEN** `lane apply` falla con `lane.default_branch_unknown` y sugiere `git remote set-head origin --auto`

#### Scenario: Repo principal en la rama por defecto
- **WHEN** el repo principal está en `main`, la rama por defecto de su remoto, y la lane lo cambia
- **THEN** `api` se integra en `main`

#### Scenario: Repo principal en HEAD separado
- **WHEN** `repositories/api` está en HEAD separado y la lane cambia `api`
- **THEN** `lane apply` falla con `lane.target_branch` e identifica `api`

#### Scenario: Auxiliar sin cambios en la rama por defecto
- **WHEN** `repositories/shared` está en `main` y la lane no cambia `shared`
- **THEN** la integración de los demás repos continúa

### Requirement: Integrar con el destino adelantado
Si el commit actual del destino de un repo `pendiente` no está contenido en la lane, `lane apply` SHALL integrar cuando no haya conflictos predichos y SHALL avisar, en texto y en JSON, que el resultado no se probó sobre ese destino. Con `--strict` MUST fallar con `lane.behind`, identificar los repos y no integrar ninguno.

#### Scenario: Otra lane se integró antes
- **GIVEN** se integró la lane `a` y `develop` avanzó, y la lane `b` no toca los mismos archivos
- **WHEN** el usuario ejecuta `lane apply <ws> b`
- **THEN** `b` se integra y el resultado avisa que `api` no se probó sobre el destino actual

#### Scenario: Modo estricto
- **WHEN** el usuario ejecuta `lane apply <ws> b --strict` en la misma situación
- **THEN** falla con `lane.behind`, identifica `api` y no crea ningún commit de integración

#### Scenario: Modo estricto con repos sin cambios
- **WHEN** `shared` no tiene cambios en la lane y su destino avanzó, y el usuario usa `--strict`
- **THEN** `shared` no impide la integración

### Requirement: Avance verificado de cada checkout
Justo antes de avanzar un checkout, yoby SHALL comprobar que HEAD apunta a la rama esperada, que esa rama y el árbol del índice están en lo observado y que el checkout sigue limpio. Al avanzarlo MUST NOT sobrescribir ignorados ni guardar cambios temporalmente. Después SHALL verificar lo mismo contra el commit creado. MUST NOT terminar con éxito si avanzó otra rama o algo no coincide.

#### Scenario: El usuario commitea durante la integración
- **WHEN** después de las comprobaciones previas el usuario commitea en `repositories/shared` antes de que yoby lo avance
- **THEN** `shared` no se modifica y el resultado es `lane.partial_apply`, con `api` integrado y `shared` pendiente

#### Scenario: El usuario cambia de rama durante el avance
- **WHEN** entre la comprobación y el avance el checkout de `api` pasa a la rama `other`, en el mismo commit
- **THEN** el resultado es `lane.publish_failed` e indica que avanzó `other` en lugar de la rama esperada, sin terminar con éxito

#### Scenario: Falla la actualización de la rama
- **WHEN** el índice y los archivos de `api` avanzan pero la rama no se puede actualizar porque está bloqueada
- **THEN** si HEAD sigue apuntando a la rama esperada, yoby la actualiza de forma condicional, desde el commit observado al creado, conservando las ediciones posteriores, y repite toda la verificación
- **AND** si tampoco puede, falla con `lane.publish_failed` e indica la rama, su commit, el árbol del índice y el commit creado

### Requirement: Integración parcial y reintento
Si `lane apply` se detiene después de integrar algún repo, SHALL informar cuáles quedaron integrados y cuáles pendientes y MUST NOT deshacer los commits creados. Un rechazo antes de avanzar un repo SHALL dar `lane.partial_apply`, y un fallo durante o después del avance, `lane.publish_failed`. Volver a ejecutarlo SHALL omitir los repos ya integrados. Sin pendientes, SHALL terminar con éxito sin crear commits de integración.

#### Scenario: Falla el segundo repo
- **WHEN** `api` se integra y la creación del commit de `shared` falla
- **THEN** el resultado indica `api` integrado y `shared` pendiente con `lane.partial_apply`, y `api` conserva su commit

#### Scenario: Rechazo en el primer repo
- **WHEN** la comprobación previa al avance de `api`, el primer repo, detecta un archivo nuevo sin commit
- **THEN** falla con `lane.target_dirty` y ningún repo queda integrado

#### Scenario: Reintento
- **WHEN** el usuario vuelve a ejecutar `lane apply` después de un `lane.partial_apply`
- **THEN** solo `shared` recibe un commit

### Requirement: Integración sin el contenedor y bajo el candado del workspace
`lane apply` SHALL funcionar con el contenedor apagado y sin invocar Docker. SHALL ejecutarse bajo el mismo candado que las demás mutaciones de lanes del workspace. MUST NOT detener ni modificar la sesión de zellij de la lane.

#### Scenario: Integración con el workspace apagado
- **WHEN** el workspace está apagado y el usuario integra una lane cerrada
- **THEN** la integración se completa sin iniciar Docker

#### Scenario: Integración con la lane abierta
- **WHEN** la sesión de `fix-login` está activa y sus worktrees están limpios
- **THEN** la integración se completa y la sesión sigue activa

### Requirement: Estado de integración en la lista
`lane list` SHALL conservar su descubrimiento por worktrees y su campo de estado, y agregar por repo y por lane la integración según los commits: `sin_cambios` (la punta es la base de origen), `integrada` (la punta es el commit de una marca válida o está en el destino), `pendiente` o `desconocida` (falta la base o el repo). La lane toma el estado de sus repos que va primero en el orden `desconocida`, `pendiente`, `integrada`, `sin_cambios`. MUST NOT predecir conflictos ni invocar Docker.

#### Scenario: Lane integrada y abierta
- **WHEN** `fix-login` está abierta y completa, su commit actual ya se integró en `api` y no cambia `shared`
- **THEN** `lane list --json` muestra `fix-login` con su estado completo y su integración `integrada`

#### Scenario: Lane con un commit nuevo
- **WHEN** la lane recibe un commit después de integrarse
- **THEN** `lane list` muestra su integración como `pendiente`
