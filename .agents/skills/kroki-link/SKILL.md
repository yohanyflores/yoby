---
name: kroki-link
description: Genera un link de Kroki en SVG para cada diagrama como código (Mermaid, D2, PlantUML, Structurizr, Graphviz/DOT, Pikchr, nomnoml) que incluyas en una respuesta al usuario. Úsalo siempre que una respuesta contenga un bloque de diagrama.
---

# kroki-link

Cada diagrama como código que entregues al usuario en una respuesta debe ir acompañado de un link de Kroki para verlo renderizado en SVG.

## Cuándo usarlo

- Siempre que tu respuesta incluya un bloque de diagrama: ` ```mermaid `, ` ```d2 `, ` ```plantuml `, ` ```structurizr `, ` ```dot ` / ` ```graphviz `, ` ```pikchr ` o ` ```nomnoml `.
- No aplica a diagramas dentro de archivos del repositorio, salvo que el usuario lo pida.

## Cómo generar el link

1. Escribe el código exacto del diagrama, el mismo que va en el bloque, en un archivo temporal (en el scratchpad si existe).
2. Ejecuta el script `scripts/kroki_url.py`, que está dentro del directorio de este skill (por ejemplo, `.agents/skills/kroki-link/` en un repositorio o `~/.agents/skills/kroki-link/` en la instalación global):

   ```bash
   python3 -I <directorio-del-skill>/scripts/kroki_url.py <tipo> <archivo>
   ```

   `<tipo>` es el lenguaje del bloque: `mermaid`, `d2`, `plantuml`, `structurizr`, `graphviz` (o `dot`), `pikchr` o `nomnoml`. El formato por defecto es SVG.
3. Debajo del bloque de código, agrega una línea con el link:

   ```markdown
   [Ver diagrama en Kroki](<url>)
   ```

4. Si el script avisa que la URL supera el límite de Kroki, igual entrega el link y menciona en una línea que puede fallar por tamaño.

## Reglas

- El link debe corresponder exactamente al código del bloque. Si cambias el diagrama, regenera el link.
- Nunca construyas la URL a mano; usa siempre el script.
- El script no se conecta a ningún servicio. El contenido del diagrama viaja a Kroki recién cuando el usuario abre el link.
- **Privacidad:** si el diagrama contiene información de clientes o infraestructura privada (nombres de host internos, IPs, nombres de sistemas de un cliente) y `KROKI_URL` no está definida o apunta a `https://kroki.io`, avisa en una línea que al abrir el link el contenido se envía al servicio público de Kroki.
- Para usar un Kroki propio, el usuario exporta `KROKI_URL` (por ejemplo, `http://localhost:8000`); el script la respeta sin más cambios.
