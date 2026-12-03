# ADR-0012: Runtime del target

- **Estado:** Reemplazado por [ADR-0013](./0013-motor-con-docker-compose.md)
- **Fecha:** 2026-11-29

## Contexto

El [ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md) decide que cada target tiene Node y el CLI de devcontainer en versiones fijadas por yoby, instalados en el espacio del usuario, sin root, y que yoby solo los actualiza cuando el usuario lo pide. Dice que se instalan "al registrar" el target, pero no de dónde salen, cómo se verifican ni dónde quedan. Instalar al registrar choca con lo que ya existe: `yoby target add` es una operación del catálogo, atómica y sin red; los targets registrados antes de que existiera el runtime no tendrían cuándo recibirlo; y en un target remoto ([ADR-0010](./0010-un-target-es-una-maquina.md)), `target add` tendría que conectarse por SSH desde cualquier PC que lo declare.

## Opciones Consideradas

1. **Instalar al registrar el target** — Fiel a la letra del ADR-0003 / `target add` pasa a depender de la red (y de SSH, en remoto), y los targets ya registrados necesitan otro comando.
2. **Usar el Node y el CLI que ya tenga el sistema** — Nada que instalar / las versiones quedan fuera del control de yoby, en contra del ADR-0003.
3. **Instalar al primer uso, desde descargas verificadas, en carpetas por versión** — Ningún paso extra para el usuario y `target add` sigue sin red / el primer `open` en un target tarda más y necesita red.

## Decisión

Elegimos la **opción 3**. Reemplaza el momento de instalación del ADR-0003 ("al registrarlo"); el resto de esa decisión sigue vigente.

- **Versiones fijadas por yoby:** cada versión de yoby fija una versión de Node (una LTS) y una del CLI de devcontainer, con el checksum de cada archivo por arquitectura (`x86_64` y `aarch64`). Cambiar esas versiones exige una versión nueva de yoby: actualizar yoby es la acción explícita del usuario que pide el ADR-0003.
- **Fuentes:**
  - **Node:** el tarball oficial de nodejs.org para Linux, verificado con su SHA-256.
  - **CLI de devcontainer:** el tarball del paquete `@devcontainers/cli` en el registro de npm, verificado con su integridad `sha512`. Se ejecuta como `node <cli>/package/devcontainer.js`, sin ejecutar npm ni scripts de instalación. Esto exige que la versión fijada no tenga dependencias en tiempo de ejecución, como ocurre con la 0.89.0. Si una versión futura las tuviera, esta decisión se revisa.
- **Descarga en el host personal:** yoby descarga y verifica los archivos en su caché (`$XDG_CACHE_HOME/yoby/downloads/`) y los instala en el target. En un target remoto, copia al target el archivo ya verificado. Así, el target no necesita acceso a nodejs.org ni a npm.
- **Ubicación:** `user/runtime/node-v<versión>-linux-<arch>/` y `user/runtime/devcontainer-cli-<versión>/` ([ADR-0004](./0004-persistencia-y-montaje.md)). Cada versión se extrae en una carpeta temporal dentro de `user/runtime/` y se renombra al final, para que nunca quede una versión a medias con su nombre definitivo.
- **Momento:** la primera vez que un comando necesita el runtime en ese target y no encuentra sus versiones fijadas.
- **Inmutable una vez instalado:** yoby nunca modifica, actualiza ni borra una versión instalada. Varias versiones conviven, y borrar las viejas será una acción explícita.
- **Verificación:** después de instalar, yoby comprueba que `node --version` y el CLI informan las versiones esperadas.

## Consecuencias

- **Positivas:** Un target nuevo, o uno registrado antes, queda listo con el primer `yoby open`, sin comandos extra. Las versiones son reproducibles y verificadas, y no dependen de lo que tenga el sistema. Un target remoto sin acceso a internet sigue pudiendo recibir el runtime.
- **Negativas / Trade-offs:** El primer `open` en un target descarga unos 50 MB. Las versiones viejas ocupan disco hasta que exista una acción para borrarlas. Depender del tarball de npm sin ejecutar npm limita el CLI de devcontainer a versiones sin dependencias en tiempo de ejecución.
