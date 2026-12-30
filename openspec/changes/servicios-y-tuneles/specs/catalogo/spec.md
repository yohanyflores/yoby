# Spec Delta

## ADDED Requirements

### Requirement: Fragmento de compose en el catálogo
`yoby catalog validate` MUST NOT interpretar `projects/<id>/services.yaml`: es un fragmento de compose, que yoby SHALL comprobar al editarlo con `project edit-services` y al usarlo.

#### Scenario: Fragmento de compose
- **WHEN** `projects/api/services.yaml` tiene una clave que yoby no admite
- **THEN** `yoby catalog validate` considera válido el catálogo, y la clave se rechaza al encender los servicios

## MODIFIED Requirements

### Requirement: Campos desconocidos
`yoby catalog validate` MUST rechazar los campos que yoby no reconoce en cualquier archivo del catálogo, indicando el archivo y el campo, para que un error de tipeo no pase inadvertido. Los archivos en formato mise (`projects/<id>/mise.toml`, `profile/config.toml` y los `mise.lock`) son la excepción: sus campos son de mise, y yoby solo exige que sean TOML válido. Tampoco interpreta `projects/<id>/services.yaml`.

#### Scenario: Campo mal escrito
- **WHEN** un workspace declara `projet = "api"` en lugar de `project`
- **THEN** la validación falla con código 3 e indica el archivo y el campo `projet`

#### Scenario: Campo propio de mise
- **WHEN** `projects/api/mise.toml` declara `[settings]` con `experimental = true`
- **THEN** `yoby catalog validate` lo considera válido
