# Proposal

## Why

Yoby no tiene código todavía. Todo lo demás (workspaces, targets, identidades, TUI) se apoya en dos piezas: una capa de comandos con salida estructurada, compartida por el CLI y la futura TUI ([ADR-0002](../../../docs/adr/0002-lenguaje-y-runtime-del-launcher.md)), y el catálogo TOML del usuario ([ADR-0007](../../../docs/adr/0007-formato-del-catalogo.md)). Construirlas primero, sin contenedores, da una base probada antes de sumar infraestructura.

## What Changes

- Módulo Go con el binario `yoby` (estático, `CGO_ENABLED=0`).
- Capa de comandos: cada comando devuelve un resultado estructurado que el CLI muestra en texto o, con `--json`, en JSON, con códigos de salida definidos.
- `yoby init`: crea el catálogo en `~/.config/yoby/catalog/` como repositorio git nuevo, o lo clona desde una URL.
- `yoby catalog validate`: valida el formato y las referencias entre entidades.
- Lectura de `~/.config/yoby/local.toml`, fuera del repositorio.
- Commits locales automáticos de los cambios que yoby hace en el catálogo, nunca push.
- Test que impide que la futura TUI dependa de algo distinto de la capa de comandos.

## Capabilities

### New Capabilities
- `interfaz-de-comandos`: contrato común de los comandos: resultado estructurado, salida `--json`, errores y códigos de salida.
- `catalogo`: creación, estructura, formato TOML, validación de referencias, `local.toml` y commits locales del catálogo.

### Modified Capabilities

## Non-goals

- Contenedores, targets, workspaces y clonado de repositorios (H2 en adelante).
- Comandos para crear proyectos, targets o identidades.
- Comandos que hagan `pull` o `push` del catálogo.
- La TUI.

## Impact

Código nuevo: `go.mod`, `cmd/yoby/` y paquetes internos. Dependencias: un parser de TOML y uno de flags (elegidos en `design.md`, según el ADR-0002). Requiere `git` en el host personal.
