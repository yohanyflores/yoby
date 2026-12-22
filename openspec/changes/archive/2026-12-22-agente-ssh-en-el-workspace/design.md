# Diseño: agente SSH en el workspace

## Context

Las decisiones durables están en el [ADR-0035](../../../../docs/adr/0035-agente-ssh-en-el-workspace.md): vida del agente, traspaso de la referencia, socket propio frente al selector, publicación por target, reenvío y cierre acotado, y forma de las claves. Este documento solo dice cómo encajan en el código de hoy.

- **Agente local:** `identity.BuildAgentPlan` arranca el agente con `-t 900` dentro del plan del clonado (`addMissingClones`, `internal/workspace/open.go`). Ese plan agrega un `AgentStopStep` explícito antes de Compose, y cada `CheckpointStep` vacía el deshacer del ejecutor. La configuración SSH del clonado apunta a `agent.sock`, el selector.
- **Agente remoto:** vive en una sesión retenida aparte (`hostAgentSession`, `host_agent.go`), confirmada al final del clonado.
- **Ventanas:** `open` lanza la ventana con `terminal.PlanLaunch` → `yoby attach <ws>`, y con `--here` llama a `attachWorkspace`. Los adaptadores de `attach` ya reenvían SIGHUP y SIGTERM y vuelven, así que el código posterior a `attachWorkspace` corre al cerrar la ventana.
- **Montajes:** `compose.go` ya monta `user/ssh-agents/<perfil>/` en solo lectura con `SSH_AUTH_SOCK=/run/yoby/agent/agent.sock`.
- **Lanes:** `lane open` comparte `PlanOpenPublish` con `open`.

## Goals / Non-Goals

**Goals:** cada pieza en la capa que manda el ADR-0009, y la vida del agente probada sin Docker ni SSH reales.

**Non-Goals:** que `workspace create` o `lane open` dejen el agente vivo: conservan su agente temporal.

## Decisions

### 1. El agente sale del plan del clonado

El agente pasa a una sesión retenida propia, igual que la remota de hoy, para los tres comandos que clonan: `open` y `workspace create` en los dos tipos de target, y `lane open` solo en local (en remoto se sigue rechazando antes, con `target.remote_unsupported`):
- **`open`:** la sesión arranca o reutiliza el agente sin `-t`. Se confirma sin detenerlo si `open` termina bien, y se revierte, deteniendo lo que arrancó, si falla en cualquier punto, también después de los clones.
- **`workspace create` y `lane open`:** la sesión es temporal (`-t 900`) y siempre detiene lo que arrancó al terminar.

En los tres casos:
- la sesión usa el socket propio (`agent-local.sock` o el del host);
- solo la de `open` toca el selector, con `AgentLinkStep`;
- el plan del clonado recibe el entorno de Git por `CloneEnv`, también desde `lane open`, que hoy no lo pasa;
- `addMissingClones` ya no agrega pasos del agente, así que un `CheckpointStep` no puede descartar la detención.

Alternativa descartada: quitar solo los `AlwaysSteps`, que no sobrevive a los puntos de control.

### 2. Agente listo y detención sin el proceso que lo arrancó

- Al arrancar, toda sesión escribe `agent.pid`. Solo la de `open`, que arranca sin `-t`, escribe `agent.ready` después del último `ssh-add` correcto; una temporal nunca lo escribe. Viven al lado del socket propio: en local, en `user/ssh-agents/<p>/`, que el contenedor ve en solo lectura (ninguno es secreto); en remoto, en `HostAgentDir`.
- «Vivo y listo» es que el socket propio responda y exista `agent.ready`. Si responde y falta `agent.ready` (una carga cortada o un temporal huérfano), `open` lo detiene por su PID y arranca otro. Una sesión temporal reutiliza un agente listo, pero no uno temporal: el candado del agente impide que dos convivan, así que uno temporal vivo sin su comando es un huérfano y se reemplaza igual.
- `internal/sys/sshagent` detiene por PID solo después de comprobar en `/proc/<pid>/cmdline` que es `ssh-agent -a <socket propio>`. Si no coincide, solo borra el socket, `agent.pid` y `agent.ready`. Depende de Linux, detrás del adaptador (ADR-0002).

### 3. Referencias y traspaso

- `flock` sobre `_agente-ventanas`, en la base de candados de la máquina actual, con la clave del candado del agente: la carpeta del socket propio.
  - La ventana toma `LOCK_SH` lo antes posible, después de validar el catálogo. Al salir intenta `LOCK_EX|LOCK_NB`; si lo consigue, es la última y detiene el agente con el candado del agente tomado. Convertir un candado no es atómico en Linux, pero de dos ventanas que cierran juntas, a lo sumo una consigue `LOCK_EX`.
  - Orden de candados: workspace → referencias → agente. Una ventana nunca toma el del workspace.
- **Traspaso:** `open` genera una marca aleatoria y la pasa a la ventana con un flag oculto (`yoby attach <ws> --agent-handoff <marca>`), en `terminal.PlanLaunch`. Después de tomar su `LOCK_SH`, la ventana crea `_agente-traspaso-<marca>` en la base de candados. `open` suelta la exclusión del workspace y el candado del agente, espera ese archivo con un plazo de 30 s, lo borra y suelta su `LOCK_SH` con la misma regla de la última referencia.
- **Si el plazo vence:** `open` informa un aviso en su resultado. Si la ventana confirma tarde, toma su referencia igual y, si el agente ya no está, avisa como «Ventana sin agente».

### 4. Paso que reapunta `agent.sock`

`plan.AgentLinkStep{Dir, Prefer, Exclude}`, aplicado por el executor de `internal/sys/local`, anclado a la carpeta y sin seguir enlaces:
- borra los `agent-*.sock` en los que `connect()` falla;
- solo considera publicable `agent-local.sock` si existe `agent.ready`: un temporal o una carga cortada nunca se elige ni se conserva en el selector, aunque su socket viva y no se borre;
- «más reciente» es el orden de publicación, no la fecha del socket: cada publicación con `Prefer` (también la de un socket reutilizado, como el de un segundo `attach` local) se registra bajo el candado, y al retirar la vigente se elige la última registrada que siga viva;
- crea el enlace nuevo con un nombre temporal y lo renombra sobre `agent.sock`.

Lo usan:
- la sesión del agente local, al quedar listo (`Prefer=agent-local.sock`);
- la ventana local, al empezar (lo mismo);
- la última ventana local, después de detener el agente (`Exclude=agent-local.sock`);
- `open` remoto, en el target después del clonado, para limpiar;
- la sesión de publicación remota, al empezar (`Prefer=<suyo>`) y al terminar (`Exclude=<suyo>`).

Siempre corre con el candado de la carpeta del agente en el target. Ya no hay un `RemoveStep` sobre `agent.sock`: nunca se borra la publicación de otro.

### 5. Ventana remota

- La conexión de la ventana es el arranque normal del servidor del protocolo (script fijo y binario ya subido por la conexión de `attach`), con el `-R` y las opciones del ADR-0035 agregados a los argumentos de `ssh`. Sobre ella, la sesión `AgentPublish(carpeta, nombre)` espera el socket, lo publica y registra su retirada en la limpieza de sesiones del servidor, que ya corre con EOF, una señal o un error de escritura.
- Antes de conectar, la ruta `agent-<6 hex>.sock` se valida con el máximo de 107 bytes.
- El supervisor es una goroutine de la ventana en `internal/commands`. Espera la primera publicación con un plazo de 15 s. Después de conectar la terminal no escribe nada, para no ensuciar zellij. Reintenta con 1 s, el doble cada vez, y un tope de 30 s.
- Cierre con un presupuesto de 5 s desde que empieza: cierra la entrada y espera hasta 3 s; SIGTERM y hasta 1 s; SIGKILL y espera el fin del proceso. La referencia se suelta en un `defer`, pase lo que pase. Pdeathsig (Linux) en ese `ssh`, para que no sobreviva a un `kill -9` de la ventana.

### 6. Claves de los servidores Git

- **Núcleo puro** (`internal/workspace/knownhosts.go`):
  - los patrones de las URLs SSH del proyecto, sin duplicados y en orden;
  - la reescritura de cada línea que devuelve `ssh-keygen -F`, partiéndola en marcador opcional, nombres, tipo, clave y comentario: queda `[marcador] <patrón> <tipo> <clave>`;
  - el contenido de `yoby.conf`.
- **Observación en el target** (`internal/sys/local`, por el puerto): `ssh-keygen -F <patrón> -f <archivo>` sobre `known_hosts` y `known_hosts2`, si existen. Devuelve las líneas sin comentarios y los patrones sin coincidencias.
- **Plan:**
  - `ssh/` (`0700`, como `git/`) entra en la estructura de `create` y de `open`;
  - `known_hosts` y `yoby.conf` (`0644`) se escriben con pasos anclados en el mismo lugar del plan que `git/config`;
  - `lane open` solo asegura la carpeta, para no vaciar lo publicado.
- **Compose:** `readOnly(ssh/, /etc/ssh/ssh_config.d)`. Cambia el hash, así que el aviso de desactualizado y `open --recreate` cubren la migración.

### 7. Orden de implementación

Primero el target local, completo (tareas 1 y 3); después el remoto (tarea 2), que reutiliza la sesión del agente, las referencias y el paso de publicación.

## Risks / Trade-offs

- [`/etc/ssh/ssh_config.d` de la imagen deja de verse] → la imagen de `experience-v6` lo tiene vacío. Se comprueba en la tarea 3.3, y si trae algo, se avisa al usuario antes de seguir.
- [`ssh` dentro del contenedor rechaza `yoby.conf` por permisos o por dueño] → se probó con la imagen el 2026-12-22. La integración lo comprueba con `ssh -G`.
- [El terminal tarda más de 30 s en ejecutar `attach`] → la ventana conecta igual y, si el agente se detuvo, avisa. Otro `open` lo arregla.
- [Pdeathsig no existe fuera de Linux] → el host es Linux (ADR-0002). En otro sistema, el target limpia al caer la conexión.

## Migration Plan

Ningún dato se migra. Los contenedores existentes reciben el aviso de desactualizado y se recrean una vez con `open --recreate`. Sin recrear, el agente se publica igual, pero el contenedor no tiene las claves de los servidores. Para volver atrás basta el binario anterior: `ssh/`, `agent.pid` y `agent.ready` quedan sin uso.
