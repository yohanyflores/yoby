#!/usr/bin/env python3
"""Lista qué marcas del árbol de prueba vio el modelo en cada petición."""
import glob
import json
import re
import sys

vistas = []
for ruta in sorted(glob.glob(sys.argv[1] + "/*.json")):
    texto = json.dumps(json.load(open(ruta)), ensure_ascii=False)
    nuevas = [m for m in dict.fromkeys(re.findall(r"(?:INS|SKL|HOOK|AGT)_[A-Z0-9_]+", texto)) if m not in vistas]
    vistas += nuevas
    print(f"  petición {ruta.rsplit('/', 1)[1][:2]}: {' '.join(nuevas) or '(nada nuevo)'}")
