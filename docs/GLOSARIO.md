# Glosario de `yoby`

> Términos del dominio de yoby. El mapa del sistema está en [`ARCHITECTURE.md`](ARCHITECTURE.md); las decisiones, en [`adr/`](adr/).

| Término | Significado |
| :--- | :--- |
| **Host personal** | La máquina del usuario, donde corren el launcher y la terminal (kitty o ghostty). |
| **Catálogo** | Repositorio git en `~/.config/yoby/catalog/` con las definiciones del usuario en TOML: perfil, identidades, targets, proyectos y workspaces. Sin secretos ni estado. Lo propio de cada máquina va aparte, en `~/.config/yoby/local.toml`. |
| **Experiencia** | Versión opinada y versionada de yoby: una imagen OCI (Debian, herramientas, defaults, zellij) más la configuración de terminal del host que la acompaña. |
| **Canal de la experiencia** | Selecciona la imagen actual de yoby según `experience` en `local.toml`. El canal por defecto usa la versión publicada fijada por digest. `main` sigue la última publicada y `local` usa la que construye `experience/build.sh`. |
| **Experiencia del workspace** | La imagen que usa ese workspace al abrir o recrear su contenedor. yoby guarda la actual y la anterior en `.yoby/experience.json` del target. Se cambia con `yoby experience upgrade` o `yoby experience rollback`. |
| **Perfil** | Personalización del usuario sobre la experiencia, común a todo yoby: configuración de herramientas, tema y herramientas personales. Vive en `profile/` del catálogo: un `config.toml` de mise con sus herramientas, su entorno y sus dotfiles, y los archivos fuente de esos dotfiles. No puede redeclarar las herramientas que fija la experiencia. |
| **Proyecto** (*project* en el CLI y el código) | Definición de lo que se trabaja: repositorios, herramientas, servicios, túneles, identidades permitidas, labels e ícono. Sus herramientas, su entorno y sus tareas van en `projects/<id>/mise.toml`. |
| **Label** | Nombre que agrupa proyectos, por ejemplo los de un cliente. Se declara en el proyecto, la heredan sus workspaces y sirve para filtrar los listados. |
| **Capa** | Cada nivel de configuración de mise que se combina dentro del contenedor: la experiencia, el perfil, el proyecto y el workspace, en ese orden de precedencia creciente. yoby aplica las del perfil y del proyecto en cada `yoby open`. |
| **Lockfile** | El `mise.lock` del proyecto o del perfil: las versiones exactas de sus herramientas, con sus checksums por plataforma. Solo cambia con `yoby project lock` o `yoby profile lock`, y `yoby open` instala desde él. |
| **Workspace** | Un proyecto materializado en un target: contenedor, carpetas, rama y sesión. Un proyecto puede tener varios. |
| **Target** | Dónde corre un workspace: una máquina concreta registrada en el catálogo (`targets/<id>.toml`), con un alias SSH opcional y raíz de yoby. Cada máquina declara en su `local.toml` cuál es la máquina actual (`this_target`): sobre esa máquina yoby opera directamente sin SSH; sobre otra máquina con alias, por SSH; sin alias, es inalcanzable desde esta PC. |
| **Perfil de identidad** | Conjunto de cuentas (por ejemplo, de cliente o personales) que usan los agentes de un workspace. |
| **Agente de código** | Una herramienta de IA que trabaja en el workspace (Claude Code, Codex, Antigravity, OpenCode, Pi o uno propio del catálogo). yoby la instala con su instalador oficial en `user/agents/` de cada máquina, la expone con un envoltorio que apaga su autoactualización y guarda su sesión por perfil de identidad. |
