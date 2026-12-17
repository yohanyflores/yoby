## ADDED Requirements

### Requirement: Git de yoby sobre los repositorios expuestos
Un repositorio está expuesto desde que está en `repositories/` o en `lanes/`. Sobre un repositorio expuesto, yoby MUST NOT ejecutar Git en el target ni seguir en el target una ruta que salga de su contenido. En el target solo SHALL hacer lecturas ancladas y acotadas y escrituras ancladas de la estructura. Lo demás SHALL hacerlo en un contenedor de Git desechable. Ningún comando definido por la configuración, los atributos o los archivos `.git` de esos repositorios MUST ejecutarse en el target.

#### Scenario: Filtro plantado desde el contenedor
- **WHEN** desde el contenedor se define en `repositories/api` un filtro `smudge` y `clean` para `*.txt`, la lane agrega un `.gitattributes` que lo usa, y el usuario ejecuta `lane apply`
- **THEN** ninguno de los comandos del filtro se ejecuta en el target

#### Scenario: Driver de merge plantado
- **WHEN** desde el contenedor se define un `merge.<driver>.driver` que los atributos del repo asignan a un archivo en conflicto, y el usuario ejecuta `lane diff`
- **THEN** el comando del driver no se ejecuta en el target

#### Scenario: Worktree de lane redirigido
- **WHEN** desde el contenedor se reescribe el `.git` de `lanes/fix-login/api` para que apunte a un directorio con una configuración plantada, y el usuario ejecuta `lane list`
- **THEN** ningún comando de esa configuración se ejecuta en el target

#### Scenario: Registro de worktree redirigido al deshacer
- **WHEN** `lane open` falla después de crear `lanes/fix-login/api`, y desde el contenedor se reescribió su `.git` para que apunte fuera de `repositories/api/.git/worktrees/`
- **THEN** yoby no lee, renombra ni borra nada fuera de ese registro, y no toca nada del target fuera de `repositories/` y `lanes/`

#### Scenario: Origen local dentro de un workspace
- **WHEN** el proyecto declara un repo cuya URL es una ruta local dentro de `workspaces/` y el usuario ejecuta `yoby workspace create`
- **THEN** el comando falla con código 1 y `workspace.plan_failed` antes de ejecutar Git sobre ese origen

### Requirement: Contenedor de Git desechable
El contenedor de Git SHALL usar la imagen del workspace, sin red y con el usuario dueño de la raíz de yoby. Del target SHALL montar solo `repositories/` y `lanes/`, cada uno si existe y en su misma ruta, y el binario de yoby en solo lectura. MUST NOT montar nada más del target. SHALL eliminarse al terminar el comando, también si yoby muere. Un comando posterior SHALL eliminar los que haya dejado una ejecución cortada, sin tocar los de otra raíz de yoby ni los de un proceso vivo.

#### Scenario: Montajes exactos
- **WHEN** `lane diff` arranca el contenedor de Git de `api-fix`, que tiene `lanes/`
- **THEN** sus únicos montajes del target son `repositories/` y `lanes/`, en sus mismas rutas, y el binario de yoby en solo lectura, sin red

#### Scenario: Workspace sin lanes
- **WHEN** `api-fix` no tiene `lanes/` y el usuario ejecuta `lane list`
- **THEN** el contenedor de Git monta solo `repositories/` y el binario, y `lanes/` sigue sin existir

#### Scenario: Workspace sin repositories
- **WHEN** a `api-fix` le falta `repositories/` y el usuario ejecuta `lane list`
- **THEN** el contenedor de Git arranca sin montar `repositories/`, `repositories/` sigue sin existir y la lista no tiene lanes

#### Scenario: Sin restos al terminar
- **WHEN** termina `lane apply`, bien o con error
- **THEN** no queda ningún contenedor de Git de ese workspace

#### Scenario: yoby terminado a mitad de una operación
- **WHEN** yoby recibe SIGKILL mientras el contenedor de Git ejecuta una operación larga de `lane diff`
- **THEN** el contenedor termina esa operación y se elimina sin esperar a que acabe

#### Scenario: Ejecución cortada
- **WHEN** un `lane list` anterior se cortó y dejó su contenedor de Git, y el usuario ejecuta otro comando de lanes en ese workspace
- **THEN** ese comando elimina el contenedor que quedó

#### Scenario: Consulta simultánea
- **WHEN** un `lane diff` de `api-fix` está en curso y otro proceso de yoby ejecuta `lane list` en `api-fix`
- **THEN** el segundo comando no elimina el contenedor de Git del primero

#### Scenario: Dueño de los archivos escritos
- **WHEN** `lane open` crea los worktrees de una lane
- **THEN** sus archivos pertenecen al usuario dueño de la raíz de yoby en el target

### Requirement: Clonado aislado del contenedor
Al clonar un repositorio, `yoby workspace create`, `yoby open` y `yoby lane open` SHALL hacer el clonado, la rama inicial y la lectura de esa rama en una carpeta que el contenedor no ve. El repositorio SHALL aparecer en `repositories/<nombre>` solo completo y en su rama. MUST NOT reemplazar nada que encuentre en esa ruta.

#### Scenario: Clonado con el contenedor en marcha
- **WHEN** el contenedor de `api-fix` está en marcha, el proyecto declara `docs`, que falta en `repositories/`, y el usuario ejecuta `yoby open api-fix`
- **THEN** desde el contenedor no se ve `repositories/docs/` hasta que el clon está completo y en su rama

#### Scenario: Destino ocupado durante el clonado
- **WHEN** mientras yoby clona `docs`, aparece `repositories/docs` creado desde el contenedor
- **THEN** el comando falla con código 1, conserva lo que encontró en `repositories/docs` y elimina el clon de la carpeta privada

#### Scenario: Clonado de un repo nuevo al abrir una lane
- **WHEN** el proyecto declara `docs`, que falta en `repositories/`, y el usuario ejecuta `yoby lane open api-fix fix-login`
- **THEN** `docs` se clona en la carpeta privada y aparece en `repositories/docs` completo y en su rama antes de crear los worktrees

#### Scenario: Fallo después de publicar
- **WHEN** `yoby workspace create` publica `repositories/api` y después falla un paso posterior
- **THEN** el workspace no queda a medio crear, y yoby borra `repositories/api` solo si es el mismo repo que publicó

## MODIFIED Requirements

### Requirement: Compatibilidad de los repositorios con lanes
Los comandos `lane` y `attach --lane` MUST comprobar que la imagen que ejecuta su Git admite worktrees relativos. `lane open` MUST verificar la imagen seleccionada y la observada si reutiliza un contenedor, antes de arrancar o conectar. `open` y `attach` MUST verificar la imagen que usarán si un repo ya usa el formato relativo. Ante incompatibilidad MUST devolver código 1 y `lane.git_incompatible`, e indicar cómo actualizar la experiencia o recrear el contenedor.

#### Scenario: Imagen anterior al soporte de lanes
- **WHEN** un workspace conserva una experiencia con Git 2.47 y el usuario intenta abrir su primera lane
- **THEN** el diagnóstico `lane.git_incompatible` indica que debe actualizar la experiencia y el comando no arranca el workspace ni cambia ramas, worktrees o el formato de los repositorios

#### Scenario: Experiencia incompatible seleccionada después de usar lanes
- **WHEN** `open` va a crear o recrear el contenedor con una experiencia sin Git compatible y un repositorio ya usa worktrees relativos
- **THEN** falla con `lane.git_incompatible` e indica `yoby experience upgrade <ws>` antes de usar la imagen

#### Scenario: Imagen observada antigua y registro compatible
- **WHEN** un repo ya usa el formato relativo, el contenedor observado usa Git antiguo y el registro apunta a una imagen compatible
- **THEN** `open` sin `--recreate`, `attach` y `lane open` fallan con `lane.git_incompatible` e indican `yoby open <ws> --recreate`
- **AND** el contenedor y el registro quedan intactos

#### Scenario: Git del target antiguo con un repositorio ya convertido
- **WHEN** Git en el target es 2.47, la imagen del workspace admite worktrees relativos y se ejecuta un comando `lane` o `attach --lane` sobre un workspace con un repo de formato relativo
- **THEN** el comando no falla por la versión de Git del target
