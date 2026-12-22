# Clientes de plataformas fuera de la imagen

## Why

`gh`, `gh-dash` y `glab` vienen fijados en la imagen de experiencia, y el perfil no puede redeclararlos (`profile.experience_tool`): si GitHub o GitLab cambian algo, el usuario espera una imagen nueva. Además, su sesión vive en el home del contenedor y se pierde al recrearlo, y ningún nivel de `[persist]` la separa por perfil de identidad: `user` la comparte entre identidades, y `workspace` obliga a iniciar sesión en cada workspace.

## What Changes

- **BREAKING:** la imagen de experiencia deja de incluir `gh`, `gh-dash` y `glab`. El perfil los declara en su capa de mise, con la versión fijada en `profile/mise.lock`, y los actualiza a pedido con `yoby profile lock`.
- `[persist]` admite un tercer nivel, `"identity"`: la carpeta se comparte entre los workspaces del mismo perfil de identidad en un target, y no entre perfiles distintos. Se guarda fuera de las carpetas que el contenedor monta con escritura.
- yoby no conoce a ningún cliente en particular: jira-cli, el CLI de Atlassian (`twg`) u otros se agregan igual, desde el perfil.

## Non-goals

- Un llavero (Secret Service) en el contenedor, o el del host reenviado.
- Credenciales en memoria (tmpfs) por perfil de identidad.
- Actualizar una sola herramienta del perfil sin mover las demás con versión flotante.
- Persistir carpetas fuera de las bases actuales (`~/.docker`, `~/.netrc`…): se redirigen con la variable de cada herramienta en el `[env]` del perfil.

## Capabilities

### New Capabilities

Ninguna.

### Modified Capabilities

- `experiencia`: la lista de herramientas de la imagen ya no incluye `gh`, `gh-dash` ni `glab`.
- `catalogo`: `[persist]` acepta el nivel `"identity"`.
- `workspaces`: dónde se guarda y con quién se comparte una carpeta de nivel `"identity"`.

## Impact

- `experience/mise/config.toml`, `experience/mise/mise.lock` y la etiqueta `dev.yoby.experience.tools` del Dockerfile; hace falta una versión nueva de la experiencia. El cambio `puertos` también toca `experience/Dockerfile`.
- Lectura de `[persist]` en el catálogo, y montajes y estructura de carpetas del workspace.
- Un ADR nuevo, que reemplaza en parte al de carpetas del home persistentes.
