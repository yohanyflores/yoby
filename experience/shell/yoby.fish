# Shell de la experiencia para fish (ADR-0016), en /etc/fish/conf.d/: fish lo
# lee antes que la configuración del usuario.
if status is-interactive
    command -q mise; and mise activate fish | source
    command -q starship; and starship init fish | source
    command -q zoxide; and zoxide init fish | source
    # fzf antes que atuin: atuin se queda con Ctrl-R.
    command -q fzf; and fzf --fish | source
    command -q atuin; and atuin init fish | source
    command -q direnv; and direnv hook fish | source
end
