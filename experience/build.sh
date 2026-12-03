#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
IMAGE_REF="localhost/yoby/experience:dev"

# Sin la atestación de procedencia, que buildx agrega por defecto: lleva la hora
# de cada build y cambia el ID de la imagen aunque nada haya cambiado, y yoby
# compara ese ID para avisar que un contenedor está desactualizado (ADR-0013).
docker build --provenance=false -t "$IMAGE_REF" "$@" "$SCRIPT_DIR"
