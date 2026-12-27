"""Maqueta: filas de una línea contra filas de dos líneas en las listas de
administrar, en 80×24 y 120×36.

Uso: python3 generar.py > maqueta.html

Dibuja cada pantalla como una grilla de celdas con los colores de
internal/tui/styles.go y los anchos de adminWidths. Los íconos salen de
iconos.json, generado con internal/icon (DiceBear, el mismo motor de yoby).
Los datos son inventados.
"""
import html
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
ICONS = json.load(open(os.path.join(HERE, "iconos.json")))

# El tema de internal/tui/styles.go.
BRAND, TEXT, SUB, MUTED = "#FF8F5A", "#CDD6F4", "#A6ADC8", "#6C7086"
BORDER, SEL, BAR, DARK = "#45475A", "#313244", "#1E1E2E", "#11111B"
OK, WARN, DANGER, INFO = "#A6E3A1", "#F9E2AF", "#F38BA8", "#89B4FA"
BG = "#11111B"

SMALL, MID, BIG = (2, 1), (4, 2), (8, 4)

# ---------------------------------------------------------------- datos

PROJECTS = [  # id, ícono, labels, workspaces, repositorios
    ("analitica", "identicon:analitica", ["globex"], 1, 2),
    ("docs-internas", "thumbs:docs-internas", ["acme"], 0, 1),
    ("dotfiles", "shapes:dotfiles", ["personal"], 1, 1),
    ("facturas", "shapes:facturas", ["acme"], 0, 1),
    ("infra", "identicon:infra", [], 1, 1),
    ("landing", "rings:landing", ["acme"], 2, 1),
    ("mobile-app", "rings:mobile-app", ["acme"], 1, 2),
    ("notas", "icons:notas", ["personal"], 1, 0),
    ("pagos", "glass:pagos", ["acme", "globex"], 2, 2),
    ("portal-clientes", "glass:portal-clientes", ["globex"], 2, 3),
    ("pr-32", "thumbs:pr-32", ["acme"], 0, 1),
    ("yoby", "bottts-neutral:yoby", ["personal"], 2, 1),
]
WORKSPACES = [  # id, ícono, estado, proyecto, servidor, ventana
    ("analitica", "identicon:analitica", "off", "analitica", "vps-2", False),
    ("api", "glass:api", "on", "pagos", "laptop", True),
    ("docs", "rings:docs", "new", "landing", "laptop", False),
    ("dotfiles", "shapes:dotfiles", "off", "dotfiles", "laptop", False),
    ("infra-prod", "identicon:infra-prod", "down", "infra", "vps", False),
    ("mobile", "rings:mobile", "off", "mobile-app", "laptop", False),
    ("notas", "icons:notas", "off", "notas", "laptop", False),
    ("portal", "glass:portal", "on", "portal-clientes", "vps-2", True),
    ("portal-v2", "glass:portal-v2", "off", "portal-clientes", "vps-2", False),
    ("web", "rings:web", "on", "landing", "laptop", False),
    ("yoby", "bottts-neutral:yoby", "on", "yoby", "laptop", True),
    ("yoby-tui", "bottts-neutral:yoby-tui", "off", "yoby", "lab", False),
]
STATE = {"on": ("●", "en marcha", OK), "off": ("○", "apagado", MUTED),
         "new": ("◌", "sin contenedor", MUTED), "down": ("?", "sin respuesta", WARN)}
TARGETS = [  # id, marca, texto, color, dónde, workspaces
    ("lab", "·", "sin consultar", MUTED, "192.168.1.18", 1),
    ("laptop", "●", "listo", OK, "esta máquina", 7),
    ("vps", "✕", "no responde", DANGER, "vps.acme.io", 1),
    ("vps-2", "○", "responde", OK, "hetzner-2", 3),
]
AGENTS = [  # id, nombre, origen, versiones
    ("agy", "Antigravity", "catálogo", "en 2 de 4"),
    ("claude", "Claude Code", "yoby", "en 3 de 4"),
    ("codex", "Codex", "yoby", "en 3 de 4"),
    ("opencode", "OpenCode", "yoby", "en 1 de 4"),
    ("pi", "Pi", "catálogo", "en ninguno"),
]
IDENTITIES = [  # id, nombre, correo, llaves, proyectos
    ("cliente", "Ana Pérez", "ana.perez@acme.com", True, 4),
    ("personal", "Ana", "ana@ejemplo.dev", True, 3),
    ("prueba", "Bot de pruebas", "bot@ejemplo.dev", False, 1),
    ("trabajo", "Ana Pérez", "aperez@globex.io", True, 3),
]
KINDS = [("workspaces", WORKSPACES), ("proyectos", PROJECTS), ("servidores", TARGETS),
         ("agentes", AGENTS), ("identidades", IDENTITIES)]
SELECTED = {"workspaces": "api", "proyectos": "pagos", "servidores": "vps",
            "agentes": "claude", "identidades": "prueba"}
DETAIL_TITLE = {"workspaces": "vista previa", "proyectos": "proyecto", "servidores": "servidor",
                "agentes": "agente", "identidades": "identidad"}

# ---------------------------------------------------------------- pantalla


class Screen:
    def __init__(s, w, h):
        s.w, s.h = w, h
        s.cells = [[[" ", TEXT, None, False] for _ in range(w)] for _ in range(h)]
        s.images = []

    def put(s, x, y, text, fg=TEXT, bg=None, bold=False, limit=None):
        """Escribe text desde (x, y), sin pasar de limit (columna final)."""
        end = s.w if limit is None else min(limit, s.w)
        for ch in text:
            if x >= end or y >= s.h:
                return x
            if x >= 0:
                s.cells[y][x] = [ch, fg, bg if bg else s.cells[y][x][2], bold]
            x += 1
        return x

    def fill(s, x, y, w, bg):
        for i in range(x, min(x + w, s.w)):
            s.cells[y][i][2] = bg

    def box(s, x, y, w, h, title, tag, color):
        top = "╭" + "─" * (w - 2) + "╮"
        s.put(x, y, top, color)
        if title:
            s.put(x + 1, y, "─ ", color)
            e = s.put(x + 3, y, title, color, bold=True)
            s.put(e, y, " ", color)
        for r in range(1, h - 1):
            s.put(x, y + r, "│", color)
            s.put(x + w - 1, y + r, "│", color)
        s.put(x, y + h - 1, "╰" + "─" * (w - 2) + "╯", color)
        if tag:
            tx = x + w - 3 - len(tag) - 1
            s.put(tx, y + h - 1, " ", color)
            s.put(tx + 1, y + h - 1, tag, MUTED)
            s.put(tx + 1 + len(tag), y + h - 1, " ─╯", color)

    def icon(s, key, x, y, size):
        s.images.append((key, x, y, size[0], size[1]))
        for r in range(size[1]):
            s.put(x, y + r, " " * size[0])

    def html(s):
        out = []
        for row in s.cells:
            line, run = [], None
            for ch, fg, bg, bold in row:
                key = (fg, bg, bold)
                if run and run[0] == key:
                    run[1].append(ch)
                else:
                    if run:
                        line.append(run)
                    run = [key, [ch]]
            line.append(run)
            spans = []
            for (fg, bg, bold), chars in line:
                st = f"color:{fg}"
                if bg:
                    st += f";background:{bg}"
                if bold:
                    st += ";font-weight:bold"
                spans.append(f'<span style="{st}">{html.escape("".join(chars))}</span>')
            out.append('<div class="r">' + "".join(spans) + "</div>")
        for key, x, y, w, h in s.images:
            out.append(f'<img class="ic" src="#{key}" data-icon="{key}" '
                       f'style="left:calc({x}*var(--cw));top:calc({y}*var(--ch));'
                       f'width:calc({w}*var(--cw));height:calc({h}*var(--ch))">')
        return f'<div class="term" style="--cols:{s.w};--rows:{s.h}">' + "".join(out) + "</div>"


def fit(text, n):
    """Corta text a n columnas con «…»."""
    if n <= 0:
        return ""
    return text if len(text) <= n else text[: n - 1] + "…"


# ---------------------------------------------------------------- barras


def topbar(s):
    s.fill(0, 0, s.w, BAR)
    x = s.put(0, 0, " yoby ", DARK, BRAND, True)
    x = s.put(x, 0, " ", TEXT, BAR)
    x = s.put(x, 0, " día a día ", MUTED, BAR)
    x = s.put(x, 0, " administrar ", TEXT, SEL, True)
    x = s.put(x, 0, " tab ", BRAND, BAR)
    x = s.put(x, 0, " ", TEXT, BAR)
    s.put(x, 0, "todas las labels", MUTED, BAR)
    msg = "✕ vps no responde "
    s.put(s.w - len(msg), 0, msg, DANGER, BAR)


def footer(s):
    y = s.h - 1
    s.fill(0, y, s.w, BAR)
    keys = [("→", "ficha"), ("esc", "volver"), ("f", "labels"), ("n", "crear")]
    if s.w >= 120:
        keys += [("/", "buscar"), ("J K", "entidad"), ("tab", "día a día"), ("?", "ayuda")]
    else:
        keys.append(("e", "editar"))
    keys.append(("espacio", "más"))
    x = s.put(0, y, " ADMIN ", DARK, BRAND, True)
    x = s.put(x, y, " ", TEXT, BAR)
    for k, what in keys:
        x = s.put(x, y, f" {k} ", BRAND, SEL, True)
        x = s.put(x, y, f" {what} ", SUB, BAR)


def panel(s, kind, h):
    w = 16
    s.box(0, 1, w, h, "", "", BORDER)
    y = 2
    groups = [("trabajo", ["workspaces", "proyectos"]), ("máquinas", ["servidores", "agentes"]),
              ("tuyo", ["identidades"])]
    for gi, (g, kinds) in enumerate(groups):
        if gi:
            y += 1
        s.put(2, y, g, MUTED)
        y += 1
        for k in kinds:
            if k == kind:
                s.put(1, y, "▌", MUTED)
                s.put(3, y, k, BRAND, bold=True)
            else:
                s.put(3, y, k, SUB)
            y += 1


# ---------------------------------------------------------------- filas


def row_one(s, kind, item, x, y, iw, cur):
    """La fila de hoy, como adminRowSegs."""
    end = x + iw
    name_fg, name_b = TEXT, cur
    if kind == "workspaces":
        wid, ic, st, proj, tgt, win = item
        mark, _, col = STATE[st]
        c = s.put(x, y, mark + " ", col, limit=end)
        s.icon(ic, c, y, SMALL)
        c = s.put(c + 2, y, wid, name_fg, bold=name_b, limit=end)
        if win:
            c = s.put(c, y, " ▣", INFO, limit=end)
        both = f"  {proj} · {tgt}"
        s.put(c, y, both if c + len(both) <= end else f"  {tgt}", MUTED, limit=end)
    elif kind == "proyectos":
        pid, ic, labels, ws, _ = item
        s.icon(ic, x + 1, y, SMALL)
        c = s.put(x + 3, y, pid, name_fg, bold=name_b, limit=end)
        lab = "  " + ", ".join(labels)
        full, short = f"  {ws} workspace" + ("" if ws == 1 else "s"), f"  {ws} ws"
        if labels and c + len(lab) + len(full) <= end:
            c = s.put(c, y, lab, INFO, limit=end)
            s.put(c, y, full, MUTED, limit=end)
        elif labels and c + len(lab) + len(short) <= end:
            c = s.put(c, y, lab, INFO, limit=end)
            s.put(c, y, short, MUTED, limit=end)
        else:
            s.put(c, y, full if c + len(full) <= end else short, MUTED, limit=end)
    elif kind == "servidores":
        tid, mark, text, col, where, _ = item
        c = s.put(x, y, mark + " ", col, limit=end)
        c = s.put(c, y, tid, name_fg, bold=name_b, limit=end)
        c = s.put(c, y, "  " + text, col, limit=end)
        w = " · " + where
        if c + len(w) <= end:
            s.put(c, y, w, INFO if where == "esta máquina" else MUTED, limit=end)
    elif kind == "agentes":
        aid, name, origin, _ = item
        c = s.put(x + 1, y, aid, name_fg, bold=name_b, limit=end)
        both = f"  {name} · {origin}"
        s.put(c, y, both if c + len(both) <= end else f"  {origin}", MUTED, limit=end)
    elif kind == "identidades":
        iid, name, mail, keys, _ = item
        c = s.put(x + 1, y, iid, name_fg, bold=name_b, limit=end)
        if not keys:
            c = s.put(c, y, " ! llaves", WARN, limit=end)
        both = f"  {name} <{mail}>"
        s.put(c, y, both if c + len(both) <= end else f"  {name}", MUTED, limit=end)


def two(s, x, y, iw, l1, right, l2, cur, lead):
    """Dos líneas: l1 con right alineado a la derecha si entra (si no, right
    pasa al final de l2), desde la columna lead. l1 y l2 son listas de
    (texto, color, negrita)."""
    end = x + iw
    room = iw - lead
    w1 = sum(len(t) for t, _, _ in l1)
    if right and w1 + 1 + len(right[0]) > room:
        l2 = l2 + [("  " if l2 else "", MUTED, False), right]
        right = None
    c = x + lead
    for t, col, b in l1:
        c = s.put(c, y, t, col, bold=b, limit=end - (len(right[0]) + 1 if right else 0))
    if right:
        s.put(end - len(right[0]), y, right[0], right[1], bold=right[2])
    used = 0
    c = x + lead
    for t, col, b in l2:
        t = fit(t, room - used) if used + len(t) > room else t
        c = s.put(c, y + 1, t, col, bold=b, limit=end)
        used += len(t)


def row_two(s, kind, item, x, y, iw, cur):
    """La fila propuesta, de dos líneas, con el ícono intermedio."""
    name = (TEXT, cur)
    if kind == "workspaces":
        wid, ic, st, proj, tgt, win = item
        mark, text, col = STATE[st]
        s.icon(ic, x + 1, y, MID)
        l1 = [(mark + " ", col, False), (wid, *name)] + ([(" ▣", INFO, False)] if win else [])
        two(s, x, y, iw, l1, None, [(f"{proj} · {tgt}", MUTED, False)], cur, 6)
    elif kind == "proyectos":
        pid, ic, labels, ws, repos = item
        s.icon(ic, x + 1, y, MID)
        l2 = []
        if labels:
            l2.append((", ".join(labels), INFO, False))
        l2.append(((" · " if labels else "") + (f"{repos} repo" + ("" if repos == 1 else "s") if repos else "sin repos"), MUTED, False))
        two(s, x, y, iw, [(pid, *name)], (f"{ws} ws", MUTED, False), l2, cur, 6)
    elif kind == "servidores":
        tid, mark, text, col, where, ws = item
        l2 = [(text, col, False), (" · " + where, INFO if where == "esta máquina" else MUTED, False)]
        two(s, x, y, iw, [(mark + " ", col, False), (tid, *name)], (f"{ws} ws", MUTED, False), l2, cur, 1)
    elif kind == "agentes":
        aid, aname, origin, vers = item
        l2 = [(aname, SUB, False), (" · " + vers, MUTED, False)]
        two(s, x, y, iw, [(aid, *name)], (origin, MUTED, False), l2, cur, 1)
    elif kind == "identidades":
        iid, iname, mail, keys, projs = item
        l1 = [(iid, *name)] + ([(" ! llaves", WARN, False)] if not keys else [])
        two(s, x, y, iw, l1, (f"{projs} proy", MUTED, False), [(f"{iname} <{mail}>", MUTED, False)], cur, 1)


def scroll(n, at, room):
    """Como scroll en internal/tui: la ventana [from, to) que muestra at."""
    if n <= room:
        return 0, n
    frm = max(0, min(at - room // 2, n - room))
    return frm, frm + room


def listbox(s, kind, items, x0, w, h, mode):
    """La lista; mode es 1 o 2 líneas por fila."""
    s.box(x0, 1, w, h, kind, f"{len(items)} de {len(items)}", BRAND)
    iw = w - 2
    x = x0 + 1
    sel = SELECTED[kind]
    at = [it[0] for it in items].index(sel)
    room = h - 2
    per = mode
    # Con indicadores de más arriba o abajo, una fila menos de cada lado.
    cap = room // per
    frm, to = scroll(len(items), at, cap)
    if frm > 0 or to < len(items):
        cap = (room - 2) // per
        frm, to = scroll(len(items), at, cap)
    y = 2
    if frm > 0:
        s.put(x, y, f"  ↑ {frm} más", MUTED)
        y += 1
    for it in items[frm:to]:
        cur = it[0] == sel
        for r in range(per):
            if cur:
                s.fill(x, y + r, iw, SEL)
                s.put(x, y + r, "▌", BRAND, SEL)
        (row_one if mode == 1 else row_two)(s, kind, it, x + 1, y, iw - 1, cur)
        y += per
    if to < len(items):
        s.put(x, y, f"  ↓ {len(items) - to} más", MUTED)


# ---------------------------------------------------------------- fichas


def detail(s, kind, items, x0, w, h):
    s.box(x0, 1, w, h, DETAIL_TITLE[kind], "", BORDER)
    x, end = x0 + 2, x0 + w - 1
    item = next(it for it in items if it[0] == SELECTED[kind])
    y = 3
    if kind in ("workspaces", "proyectos"):
        s.icon(item[1], x, y, BIG)
        tx = x + BIG[0] + 2
        col = ICONS[item[1]]["color"]
        col = INFO if col.lower() == "#ffffff" else col
        if kind == "proyectos":
            pid, _, labels, ws, repos = item
            s.put(tx, y, pid, col, bold=True, limit=end)
            s.put(tx, y + 1, ", ".join(labels), INFO, limit=end)
            s.put(tx, y + 2, f"tiene {ws} workspaces", SUB, limit=end)
            tabs, body = ["repositorios", "identidades", "workspaces"], [
                ("api", "git@example.com:pagos/api.git"), ("shared", "git@example.com:pagos/shared.git")]
        else:
            wid, _, st, proj, tgt, _ = item
            mark, text, c = STATE[st]
            s.put(tx, y, wid, TEXT, bold=True, limit=end)
            s.put(tx, y + 1, f"{mark} {text}", c, limit=end)
            s.icon(dict((p[0], p[1]) for p in PROJECTS)[proj], tx, y + 2, SMALL)
            s.put(tx + 3, y + 2, f"{proj} en {tgt}", SUB, limit=end)
            tabs, body = ["repositorios"], [("api", "git@example.com:pagos/api.git"),
                                            ("shared", "git@example.com:pagos/shared.git")]
        y += BIG[1] + 1
    else:
        if kind == "servidores":
            tid, mark, text, c, where, ws = item
            s.put(x, y, tid, TEXT, bold=True, limit=end)
            s.put(x, y + 1, f"{mark} {text}", c, limit=end)
            s.put(x, y + 2, f"ssh {where}", MUTED, limit=end)
            tabs, body = ["conexión", "workspaces"], [("ssh", where), ("raíz", "/srv/yoby"), ("docker", "sin consultar")]
        elif kind == "agentes":
            aid, aname, origin, vers = item
            s.put(x, y, aid, TEXT, bold=True, limit=end)
            s.put(x, y + 1, aname, SUB, limit=end)
            s.put(x, y + 2, "de yoby" if origin == "yoby" else "del catálogo", MUTED, limit=end)
            tabs, body = ["servidores"], [("laptop", "2.1.4  al día"), ("vps-2", "2.1.2  hay 2.1.4"),
                                          ("lab", "2.1.4  al día"), ("vps", "no responde")]
        else:
            iid, iname, mail, keys, projs = item
            s.put(x, y, iid, TEXT, bold=True, limit=end)
            s.put(x, y + 1, f"{iname} <{mail}>", SUB, limit=end)
            s.put(x, y + 2, "le falta una llave en esta máquina" if not keys else "llaves en esta máquina", WARN if not keys else MUTED, limit=end)
            tabs, body = ["llaves", "proyectos"], [("~/.ssh/id_prueba", "no existe")]
        y += 4
    c = x
    for i, t in enumerate(tabs):
        c = s.put(c, y, t, BRAND if i == 0 else MUTED, bold=i == 0, limit=end) + 1
    s.put(x, y + 1, "─" * (w - 4), BORDER)
    for i, (a, b) in enumerate(body):
        c = s.put(x, y + 2 + i, a, TEXT, limit=end)
        s.put(c + 2, y + 2 + i, b, MUTED, limit=end)


def screen(w, h, kind, mode):
    s = Screen(w, h)
    items = dict(KINDS)[kind]
    nw = 16
    lw = max(24, min(34, w // 4))
    topbar(s)
    panel(s, kind, h - 2)
    listbox(s, kind, items, nw, lw, h - 2, mode)
    detail(s, kind, items, nw + lw, w - nw - lw, h - 2)
    footer(s)
    return s


# ---------------------------------------------------------------- página


def rule(kind, h, w):
    """La regla propuesta: dos líneas si la lista entra entera así, o si la
    terminal tiene 36 filas o más."""
    n = len(dict(KINDS)[kind])
    room = h - 4
    if n * 2 <= room:
        return 2, f"la lista entra entera con dos líneas ({n} filas, {room} de alto)"
    if h >= 36:
        return 2, f"la terminal es alta ({h} filas), aunque no entra entera"
    return 1, f"con dos líneas no entra entera ({n} filas en {room // 2}) y la terminal es baja"


CSS = """
:root{--cw:9.6px;--ch:20px}
body{background:#0b0b12;color:#cdd6f4;font:15px/1.45 system-ui,sans-serif;margin:24px}
h1{font-size:20px;margin:0 0 4px} h2{font-size:16px;margin:28px 0 8px;color:#ff8f5a}
p{max-width:1100px;color:#a6adc8}
.bar{display:flex;gap:6px;flex-wrap:wrap;margin:12px 0}
.bar button{background:#1e1e2e;color:#a6adc8;border:1px solid #45475a;border-radius:6px;padding:4px 10px;cursor:pointer;font:inherit}
.bar button.on{background:#313244;color:#ff8f5a;border-color:#ff8f5a}
.pair{display:flex;gap:24px;flex-wrap:wrap;align-items:flex-start}
.cap{font-size:13px;color:#a6adc8;margin:0 0 6px} .cap b{color:#cdd6f4}
.pick{color:#a6e3a1}
.term{position:relative;background:#11111b;font-family:"JetBrainsMono Nerd Font Mono","JetBrains Mono","DejaVu Sans Mono",monospace;
 font-size:16px;line-height:var(--ch);width:calc(var(--cols)*var(--cw));border:1px solid #313244;border-radius:6px;padding:8px}
.term .r{height:var(--ch);white-space:pre;overflow:hidden}
.term .ic{position:absolute;margin:8px;image-rendering:auto}
.v{display:none}.v.on{display:block}
ul{color:#a6adc8;max-width:1100px}
"""

JS = """
const icons = JSON.parse(document.getElementById('icons').textContent);
for (const img of document.querySelectorAll('img[data-icon]'))
  img.src = 'data:image/svg+xml;base64,' + btoa(unescape(encodeURIComponent(icons[img.dataset.icon])));
let kind = 'proyectos', size = '80x24';
function show(){
  for (const v of document.querySelectorAll('.v')) v.classList.toggle('on', v.dataset.kind===kind && v.dataset.size===size);
  for (const b of document.querySelectorAll('button[data-kind]')) b.classList.toggle('on', b.dataset.kind===kind);
  for (const b of document.querySelectorAll('button[data-size]')) b.classList.toggle('on', b.dataset.size===size);
}
for (const b of document.querySelectorAll('button[data-kind]')) b.onclick=()=>{kind=b.dataset.kind;show()};
for (const b of document.querySelectorAll('button[data-size]')) b.onclick=()=>{size=b.dataset.size;show()};
const q = new URLSearchParams(location.search);
if (q.get('kind')) kind = q.get('kind'); if (q.get('size')) size = q.get('size');
show();
"""


def page():
    out = ['<!DOCTYPE html><html lang="es"><head><meta charset="utf-8">',
           "<title>Maqueta: filas de dos líneas en administrar</title>", f"<style>{CSS}</style></head><body>",
           "<h1>Filas de una línea contra filas de dos líneas, en las listas de administrar</h1>",
           "<p>Maqueta con los colores y los anchos reales del manager (la lista mide 24 columnas en 80×24 y 30 en 120×36) "
           "y datos inventados. A la izquierda, la fila de hoy; a la derecha, la de dos líneas con el ícono intermedio "
           "(4×2 celdas, entre el chico de 2×1 y el grande de 8×4). Debajo de cada par, qué elegiría la regla propuesta.</p>",
           '<div class="bar">']
    for k, _ in KINDS:
        out.append(f'<button data-kind="{k}">{k}</button>')
    out.append("</div><div class=\"bar\">")
    for sz in ("80x24", "120x36"):
        out.append(f'<button data-size="{sz}">{sz.replace("x", "×")}</button>')
    out.append("</div>")
    for k, _ in KINDS:
        for w, h in ((80, 24), (120, 36)):
            pick, why = rule(k, h, w)
            out.append(f'<div class="v" data-kind="{k}" data-size="{w}x{h}"><div class="pair">')
            for mode in (1, 2):
                label = "una línea (hoy)" if mode == 1 else "dos líneas"
                mark = ' <span class="pick">← la regla elige esta</span>' if mode == pick else ""
                out.append(f'<div><p class="cap"><b>{label}</b>{mark}</p>{screen(w, h, k, mode).html()}</div>')
            out.append(f'</div><p class="cap">Regla: {html.escape(why)}.</p></div>')
    out.append("<h2>Qué muestra cada fila de dos líneas</h2><ul>"
               "<li><b>workspaces</b>: ícono intermedio; estado, nombre y ▣ arriba; proyecto · servidor abajo (hoy, en 80 columnas, el proyecto no entra).</li>"
               "<li><b>proyectos</b>: ícono intermedio; nombre y cantidad de workspaces arriba; labels · repositorios abajo.</li>"
               "<li><b>servidores</b>: sin ícono; estado, nombre y cantidad de workspaces arriba; texto del estado · alias o «esta máquina» abajo.</li>"
               "<li><b>agentes</b>: sin ícono; nombre y origen arriba; nombre largo · en cuántos servidores está instalado abajo.</li>"
               "<li><b>identidades</b>: sin ícono; nombre, «! llaves» y cantidad de proyectos arriba; nombre y correo de git abajo.</li>"
               "</ul>")
    out.append(f'<script id="icons" type="application/json">{json.dumps({k: v["svg"] for k, v in ICONS.items()})}</script>')
    out.append(f"<script>{JS}</script></body></html>")
    return "\n".join(out)


if __name__ == "__main__":
    print(page())
