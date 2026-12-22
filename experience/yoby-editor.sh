#!/bin/sh
# Editor por defecto de la experiencia (ADR-0034): abre los archivos con el
# editor del workspace, $VISUAL o $EDITOR de las capas de mise, o nvim si no
# declaran ninguno. Lo usan los programas que corren sin mise activado, como el
# servidor de zellij al editar el historial de un panel.
#
# Las variables heredadas se descartan, porque EDITOR es este mismo comando, y
# una capa que lo declare a él cuenta como si no declarara nada: si no, se
# llamaría a sí mismo sin fin. mise corre desde /workspace, donde están sus
# capas, y el editor, en la carpeta de origen.
unset EDITOR VISUAL
# shellcheck disable=SC2016 # las expande el sh que lanza mise
exec mise --cd /workspace exec -- sh -c '
cd "$1" || exit 1
shift
for editor in "$VISUAL" "$EDITOR" nvim; do
    case "${editor%% *}" in
    "" | yoby-editor | */yoby-editor) ;;
    *) exec $editor "$@" ;;
    esac
done' yoby-editor "$PWD" "$@"
