#!/usr/bin/env bash
# Regenera los lockfiles de la experiencia (ADR-0016):
#
# - experience/mise/mise.lock desde experience/mise/config.toml: la URL y el
#   checksum de cada herramienta para linux-x64 y linux-arm64.
# - experience/python/<app>.txt desde <app>.in: todas las dependencias, con sus
#   hashes, para las dos arquitecturas. Después comprueba que cada una tiene
#   wheel para x86_64 y aarch64: la imagen no trae compilador.
#
# Corre `mise lock` en un contenedor efímero de la imagen de experiencia local
# (experience/build.sh, o la de YOBY_EXPERIENCE_IMAGE), con el UID del usuario.
# Si existe GITHUB_TOKEN, se lo pasa, por el límite de consultas sin autenticar
# de la API de GitHub.
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
IMAGE_REF="${YOBY_EXPERIENCE_IMAGE:-localhost/yoby/experience:dev}"
# Las mismas imágenes, fijadas por digest, que usa el Dockerfile.
BASE_REF="$(sed -n 's/^FROM \(debian:[^ ]*\)$/\1/p' "$SCRIPT_DIR/Dockerfile")"
UV_REF="$(sed -n 's/^FROM \(ghcr.io\/astral-sh\/uv:[^ ]*\) AS uv$/\1/p' "$SCRIPT_DIR/Dockerfile")"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/.mise"
cp "$SCRIPT_DIR/mise/config.toml" "$work/.mise/config.toml"
if [[ -f "$SCRIPT_DIR/mise/mise.lock" ]]; then
    cp "$SCRIPT_DIR/mise/mise.lock" "$work/.mise/mise.lock"
fi

env_args=()
for name in GITHUB_TOKEN MISE_GITHUB_TOKEN; do
    if [[ -n "${!name:-}" ]]; then
        env_args+=(-e "$name")
    fi
done

docker run --rm --pull never \
    --entrypoint mise \
    --user "$(id -u):$(id -g)" \
    -e HOME=/tmp \
    -e MISE_TRUSTED_CONFIG_PATHS=/lock \
    "${env_args[@]}" \
    -v "${work}:/lock" \
    -w /lock \
    "$IMAGE_REF" \
    lock --platform linux-x64,linux-arm64

cp "$work/.mise/mise.lock" "$SCRIPT_DIR/mise/mise.lock"
echo "experience/mise/mise.lock actualizado"

# uv corre sobre la base de la imagen, montado desde su imagen oficial.
uv() {
    docker run --rm --pull missing \
        --mount "type=image,source=${UV_REF},target=/uv" \
        --user "$(id -u):$(id -g)" \
        -e HOME=/tmp -e UV_CACHE_DIR=/tmp/uv-cache \
        -v "$SCRIPT_DIR/python:/py" -w /py \
        "$BASE_REF" /uv/uv "$@"
}

docker pull -q "$UV_REF" >/dev/null
for in_file in "$SCRIPT_DIR"/python/*.in; do
    app="$(basename "$in_file" .in)"
    uv pip compile --universal --generate-hashes --python-version 3.13 \
        --no-header -q "$app.in" -o "$app.txt"
    for platform in x86_64-manylinux_2_28 aarch64-manylinux_2_28; do
        uv pip compile --only-binary :all: --python-platform "$platform" \
            --python-version 3.13 -q "$app.txt" -o /dev/null
    done
    echo "experience/python/$app.txt actualizado"
done
