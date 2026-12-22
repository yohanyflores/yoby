## MODIFIED Requirements

### Requirement: Referencias de local.toml
`yoby catalog validate` SHALL rechazar un `this_target` que no sea un target del catálogo y una tabla `[identities.<id>]` cuya identidad no exista, indicando `local.toml` y la referencia rota. Una tabla `[interaction.workspaces.<ws>]` cuyo workspace no exista MUST NOT ser un error en ningún comando: SHALL ignorarse, porque el workspace pudo borrarse, también desde otro host.

#### Scenario: Máquina actual inexistente
- **WHEN** `local.toml` declara `this_target = "laptop"` y no existe `targets/laptop.toml`
- **THEN** la validación falla con código 1 e indica `local.toml` y la referencia `laptop`

#### Scenario: Workspace inexistente
- **WHEN** `local.toml` declara `[interaction.workspaces.viejo]` y no existe `workspaces/viejo.toml`
- **THEN** `yoby catalog validate` lo considera válido, y `yoby open api-fix` no falla por esa tabla
