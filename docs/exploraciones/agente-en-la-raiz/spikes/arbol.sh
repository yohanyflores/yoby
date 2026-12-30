#!/usr/bin/env bash
# Crea el árbol de prueba en $1: un workspace con dos repos dentro de una raíz
# que no es git, un worktree, y un home con la capa del usuario. Cada archivo
# lleva una marca única: INS_ (instrucciones), SKL_ (skill), AGT_ (subagente) y HOOK_ (hook).
set -euo pipefail
B=$1; W=$B/workspace; H=$B/home
skill() { mkdir -p "$1"; printf -- '---\nname: %s\ndescription: %s skill de prueba\n---\ncuerpo\n' "$(basename "$1")" "$2" > "$1/SKILL.md"; }
mkdir -p "$W/repositories" "$H/claude" "$H/codex" "$H/pi" "$H/.config/opencode"
for r in api web; do
  R=$W/repositories/$r; U=${r^^}
  git init -q "$R"
  echo "INS_${U}_AGENTS" > "$R/AGENTS.md"; echo "leeme" > "$R/README.md"
  skill "$R/.agents/skills/deploy" "SKL_${U}_AGENTS_DEPLOY"
  skill "$R/.claude/skills/deploy" "SKL_${U}_CLAUDE_DEPLOY"
  mkdir -p "$R/.claude/agents"
  printf -- '---\nname: rev-%s\ndescription: AGT_%s\n---\nx\n' "$r" "$U" > "$R/.claude/agents/rev-$r.md"
done
for r in api web; do   # un hook por repo, que agrega contexto a cada mensaje
  printf '{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"echo HOOK_%s"}]}]}}' "${r^^}" > "$W/repositories/$r/.claude/settings.json"
done
echo '@AGENTS.md' > "$W/repositories/api/CLAUDE.md"   # api importa AGENTS.md; web solo tiene AGENTS.md
# Capa del usuario, en el ámbito de usuario de cada agente y en la ruta común.
skill "$H/.agents/skills/mio" SKL_USER_AGENTS; skill "$H/claude/skills/mio" SKL_USER_CLAUDE
echo INS_USER_CLAUDE > "$H/claude/CLAUDE.md"; echo INS_USER_CODEX > "$H/codex/AGENTS.md"
echo INS_USER_PI > "$H/pi/AGENTS.md"; echo INS_USER_OPENCODE > "$H/.config/opencode/AGENTS.md"
for r in api web; do git -C "$W/repositories/$r" -c user.name=x -c user.email=x@x add -A; git -C "$W/repositories/$r" -c user.name=x -c user.email=x@x commit -qm x; done
# Arnés de la raíz: $2 dice dónde ponerlo (raiz = junto a los repos, arriba = /workspace, nada).
poner() { printf 'INS_%s\n' "$2" > "$1/AGENTS.md"; skill "$1/.agents/skills/de-$3" "SKL_$2_AGENTS"; skill "$1/.claude/skills/de-$3" "SKL_$2_CLAUDE"; }
touch "$W/.yoby-root"   # marcador para project_root_markers de Codex
# Arnés generado fuera de la raíz, como el que montaría yoby en solo lectura.
G=$W/.arnes; echo INS_GENERADO > "$W/arnes.md"; mkdir -p "$G/skills" "$G/plugin/.claude-plugin"
mv "$W/arnes.md" "$G/AGENTS.md"; echo '{"name":"yoby"}' > "$G/plugin/.claude-plugin/plugin.json"
skill "$G/skills/generado" SKL_GENERADO; ln -s ../skills "$G/plugin/skills"
for r in api web; do ln -s "../../repositories/$r/.agents/skills/deploy" "$G/skills/$r--deploy"; done
case ${2:-nada} in
  raiz) poner "$W/repositories" RAIZ raiz ;;
  arriba) poner "$W" ARRIBA arriba ;;
  ambos) poner "$W/repositories" RAIZ raiz; poner "$W" ARRIBA arriba ;;
  claudemd) echo INS_RAIZ_CLAUDE_MD > "$W/repositories/CLAUDE.md" ;;
  arriba-claudemd) echo INS_ARRIBA_CLAUDE_MD > "$W/CLAUDE.md" ;;
  worktree) mkdir -p "$W/worktrees/arreglo"; echo INS_RAIZ > "$W/worktrees/arreglo/AGENTS.md"
    for r in api web; do git -C "$W/repositories/$r" worktree add -q --relative-paths -b arreglo "$W/worktrees/arreglo/$r"; done ;;
  enlaces) for c in agents claude; do mkdir -p "$W/repositories/.$c/skills"
      for r in api web; do ln -s "../../$r/.$c/skills/deploy" "$W/repositories/.$c/skills/$r--deploy"; done; done ;;
esac
