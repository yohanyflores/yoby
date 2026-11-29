#!/usr/bin/env bash
# Ciclo de vida del worktree de un cambio. Se ejecuta desde la copia principal.
#
#   change.sh new   <cambio>                 crea ../<repo>.worktrees/<cambio> en la rama change/<cambio>
#   change.sh close <cambio> -m "<mensaje>"  integra la rama en la base con un squash y limpia
#
# La rama base es la que está abierta en la copia principal.
set -euo pipefail

die() { printf 'change: %s\n' "$*" >&2; exit 1; }

usage() {
	cat >&2 <<'USO'
uso:
  change.sh new   <cambio>
  change.sh close <cambio> -m "<mensaje del commit en la base>"
USO
	exit 2
}

# Comprueba que estamos en la copia principal y define top, base, wt y branch.
locate() {
	local name=$1
	[[ $name =~ ^[a-z0-9][a-z0-9-]*$ ]] || die "nombre inválido '$name': usa kebab-case (a-z, 0-9, -)"
	git rev-parse --is-inside-work-tree >/dev/null 2>&1 || die "no estás dentro de un repositorio git"
	local gitdir common
	gitdir=$(git rev-parse --absolute-git-dir)
	common=$(git rev-parse --path-format=absolute --git-common-dir)
	[[ $gitdir == "$common" ]] || die "estás dentro de un worktree; ejecuta esto desde la copia principal"
	top=$(git rev-parse --show-toplevel)
	base=$(git -C "$top" branch --show-current)
	[[ -n $base ]] || die "la copia principal no está en una rama (HEAD separado)"
	[[ $base != change/* ]] || die "la copia principal está en '$base'; debe estar en la rama base"
	branch="change/$name"
	wt="$(dirname "$top")/$(basename "$top").worktrees/$name"
}

cmd_new() {
	[[ $# -eq 1 ]] || usage
	locate "$1"
	git -C "$top" show-ref --verify --quiet "refs/heads/$branch" && die "la rama $branch ya existe"
	[[ ! -e $wt ]] || die "ya existe $wt"
	if [[ -n $(git -C "$top" status --porcelain) ]]; then
		printf 'change: aviso: la copia principal tiene cambios sin commitear; el worktree parte de %s y no los incluye\n' "$base" >&2
	fi
	git -C "$top" worktree add "$wt" -b "$branch" "$base"
	printf '\nWorktree listo: %s (rama %s, desde %s).\n' "$wt" "$branch" "$base"
	printf 'Abre la sesión del agente en esa carpeta y trabaja ahí todo el ciclo.\n'
}

cmd_close() {
	local name="" msg=""
	while [[ $# -gt 0 ]]; do
		case $1 in
			-m) [[ $# -ge 2 ]] || usage; msg=$2; shift 2 ;;
			-*) usage ;;
			*) [[ -z $name ]] || usage; name=$1; shift ;;
		esac
	done
	[[ -n $name && -n $msg ]] || usage
	locate "$name"

	# Comprobaciones antes de tocar nada.
	git -C "$top" show-ref --verify --quiet "refs/heads/$branch" || die "no existe la rama $branch"
	[[ -d $wt ]] || die "no existe el worktree $wt"
	[[ $(git -C "$wt" branch --show-current) == "$branch" ]] || die "$wt no está en la rama $branch"
	[[ -z $(git -C "$top" status --porcelain) ]] ||
		die "la copia principal ($base) tiene cambios sin commitear o en el stage; el squash los absorbería"
	[[ -z $(git -C "$wt" status --porcelain) ]] ||
		die "el worktree tiene cambios sin commitear; falta el commit final en $branch (git add -A && git commit)"
	[[ $(git -C "$top" rev-list --count "$base..$branch") -gt 0 ]] ||
		die "$branch no tiene commits nuevos respecto de $base; nada que integrar"
	! git -C "$top" diff --quiet "$base" "$branch" ||
		die "$branch no tiene cambios netos respecto de $base; nada que integrar"
	git -C "$top" merge-base --is-ancestor "$base" "$branch" ||
		die "$base avanzó desde que se creó $branch; en el worktree: git merge $base (si hay conflictos, resuélvelos y commitea) y corre los tests"

	git -C "$top" merge --squash "$branch"
	git -C "$top" commit -m "$msg"

	# Solo se limpia si la base quedó idéntica a la rama.
	git -C "$top" diff --quiet HEAD "$branch" ||
		die "la base no quedó igual a $branch después del squash; no se borra nada, revisa a mano"

	git -C "$top" worktree remove "$wt"
	git -C "$top" branch -D "$branch"
	rmdir "$(dirname "$wt")" 2>/dev/null || true
	printf '\n%s integrado en %s (%s). Worktree y rama borrados.\n' "$branch" "$base" "$(git -C "$top" rev-parse --short HEAD)"
}

[[ $# -ge 1 ]] || usage
sub=$1; shift
case $sub in
	new) cmd_new "$@" ;;
	close) cmd_close "$@" ;;
	*) usage ;;
esac
