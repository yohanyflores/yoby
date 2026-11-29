# Glosario de `yoby`

> Términos del dominio de yoby. El mapa del sistema está en [`ARCHITECTURE.md`](ARCHITECTURE.md); las decisiones, en [`adr/`](adr/).

| Término | Significado |
| :--- | :--- |
| **Host personal** | La máquina del usuario, donde corren el launcher y la terminal (kitty o ghostty). |
| **Catálogo** | Repositorio git en `~/.config/yoby/catalog/` con las definiciones del usuario en TOML: perfil, identidades, targets, proyectos y workspaces. Sin secretos ni estado. Lo propio de cada máquina va aparte, en `~/.config/yoby/local.toml`. |
| **Experiencia** | Versión opinada y versionada de yoby: una imagen OCI (Debian, herramientas, defaults, zellij) más la configuración de terminal del host que la acompaña. |
| **Perfil** | Personalización del usuario sobre la experiencia, común a todo yoby: configuración de herramientas, tema y herramientas personales. |
| **Proyecto** (*project* en el CLI y el código) | Definición de lo que se trabaja: repositorios, herramientas, servicios, túneles, identidades permitidas e identidad visual base. |
| **Workspace** | Un proyecto materializado en un target: contenedor, carpetas, rama y sesión. Un proyecto puede tener varios. |
| **Target** | Dónde corre un workspace: una máquina concreta registrada en el catálogo (`targets/<id>.toml`), con un alias SSH opcional y raíz de yoby. Cada máquina declara en su `local.toml` cuál es la máquina actual (`this_target`): sobre esa máquina yoby opera directamente sin SSH; sobre otra máquina con alias, por SSH; sin alias, es inalcanzable desde esta PC. |
| **Perfil de identidad** | Conjunto de cuentas (por ejemplo, de cliente o personales) que usan los agentes de un workspace. |
