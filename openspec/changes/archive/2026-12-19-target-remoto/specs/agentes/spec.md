## ADDED Requirements

### Requirement: Target de los comandos de agentes
`yoby agent list`, `install` y `upgrade` SHALL operar sobre el target que indica `--target <id>`, la máquina actual o uno remoto, y sin la opción, sobre la máquina actual. Un target que no existe en el catálogo MUST fallar con código 1 y `target.not_found` sin modificar nada; uno inalcanzable, con `target.unreachable`.

#### Scenario: Instalar en un servidor
- **WHEN** `server` es un target remoto y el usuario ejecuta `yoby agent install claude --target server`
- **THEN** `claude` queda instalado en `user/agents/` de la raíz de `server` y la instalación de la máquina actual no cambió

#### Scenario: Listar los agentes de un servidor
- **WHEN** `claude` está instalado en `server` y no en la máquina actual, y el usuario ejecuta `yoby agent list --target server --json`
- **THEN** el resultado muestra la versión de `claude` instalada en `server`

#### Scenario: Target desconocido
- **WHEN** no existe `targets/nada.toml` y el usuario ejecuta `yoby agent install claude --target nada`
- **THEN** el comando falla con código 1, `error.code` vale `target.not_found` y no se instala nada

## MODIFIED Requirements

### Requirement: Agentes incorporados
yoby SHALL traer definidos los agentes `claude` (Claude Code), `codex` (Codex CLI), `agy` (Antigravity CLI), `opencode` (OpenCode) y `pi` (Pi). `yoby agent list` SHALL listar cada agente definido, de yoby o del catálogo, con su origen y la versión instalada en el target de la operación, o que no está instalado, sin ejecutar Docker. Necesita el catálogo y `local.toml` válidos y, sin `--target`, la máquina actual declarada (`target.not_declared`).

#### Scenario: Lista inicial
- **WHEN** ningún agente está instalado y el usuario ejecuta `yoby agent list --json`
- **THEN** el resultado incluye `claude`, `codex`, `agy`, `opencode` y `pi`, cada uno con origen `yoby` y sin versión instalada

### Requirement: Instalar agentes
`yoby agent install <agente>...` SHALL instalar cada agente con su instalador oficial, en su última versión, dentro de `user/agents/` del target de la operación. Un agente ya instalado MUST NOT cambiar: el resultado lo informa y sugiere `yoby agent upgrade`.

#### Scenario: Instalar Claude Code
- **WHEN** el usuario ejecuta `yoby agent install claude --json`
- **THEN** el comando termina con código 0, el resultado informa `claude` como instalado con su versión, y `yoby agent list` muestra esa versión

#### Scenario: Agente ya instalado
- **WHEN** `claude` está instalado y el usuario ejecuta `yoby agent install claude`
- **THEN** el comando termina con código 0 sin ejecutar Docker, la instalación no cambia y el resultado sugiere `yoby agent upgrade claude`

### Requirement: Comprobaciones antes de instalar agentes
`yoby agent install` y `yoby agent upgrade` MUST comprobar, antes de modificar nada y en este orden: catálogo y `local.toml` válidos, el target (`--target` o la máquina actual declarada, `target.not_declared`), que cada agente pedido está definido (`agent.not_found`) y, en `upgrade`, instalado (`agent.not_installed`), y los permisos de la raíz.

#### Scenario: Agente desconocido
- **WHEN** el usuario ejecuta `yoby agent install nada`
- **THEN** el comando falla con código 1, `error.code` vale `agent.not_found`, no se ejecuta Docker y no se instala nada

