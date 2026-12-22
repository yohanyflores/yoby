# ADR-0023: yoby en el target remoto

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0028](./0028-envio-y-recepcion-de-archivos.md) y [ADR-0035](./0035-agente-ssh-en-el-workspace.md)
- **Fecha:** 2026-12-17

## Contexto

Un target remoto se alcanza por SSH ([ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md), [ADR-0010](./0010-un-target-es-una-maquina.md)). Lo que yoby hace en el target no se reduce a lanzar `docker compose` y `git`. Escribe con pasos anclados que no siguen enlaces, publica clones sin reemplazar nada (`RENAME_NOREPLACE`), lee el checkout sin seguir enlaces y sostiene candados con `flock` durante todo el comando. Esas garantías protegen al target del contenedor, que puede escribir en las carpetas montadas y dejar enlaces en ellas ([ADR-0021](./0021-git-del-workspace-en-un-contenedor-desechable.md), [ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md)). Además, la capa de comandos intercala decisiones del host (catálogo, terminal, llaves) con observaciones del target.

## Opciones consideradas

1. **yoby en el target como servidor, con corte fino.** El host lee el catálogo y arma los planes, y una copia del binario de yoby en el target observa y ejecuta los pasos con el mismo ejecutor que en local, hablando por la conexión SSH con mensajes. Ventaja: las mismas garantías que en local, sin un segundo ejecutor. Desventaja: hay que llevar el binario al target y la capa de comandos tiene que hablar con el target a través de un puerto.
2. **Cada paso traducido a comandos de shell por SSH.** Ventaja: no se lleva nada al target. Desventaja: la shell no tiene `openat` ni `renameat2`, así que se pierden las garantías frente al contenedor, o hay que llevar un ayudante, que es la opción 1 en otro lenguaje. Además, cada argumento pasa por la shell remota.
3. **El comando completo en el target (corte grueso).** Ventaja: menos idas y vueltas. Desventaja: el mismo costo de llevar el binario, cada comando partido en dos mitades, los tipos del catálogo serializados y validados de nuevo, y los flujos intercalados de `open` obligan a afinar el corte igual.

## Decisión

Elegimos la **opción 1**.

```mermaid
sequenceDiagram
    participant H as yoby (host)
    participant S as yoby en el target
    participant D as Docker del target
    H->>H: catálogo, local.toml, terminal y llaves
    H->>S: ssh alias: arranque y saludo (versión, huella, sistema, UID, home)
    H->>S: observaciones
    S->>D: docker, lecturas ancladas
    S-->>H: resultados
    H->>H: núcleo puro: plan como datos
    H->>S: aplicar el plan
    S->>D: compose up, exec, clonado
    S-->>H: resultado o error tipado
    H->>H: terminal: ssh -t alias … attach
```

- **Alcance.** Sigue el modelo de uso y concurrencia del [ADR-0024](./0024-modelo-de-uso-y-concurrencia.md): varios hosts de la misma persona y el yoby local del target pueden actuar a la vez sobre un target, así que las exclusiones se toman en el target.
- **Qué corre dónde.** En el host: el catálogo, `local.toml`, la terminal, el agente SSH del perfil con sus llaves, el candado del catálogo y los planes. En el target: todo lo que lee o escribe la raíz de yoby, Docker, el clonado y los candados de workspaces, perfiles y agentes. En el target local, las dos partes corren en el mismo proceso.
- **Binario.** La copia vive en `~/.cache/yoby/bin/yoby-<huella>` del usuario del target, fuera de toda raíz de yoby, donde la huella es el SHA-256 del binario del host. Ningún contenedor de yoby monta el home del target. Así, subir el binario no modifica lo que yoby administra en la raíz (`yoby.toml`, `user/`, `workspaces/`), que se comprueba después (permisos y formato). Una raíz que coincide con la caché, la contiene o está dentro de ella se rechaza antes de subir o ejecutar nada. Se sube a un temporal con `umask 077`, se comprueba su tamaño, se le dan permisos `0500` y se publica con `ln` solo si el destino no existe ni es un enlace: una subida cortada no se publica. La copia no cuenta como un cambio del target cuando un comando promete no modificar nada. Las copias de otras versiones conviven. `user/bin/` sigue reservado para los procesos dentro del contenedor ([ADR-0004](./0004-persistencia-y-montaje.md)). yoby nunca ejecuta otro yoby del target.
- **Verificación del binario.** Antes de ejecutarla, el script de arranque comprueba que la copia es un archivo regular y no un enlace. Su contenido se comprueba en el saludo: el servidor informa la huella de su propio ejecutable y el host no sigue si no coincide. Una copia que termina sin saludar, sin que SSH haya fallado, también se rechaza. La copia solo puede alterarla otro proceso del mismo usuario, que queda fuera del modelo de amenaza ([ADR-0022](./0022-carpetas-que-el-contenedor-puede-escribir.md), «Alcance»).
- **Misma plataforma.** El target remoto tiene el mismo sistema y la misma arquitectura que el host. Publicar binarios por arquitectura queda para más adelante.
- **Conexión.** Se usa el `ssh` del sistema con el alias del target y la configuración del usuario, con `-a` (sin reenviar el agente principal del usuario), `-T` en las conexiones del protocolo y `--` antes del alias. En la línea de comandos remota solo van: un script fijo de `sh` sin datos del usuario, la ruta del binario entre comillas simples (un home con comillas simples, barras invertidas o caracteres de control se rechaza), en la subida el tamaño en decimal y, en `attach`, el paso de conexión en base64url. Todos son literales en sh, bash, zsh y fish. Todo lo demás viaja como mensajes. El script fijo convierte un código 255 de la copia en 1, para que un 255 solo signifique un fallo de SSH.
- **Protocolo.** Mensajes con tamaño y JSON, como el relevo de Git, con una versión de protocolo en el saludo. El saludo informa la huella del propio binario, el sistema, la arquitectura, el UID, el GID y el home del usuario en el target. La salida del sondeo y la del servidor empiezan con una marca fija, y el cliente descarta lo previo con un tope, porque la shell de login puede escribir antes. Las operaciones van por nombre: observaciones, sesiones (el reenvío del agente) y aplicar un plan. Los errores vuelven con su clase, para que el host los traduzca a los mismos códigos que en local. Un corte de la conexión tiene prioridad sobre cualquier otro error y da `target.ssh_failed`.
- **Aplicación retenida.** Un plan se puede aplicar sin cerrar: el ejecutor conserva todo su estado (deshacer, descriptores anclados, agentes arrancados) hasta que se confirma o se revierte, una sola vez, y recién entonces corre los pasos finales. El cierre es el mismo que el de una aplicación común: los pasos finales, después el deshacer y al final soltar los descriptores. En el servidor, el fin de la entrada, un error al escribir la salida, una señal de cierre y la cancelación llevan al mismo cierre, que revierte si no se confirmó. `workspace create` aplica así la estructura y el clonado, con la exclusión del workspace tomada, hace el commit del catálogo en el host y recién entonces confirma. El resultado lo decide el commit del host: si falló, la creación falla y el target revierte; si terminó bien, el workspace existe aunque no se haya podido confirmar, y `open` completa lo que falte. La raíz, su formato y `user/` se preparan aparte y no se revierten, porque los comparten los workspaces del target.
- **Fin del servidor.** Al cerrarse su entrada, el servidor cancela lo que esté haciendo, revierte lo no confirmado, limpia sus sesiones y termina, y con eso suelta sus candados.
- **Conexión interactiva.** `attach` usa su propia conexión `ssh -t`, que ejecuta el binario del target con el paso de conexión.
- **Candados.** En cualquier target, los candados de yoby se toman en `/tmp/yoby-<uid>/locks/`, una carpeta privada del usuario que yoby comprueba antes de usar, sin depender de `XDG_RUNTIME_DIR` ni de `TMPDIR`. La clave es el recurso: el proyecto de Compose para el workspace (como hoy), la raíz para el perfil sincronizado y los agentes instalados, y la carpeta del agente para el agente de una identidad. La exclusión del workspace se toma antes que la del agente y antes de observar el workspace. Así se excluyen entre sí el yoby local del target y los que llegan por SSH desde cualquier host. El candado del catálogo se queda en el host.
- **Agente para clonar.** En la máquina actual no cambia: el agente vive en la raíz, como dice el [ADR-0008](./0008-clonado-de-repositorios.md). Para un target remoto, el agente del perfil corre en el host, fuera de toda raíz de yoby, como una aplicación retenida que al cerrarse lo detiene si lo arrancó. En los dos casos, un candado por carpeta del agente cubre su vida: observar si vive, arrancarlo, usarlo y detenerlo. Mientras dura el clonado, una sesión de reenvío (una conexión propia con `ControlPath=none` y `-R`) lo publica en un socket nuevo dentro de `/tmp/yoby-<uid>/fwd/<id>/` del target, que el contenedor no monta. El clonado lo usa a través de la configuración SSH generada en esa misma carpeta, con `IdentityFile none` y el `known_hosts` del usuario del target ([ADR-0011](./0011-configuracion-ssh-generada-por-perfil.md)). yoby vigila la conexión del reenvío y la del protocolo, y si cae una, cierra la otra. Al terminar, yoby cierra el reenvío y el servidor borra la carpeta. Esto reemplaza, para los targets remotos, el clonado con el agente publicado en la carpeta compartida del perfil del [ADR-0008](./0008-clonado-de-repositorios.md). `user/ssh-agents/<perfil>/` solo se crea vacía si falta, como punto de montaje: su publicación persistente es del hito de identidades.
- **Formato de la raíz.** La raíz de yoby de cada target tiene `yoby.toml` con `format = <n>`. Todo comando que lee o escribe la raíz lo lee antes de hacerlo. Sin el archivo, la raíz es de formato 1. Un archivo ilegible o inválido, o un formato más nuevo que el del binario, detiene el comando sin escribir nada. Se escribe sin reemplazar uno existente, al crear o preparar la raíz.

## Consecuencias

- **Positivas:** el remoto conserva todas las garantías del local frente al contenedor, porque corre el mismo ejecutor. Un comando nuevo que use el puerto del target funciona en remoto sin código propio. Los candados ya no dependen de la sesión, y el yoby local de un servidor convive con los que llegan por SSH.
- **Negativas / Trade-offs:** el target recibe en `~/.cache/yoby/bin/` un binario por cada versión del host, que nadie borra todavía. Un host y un target de distinta arquitectura no funcionan. La capa de comandos ya no puede leer el target directamente: todo pasa por el puerto. El workspace remoto no tiene agente SSH hasta el hito de identidades, igual que hoy en local fuera del comando.
