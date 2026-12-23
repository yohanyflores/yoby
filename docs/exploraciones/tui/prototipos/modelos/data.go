package main

import (
	"slices"
	"strings"
)

type wsState int

const (
	wsRunning wsState = iota
	wsStopped
	wsUnknown
)

type targetState int

const (
	tgOnline targetState = iota
	tgUnreachable
)

type repoStatus struct {
	name     string
	branch   string
	changes  int
	unpushed int
	stashes  int
}

func (r repoStatus) pending() bool {
	return r.changes > 0 || r.unpushed > 0 || r.stashes > 0
}

type workspace struct {
	name       string
	project    string
	target     string
	identity   string
	branch     string
	state      wsState
	windows    int // >0: ya tiene ventana abierta (su panel TUI lo atiende)
	lastUsed   string
	experience string
	expUpgrade string // vacío si está al día
	reviewed   string
	repos      []repoStatus
	busy       string // descripción del paso en curso
	busyStep   int
	busyTotal  int
	err        string
}

func (w workspace) hasPending() bool {
	for _, r := range w.repos {
		if r.pending() {
			return true
		}
	}
	return false
}

func (w workspace) isBusy() bool {
	return w.busy != ""
}

type project struct {
	id         string
	icon       int // 1..6 (DiceBear)
	labels     []string
	identities []string
	repos      []string // el primero es el principal
	miseStatus string   // "al día", "lock pendiente", "import disponible"
	miseTools  []string
}

type targetAgent struct {
	name    string
	version string
	latest  string
}

func (a targetAgent) hasUpgrade() bool {
	return a.latest != "" && a.latest != a.version
}

type target struct {
	id         string
	sshAlias   string // vacío si es local
	root       string
	isLocal    bool
	state      targetState
	errDetail  string
	dockerVer  string
	experience string
	expLatest  string
	agents     []targetAgent
	retrying   bool
}

type agentAccount struct {
	id       string
	agent    string // claude, codex, gemini
	target   string
	identity string
	name     string
	active   bool
	lastUsed string
}

type identity struct {
	id          string
	keys        []string
	gitName     string
	gitEmail    string
	agentLoaded bool
}

type profileInfo struct {
	tools      []string
	persist    []string
	lockStatus string
	dotfiles   int
}

// store concentra todas las entidades del manager y aplica el aislamiento
// estricto por labels (un cliente nunca ve nombres ni avisos de otro).
type store struct {
	labels       []string
	activeLabels map[string]bool
	projects     []project
	targets      []target
	identities   []identity
	workspaces   []workspace
	accounts     []agentAccount
	profile      profileInfo
}

func sampleStore() store {
	return store{
		labels:       []string{"acme", "globex", "personal"},
		activeLabels: map[string]bool{},
		identities: []identity{
			{
				id:          "personal",
				keys:        []string{"~/.ssh/id_ed25519_personal"},
				gitName:     "Yohany Flores",
				gitEmail:    "yohany@personal.dev",
				agentLoaded: true,
			},
			{
				id:          "trabajo",
				keys:        []string{"~/.ssh/id_ed25519_acme", "~/.ssh/id_ed25519_github_work"},
				gitName:     "Yohany Flores",
				gitEmail:    "yflores@acme.io",
				agentLoaded: true,
			},
			{
				id:          "cliente-globex",
				keys:        []string{"~/.ssh/id_ed25519_globex"},
				gitName:     "Yohany Flores (Ext)",
				gitEmail:    "yflores@globex.example",
				agentLoaded: false,
			},
		},
		targets: []target{
			{
				id:         "laptop",
				sshAlias:   "",
				root:       "~/.local/share/yoby",
				isLocal:    true,
				state:      tgOnline,
				dockerVer:  "29.1.2",
				experience: "v6",
				expLatest:  "v6",
				agents: []targetAgent{
					{name: "claude", version: "2.1.4", latest: "2.1.4"},
					{name: "codex", version: "0.98.0", latest: "0.99.1"},
					{name: "gemini", version: "1.4.0", latest: "1.4.0"},
				},
			},
			{
				id:         "srv-casa",
				sshAlias:   "srv-casa",
				root:       "~/yoby",
				isLocal:    false,
				state:      tgOnline,
				dockerVer:  "28.4.0",
				experience: "v5",
				expLatest:  "v6",
				agents: []targetAgent{
					{name: "claude", version: "2.1.2", latest: "2.1.4"},
					{name: "codex", version: "0.98.0", latest: "0.99.1"},
					{name: "gemini", version: "1.4.0", latest: "1.4.0"},
				},
			},
			{
				id:         "vps-1",
				sshAlias:   "vps-globex",
				root:       "/srv/yoby",
				isLocal:    false,
				state:      tgUnreachable,
				errDetail:  "SSH timeout tras 5 s (vps-globex)",
				dockerVer:  "—",
				experience: "v5",
				expLatest:  "v6",
				agents: []targetAgent{
					{name: "claude", version: "2.0.9", latest: "2.1.4"},
				},
			},
		},
		projects: []project{
			{
				id:         "yoby",
				icon:       1,
				labels:     []string{"personal"},
				identities: []string{"personal"},
				repos:      []string{"git@github.com:yohanyflores/yoby.git", "git@github.com:yohanyflores/yoby-docs.git"},
				miseStatus: "al día",
				miseTools:  []string{"go@1.27.5", "golangci-lint@2.1", "openspec@0.5"},
			},
			{
				id:         "pagos",
				icon:       2,
				labels:     []string{"acme"},
				identities: []string{"trabajo"},
				repos:      []string{"git@github.com:acme/pagos-api.git", "git@github.com:acme/pagos-sdk.git"},
				miseStatus: "import disponible",
				miseTools:  []string{"go@1.26.2", "buf@1.47", "psql@16"},
			},
			{
				id:         "facturas",
				icon:       6,
				labels:     []string{"acme"},
				identities: []string{"trabajo", "personal"},
				repos:      []string{"git@github.com:acme/facturas.git"},
				miseStatus: "lock pendiente",
				miseTools:  []string{"node@22.14", "pnpm@10"},
			},
			{
				id:         "landing",
				icon:       3,
				labels:     []string{"acme"},
				identities: []string{"trabajo"},
				repos:      []string{"git@github.com:acme/landing.git"},
				miseStatus: "al día",
				miseTools:  []string{"node@22.14", "astro@5"},
			},
			{
				id:         "infra",
				icon:       4,
				labels:     []string{"globex"},
				identities: []string{"cliente-globex"},
				repos:      []string{"git@gitlab.globex.example:ops/infra.git"},
				miseStatus: "al día",
				miseTools:  []string{"opentofu@1.9", "kubectl@1.32"},
			},
			{
				id:         "notas",
				icon:       5,
				labels:     []string{"personal"},
				identities: []string{"personal"},
				repos:      []string{"git@github.com:yohanyflores/notas.git"},
				miseStatus: "al día",
				miseTools:  []string{"zk@0.14"},
			},
		},
		workspaces: []workspace{
			{
				name:       "yoby-main",
				project:    "yoby",
				target:     "laptop",
				identity:   "personal",
				branch:     "main",
				state:      wsRunning,
				windows:    1,
				lastUsed:   "4 min",
				experience: "v6",
				reviewed:   "hace 1 min",
				repos: []repoStatus{
					{name: "yoby", branch: "main"},
					{name: "yoby-docs", branch: "main"},
				},
			},
			{
				name:       "api-pagos",
				project:    "pagos",
				target:     "srv-casa",
				identity:   "trabajo",
				branch:     "develop",
				state:      wsRunning,
				windows:    0,
				lastUsed:   "2 h",
				experience: "v5",
				expUpgrade: "v6",
				reviewed:   "hace 2 min",
				repos: []repoStatus{
					{name: "pagos-api", branch: "develop", changes: 3, unpushed: 2, stashes: 1},
					{name: "pagos-sdk", branch: "main"},
				},
			},
			{
				name:       "yoby-tui",
				project:    "yoby",
				target:     "laptop",
				identity:   "personal",
				branch:     "feat/tui-manager",
				state:      wsStopped,
				windows:    0,
				lastUsed:   "ayer",
				experience: "v6",
				reviewed:   "ayer",
				repos: []repoStatus{
					{name: "yoby", branch: "feat/tui-manager", changes: 4, unpushed: 1},
					{name: "yoby-docs", branch: "main"},
				},
			},
			{
				name:       "pagos-local",
				project:    "pagos",
				target:     "laptop",
				identity:   "trabajo",
				branch:     "fix/reintentos",
				state:      wsStopped,
				windows:    0,
				lastUsed:   "ayer",
				experience: "v6",
				reviewed:   "hace 18 h",
				repos: []repoStatus{
					{name: "pagos-api", branch: "fix/reintentos", unpushed: 2},
					{name: "pagos-sdk", branch: "main"},
				},
			},
			{
				name:       "notas",
				project:    "notas",
				target:     "laptop",
				identity:   "personal",
				branch:     "main",
				state:      wsRunning,
				windows:    1,
				lastUsed:   "2 d",
				experience: "v6",
				reviewed:   "hace 2 d",
				repos: []repoStatus{
					{name: "notas", branch: "main"},
				},
			},
			{
				name:       "web-landing",
				project:    "landing",
				target:     "srv-casa",
				identity:   "trabajo",
				branch:     "campaign/q1",
				state:      wsStopped,
				windows:    0,
				lastUsed:   "5 d",
				experience: "v5",
				expUpgrade: "v6",
				reviewed:   "hace 5 d",
				repos: []repoStatus{
					{name: "landing", branch: "campaign/q1"},
				},
			},
			{
				name:       "infra",
				project:    "infra",
				target:     "vps-1",
				identity:   "cliente-globex",
				branch:     "prod",
				state:      wsUnknown,
				windows:    0,
				lastUsed:   "13 d",
				experience: "v5",
				expUpgrade: "v6",
				reviewed:   "sin revisar",
				repos: []repoStatus{
					{name: "infra", branch: "prod"},
				},
			},
		},
		accounts: []agentAccount{
			{id: "acc-1", agent: "claude", target: "srv-casa", identity: "trabajo", name: "acme-pro", active: true, lastUsed: "hace 2 h"},
			{id: "acc-2", agent: "claude", target: "srv-casa", identity: "trabajo", name: "acme-backup", active: false, lastUsed: "hace 4 d"},
			{id: "acc-3", agent: "claude", target: "laptop", identity: "personal", name: "yohany-max", active: true, lastUsed: "hace 4 min"},
			{id: "acc-4", agent: "codex", target: "laptop", identity: "personal", name: "personal-plus", active: true, lastUsed: "hace 20 min"},
			{id: "acc-5", agent: "codex", target: "laptop", identity: "personal", name: "personal-team", active: false, lastUsed: "hace 3 d"},
			{id: "acc-6", agent: "codex", target: "laptop", identity: "trabajo", name: "acme-codex", active: true, lastUsed: "ayer"},
			{id: "acc-7", agent: "claude", target: "vps-1", identity: "cliente-globex", name: "globex-corp", active: true, lastUsed: "hace 13 d"},
		},
		profile: profileInfo{
			tools:      []string{"gh@2.68", "gh-dash@4.12", "twg@1.6.1", "lazygit@0.48"},
			persist:    []string{"~/.config/gh (identity)", "~/.config/twg (identity)", "~/.config/nvim (user)", "~/.cache/go-build (workspace)"},
			lockStatus: "al día",
			dotfiles:   7,
		},
	}
}

func (s *store) hasLabelFilter() bool {
	return len(s.activeLabels) > 0
}

func (s *store) activeLabelList() []string {
	var out []string
	for _, l := range s.labels {
		if s.activeLabels[l] {
			out = append(out, l)
		}
	}
	return out
}

func (s *store) projectMatchesLabels(p project) bool {
	if !s.hasLabelFilter() {
		return true
	}
	for _, l := range p.labels {
		if s.activeLabels[l] {
			return true
		}
	}
	return false
}

func (s *store) projectByID(id string) (project, bool) {
	for _, p := range s.projects {
		if p.id == id {
			return p, true
		}
	}
	return project{id: id}, false
}

func (s *store) targetByID(id string) (target, bool) {
	for _, t := range s.targets {
		if t.id == id {
			return t, true
		}
	}
	return target{id: id}, false
}

func (s *store) identityByID(id string) (identity, bool) {
	for _, idn := range s.identities {
		if idn.id == id {
			return idn, true
		}
	}
	return identity{id: id}, false
}

func (s *store) visibleProjects(query string) []project {
	var out []project
	q := strings.ToLower(strings.TrimSpace(query))
	for _, p := range s.projects {
		if !s.projectMatchesLabels(p) {
			continue
		}
		if q != "" && !containsFold(p.id, q) && !containsAnyFold(p.labels, q) && !containsAnyFold(p.repos, q) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (s *store) visibleWorkspaces(projFilter, targetFilter, query string) []int {
	var out []int
	q := strings.ToLower(strings.TrimSpace(query))
	for i, w := range s.workspaces {
		p, ok := s.projectByID(w.project)
		if !ok || !s.projectMatchesLabels(p) {
			continue
		}
		if projFilter != "" && w.project != projFilter {
			continue
		}
		if targetFilter != "" && w.target != targetFilter {
			continue
		}
		if q != "" && !containsFold(w.name, q) && !containsFold(w.project, q) && !containsFold(w.target, q) && !containsFold(w.branch, q) {
			continue
		}
		out = append(out, i)
	}
	return out
}

// visibleTargets respeta aislamiento de labels: con filtro activo, solo muestra
// la máquina local y los servidores que usan los proyectos visibles.
func (s *store) visibleTargets(query string) []target {
	used := map[string]bool{}
	if s.hasLabelFilter() {
		for _, w := range s.workspaces {
			if p, ok := s.projectByID(w.project); ok && s.projectMatchesLabels(p) {
				used[w.target] = true
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []target
	for _, t := range s.targets {
		if s.hasLabelFilter() && !t.isLocal && !used[t.id] {
			continue
		}
		if q != "" && !containsFold(t.id, q) && !containsFold(t.sshAlias, q) && !containsFold(t.root, q) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (s *store) visibleIdentities(query string) []identity {
	allowed := map[string]bool{}
	if s.hasLabelFilter() {
		for _, p := range s.visibleProjects("") {
			for _, id := range p.identities {
				allowed[id] = true
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []identity
	for _, idn := range s.identities {
		if s.hasLabelFilter() && !allowed[idn.id] {
			continue
		}
		if q != "" && !containsFold(idn.id, q) && !containsFold(idn.gitEmail, q) && !containsFold(idn.gitName, q) {
			continue
		}
		out = append(out, idn)
	}
	return out
}

func (s *store) visibleAccounts(query string) []int {
	vTargets := map[string]bool{}
	for _, t := range s.visibleTargets("") {
		vTargets[t.id] = true
	}
	vIdents := map[string]bool{}
	for _, idn := range s.visibleIdentities("") {
		vIdents[idn.id] = true
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []int
	for i, acc := range s.accounts {
		if !vTargets[acc.target] || !vIdents[acc.identity] {
			continue
		}
		if q != "" && !containsFold(acc.agent, q) && !containsFold(acc.name, q) && !containsFold(acc.target, q) && !containsFold(acc.identity, q) {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (s *store) unreachableVisibleTargets() []target {
	var out []target
	for _, t := range s.visibleTargets("") {
		if t.state == tgUnreachable {
			out = append(out, t)
		}
	}
	return out
}

func (s *store) projectWSCount(projectID string) int {
	n := 0
	for _, w := range s.workspaces {
		if w.project == projectID {
			n++
		}
	}
	return n
}

func (s *store) targetWSCounts(targetID string) (total, running int) {
	for _, w := range s.workspaces {
		p, ok := s.projectByID(w.project)
		if !ok || !s.projectMatchesLabels(p) {
			continue
		}
		if w.target == targetID {
			total++
			if w.state == wsRunning {
				running++
			}
		}
	}
	return total, running
}

func (s *store) targetAllWSCount(targetID string) int {
	n := 0
	for _, w := range s.workspaces {
		if w.target == targetID {
			n++
		}
	}
	return n
}

func (s *store) identityProjects(identityID string) []string {
	var out []string
	for _, p := range s.visibleProjects("") {
		if slices.Contains(p.identities, identityID) {
			out = append(out, p.id)
		}
	}
	return out
}

func (s *store) identityAllProjectsCount(identityID string) int {
	n := 0
	for _, p := range s.projects {
		if slices.Contains(p.identities, identityID) {
			n++
		}
	}
	return n
}

// affectedWorkspaces devuelve todos los workspaces visibles que comparten
// (target, identity) y por tanto cambian juntos al rotar una cuenta de agente.
func (s *store) affectedWorkspaces(targetID, identityID string) []string {
	var out []string
	for _, w := range s.workspaces {
		p, ok := s.projectByID(w.project)
		if !ok || !s.projectMatchesLabels(p) {
			continue
		}
		if w.target == targetID && w.identity == identityID {
			out = append(out, w.name)
		}
	}
	return out
}

func (s *store) switchAccount(accIdx int) (agentAccount, []string) {
	chosen := s.accounts[accIdx]
	for i := range s.accounts {
		if s.accounts[i].agent == chosen.agent && s.accounts[i].target == chosen.target && s.accounts[i].identity == chosen.identity {
			s.accounts[i].active = (i == accIdx)
		}
	}
	s.accounts[accIdx].lastUsed = "ahora"
	return s.accounts[accIdx], s.affectedWorkspaces(chosen.target, chosen.identity)
}

func (s *store) ensureLabel(label string) {
	l := strings.TrimSpace(strings.ToLower(label))
	if l != "" && !slices.Contains(s.labels, l) {
		s.labels = append(s.labels, l)
		slices.Sort(s.labels)
	}
}

func containsFold(s, q string) bool {
	return strings.Contains(strings.ToLower(s), q)
}

func containsAnyFold(list []string, q string) bool {
	for _, item := range list {
		if containsFold(item, q) {
			return true
		}
	}
	return false
}
