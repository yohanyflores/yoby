# Arquitectura de `yoby`

> **Regla de mantenimiento:** Este documento es un **mapa vivo del sistema actual** (máximo 1–2 páginas), no un tutorial ni un registro histórico. Debe revisarse y actualizarse antes de archivar cualquier cambio que altere módulos, límites o flujos.

## 1. Visión del Sistema

*Pendiente de definir al establecer el alcance inicial del proyecto.*

## 2. Mapa de Módulos y Responsabilidades

| Módulo / Ruta | Responsabilidad | Depende de |
| :--- | :--- | :--- |
| *Por definir* | *Por definir* | — |

## 3. Límites e Invariantes Globales

- *Fronteras entre capas/módulos y lo que está prohibido acoplar (por definir).*

## 4. Flujos Principales

```mermaid
flowchart LR
    A["Entrada (por definir)"] --> B["Núcleo yoby (por definir)"]
```

## 5. Decisiones Fundacionales (ADRs Vigentes)

- [ADR-0001: Propósito y alcance de yoby](adr/0001-proposito-y-alcance.md): principios, alcance de la v0.1 y fronteras del producto.
- [ADR-0002: Lenguaje y runtime del launcher](adr/0002-lenguaje-y-runtime-del-launcher.md): Go + Bubble Tea, binario estático único y uso de los binarios del sistema.
- [ADR-0003: Arquitectura base y motor de ejecución](adr/0003-arquitectura-base-y-motor-de-ejecucion.md): SSH del sistema, CLI de devcontainer en el target, contenedor desechable con zellij y distribución por registro OCI.
- [ADR-0004: Persistencia y montaje](adr/0004-persistencia-y-montaje.md): carpetas del target por categoría en dos niveles (usuario y workspace), `~` generado y perfil en solo lectura.
- Consultar el detalle y *trade-offs* en `docs/adr/` (plantilla en `docs/adr/0000-plantilla.md`).
