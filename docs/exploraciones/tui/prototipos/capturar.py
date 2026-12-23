"""Convierte la salida con color de una prueba (dump) en SVG.

Uso: go run ./v2 dump panel 120 34 | python3 capturar.py > panel.svg
     rsvg-convert panel.svg -o panel.png

Los íconos de la prueba 3 (celdas con el marcador de gráficos de kitty) se
reemplazan por el PNG de v3/iconos/.

Los 16 colores ANSI son los del tema de kitty con que se capturó.
"""
import base64, os, re, sys, html
BG, FG = "#131313", "#e2e2e2"
ANSI = ["#131313", "#ff7572", "#99ff7f", "#ffe472", "#f29c8c", "#7d2c1e", "#ffb4a6", "#fff1ef",
        "#48403f", "#ffa19f", "#b7ffa5", "#ffeea5", "#ffbfb3", "#ffcac0", "#ffddd6", "#fff9f8"]
CW, CH = 9.6, 20
MARK = "\U0010EEEE"  # marcador de kitty: el color dice qué imagen es
ICONS = ["yoby", "pagos", "landing", "infra", "notas", "facturas"]
src = sys.stdin.read()
# Los dos signos que siguen al marcador dicen su fila y su columna.
src = re.sub(MARK + "..", MARK, src)
lines = src.split("\n")
tok = re.compile(r"\x1b\[([0-9;]*)m")
rows = []
for line in lines:
    fg, bg, bold = None, None, False
    cells = []
    pos = 0
    for mt in tok.finditer(line):
        for ch in line[pos:mt.start()]:
            cells.append((ch, fg, bg, bold))
        pos = mt.end()
        ps = [int(x) if x else 0 for x in mt.group(1).split(";")]
        i = 0
        while i < len(ps):
            p = ps[i]
            if p == 0: fg, bg, bold = None, None, False
            elif p == 1: bold = True
            elif p == 22: bold = False
            elif p == 39: fg = None
            elif p == 49: bg = None
            elif 30 <= p <= 37: fg = ANSI[p-30]
            elif 90 <= p <= 97: fg = ANSI[p-90+8]
            elif 40 <= p <= 47: bg = ANSI[p-40]
            elif 100 <= p <= 107: bg = ANSI[p-100+8]
            elif p in (38, 48) and i + 4 < len(ps) + 0 and ps[i+1] == 2:
                c = "#%02x%02x%02x" % tuple(ps[i+2:i+5])
                if p == 38: fg = c
                else: bg = c
                i += 4
            i += 1
    for ch in line[pos:]:
        cells.append((ch, fg, bg, bold))
    rows.append(cells)
W = max(len(r) for r in rows)
out = [f'<svg xmlns="http://www.w3.org/2000/svg" width="{W*CW+24}" height="{len(rows)*CH+24}">',
       f'<rect width="100%" height="100%" fill="{BG}"/>',
       '<g font-family="JetBrainsMono Nerd Font Mono" font-size="16" transform="translate(12,12)">']
for y, r in enumerate(rows):
    for x, (ch, fg, bg, bold) in enumerate(r):
        if bg:
            out.append(f'<rect x="{x*CW:.1f}" y="{y*CH}" width="{CW+0.6:.1f}" height="{CH}" fill="{bg}"/>')
    for x, (ch, fg, bg, bold) in enumerate(r):
        if ch == " ": continue
        if ch == MARK:
            if (x and r[x-1][0] == MARK) or (y and x < len(rows[y-1]) and rows[y-1][x][0] == MARK): continue
            n = next((i for i in range(x, len(r)) if r[i][0] != MARK), len(r)) - x
            k = next((i for i in range(y, len(rows)) if rows[i][x][0] != MARK), len(rows)) - y
            name = ICONS[int(fg[1:], 16) - 1]
            png = open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "v3/iconos", name + ".png"), "rb").read()
            out.append(f'<image x="{x*CW:.1f}" y="{y*CH}" width="{n*CW:.1f}" height="{k*CH}" href="data:image/png;base64,{base64.b64encode(png).decode()}"/>')
            continue
        w = ' font-weight="bold"' if bold else ""
        out.append(f'<text x="{x*CW:.1f}" y="{y*CH+15}" fill="{fg or FG}"{w}>{html.escape(ch)}</text>')
out.append("</g></svg>")
print("\n".join(out))
