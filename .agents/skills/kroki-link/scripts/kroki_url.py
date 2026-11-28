#!/usr/bin/env python3
"""Genera un link de Kroki para un diagrama como código.

Uso:
    kroki_url.py <tipo> [archivo] [--format svg|png|pdf]

Lee el código del diagrama desde el archivo o, si no se indica, desde stdin.
No se conecta a ningún servicio: solo construye la URL.

La URL base sale de la variable de entorno KROKI_URL (por defecto
https://kroki.io). Para mantener los diagramas en tu máquina, levanta
Kroki localmente y exporta KROKI_URL=http://localhost:8000.
"""

import argparse
import base64
import os
import sys
import zlib

# Alias aceptados -> tipo de diagrama de Kroki.
TIPOS = {
    "mermaid": "mermaid",
    "d2": "d2",
    "plantuml": "plantuml",
    "puml": "plantuml",
    "c4plantuml": "c4plantuml",
    "structurizr": "structurizr",
    "graphviz": "graphviz",
    "dot": "graphviz",
    "pikchr": "pikchr",
    "nomnoml": "nomnoml",
}

# Límite de URI por defecto del servidor de Kroki (KROKI_MAX_URI_LENGTH).
LIMITE_URI = 4096


def codificar(codigo: str) -> str:
    """Comprime con zlib (nivel 9) y codifica en base64 url-safe sin padding '='.

    Se elimina '=' porque clientes como VS Code / Antigravity percent-encodean
    '=' a '%3D' al abrir enlaces externos y el decodificador de Kroki falla con 400.
    """
    return base64.urlsafe_b64encode(zlib.compress(codigo.encode("utf-8"), 9)).decode("ascii").rstrip("=")


def main() -> int:
    parser = argparse.ArgumentParser(description="Genera un link de Kroki para un diagrama.")
    parser.add_argument("tipo", help="Lenguaje del diagrama: " + ", ".join(sorted(TIPOS)))
    parser.add_argument("archivo", nargs="?", help="Archivo con el diagrama (por defecto, stdin)")
    parser.add_argument("--format", default="svg", choices=["svg", "png", "pdf"], help="Formato de salida")
    args = parser.parse_args()

    tipo = TIPOS.get(args.tipo.lower())
    if tipo is None:
        print(f"error: tipo no soportado '{args.tipo}'. Usa uno de: {', '.join(sorted(TIPOS))}", file=sys.stderr)
        return 2

    if args.archivo:
        with open(args.archivo, encoding="utf-8") as f:
            codigo = f.read()
    else:
        codigo = sys.stdin.read()

    if not codigo.strip():
        print("error: el diagrama está vacío", file=sys.stderr)
        return 2

    base = os.environ.get("KROKI_URL", "https://kroki.io").rstrip("/")
    url = f"{base}/{tipo}/{args.format}/{codificar(codigo)}"

    if len(url) > LIMITE_URI:
        print(
            f"aviso: la URL mide {len(url)} caracteres y supera el límite por defecto de Kroki ({LIMITE_URI}); "
            "puede fallar. Simplifica el diagrama o usa un Kroki propio con un límite mayor.",
            file=sys.stderr,
        )

    print(url)
    return 0


if __name__ == "__main__":
    sys.exit(main())
