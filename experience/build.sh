#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
IMAGE_REF="localhost/yoby/experience:dev"

docker build -t "$IMAGE_REF" "$@" "$SCRIPT_DIR"
