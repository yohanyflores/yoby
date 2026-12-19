## MODIFIED Requirements

### Requirement: Revisar una importación de mise
`yoby project import-mise <proyecto> --from <workspace>` SHALL revisar el `mise.toml` de la raíz del repositorio principal del proyecto en el checkout de un workspace existente del mismo proyecto, en su target, sea la máquina actual o uno remoto. La revisión MUST NOT modificar el catálogo ni sus archivos de lock, clonar, usar Docker, cargar la configuración del repositorio en mise ni ejecutar tareas.

#### Scenario: Revisar el checkout de un workspace
- **WHEN** `api-fix` tiene como principal el repo `api`, su `mise.toml` declara `node = "22"` y `[tasks.test]`, y el usuario ejecuta `yoby project import-mise api --from api-fix`
- **THEN** el resultado identifica proyecto, workspace, repositorio, archivo y las dos altas
- **AND** el catálogo y el checkout quedan iguales

#### Scenario: Revisar el checkout de un workspace remoto
- **WHEN** `api-fix` está en el target remoto `server`, su repo principal `api` tiene un `mise.toml` que declara `node = "22"`, y el usuario ejecuta `yoby project import-mise api --from api-fix` en la laptop
- **THEN** el resultado informa el alta de `node`
- **AND** el catálogo de la laptop y el checkout de `server` quedan iguales

#### Scenario: Aplicar la importación desde un workspace remoto
- **WHEN** en ese mismo caso el catálogo todavía no registra `node` y el usuario ejecuta `yoby project import-mise api --from api-fix --yes`
- **THEN** el catálogo de la laptop registra la importación de `node` con un commit local
- **AND** el checkout de `server` queda igual

#### Scenario: Origen inválido
- **WHEN** el workspace corresponde a otro proyecto, su target es inalcanzable o no tiene un checkout principal con un `mise.toml` regular y legible
- **THEN** la revisión y la aplicación fallan con código 1 indicando el origen y el motivo
- **AND** no modifican el catálogo ni el checkout
