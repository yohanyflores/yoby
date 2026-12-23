# Elegido: lo que el usuario tomó de cada versión

> Prueba desechable, con datos falsos. Ver la [exploración](../../README.md).

```sh
go run .
go run . dump "j c" 120 30   # imprime la pantalla tras esas teclas
go test .
```

| De dónde | Qué |
| :--- | :--- |
| [Mezclas](../mezclas/README.md), A | El **día a día**: encendidos y últimos, con vista previa |
| [Mezclas](../mezclas/README.md), B | **Administrar**: entidades, lista y detalle con pestañas |
| Prueba 5 | `p` va al proyecto del workspace elegido; `enter` en un proyecto vacío propone crear su primer workspace; `esc` desanda el camino |
| Modelo C | Escribir para filtrar en el menú de `espacio` |
| Modelos | Las **cuentas de los agentes** y las **actualizaciones de la experiencia** |

Y se agregó:

- **`espacio` encuentra cualquier cosa por su nombre:** `fact` lleva al proyecto `facturas`. Si se escribe la tecla de una acción, esa queda primera (`espacio d ⏎`).
- **`c` cambia de cuenta desde el día a día,** y dice antes en qué otros workspaces cambia.
- **Lo que se lista en un detalle se puede usar:** abrir un workspace desde su proyecto o servidor, ir a un proyecto desde su identidad.
- **El ícono del proyecto en las listas,** en dos celdas, en vez del cuadrito de color. Sin gráficos (por ejemplo, dentro de zellij) queda el cuadrito.
- **De a varios:** actualizar la experiencia de todos y apagar todos los encendidos. Con una label elegida, solo los de esa label.

## Dónde va cada cosa

El panel de la izquierda tiene **solo lo que tiene vida propia**, en tres grupos y sin números: la cantidad va en la lista que la cuenta (`2 de 7`). Lo que es de un workspace o de un proyecto es una pestaña suya, y una operación es una acción en `espacio`. Así, una función nueva casi nunca agrega una fila al panel.

| Grupo | Entidad | Pestañas | Por venir |
| :--- | :--- | :--- | :--- |
| trabajo | workspaces | repos, cuentas, experiencia, red, inbox, ajustes | servicios y túneles en marcha, en red |
| trabajo | proyectos | repos, workspaces, herramientas | servicios y túneles declarados, tareas |
| máquinas | servidores | conexión, workspaces | |
| máquinas | agentes | cuentas, workspaces | |
| tuyo | identidades | llaves, proyectos | |
| tuyo | perfil | herramientas, dotfiles y carpetas persistentes | |

Un workspace tiene como mucho **seis pestañas**: lo nuevo entra en una que ya existe. Lo que pide atención sin entrar (un agente que espera, un túnel a producción) es una señal en la lista, como `!` y `↑`.

Todas usan las mismas teclas: `enter` entra, `esc` vuelve, `n` crea, `e` edita, `/` busca, `J K` cambia de entidad, y `→` entra en la ficha y recorre sus pestañas (`←` vuelve). En el día a día es igual: `→` convierte la vista previa en la ficha, sin pasar a administrar. Lo que corta o borra va en `espacio`.

Quedan en el CLI los comandos que actúan sobre archivos o rutas señaladas (`send`, `receive`, `view`), `init`, y las lanes, que están en pausa.

Capturas, en `../../capturas/`: [día a día](../../capturas/elegido-dia.png), [espacio](../../capturas/elegido-espacio.png), [filtrar en espacio](../../capturas/elegido-espacio-filtro.png), [cuentas](../../capturas/elegido-cuentas.png), [experiencia](../../capturas/elegido-experiencia.png), [workspaces de un proyecto](../../capturas/elegido-proyecto.png), [primer workspace](../../capturas/elegido-primer-workspace.png), [agentes](../../capturas/elegido-agentes.png), [entidades](../../capturas/elegido-entidades.png), [ficha](../../capturas/elegido-ficha.png), [puertos](../../capturas/elegido-puertos.png), [balance de una acción de a varios](../../capturas/elegido-balance.png), [limpiar el inbox](../../capturas/elegido-inbox.png), [editar un proyecto](../../capturas/elegido-editar-proyecto.png), [workspaces al administrar](../../capturas/elegido-workspaces.png), [80×24](../../capturas/elegido-80x24.png), [agentes a 80×24](../../capturas/elegido-80x24-agentes.png).

## Qué existe hoy en yoby

Revisado por Codex contra `internal/commands` y las specs.

| Lo que muestra | Hoy |
| :--- | :--- |
| Workspaces: listar, crear, abrir, apagar, borrar, ajustes | Existe. `workspace list` espera a todos los servidores |
| Proyectos: listar, crear, y editar labels e ícono | Existe. `project edit --label` reemplaza todas: hay que conservar las que el filtro oculta |
| Cuentas: listar, usar, guardar, agregar | Existe, siempre a través de un workspace. A quién más afecta un cambio se sabe después de hacerlo |
| Agentes: listar, instalar, actualizar | Existe, por servidor. La última versión no se conoce hasta actualizar, por eso no se muestra |
| Experiencia: revisar, actualizar, volver atrás | Existe. La marca `↑` pide una consulta liviana: la revisión completa puede descargar imágenes |
| Inbox: listar y limpiar | Existe |
| Puertos: listar y reenviar | Existe. No dice qué proceso escucha, y `forward` corre en primer plano: el manager tendría que sostenerlo |
| Fijar herramientas del proyecto y del perfil; revisar el catálogo | Existe |
| Importar herramientas del repositorio | Existe, pero necesita un workspace y revisar antes de aplicar |
| Última apertura; ventana abierta y volver a ella; rama y trabajo sin subir en la lista | Falta |
| Servidores e identidades: listar, editar y borrar; alias de SSH; probar la conexión | Falta. `target add` e `identity add` existen |
| Proyectos: editar repositorios e identidades, y borrar | Falta |
| Perfil: ver herramientas, dotfiles y carpetas | Falta |
| Avance de `open` y `create` por pasos | Falta; `open` informa texto |

El orden en que se construye está en la [respuesta a las revisiones](revision-respuesta.md).
