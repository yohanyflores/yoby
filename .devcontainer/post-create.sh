#!/usr/bin/env bash
# Se ejecuta una vez, al crear el contenedor de desarrollo.
set -euo pipefail

# Dependencias de Go.
go mod download

# mise y openspec: AGENTS.md usa `mise exec -- openspec …`.
if ! command -v mise >/dev/null 2>&1 && [ ! -x "$HOME/.local/bin/mise" ]; then
    curl -fsSL https://mise.run | sh
fi
MISE="$HOME/.local/bin/mise"
"$MISE" use --global node@lts npm:@fission-ai/openspec@2.2.0
grep -q 'mise activate bash' "$HOME/.bashrc" ||
    echo 'eval "$(~/.local/bin/mise activate bash)"' >>"$HOME/.bashrc"

"$MISE" exec -- openspec --version
go version
