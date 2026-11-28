# ADR-0002: Lenguaje y runtime del launcher

- **Estado:** Aceptado
- **Fecha:** 2026-11-27

## Contexto

El launcher de yoby ([ADR-0001](./0001-proposito-y-alcance.md)) es un CLI/TUI para host personal Linux, que más adelante podría llegar a macOS. Su trabajo es sobre todo orquestar procesos y conexiones: `ssh`, `scp`, `docker`, el CLI de devcontainer en el target, la terminal y el portapapeles. Además mantiene en paralelo port forwards y túneles supervisados, y genera archivos de configuración. Casi todo el tiempo espera por la red o por Docker; la CPU y la memoria no son el cuello de botella. Debe instalarse sin runtime, y podría hacer falta un binario auxiliar dentro del contenedor del workspace. El código lo escribirán principalmente agentes de IA, con revisión.

## Opciones Consideradas

1. **Go** — Binario estático y compilación cruzada triviales; concurrencia simple; ecosistema del dominio (Docker, DevPod, Coder); compila rápido / tipos menos expresivos y manejo de errores verboso.
2. **Rust** — Tipos expresivos y seguridad de memoria; Ratatui para TUI; ecosistema de herramientas de terminal (zellij, yazi, mise) / compila más lento y es más costoso de iterar; sus ventajas de rendimiento no son relevantes para un orquestador.
3. **TypeScript compilado con Bun** — El mismo lenguaje que el CLI de devcontainer / binarios de 60–100 MB, TUI más débil (Ink) y el CLI de devcontainer no ofrece una API estable para usarlo como librería.

## Decisión

Elegimos **Go**, con **Bubble Tea** (Charm) para la TUI.

- **Distribución:** un único binario estático (`CGO_ENABLED=0`), sin runtime. El mismo binario sirve en el host personal y, si hace falta, dentro del contenedor del workspace.
- **TUI sobre el CLI:** la TUI llama, en el mismo proceso, a la misma capa de comandos que usa el CLI, y consume el mismo resultado estructurado que el CLI serializa con `--json`. No ejecuta el CLI como subproceso ni tiene lógica propia; así hay una sola fuente de verdad.
- **Procesos externos:** yoby usa los binarios del sistema (`ssh`, `docker`, etc.) en lugar de reimplementar sus protocolos, para respetar la configuración existente del usuario (por ejemplo, `~/.ssh/config`).

Las librerías menores (flags, parsers de YAML y TOML, etc.) se eligen durante la implementación. Las dependencias del target (Node y el CLI de devcontainer) se deciden en el ADR de arquitectura base.

## Consecuencias

- **Positivas:** Instalación copiando un archivo. Compilación cruzada para macOS sin cambios de toolchain. Iteración rápida. Un solo binario para el host y el contenedor.
- **Negativas / Trade-offs:** Hay que ser disciplinados con los errores y con el modelo de dominio, porque el sistema de tipos de Go no los impone tanto como Rust. Depender de los binarios del sistema exige verificar sus versiones y su presencia, y dar mensajes claros cuando falten.
