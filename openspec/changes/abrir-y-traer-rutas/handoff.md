# Handoff: abrir-y-traer-rutas

## Estado
- **Tarea:** planificación terminada: propuesta, specs de `interaccion` y `catalogo`, diseño, tareas y ADR-0031, commiteado en `main` a pedido del usuario, mientras se hace la revisión.
- **Agente y fecha:** claude-code/opus-5.5:planificador, 2026-12-20.

## Roles
- **Planificador:** claude-code/opus-5.5
- **Implementador:** pendiente de asignar
- **Revisor:** pendiente de asignar

## Próximo paso
- **Revisor:** tarea 0.1, la revisión del plan, con el dictamen registrado aquí.

## Hallazgos
- zellij 0.46.1 (el de la imagen): `action list-panes -a -j` da `pane_cwd` e `is_focused`, y `action edit` acepta `--floating`, `--direction`, `--line-number`, `--cwd`, `--in-place` y `--tab-id`. Lo verificó el planificador con una sesión desechable. → pendiente (lo usa el diseño)
- kitty 0.51: `kitten hints` admite `--type regex|path|linenum|hyperlink`, `--program launch …` y `--multiple`. Lo dice el manual instalado; falta ver en vivo cómo pasa la ruta (tarea 7.3). → pendiente
- En el host del usuario, `xdg-mime query filetype` decide por el contenido (un `.sh` con texto da `text/plain`, y un `.txt` con shebang da `text/x-shellscript`), y `xdg-open` es un envoltorio propio en `~/.local/bin`. Por eso el ADR decide el tipo por firma y extensión. → ADR-0031
- zellij no arranca dentro del sandbox: no puede crear su socket. Una prueba con zellij real va fuera del sandbox, con un `ZELLIJ_SOCKET_DIR` propio y plazos. → pendiente (entorno de la sesión)

## Decisiones menores
- **Decidido por el usuario (2026-12-20):**
  - todo en un solo cambio, en `main`, antes del cambio `puertos`;
  - solo kitty, sin ghostty, y sin lanes;
  - un atajo por acción, y con `shift` la ruta sale del portapapeles;
  - flotante por defecto, configurable, con atajos extra de lugar que también se pueden cambiar;
  - descargas en `~/Descargas/yoby/<ws>`;
  - la ruta relativa se busca primero en la carpeta del panel y después en los repositorios;
  - no hay acción «solo descargar»;
  - la configuración va en `local.toml`, con el comando `workspace settings` para el panel;
  - el comando se llama `yoby view`.
- **Abrir en el host con una lista cerrada:** el usuario pidió abrir «todo salvo ejecutables», con un botón para abrirlo como texto. El plan lo cumple con una lista de tipos seguros (imagen, PDF, audio, video y texto como texto), y todo lo demás lleva los botones «Abrir como texto» y «Mostrar carpeta». Un denylist dependería de cómo cada escritorio decide el tipo (ver Hallazgos). Un script, un `.desktop` o un HTML son texto, así que se abren directo con la aplicación de `text/plain`: es lo mismo que pulsar «Abrir como texto», sin el paso de la notificación. El usuario lo confirmó el 2026-12-20. Si el usuario quiere más tipos con visor, se agregan firmas.
- **`--open` y la notificación corren sin la exclusión:** la notificación espera al usuario.
- **Forma de ruta del portapapeles:** se exige una `/` o una extensión, para que una palabra suelta (una contraseña) no salga del host.
- **ADR-0031:** el número 0030 ya lo usa el cambio `puertos`, que está sin rastrear.

## Descartado
- Clics sobre links OSC 8 o rutas, y un canal del contenedor hacia el host — ver ADR-0031, Opciones.
- Partir el cambio en dos (el portapapeles después): el usuario lo pidió todo junto.
