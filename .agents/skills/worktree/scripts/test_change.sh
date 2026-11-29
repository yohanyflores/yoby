#!/usr/bin/env bash
# Prueba change.sh en un repositorio temporal, con la configuración de git aislada.
#   bash .agents/skills/worktree/scripts/test_change.sh
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/change.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME=$tmp GIT_CONFIG_GLOBAL=$tmp/gitconfig GIT_CONFIG_NOSYSTEM=1
git config --global user.name test
git config --global user.email test@example.invalid
git config --global init.defaultBranch main

fails=0
ok() { printf 'ok   %s\n' "$1"; }
ko() { printf 'FAIL %s\n' "$1"; fails=$((fails + 1)); }
# expect_fail <descripción> <texto esperado en stderr> <comando…>
expect_fail() {
	local desc=$1 want=$2; shift 2
	local err
	if err=$("$@" 2>&1 >/dev/null); then ko "$desc (no falló)"; return; fi
	[[ $err == *"$want"* ]] && ok "$desc" || ko "$desc (stderr: $err)"
}

repo=$tmp/proj
git init -q "$repo"
cd "$repo"
echo uno >a.txt && git add a.txt && git commit -qm inicial
wt=$tmp/proj.worktrees/demo

expect_fail "nombre inválido" "nombre inválido" "$script" new Demo_X

"$script" new demo >/dev/null 2>&1
[[ -d $wt && $(git -C "$wt" branch --show-current) == change/demo ]] && ok "new crea worktree y rama" || ko "new crea worktree y rama"

expect_fail "new repetido" "ya existe" "$script" new demo
expect_fail "new desde el worktree" "copia principal" bash -c "cd '$wt' && '$script' new otro"

expect_fail "close sin mensaje" "uso:" "$script" close demo
expect_fail "close sin commits" "nada que integrar" "$script" close demo -m x

echo tmp >"$wt/t.txt" && git -C "$wt" add -A && git -C "$wt" commit -qm tmp
git -C "$wt" rm -q t.txt && git -C "$wt" commit -qm "deshace tmp"
expect_fail "close sin cambios netos" "cambios netos" "$script" close demo -m x
[[ ! -f .git/SQUASH_MSG ]] && ok "sin cambios netos no deja SQUASH_MSG" || ko "sin cambios netos no deja SQUASH_MSG"

echo dos >"$wt/b.txt"
expect_fail "close con worktree sucio" "commit final" "$script" close demo -m x
git -C "$wt" add -A && git -C "$wt" commit -qm "wip 1"

echo sucio >>a.txt && git add a.txt
expect_fail "close con la base en el stage" "squash los absorbería" "$script" close demo -m x
git restore --staged --worktree a.txt

echo base >c.txt && git add c.txt && git commit -qm "fast-track en main"
expect_fail "close con la base avanzada" "avanzó" "$script" close demo -m x
git -C "$wt" merge -q --no-edit main

"$script" close demo -m "feat(demo): resumen" >/dev/null
[[ $(git log -1 --format=%s) == "feat(demo): resumen" && -f b.txt && -f c.txt ]] && ok "close integra con squash" || ko "close integra con squash"
[[ $(git rev-list --count HEAD) -eq 3 ]] && ok "un solo commit en la base" || ko "un solo commit en la base"
[[ ! -e $wt && ! -e $tmp/proj.worktrees ]] && ok "close quita el worktree y su carpeta" || ko "close quita el worktree y su carpeta"
git show-ref --verify --quiet refs/heads/change/demo && ko "close borra la rama" || ok "close borra la rama"

git switch -q -c change/rara
expect_fail "close con la copia principal en change/*" "rama base" "$script" close demo -m x
git switch -q main && git branch -q -D change/rara

mkdir -p sub && (cd sub && "$script" new desde-sub >/dev/null 2>&1)
[[ -d $tmp/proj.worktrees/desde-sub ]] && ok "new desde un subdirectorio" || ko "new desde un subdirectorio"

[[ $fails -eq 0 ]] || { printf '%d fallos\n' "$fails"; exit 1; }
echo "todo ok"
