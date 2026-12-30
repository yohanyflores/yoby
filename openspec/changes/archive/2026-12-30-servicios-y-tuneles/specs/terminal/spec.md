# Spec Delta

## ADDED Requirements

### Requirement: Recrear en la misma ventana
En Hyprland, `yoby open <ws> --recreate` SHALL seguir en la ventana de kitty del workspace que quedó solo con el tab `control`, porque el del workspace se fue con su contenedor: SHALL abrirle ese tab y enfocarla, sin abrir otra. Con `--new-window`, o si no queda una ventana así, SHALL abrir una nueva.

#### Scenario: Recrear con el control abierto
- **WHEN** en Hyprland la ventana de `api-fix` tiene el control y el workspace, y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** esa ventana queda enfocada, con el mismo control y un tab nuevo del workspace, y no se abre otra

#### Scenario: Recrear sin el control
- **WHEN** la ventana de `api-fix` tiene solo el workspace y el usuario ejecuta `yoby open api-fix --recreate`
- **THEN** se abre una ventana nueva
