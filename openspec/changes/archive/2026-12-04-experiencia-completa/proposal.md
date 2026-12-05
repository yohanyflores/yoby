# Proposal

## Why

La imagen de experiencia solo trae bash, git, ssh, zellij y mise, no tiene agentes de código y existe solo si cada usuario la construye. La regla de dotfiles del ADR-0005 (`block`) no existe en mise 2026.12.1 y choca con un perfil que reemplaza esos archivos. Las lanes (L1) necesitan agentes y herramientas en el workspace.

## What Changes

- La imagen trae las herramientas de la experiencia fijadas con un lockfile de mise, lo básico del sistema, `python3` y las TUIs acordadas.
- GitHub publica la imagen en GHCR (amd64 y arm64): canal `main` con cada merge y versiones `experience-vN`. yoby usa la suya por digest y la descarga si falta; `local.toml` elige `main` o `local`.
- `yoby agent install|upgrade|list`: agentes con su instalador oficial en `user/agents/`, montados en solo lectura, sin autoactualización y con sesión por perfil. El catálogo acepta agentes propios.
- La experiencia configura la shell en `/etc` y sus defaults con `merge = "missing"`; yoby rechaza dotfiles del perfil que chocan.
- **BREAKING:** el contrato de la imagen sube a `3`.

## Capabilities

### New Capabilities
- `agentes`: instalación, actualización, uso, sesión y definiciones de los agentes de código.

### Modified Capabilities
- `experiencia`: herramientas, publicación, canales y dotfiles de la imagen.
- `capas`: validación de los dotfiles del perfil.
- `workspaces`: estructura, montajes y descarga de la imagen.
- `catalogo`: definiciones de agentes y canal en `local.toml`.

## Non-goals

- El sexto agente y medir su eficiencia (después de H3b).
- Verificar la attestation desde yoby y `experience upgrade` (H3c).
- Agentes en targets remotos (H4); varios perfiles por workspace (H5).

## Impact

`experience/`, `.github/workflows/`, `internal/{experience,config,catalog,agent,workspace,commands,plan,sys}` y el CLI. ADR-0015 (agentes) y ADR-0016 (publicación y dotfiles, reemplaza en parte al ADR-0005); las lanes pasan al ADR-0017.
