package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// agentsLockName es el nombre del candado de los agentes del target en la
// carpeta de locks (<target>-_agentes.lock): serializa `agent install` y
// `agent upgrade`. El guion bajo no es válido en un ID.
const agentsLockName = "_agentes"

// AgentInstallOptions agrupa los parámetros de `yoby agent install <agente>...`.
type AgentInstallOptions struct {
	Agents []string
	// Target es el target de --target; vacío, la máquina actual.
	Target string
	// Progress recibe el aviso de la descarga de la imagen; nil lo calla (--json).
	Progress io.Writer
}

// AgentUpgradeOptions agrupa los parámetros de `yoby agent upgrade [agente...]`.
// Sin agentes, actualiza todos los instalados.
type AgentUpgradeOptions struct {
	Agents []string
	// Target es el target de --target; vacío, la máquina actual.
	Target string
	// Progress recibe el aviso de la descarga de la imagen; nil lo calla (--json).
	Progress io.Writer
}

// AgentOutcome es el resultado de un agente (o de Node) en `agent install` y
// `agent upgrade` (spec agentes, "Resultado de los comandos de agentes").
type AgentOutcome struct {
	ID              string       `json:"id"`
	Status          agent.Status `json:"status"`
	Version         string       `json:"version,omitempty"`
	PreviousVersion string       `json:"previous_version,omitempty"`
	Error           string       `json:"error,omitempty"`
}

// AgentResult describe el resultado de `yoby agent install` y `yoby agent
// upgrade`. Node aparece solo si hubo que instalarlo o actualizarlo.
type AgentResult struct {
	Upgrade bool `json:"-"`
	// TargetFlag repite el target de la orden en las sugerencias.
	TargetFlag string         `json:"-"`
	Agents     []AgentOutcome `json:"agents"`
	Node       *AgentOutcome  `json:"node,omitempty"`
}

// Text devuelve la representación legible del resultado.
func (r AgentResult) Text() string {
	if r.Upgrade && len(r.Agents) == 0 {
		return "No hay agentes instalados que actualizar"
	}
	var lines []string
	if r.Node != nil {
		lines = append(lines, outcomeLine(*r.Node, false, r.TargetFlag))
	}
	for _, o := range r.Agents {
		lines = append(lines, outcomeLine(o, r.Upgrade, r.TargetFlag))
	}
	return strings.Join(lines, "\n")
}

func outcomeLine(o AgentOutcome, upgrade bool, targetFlag string) string {
	switch o.Status {
	case agent.StatusInstalled:
		return fmt.Sprintf("%s: instalado (%s)", o.ID, o.Version)
	case agent.StatusUpdated:
		return fmt.Sprintf("%s: actualizado de %s a %s", o.ID, o.PreviousVersion, o.Version)
	case agent.StatusUnchanged:
		if upgrade || o.ID == agent.NodeID {
			return fmt.Sprintf("%s: ya estaba en la última versión (%s)", o.ID, o.Version)
		}
		return fmt.Sprintf("%s: ya estaba instalado (%s); para actualizarlo, ejecuta `yoby agent upgrade %s%s`", o.ID, o.Version, o.ID, targetFlag)
	}
	return fmt.Sprintf("%s: falló: %s", o.ID, o.Error)
}

// AgentListEntry es un agente definido en `yoby agent list`.
type AgentListEntry struct {
	ID        string       `json:"id"`
	Name      string       `json:"name,omitempty"`
	Origin    agent.Origin `json:"origin"`
	Installed bool         `json:"installed"`
	Version   string       `json:"version,omitempty"`
}

// AgentListResult describe el resultado de `yoby agent list`.
type AgentListResult struct {
	Agents []AgentListEntry `json:"agents"`
}

// Text devuelve la representación legible del resultado.
func (r AgentListResult) Text() string {
	lines := make([]string, 0, len(r.Agents))
	for _, a := range r.Agents {
		version := "no instalado"
		if a.Installed {
			version = a.Version
		}
		lines = append(lines, fmt.Sprintf("%-10s %-9s %s", a.ID, a.Origin, version))
	}
	return strings.Join(lines, "\n")
}

// agentDeps centraliza las observaciones y el aplicador de los comandos de
// agentes, para probarlos sin Docker.
type agentDeps struct {
	applier             planApplier
	dockerCheck         func(ctx context.Context) error
	dockerInspectImage  func(ctx context.Context, imageRef string) (string, error)
	dockerImageDetails  func(ctx context.Context, imageRef string) (local.ImageInfo, error)
	dockerReadImageFile func(ctx context.Context, imageRef, file string) ([]byte, error)
	ownerUID            int
	ownerGID            int
	publishedImage      string
	progress            io.Writer
	// lockBase es la carpeta de los candados del target; vacía, la de
	// siempre (/tmp/yoby-<uid>).
	lockBase string
}

// AgentInstall instala agentes con su instalador oficial (ADR-0015).
func AgentInstall(ctx context.Context, opts AgentInstallOptions) (AgentResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return AgentResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	deps := defaultAgentDeps()
	deps.progress = opts.Progress
	return agentInstallAt(ctx, paths.CatalogDir, paths.LocalFile, opts.Target, opts.Agents, false, deps)
}

// AgentUpgrade actualiza los agentes instalados (o los indicados) a su última
// versión oficial (ADR-0015).
func AgentUpgrade(ctx context.Context, opts AgentUpgradeOptions) (AgentResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return AgentResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	deps := defaultAgentDeps()
	deps.progress = opts.Progress
	return agentInstallAt(ctx, paths.CatalogDir, paths.LocalFile, opts.Target, opts.Agents, true, deps)
}

// AgentListOptions agrupa los parámetros de `yoby agent list`.
type AgentListOptions struct {
	// Target es el target de --target; vacío, la máquina actual.
	Target string
	// NoState devuelve las definiciones del catálogo y de yoby sin conectarse
	// a ningún target, con Installed en falso. No es una opción del CLI: la usa
	// el manager para listar los agentes sin depender de un servidor.
	NoState bool
}

// AgentList lista los agentes definidos y su versión en el target, sin Docker.
func AgentList(ctx context.Context, opts AgentListOptions) (AgentListResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return AgentListResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	if opts.NoState {
		return agentDefinitionsAt(paths.CatalogDir)
	}
	return agentListAt(ctx, paths.CatalogDir, paths.LocalFile, opts.Target, defaultAgentDeps())
}

// agentDefinitionsAt lista los agentes definidos, sin conectarse.
func agentDefinitionsAt(catalogDir string) (AgentListResult, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return AgentListResult{}, err
	}
	res := AgentListResult{Agents: []AgentListEntry{}}
	for _, d := range agent.Definitions(cat) {
		res.Agents = append(res.Agents, AgentListEntry{ID: d.ID, Name: d.Name, Origin: d.Origin})
	}
	return res, nil
}

// agentContext es lo que comparten los tres comandos: el catálogo, local.toml,
// las definiciones, la raíz del target y su puerto, que el llamador cierra.
type agentContext struct {
	localCfg config.LocalConfig
	targetID string
	root     string
	layout   agent.Layout
	defs     []agent.Definition
	port     targetPort
}

// loadAgentContext hace las comprobaciones de los comandos de agentes hasta
// la conexión: catálogo y local.toml válidos, el target (--target o la máquina
// actual declarada) y, antes de conectarse, beforeConnect con las
// definiciones (los agentes pedidos). Después se conecta al target.
func loadAgentContext(ctx context.Context, catalogDir, localFile, rawTarget string, deps agentDeps, beforeConnect func([]agent.Definition) error) (agentContext, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return agentContext{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return agentContext{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return agentContext{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	tgtID, resolved, err := resolveTargetFlag(cat, localCfg, rawTarget)
	if err != nil {
		return agentContext{}, err
	}
	defs := agent.Definitions(cat)
	if beforeConnect != nil {
		if err := beforeConnect(defs); err != nil {
			return agentContext{}, err
		}
	}
	port, resolved, err := connectAnyTarget(ctx, resolved, deps.localTarget())
	if err != nil {
		return agentContext{}, err
	}
	return agentContext{
		localCfg: localCfg,
		targetID: tgtID.String(),
		root:     resolved.RootDir,
		layout:   agent.NewLayout(resolved.RootDir),
		defs:     defs,
		port:     port,
	}, nil
}

func agentListAt(ctx context.Context, catalogDir, localFile, rawTarget string, deps agentDeps) (res AgentListResult, err error) {
	defer func() { err = preferTransport(err) }()
	// Una consulta: espera a un target remoto lo mismo que `workspace list`.
	ctx = withConnectTimeout(ctx, listConnectTimeout)
	ac, err := loadAgentContext(ctx, catalogDir, localFile, rawTarget, deps, nil)
	if err != nil {
		return AgentListResult{}, err
	}
	defer ac.port.Close()
	res = AgentListResult{Agents: []AgentListEntry{}}
	for _, d := range ac.defs {
		inst, err := ac.port.ObserveAgent(ac.layout, d.ID)
		if err != nil {
			return AgentListResult{}, WrapError(CategoryGeneral, "agent.observe_failed", err.Error(), err)
		}
		res.Agents = append(res.Agents, AgentListEntry{
			ID: d.ID, Name: d.Name, Origin: d.Origin, Installed: inst.Installed(), Version: inst.Version,
		})
	}
	return res, nil
}

// agentInstallAt implementa `agent install` y `agent upgrade` con el orden de
// comprobaciones de la spec: catálogo y local.toml, máquina actual, agentes
// definidos (e instalados, en upgrade), permisos de la raíz y, solo si queda
// algo por instalar o actualizar, Docker y la imagen. Después crea la raíz y
// user/agents/ con 0700 y, con el candado de los agentes tomado, instala Node
// si hace falta y cada agente, sin que el fallo de uno detenga a los demás.
func agentInstallAt(ctx context.Context, catalogDir, localFile, rawTarget string, names []string, upgrade bool, deps agentDeps) (_ AgentResult, err error) {
	defer func() { err = preferTransport(err) }()
	// Agentes pedidos: definidos (antes de conectarse) y, en upgrade,
	// instalados. Sin nombres, upgrade toma todos los instalados.
	var selected []agent.Definition
	ac, err := loadAgentContext(ctx, catalogDir, localFile, rawTarget, deps, func(defs []agent.Definition) error {
		if len(names) == 0 && upgrade {
			selected = defs
			return nil
		}
		var unknown []string
		seen := map[string]bool{}
		for _, n := range names {
			if seen[n] {
				continue
			}
			seen[n] = true
			d, ok := agent.Find(defs, n)
			if !ok {
				unknown = append(unknown, n)
				continue
			}
			selected = append(selected, d)
		}
		if len(unknown) > 0 {
			return NewError(CategoryGeneral, "agent.not_found", fmt.Sprintf(
				"no hay ningún agente definido como %s; `yoby agent list` muestra los definidos", quoteList(unknown)))
		}
		return nil
	})
	if err != nil {
		return AgentResult{}, err
	}
	defer ac.port.Close()
	port := ac.port
	result := AgentResult{Upgrade: upgrade, TargetFlag: targetFlagSuffix(rawTarget), Agents: []AgentOutcome{}}
	before := map[string]agent.Installation{}
	var notInstalled []string
	var pending []agent.Definition
	for _, d := range selected {
		inst, err := ac.port.ObserveAgent(ac.layout, d.ID)
		if err != nil {
			return AgentResult{}, WrapError(CategoryGeneral, "agent.observe_failed", err.Error(), err)
		}
		before[d.ID] = inst
		switch {
		case upgrade && !inst.Installed() && len(names) > 0:
			notInstalled = append(notInstalled, d.ID)
		case upgrade && !inst.Installed():
			// Sin nombres, upgrade ignora los que no están instalados.
		case !upgrade && inst.Installed():
			result.Agents = append(result.Agents, AgentOutcome{ID: d.ID, Status: agent.StatusUnchanged, Version: inst.Version})
		default:
			pending = append(pending, d)
		}
	}
	if len(notInstalled) > 0 {
		return AgentResult{}, NewError(CategoryGeneral, "agent.not_installed", fmt.Sprintf(
			"%s no está instalado en el target %s; instálalo con `yoby agent install %s%s`",
			quoteList(notInstalled), ac.targetID, strings.Join(notInstalled, " "), targetFlagSuffix(rawTarget)))
	}

	if err := checkRootAccess(port, ac.root, ac.layout.Dir); err != nil {
		return AgentResult{}, err
	}
	if len(pending) == 0 {
		return result, nil
	}

	// Docker solo cuando hace falta.
	if err := port.DockerCheck(ctx); err != nil {
		return AgentResult{}, mapContainerLookupError(err)
	}
	image, err := ensureExperienceImage(ctx, portImageDeps(port, deps.publishedImage, deps.progress), ac.localCfg.Experience)
	if err != nil {
		return AgentResult{}, err
	}

	if err := port.Apply(ctx, agent.PlanAgentsDir(ac.root, ac.layout)); err != nil {
		return AgentResult{}, WrapError(CategoryGeneral, "agent.install_failed", formatWorkspaceApplyError(err), err)
	}

	release, err := port.LockShared(ctx, ac.root, agentsLockName)
	if err != nil {
		return AgentResult{}, err
	}
	defer release()

	runner := agent.Runner{Image: image.Identity.Ref(), UID: port.Info().UID, GID: port.Info().GID}

	// Otro proceso pudo instalar o actualizar un agente mientras se esperaba
	// el candado: se vuelve a observar, para numerar la versión nueva después
	// de las suyas y comparar con la versión que dejó activa.
	var still []agent.Definition
	for _, d := range pending {
		inst, err := ac.port.ObserveAgent(ac.layout, d.ID)
		if err != nil {
			return AgentResult{}, WrapError(CategoryGeneral, "agent.observe_failed", err.Error(), err)
		}
		before[d.ID] = inst
		if !upgrade && inst.Installed() {
			result.Agents = append(result.Agents, AgentOutcome{ID: d.ID, Status: agent.StatusUnchanged, Version: inst.Version})
			continue
		}
		still = append(still, d)
	}
	pending = still

	// Node, antes que los agentes que lo necesitan.
	nodeReq := agent.NodeRequirement(pending)
	nodeOK := true
	nodeErr := ""
	// Un corte de SSH interrumpe el lote: el comando falla con
	// target.ssh_failed y el resultado parcial dice qué quedó hecho.
	stopOnCut := func(cut *Error) (AgentResult, error) {
		slices.SortStableFunc(result.Agents, func(a, b AgentOutcome) int {
			return indexOf(ac.defs, a.ID) - indexOf(ac.defs, b.ID)
		})
		return AgentResult{}, WrapError(cut.Category, cut.Code, cut.Message, cut).WithDetails(result)
	}
	if nodeReq != "" {
		var cut *Error
		result.Node, nodeOK, cut = ensureNode(ctx, port, ac.layout, runner, nodeReq, upgrade)
		if cut != nil {
			return stopOnCut(cut)
		}
		if !nodeOK && result.Node != nil {
			nodeErr = result.Node.Error
		}
	}

	for _, d := range pending {
		prev := before[d.ID]
		if d.Node != "" && !nodeOK {
			result.Agents = append(result.Agents, AgentOutcome{ID: d.ID, Status: agent.StatusFailed,
				PreviousVersion: prev.Version, Error: "no hay un Node de los agentes que cumpla " + d.Node + ": " + nodeErr})
			continue
		}
		outcome, cut := installOne(ctx, port, ac.layout, runner, d, prev)
		result.Agents = append(result.Agents, outcome)
		if cut != nil {
			return stopOnCut(cut)
		}
	}

	slices.SortStableFunc(result.Agents, func(a, b AgentOutcome) int {
		return indexOf(ac.defs, a.ID) - indexOf(ac.defs, b.ID)
	})
	// Un Node que no se pudo instalar o actualizar es un fallo del comando,
	// aunque los agentes sigan funcionando con el Node anterior.
	var failed []string
	if result.Node != nil && result.Node.Status == agent.StatusFailed {
		failed = append(failed, fmt.Sprintf("%s: %s", result.Node.ID, result.Node.Error))
	}
	for _, o := range result.Agents {
		if o.Status == agent.StatusFailed {
			failed = append(failed, fmt.Sprintf("%s: %s", o.ID, o.Error))
		}
	}
	if len(failed) > 0 {
		verb := "instalar"
		if upgrade {
			verb = "actualizar"
		}
		return AgentResult{}, NewError(CategoryGeneral, "agent.install_failed", fmt.Sprintf(
			"no se pudo %s:\n%s", verb, strings.Join(failed, "\n"))).WithDetails(result)
	}
	return result, nil
}

// checkRootAccess falla si la raíz del target no es una carpeta o la pueden
// leer otros usuarios. dir es la carpeta que se va a usar.
func checkRootAccess(port targetPort, root, dir string) error {
	obs, err := port.ObserveTarget(root, dir)
	if err != nil {
		return WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if err := workspace.ValidateRootObservation(root, obs.RootExists, obs.RootIsDir, obs.RootPerm); err != nil {
		if errors.Is(err, workspace.ErrInsecureRoot) {
			return WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		}
		return WrapError(CategoryGeneral, "workspace.invalid_root", err.Error(), err)
	}
	return nil
}

// installOne instala una versión nueva de un agente y la activa. Si algo
// falla, borra la carpeta nueva y la versión que estaba en uso sigue intacta.
// Devuelve además el corte de SSH, si lo hubo (al instalar o al descartar).
func installOne(ctx context.Context, port targetPort, l agent.Layout, r agent.Runner, d agent.Definition, prev agent.Installation) (AgentOutcome, *Error) {
	out := AgentOutcome{ID: d.ID, PreviousVersion: prev.Version}
	n := prev.Next()
	dir := l.ReleaseDir(d.ID, n)
	fail := func(err error) (AgentOutcome, *Error) {
		cut := findTransport(err)
		if cut == nil {
			cut = findTransport(port.Apply(context.WithoutCancel(ctx), agent.PlanDiscard(dir)))
		}
		out.Status = agent.StatusFailed
		out.Error = agentDiagnostic(err)
		return out, cut
	}
	if err := port.Apply(ctx, agent.PlanRelease(l, d, n, r, d.Node != "")); err != nil {
		return fail(err)
	}
	version, err := port.ReadVersionOutput(l, d.ID, n)
	if err != nil {
		return fail(err)
	}
	p, status := agent.PlanActivate(l, d, n, version, prev)
	if err := port.Apply(ctx, p); err != nil {
		return fail(err)
	}
	out.Status = status
	out.Version = version
	if status == agent.StatusInstalled {
		out.PreviousVersion = ""
	}
	return out, nil
}

// ensureNode instala el Node de los agentes si falta o no cumple el mínimo, o
// lo actualiza en upgrade (ADR-0015). Devuelve el resultado de Node (nil si no
// hizo nada), si hay un Node activo que cumple el mínimo y el corte de SSH,
// si lo hubo.
func ensureNode(ctx context.Context, port targetPort, l agent.Layout, r agent.Runner, req string, upgrade bool) (*AgentOutcome, bool, *Error) {
	prev, err := port.ObserveNode(l)
	if err != nil {
		return &AgentOutcome{ID: agent.NodeID, Status: agent.StatusFailed, Error: err.Error()}, false, findTransport(err)
	}
	if !upgrade && prev.Installed() && agent.NodeSatisfies(prev.Version, req) {
		return nil, true, nil
	}
	out := &AgentOutcome{ID: agent.NodeID, PreviousVersion: prev.Version}
	n := prev.Next()
	dir := l.NodeRelease(n)
	fail := func(err error) (*AgentOutcome, bool, *Error) {
		cut := findTransport(err)
		if cut == nil {
			cut = findTransport(port.Apply(context.WithoutCancel(ctx), agent.PlanDiscard(dir)))
		}
		out.Status = agent.StatusFailed
		out.Error = agentDiagnostic(err)
		// En upgrade, el Node anterior sigue sirviendo si cumple el mínimo.
		return out, prev.Installed() && agent.NodeSatisfies(prev.Version, req), cut
	}
	if err := port.Apply(ctx, agent.PlanNodeRelease(l, n, r)); err != nil {
		return fail(err)
	}
	version, err := port.ReadNodeVersion(l, n)
	if err != nil {
		return fail(err)
	}
	if !agent.NodeSatisfies(version, req) {
		return fail(fmt.Errorf("la última versión LTS de Node (%s) no cumple %s", version, req))
	}
	p, status := agent.PlanNodeActivate(l, n, version, prev)
	if err := port.Apply(ctx, p); err != nil {
		return fail(err)
	}
	out.Status = status
	out.Version = version
	if status == agent.StatusInstalled {
		out.PreviousVersion = ""
	}
	return out, true, nil
}

// agentDiagnostic resume el fallo de una instalación con las últimas líneas
// de la salida del instalador.
func agentDiagnostic(err error) string {
	var cmdErr *local.CommandError
	if errors.As(err, &cmdErr) {
		if tail := cmdErr.Tail(layersDiagnosticLines); tail != "" {
			return tail
		}
	}
	return formatWorkspaceApplyError(err)
}

func indexOf(defs []agent.Definition, id string) int {
	for i, d := range defs {
		if d.ID == id {
			return i
		}
	}
	return len(defs)
}

func quoteList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(q, ", ")
}

// targetFlagSuffix repite --target en una sugerencia, si se usó.
func targetFlagSuffix(rawTarget string) string {
	if rawTarget == "" {
		return ""
	}
	return " --target " + rawTarget
}
