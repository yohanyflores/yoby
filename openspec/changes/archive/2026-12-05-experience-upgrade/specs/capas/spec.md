## MODIFIED Requirements

### Requirement: Capas con un contenedor desactualizado
Si el contenedor que `yoby open` usa no tiene la imagen de la experiencia actual del workspace, yoby MUST NOT aplicar las capas, y SHALL conectar la terminal con un aviso que dice que las capas no se aplicaron y sugiere `--recreate`, además del aviso de contenedor desactualizado. Con la imagen de la experiencia del workspace, las capas SHALL aplicarse aunque no sea la experiencia actual de yoby.

#### Scenario: Contenedor con la imagen anterior
- **WHEN** el contenedor de `api-fix` está en marcha con una imagen que no es la experiencia registrada de `api-fix`, y el usuario ejecuta `yoby open api-fix`
- **THEN** el comando termina con código 0 y no ejecuta mise en el contenedor
- **AND** el resultado incluye un aviso que dice que las capas no se aplicaron y sugiere `yoby open api-fix --recreate`

#### Scenario: Experiencia anterior a la de yoby
- **WHEN** el contenedor de `api-fix` está en marcha con la experiencia registrada de `api-fix`, la `v1`, compatible, yoby trae fijada la `v2`, y el usuario ejecuta `yoby open api-fix`
- **THEN** yoby aplica las capas en el contenedor y el resultado no incluye el aviso de capas no aplicadas
