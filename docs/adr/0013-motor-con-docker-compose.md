# ADR-0013: Motor de ejecución con Docker Compose

- **Estado:** Aceptado · Reemplazado en parte por [ADR-0018](./0018-experiencia-de-cada-workspace.md)
- **Fecha:** 2026-11-30

## Contexto

El [ADR-0003](./0003-arquitectura-base-y-motor-de-ejecucion.md) eligió el CLI de devcontainer en el target como motor, por tres capacidades que no queríamos reimplementar: el ajuste de UID, los hooks y el ciclo de vida. Desde entonces, la imagen de experiencia es nuestra, opinada y fija, y no tiene que adaptarse a todos los ambientes. En H2b, el CLI costó caro: Node y el CLI fijados en cada target ([ADR-0012](./0012-runtime-del-target.md)), unos 50 MB en el primer `open`, y una imagen derivada `vsc-…-uid` por workspace, aunque el UID coincida, que nadie borra. Además, los servicios auxiliares del [ADR-0001](./0001-proposito-y-alcance.md) ya se declaran como compose, y el tab de control quiere iniciarlos y detenerlos por separado.

## Opciones Consideradas

1. **Seguir con el CLI de devcontainer** — Ya funciona / runtime en cada target, imágenes derivadas, y un motor pensado para adaptarse a configuraciones ajenas que yoby nunca lee.
2. **Docker directo (`docker create`, `start`, `exec`)** — Sin dependencias extra / los servicios de H7 necesitarían otro ciclo de vida y una red que yoby tendría que coordinar a mano.
3. **Docker Compose solo cuando hay servicios** — Compose solo donde hace falta / dos caminos distintos para el mismo workspace, según tenga servicios o no.
4. **Docker Compose siempre** — Un solo ciclo de vida, el estado de todo en una consulta, red común y control por servicio / el target necesita el plugin de compose.

## Decisión

Elegimos la **opción 4**. Reemplaza la parte de motor y las dependencias del target del ADR-0003, todo el ADR-0012, y lo que el [ADR-0004](./0004-persistencia-y-montaje.md) dice de `user/runtime/` y del contenido de `.yoby/`. El resto de esos ADRs sigue vigente.

- **Un proyecto de compose por workspace**, llamado `yoby-<UID del usuario del target>-<ws>`. El UID evita choques entre usuarios del mismo servidor. El contenedor de la experiencia es un servicio del proyecto, aunque sea el único; los servicios de H7 se suman al mismo proyecto.
- **Configuración generada:** yoby escribe el proyecto en `.yoby/compose.json`, en JSON, y nunca lee la configuración de compose ni de devcontainer de los repositorios. La configuración es literal: yoby escapa cada `$` como `$$` y pasa un archivo de entorno propio y vacío, para que compose no interpole variables ni cargue un `.env` implícito. Las carpetas montadas nunca las crea compose.
- **El contenedor sigue identificado por las etiquetas** `yoby.workspace`, `yoby.project` y `yoby.owner` (ADR-0003), además de las que pone compose. El contenedor de un workspace es el de su proyecto de compose (`com.docker.compose.project`); yoby no mira ningún contenedor fuera de ese proyecto.
- **Contenedor desactualizado:** la etiqueta `yoby.config` lleva el SHA-256 de la configuración generada, calculado sin esa etiqueta. Un contenedor está desactualizado si su imagen no es la imagen de experiencia actual o si su `yoby.config` difiere del de la configuración recién generada.
- **Contrato entre yoby y la imagen de experiencia:**
  - La imagen declara la versión del contrato que cumple con la etiqueta `dev.yoby.experience.contract`. Yoby comprueba esa versión antes de modificar nada, y rechaza una imagen que no la declare o que declare otra.
  - El contenedor arranca como root con el *entrypoint* de la imagen, que recibe el UID y el GID del usuario del target por las variables `YOBY_UID` y `YOBY_GID`. El entrypoint ajusta el usuario `yoby` a esos valores y le da la propiedad del home y de los padres de los puntos de montaje, sin tocar nunca un punto de montaje ni lo que hay dentro.
  - Al terminar el ajuste, el entrypoint crea `/run/yoby/ready`, y la configuración generada declara un *healthcheck* sobre esa marca. Un contenedor está listo cuando está en marcha y su *healthcheck* pasa. Yoby solo ejecuta procesos en un contenedor listo.
  - Los procesos del usuario los lanza yoby con `docker exec --user yoby`. Nunca se construye una imagen derivada.
- **Dependencias del target:** SSH, Docker con el plugin de compose, y git. El *healthcheck* usa `start_interval`, así que hacen falta Docker Engine 25 y compose v2.24.0 o posteriores. Yoby no instala ningún runtime en el target para levantar contenedores, y `user/runtime/` deja de usarse.
- **Binarios del sistema:** yoby invoca `docker` y `docker compose` con `os/exec`, nunca el SDK (ADR-0002).

## Consecuencias

- **Positivas:** Un target queda listo sin descargar nada, y H4 no tiene que llevar un runtime a cada servidor. Ninguna imagen por workspace. Detener, arrancar, recrear y consultar el workspace son operaciones de compose sobre un solo proyecto, que ya sirve para los servicios de H7.
- **Negativas / Trade-offs:** El ajuste de UID, que antes resolvía el CLI, ahora es código nuestro en la imagen, y tiene que cuidar no recorrer las carpetas montadas. El contenedor arranca como root para poder ajustar el usuario. Los contenedores creados con el CLI de devcontainer no se reutilizan ni se detectan: hay que reconstruir la imagen con el contrato nuevo, y los que queden se borran a mano. Cambiar el contrato de la imagen exige subir su versión. El target necesita el plugin de compose, que viene con las instalaciones habituales de Docker.
