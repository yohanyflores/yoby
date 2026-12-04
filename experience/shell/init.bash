# Shell de la experiencia para bash (ADR-0016). /etc/bash.bashrc lo carga en
# cada shell interactiva, después de `mise activate bash`, así que sigue activo
# aunque el perfil reemplace ~/.bashrc. Cada herramienta se inicializa solo si
# está en el PATH: un proyecto puede fijar otra versión o ninguna.
command -v starship >/dev/null 2>&1 && eval "$(starship init bash)"
command -v zoxide >/dev/null 2>&1 && eval "$(zoxide init bash)"
# fzf antes que atuin: atuin se queda con Ctrl-R.
command -v fzf >/dev/null 2>&1 && eval "$(fzf --bash)"
command -v atuin >/dev/null 2>&1 && eval "$(atuin init bash)"
command -v direnv >/dev/null 2>&1 && eval "$(direnv hook bash)"
