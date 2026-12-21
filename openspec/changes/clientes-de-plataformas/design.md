# Design

## Context

Las decisiones durables están en el [ADR-0032](../../../docs/adr/0032-clientes-de-plataformas-y-sesion-por-identidad.md): los clientes de plataformas salen de la imagen y `[persist]` suma el nivel `identity`. Este documento solo fija cómo se implementa y en qué orden se migra.

Estado actual:

- `catalog.ParsePersistDir` acepta los niveles `user` y `workspace`, y `workspace.PersistSource` elige entre `user/home/` y `workspaces/<id>/home/`.
- `addUserDirs` crea las carpetas de `user/` con `0700`, y `addWorkspaceStructure` crea cada carpeta persistente como punto de montaje.
- `user/identities/<perfil>/` se monta entera con escritura, y `internal/workspace/mount_rule_test.go` comprueba que ninguna fuente de montaje quede dentro de una carpeta montada con escritura.
- La imagen fijada es `experience-v4`. `gh`, `gh-dash` y `glab` están en `experience/mise/config.toml`, en `mise.lock`, en la etiqueta `dev.yoby.experience.tools` y en la lista de `internal/cli/testdata/integration-open/experiencia.txtar`.

## Goals / Non-Goals

**Goals:**

- Que el nivel `identity` reuse el mismo camino que los otros dos: validar, crear la carpeta, montarla y avisar si el contenedor quedó desactualizado.
- Sacar los tres clientes de la imagen en una versión nueva de la experiencia.

**Non-Goals:**

- Nada que yoby sepa de `gh`, `glab`, jira-cli o `twg`: ni envoltorios ni variables.
- Cambiar el aviso de `profile.experience_tool` para sugerir `experience upgrade`.

## Decisions

- **`PersistSource` recibe el perfil de identidad** y, con el nivel `identity`, devuelve la ubicación que fija el ADR-0032. Las dos llamadas, la estructura en `open.go` y los montajes en `compose.go`, ya tienen el perfil del workspace. Se descartó guardar el perfil dentro de `PersistDir`, porque es un dato del workspace y no del catálogo del perfil.
- **`addUserDirs` crea las carpetas madre del nivel `identity` con `0700`,** igual que hace con `user/home/`.
- **Un caso nuevo en `mount_rule_test.go`** con una carpeta `identity`, para que el test falle si alguien la mueve a `user/identities/<perfil>/`.
- **El hash de compose** ya incluye los montajes, así que el aviso de contenedor desactualizado sale solo, sin código nuevo.
- **La experiencia:** quitar las tres herramientas, y las entradas de `glab` y `gh-dash` en `[tool_alias]`, de `experience/mise/config.toml`; regenerar `mise.lock` con `experience/lock.sh`; actualizar la etiqueta y la lista del txtar. El test que exige que la etiqueta coincida con la configuración lo verifica.

## Risks / Trade-offs

- [Volver a `experience-v4` con un perfil que ya declara `gh`] → la revisión de `experience rollback` informa el choque `profile.experience_tool` y `--yes` no aplica nada. Es lo que el spec ya promete; se anota en el roadmap como paso del usuario.
- [Un workspace con la experiencia vieja y `gh` en el perfil] → `open` falla con `profile.experience_tool`. El orden de migración lo evita.
- [El cambio `puertos` también toca `experience/Dockerfile` y está sin commitear en `main`] → implementar este cambio después de que `puertos` esté commiteado, para no mezclar sus diffs.

## Migration Plan

1. Implementar el código y la experiencia en este cambio; los tests en verde.
2. El usuario publica `experience-v5`, integra el PR que fija su digest en `internal/experience/published.go` y usa el yoby resultante.
3. En cada target, el usuario revisa con `yoby experience upgrade` y aplica con `yoby experience upgrade --yes`. Sin `--yes` solo se muestra la revisión, y `open --recreate` no cambia la experiencia registrada.
4. Recién entonces declara en su perfil los clientes que usa y sus carpetas `identity`, y corre `yoby profile lock` y `yoby open <ws> --recreate`. Antes del paso 3, declarar `gh` hace fallar `open` con `profile.experience_tool`.
5. Inicia sesión una vez por perfil de identidad y por target, y comprueba que la sesión se comparte y sobrevive a recrear.
