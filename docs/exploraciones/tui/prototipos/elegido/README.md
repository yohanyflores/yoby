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
| trabajo | workspaces | repositorios, cuentas, experiencia, puertos, inbox, ajustes | servicios en marcha, estado de los agentes |
| trabajo | proyectos | repositorios, workspaces, herramientas | servicios y túneles declarados, tareas |
| máquinas | servidores | conexión, workspaces | |
| máquinas | agentes | cuentas, workspaces | |
| tuyo | identidades | llaves, proyectos | |
| tuyo | perfil | herramientas, dotfiles y carpetas persistentes | |

Todas usan las mismas teclas: `enter` entra, `esc` vuelve, `n` crea, `e` edita, `/` busca, `J K` cambia de entidad, y `→` entra en la ficha y recorre sus pestañas (`←` vuelve). En el día a día es igual: `→` convierte la vista previa en la ficha, sin pasar a administrar. Lo que corta o borra va en `espacio`.

Quedan en el CLI los comandos que actúan sobre archivos o rutas señaladas (`send`, `receive`, `view`), `init`, y las lanes, que están en pausa.

Capturas, en `../../capturas/`: [día a día](../../capturas/elegido-dia.png), [espacio](../../capturas/elegido-espacio.png), [filtrar en espacio](../../capturas/elegido-espacio-filtro.png), [cuentas](../../capturas/elegido-cuentas.png), [experiencia](../../capturas/elegido-experiencia.png), [workspaces de un proyecto](../../capturas/elegido-proyecto.png), [primer workspace](../../capturas/elegido-primer-workspace.png), [agentes](../../capturas/elegido-agentes.png), [entidades](../../capturas/elegido-entidades.png), [ficha](../../capturas/elegido-ficha.png), [puertos](../../capturas/elegido-puertos.png), [80×24](../../capturas/elegido-80x24.png), [agentes a 80×24](../../capturas/elegido-80x24-agentes.png).

## Qué existe hoy en yoby

| Lo que muestra | Comando |
| :--- | :--- |
| Workspaces: listar, crear, abrir, apagar, borrar, ajustes | Existe |
| Proyectos: listar, crear, labels e ícono | Existe |
| Cuentas: listar, usar, guardar, agregar | Existe (`agent account`), nombrando un workspace |
| Agentes: listar, instalar, actualizar | Existe. La última versión disponible no se conoce hasta actualizar, por eso no se muestra |
| Experiencia: revisar, actualizar, volver atrás | Existe (`experience upgrade` y `rollback`) |
| Puertos: listar y reenviar; inbox: listar y limpiar | Existe. `forward` corre en primer plano: el manager tendría que sostenerlo |
| Herramientas: fijar las del proyecto y las del perfil, e importar del repositorio; revisar el catálogo | Existe |
| Perfil: ver herramientas, dotfiles y carpetas | Falta un comando que lo liste |
| Proyectos: editar repositorios e identidades, y borrar | Falta |
| Servidores e identidades: listar, editar y borrar; probar la conexión | Falta |
| Último uso, trabajo sin subir y ventana abierta en la lista | Falta |
| Avance de `open` y `create` por pasos | Falta; hoy informan texto |
