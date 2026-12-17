package agent

// BuiltinIDs son los identificadores de los agentes que trae yoby, en el orden
// en que se listan (spec agentes, "Agentes incorporados").
var BuiltinIDs = []string{"claude", "codex", "agy", "opencode", "pi"}

// ReservedIDs devuelve los identificadores que no puede usar un agente del
// catálogo, cada uno con su motivo: los incorporados y las carpetas que
// comparten nombre con las de los agentes (user/agents/<agente>/ y
// user/identities/<perfil>/<agente>/), incluida la carpeta vieja del agente SSH.
func ReservedIDs() map[string]string {
	reserved := map[string]string{
		binDirName:        "es la carpeta de los envoltorios de los agentes (user/agents/bin/)",
		runtimesDirName:   "es la carpeta de los runtimes de los agentes (user/agents/runtimes/)",
		LegacySSHAgentDir: "es la carpeta vieja del agente SSH de cada perfil (user/identities/<perfil>/agent/)",
	}
	for _, id := range BuiltinIDs {
		reserved[id] = "es un agente incorporado de yoby"
	}
	return reserved
}

// builtins son las definiciones incorporadas (ADR-0015 y la tabla del diseño
// del cambio experiencia-completa), verificadas en el spike del 2026-12-03.
// Cada una instala con el método oficial del proveedor, y su envoltorio apaga
// la autoactualización y guarda la sesión en {identity}.
var builtins = map[string]Definition{
	"claude": {
		Name:    "Claude Code",
		Install: "curl -fsSL https://claude.ai/install.sh | bash",
		Bin:     ".local/bin/claude",
		Env: map[string]string{
			"CLAUDE_CONFIG_DIR":           IdentityPlaceholder,
			"DISABLE_UPDATES":             "1",
			"DISABLE_AUTOUPDATER":         "1",
			"DISABLE_INSTALLATION_CHECKS": "1",
		},
	},
	"codex": {
		Name: "Codex CLI",
		// El instalador ata la instalación a CODEX_HOME; la sesión va en
		// {identity} por el envoltorio.
		Install: `curl -fsSL https://chatgpt.com/codex/install.sh | CODEX_HOME="$YOBY_AGENT_DIR/home" CODEX_INSTALL_DIR="$YOBY_AGENT_DIR/bin" CODEX_NON_INTERACTIVE=1 sh`,
		Bin:     "bin/codex",
		Env:     map[string]string{"CODEX_HOME": IdentityPlaceholder},
		// Su autoactualización solo se apaga por configuración.
		Args: []string{"-c", "check_for_update_on_startup=false"},
	},
	"agy": {
		Name:    "Antigravity CLI",
		Install: `curl -fsSL https://antigravity.google/cli/install.sh | bash -s -- -d "$YOBY_AGENT_DIR/bin"`,
		Bin:     "bin/agy",
		Env:     map[string]string{"AGY_CLI_DISABLE_AUTO_UPDATE": "true"},
		// Sin keyring, agy guarda la sesión en su home; cambiar HOME haría que
		// git y ssh leyeran otra configuración.
		Links: []string{".gemini", ".config/antigravity"},
	},
	"opencode": {
		Name:    "OpenCode",
		Install: "curl -fsSL https://opencode.ai/v2/install | bash -s -- --no-modify-path",
		Bin:     ".opencode/bin/opencode",
		Env:     map[string]string{"OPENCODE_DISABLE_AUTOUPDATE": "1"},
		// Enlaces y no XDG_*: los heredarían los comandos que lanza el agente.
		Links: []string{".config/opencode", ".local/share/opencode", ".local/state/opencode", ".cache/opencode"},
	},
	"pi": {
		Name:    "Pi",
		Install: `curl -fsSL https://pi.dev/install.sh | PI_CODING_AGENT_DIR="$YOBY_AGENT_DIR" sh`,
		Bin:     "bin/pi",
		Env: map[string]string{
			"PI_CODING_AGENT_DIR":   IdentityPlaceholder,
			"PI_SKIP_VERSION_CHECK": "1",
		},
		Node: ">=22.19",
	},
}
