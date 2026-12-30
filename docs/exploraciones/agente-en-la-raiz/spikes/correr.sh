#!/usr/bin/env bash
# correr.sh <agente> <arbol: nada|raiz|arriba|ambos> <carpeta relativa a /workspace> <rutas a leer, con ':'> [args del agente…]
# Corre el agente contra el modelo falso con un HOME temporal y muestra las marcas que vio el modelo.
set -euo pipefail
aqui=$(cd "$(dirname "$0")" && pwd); agente=$1; arbol=$2; cwd=$3; leer=$4; shift 4
B=$(mktemp -d "${TMPDIR:-/tmp}/raiz.XXXXXX"); trap 'kill $srv 2>/dev/null || true; rm -rf "$B"' EXIT
bash "$aqui/arbol.sh" "$B" "$arbol"; W=$B/workspace; H=$B/home; P=$((20000 + RANDOM % 20000))
abs=""; IFS=: read -ra rs <<< "$leer"; for r in "${rs[@]}"; do [ -n "$r" ] && abs+="$W/$r:"; done
python3 "$aqui/modelo_falso.py" "$P" "$B/req" "$abs" & srv=$!
for _ in $(seq 50); do curl -s -o /dev/null "http://127.0.0.1:$P/" && break; sleep 0.1; done
args=(); for a in "$@"; do args+=("${a//@W/$W}"); done
limpio=(env -i "PATH=$PATH" "HOME=$H" "TERM=xterm" "LANG=C.UTF-8" "TMPDIR=$B" ${EXTRA_ENV:+${EXTRA_ENV//@W/$W}})
cd "$W/$cwd"
case $agente in
  claude) cmd=("${limpio[@]}" CLAUDE_CONFIG_DIR="$H/claude" ANTHROPIC_BASE_URL="http://127.0.0.1:$P" ANTHROPIC_API_KEY=falsa CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 DISABLE_AUTOUPDATER=1 claude -p hola --model claude-sonnet-5-5 "${args[@]}") ;;
  codex) printf 'model="falso"\nmodel_provider="f"\n[model_providers.f]\nname="f"\nbase_url="http://127.0.0.1:%s/v1"\nwire_api="responses"\n' "$P" > "$H/codex/config.toml"
    cmd=("${limpio[@]}" CODEX_HOME="$H/codex" codex exec --skip-git-repo-check -s danger-full-access "${args[@]}" hola) ;;
  pi) printf '{"providers":{"f":{"baseUrl":"http://127.0.0.1:%s/v1","api":"openai-completions","apiKey":"falsa","models":[{"id":"falso"}]}}}' "$P" > "$H/pi/models.json"
    cmd=("${limpio[@]}" PI_CODING_AGENT_DIR="$H/pi" PI_OFFLINE=1 pi -p --provider f --model falso "${args[@]}" hola) ;;
  opencode) printf '{"model":"f/falso","small_model":"f/falso","provider":{"f":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:%s/v1","apiKey":"falsa"},"models":{"falso":{}}}}}' "$P" > "$H/.config/opencode/opencode.json"
    cmd=("${limpio[@]}" OPENCODE_DISABLE_AUTOUPDATE=1 opencode run "${args[@]}" hola) ;;
esac
timeout 90 "${cmd[@]}" < /dev/null > "$B/salida" 2>&1 || { echo "  (salió con $?)"; tail -5 "$B/salida" | cut -c1-400; }
python3 "$aqui/marcas.py" "$B/req"
[ -z "${GUARDAR:-}" ] || { mkdir -p "$GUARDAR"; cp -r "$B/req/." "$GUARDAR/"; }
