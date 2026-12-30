## MODIFIED Requirements

### Requirement: Rutas señaladas
En `yoby view`, y en `yoby receive` con `--from-pane` o `--from-clipboard`, una ruta señalada SHALL resolverse en el contenedor. Una ruta absoluta se usa tal cual. Una relativa se busca en la carpeta del panel con foco del único cliente de la sesión, si lo hay y no es una lane: si ahí es un archivo regular, se usa ese. Si no, se busca dentro de cada repositorio del workspace. La excepción es `yoby receive` lanzado desde el tab de un worktree enfocado: ahí una ruta relativa MUST fallar con código 1 y `path.ambiguous`, pidiendo la ruta absoluta, sin buscar en la copia principal.

#### Scenario: Relativa a la carpeta del panel
- **WHEN** el panel con foco está en `/workspace/repositories/api` y el usuario ejecuta `yoby view internal/x.go`
- **THEN** se abre `/workspace/repositories/api/internal/x.go`

#### Scenario: Relativa encontrada en un repositorio
- **WHEN** el panel con foco está en `/workspace` y solo el repositorio `api` tiene `internal/x.go`
- **THEN** `yoby view internal/x.go` abre `/workspace/repositories/api/internal/x.go`

#### Scenario: La carpeta del panel gana a los repositorios
- **WHEN** el panel con foco está en `/workspace/repositories/api`, y `api` y `web` tienen `README.md`
- **THEN** `yoby view README.md` abre `/workspace/repositories/api/README.md`

#### Scenario: Relativa desde el tab de un worktree
- **WHEN** el usuario está en el tab `fix-login`, `worktrees/fix-login/api/informe.pdf` y `repositories/api/informe.pdf` existen, y el atajo lanza `yoby receive --from-pane` con `informe.pdf` señalado
- **THEN** el comando falla con código 1 y `path.ambiguous`, y no trae ningún archivo

#### Scenario: Absoluta desde el tab de un worktree
- **WHEN** el usuario está en el tab `fix-login` y el atajo lanza `yoby receive --from-clipboard` con `/workspace/worktrees/fix-login/api/informe.pdf` copiado
- **THEN** trae ese archivo

#### Scenario: Relativa del portapapeles desde el tab de un worktree
- **WHEN** el usuario está en el tab `fix-login`, `worktrees/fix-login/api/informe.pdf` y `repositories/api/informe.pdf` existen, y el atajo lanza `yoby receive --from-clipboard` con `informe.pdf` copiado
- **THEN** el comando falla con código 1 y `path.ambiguous`, y no trae ningún archivo

### Requirement: Reenviar en la ventana del workspace
`yoby forward --window <puerto>[:<local>]…` SHALL abrir el reenvío en la ventana del workspace y terminar con código 0 en cuanto lo abrió ([ADR-0043](../../../docs/adr/0043-reenvios-en-la-ventana-del-workspace.md), [ADR-0045](../../../docs/adr/0045-control-del-workspace.md)):
- con kitty, en un panel titulado `reenvío <puertos>` dentro de la pestaña `🔌 reenvíos` de la ventana del workspace, que agrupa todos sus reenvíos y se abre con el primero; si ese panel ya existe, SHALL enfocarlo en vez de abrir otro, y MUST NOT abrir una pestaña por reenvío;
- un puerto pedido que ya tiene un reenvío vivo en este host MUST NOT lanzarse otra vez: se lanzan solo los demás, y si no queda ninguno, SHALL enfocar el panel del reenvío vivo, si lo encuentra, y decir dónde se reenvía, sin afirmar que enfocó un panel que no encontró; pedirlo con otro puerto local SHALL fallar con `forward.already_forwarded`;
- con ghostty, en una ventana aparte con la clase de la ventana del workspace, que MUST NOT contar como su ventana principal.

Para eso, `yoby open` SHALL lanzar la ventana de kitty con un socket de control remoto propio. Si la ventana del workspace no está abierta o no tiene ese socket, `--window` con kitty SHALL fallar con `forward.no_window` cuando tiene que abrir un reenvío, y pedir que se abra, o se reabra, con `yoby open`; si todos los pedidos ya se reenvían, SHALL decir dónde, sin fallar. Un `yoby forward` de un puerto que otro `forward` de este host ya reenvía SHALL fallar con `forward.already_forwarded`, sin tocar el registro del primero.

El reenvío corre como `yoby forward` y SHALL volver a empezar solo si termina con error, tras unos segundos y con los mismos puertos locales, hasta que el usuario lo corte con Ctrl+C o cierre su panel o la ventana. El workspace, la terminal y los errores de uso se resuelven como en `forward` y en `open`, antes de abrir nada. `--window` con `--list` o con `--json` MUST fallar con código 2 y `cli.usage`.

#### Scenario: Reenvío en una pestaña
- **WHEN** la ventana de `api-fix` está abierta en kitty, y el usuario ejecuta `yoby forward --window --workspace api-fix 5173`
- **THEN** la ventana de `api-fix` tiene la pestaña `🔌 reenvíos` con un panel `reenvío 5173` que reenvía el 5173, y el comando termina con código 0

#### Scenario: Dos reenvíos
- **WHEN** la pestaña `🔌 reenvíos` de `api-fix` tiene el panel `reenvío 5173`, y el usuario ejecuta `yoby forward --window --workspace api-fix 8000`
- **THEN** la misma pestaña suma un panel `reenvío 8000`, y la ventana no tiene otra pestaña de reenvíos

#### Scenario: Pedirlo otra vez
- **WHEN** el panel `reenvío 5173` de `api-fix` ya existe, y el usuario vuelve a ejecutar `yoby forward --window --workspace api-fix 5173`
- **THEN** yoby enfoca ese panel y no abre otro

#### Scenario: Uno vivo y uno nuevo
- **WHEN** un `forward` reenvía el 8000 de `api-fix` en el 8001, y el usuario ejecuta `yoby forward --window --workspace api-fix 8000 5173`
- **THEN** yoby abre un panel solo para el 5173, dice que el 8000 ya se reenviaba en `127.0.0.1:8001`, y el registro del 8000 sigue siendo del primer `forward`

#### Scenario: Sin la ventana del workspace
- **WHEN** la ventana de `api-fix` no está abierta, la terminal es kitty, y el usuario ejecuta `yoby forward --window --workspace api-fix 5173`
- **THEN** el comando falla con `forward.no_window`, sin abrir nada, y dice que se abra con `yoby open api-fix`

#### Scenario: El reenvío se cae
- **WHEN** el panel reenvía el 5173 en el puerto local 5173, y el contenedor de `api-fix` se detiene
- **THEN** el panel muestra el error y vuelve a intentar cada pocos segundos, y cuando el contenedor vuelve, reenvía otra vez en el puerto local 5173

#### Scenario: Puerto mal escrito
- **WHEN** el usuario ejecuta `yoby forward --window 70000`
- **THEN** el comando falla con código 2 y `forward.invalid_port`, sin abrir nada

### Requirement: Reenvíos vivos
Cada `yoby forward` SHALL registrar, al quedar listo, cada puerto que reenvía con su puerto local, su PID y su estado (listo, o reintentando mientras `--keep` espera), y SHALL borrar el registro al terminar ([ADR-0044](../../../docs/adr/0044-puertos-del-workspace.md)). Un puerto sin puerto local en la línea de comandos SHALL usar el `local` de su configuración efectiva, como si se hubiera escrito `<puerto>:<local>`.

`yoby forward --list` SHALL listar la unión de los puertos que escuchan, los reenviados y los configurados, cada uno con su alcance (o que no escucha), su configuración efectiva y, si está reenviado, su dirección local y su estado. `yoby forward --stop <puerto>` SHALL terminar el reenvío vivo de ese puerto, y `yoby forward --open <puerto>` SHALL abrir `http://127.0.0.1:<local>` en el navegador; sin un reenvío vivo de ese puerto, los dos SHALL fallar con `forward.not_forwarded`. Un registro de un proceso que ya no existe, o que no es un `yoby forward`, SHALL descartarse.

#### Scenario: Usar el puerto local configurado
- **WHEN** el 5173 de `api` tiene `local = 9000`, y el usuario ejecuta `yoby forward --workspace api 5173`
- **THEN** el reenvío escucha en `127.0.0.1:9000`, y si ese puerto está ocupado, falla y lo dice

#### Scenario: Ver un reenvío vivo
- **WHEN** un panel reenvía el 5173 de `api` en el 5174, y el usuario ejecuta `yoby forward --list --workspace api`
- **THEN** el 5173 figura reenviado a `127.0.0.1:5174` y listo

#### Scenario: Cortar un reenvío
- **WHEN** un panel reenvía el 5173 de `api` con `--keep`, y el usuario ejecuta `yoby forward --stop --workspace api 5173`
- **THEN** el reenvío termina sin volver a intentar, su panel se cierra, y el 5173 deja de figurar reenviado

#### Scenario: Registro de un proceso muerto
- **WHEN** quedó el registro del 5173 de un `forward` que se mató con SIGKILL
- **THEN** `--list` no lo muestra reenviado y borra el registro
