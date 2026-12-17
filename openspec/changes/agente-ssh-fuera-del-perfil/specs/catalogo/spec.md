## MODIFIED Requirements

### Requirement: Identificadores reservados de los agentes
`yoby catalog validate` MUST rechazar, con código 3, un agente propio cuyo identificador sea el de un agente incorporado o el de una carpeta que yoby usa o usó junto a las de los agentes: `bin` y `runtimes` (en `user/agents/`) y `agent` (la carpeta vieja del agente SSH en `user/identities/<perfil>/`).

#### Scenario: Identificador de un agente incorporado
- **WHEN** existe `agents/claude.toml`
- **THEN** la validación falla con código 3 e indica `agents/claude.toml` y que `claude` es un agente incorporado

#### Scenario: Identificador de una carpeta de yoby
- **WHEN** existe `agents/bin.toml`
- **THEN** la validación falla con código 3 e indica `agents/bin.toml` y que `bin` es una carpeta de yoby
