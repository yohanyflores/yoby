## MODIFIED Requirements

### Requirement: Herramientas de la experiencia
La imagen SHALL incluir las herramientas de la experiencia, cuyos comandos enumera el escenario, fijadas por versión y checksum para `linux/amd64` y `linux/arm64`. Harlequin MUST incluir sus adaptadores de PostgreSQL y MySQL.

#### Scenario: Herramientas en el PATH
- **WHEN** el usuario abre un panel nuevo en la sesión del workspace
- **THEN** `nvim`, `micro`, `fish`, `rg`, `fd`, `fzf`, `bat`, `eza`, `jq`, `yq`, `delta`, `difft`, `yazi`, `lazygit`, `starship`, `zoxide`, `atuin`, `direnv`, `just`, `shfmt`, `shellcheck`, `xh`, `gum`, `glow`, `gomplate`, `resvg`, `ast-grep`, `gitleaks`, `watchexec`, `btop`, `hyperfine`, `hurl`, `slumber`, `atac`, `lazysql`, `csvlens`, `jnv`, `fx`, `lnav`, `dua`, `posting` y `harlequin` están en su `PATH`

## ADDED Requirements

### Requirement: Clientes de plataformas fuera de la imagen
La imagen MUST NOT incluir clientes de plataformas (`gh`, `gh-dash`, `glab`), ni declararlos entre sus herramientas. El perfil SHALL poder declararlos en su capa de mise sin que `yoby open` falle con `profile.experience_tool`.

#### Scenario: Perfil sin clientes de plataformas
- **WHEN** el workspace usa la experiencia nueva, ni el perfil ni el proyecto declaran `gh`, `gh-dash` o `glab`, y el usuario abre un panel nuevo en la sesión del workspace
- **THEN** `gh`, `gh-dash` y `glab` no están en su `PATH`

#### Scenario: Perfil que declara gh
- **WHEN** `api-fix` usa la experiencia nueva, el proyecto no declara `gh`, `profile/config.toml` declara `gh = "latest"`, `profile/mise.lock` lo fija, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 y `gh --version` muestra la versión fijada en `profile/mise.lock`
