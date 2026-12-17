package commands

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

type relayWireRequest struct {
	Op   string   `json:"op"`
	Dir  []byte   `json:"dir,omitempty"`
	Args [][]byte `json:"args,omitempty"`
}

func (r relayWireRequest) argsStrings() []string {
	out := make([]string, len(r.Args))
	for i, a := range r.Args {
		out[i] = string(a)
	}
	return out
}

func readRelayWireFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > 64*1024*1024 {
		return nil, fmt.Errorf("marco inválido: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeRelayWireFrame(w io.Writer, payload []byte) error {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func openInProcessGitRelayWithClose(ctx context.Context, opts local.GitRelaySessionOptions, onClose func()) (*local.GitRelaySession, error) {
	var mountPaths []string
	if opts.MountRepositories {
		mountPaths = append(mountPaths, filepath.Clean(opts.RepositoriesDir))
	}
	if opts.MountLanes {
		mountPaths = append(mountPaths, filepath.Clean(opts.LanesDir))
	}
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()
	srvDone := make(chan error, 1)
	go func() {
		err := local.ServeGitRelay(context.Background(), srvInR, srvOutW)
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()
	sess, err := local.DialGitRelay(ctx, srvOutR, srvInW, opts.Identity, mountPaths, func() error {
		_ = srvOutR.Close()
		select {
		case <-srvDone:
		case <-time.After(5 * time.Second):
		}
		if onClose != nil {
			onClose()
		}
		return nil
	})
	if err != nil {
		_ = srvInW.Close()
		_ = srvOutR.Close()
		<-srvDone
		return nil, err
	}
	return sess, nil
}

type relayFaultConfig struct {
	// killAt corta el relevo en el mensaje contado número killAt. Con
	// cutAfter, el mensaje se reenvía, el servidor responde y la respuesta no
	// se entrega: el paso ocurrió y yoby no lo sabe (design.md, "Dos cortes por
	// k"). Sin cutAfter, se corta antes de reenviarlo.
	killAt   int32
	cutAfter bool
	// killWhen, si no es nil, reemplaza a killAt: decide con cada mensaje
	// contado si es el que se corta (modo por defecto, por tipo y aparición).
	killWhen func(req relayWireRequest) bool
	// cut registra si el corte ocurrió: una ejecución que terminó antes de
	// llegar a killAt no cortó (design.md, "N estable").
	cut           *atomic.Bool
	killOnRelease bool
	killOnClose   bool
	shouldKill    func(count int32, req relayWireRequest) bool
	beforeForward func(req relayWireRequest) (afterForward func())
	onRequest     func(req relayWireRequest)
	// trace recibe cada mensaje contado, antes de decidir el corte.
	trace         func(req relayWireRequest)
	activeServers *atomic.Int32
	countedMsgs   *atomic.Int32
	releaseSeen   *atomic.Int32
}

func newRelayProxyOpener(t *testing.T, cfg relayFaultConfig) func(context.Context, local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
	t.Helper()
	return func(ctx context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
		var mountPaths []string
		if opts.MountRepositories {
			mountPaths = append(mountPaths, filepath.Clean(opts.RepositoriesDir))
		}
		if opts.MountLanes {
			mountPaths = append(mountPaths, filepath.Clean(opts.LanesDir))
		}

		// Tuberías cliente <-> proxy <-> servidor.
		c2pR, c2pW := io.Pipe()
		p2cR, p2cW := io.Pipe()
		p2sR, p2sW := io.Pipe()
		s2pR, s2pW := io.Pipe()

		if cfg.activeServers != nil {
			cfg.activeServers.Add(1)
		}
		srvDone := make(chan error, 1)
		go func() {
			defer func() {
				if cfg.activeServers != nil {
					cfg.activeServers.Add(-1)
				}
			}()
			err := local.ServeGitRelay(context.Background(), p2sR, s2pW)
			_ = s2pW.Close()
			_ = p2sR.Close()
			srvDone <- err
		}()

		var closePipesOnce sync.Once
		closeProxyPipes := func() {
			closePipesOnce.Do(func() {
				_ = p2sW.Close()
				_ = p2cW.Close()
				_ = c2pR.Close()
				_ = s2pR.Close()
			})
		}

		proxyDone := make(chan struct{})
		go func() {
			defer close(proxyDone)
			defer closeProxyPipes()
			var count int32
			markCut := func() {
				if cfg.cut != nil {
					cfg.cut.Store(true)
				}
			}
			for {
				payload, err := readRelayWireFrame(c2pR)
				if err != nil {
					return
				}
				var req relayWireRequest
				if err := json.Unmarshal(payload, &req); err != nil {
					return
				}
				if cfg.onRequest != nil {
					cfg.onRequest(req)
				}

				cutAfterResponse := false
				switch req.Op {
				case "hello":
					// El saludo no entra en N.
				case "worktree.release":
					if cfg.releaseSeen != nil {
						cfg.releaseSeen.Add(1)
					}
					if cfg.killOnRelease {
						markCut()
						closeProxyPipes()
						return
					}
				default:
					count++
					if cfg.countedMsgs != nil {
						cfg.countedMsgs.Store(count)
					}
					if cfg.trace != nil {
						cfg.trace(req)
					}
					hit := cfg.killAt > 0 && count == cfg.killAt
					if cfg.killWhen != nil {
						hit = cfg.killWhen(req)
					}
					if hit {
						if !cfg.cutAfter {
							markCut()
							closeProxyPipes()
							return
						}
						cutAfterResponse = true
					}
					if cfg.shouldKill != nil && cfg.shouldKill(count, req) {
						markCut()
						closeProxyPipes()
						return
					}
				}

				var after func()
				if cfg.beforeForward != nil {
					after = cfg.beforeForward(req)
				}
				if err := writeRelayWireFrame(p2sW, payload); err != nil {
					if after != nil {
						after()
					}
					return
				}
				respPayload, err := readRelayWireFrame(s2pR)
				if after != nil {
					after()
				}
				if err != nil {
					return
				}
				if cutAfterResponse {
					// El servidor ya ejecutó el paso y respondió: la respuesta se pierde.
					markCut()
					closeProxyPipes()
					return
				}
				if err := writeRelayWireFrame(p2cW, respPayload); err != nil {
					return
				}
			}
		}()

		sess, err := local.DialGitRelay(ctx, p2cR, c2pW, opts.Identity, mountPaths, func() error {
			if cfg.killOnClose {
				closeProxyPipes()
			}
			_ = p2cR.Close()
			select {
			case <-proxyDone:
			case <-time.After(5 * time.Second):
			}
			select {
			case <-srvDone:
			case <-time.After(5 * time.Second):
			}
			if cfg.killOnClose {
				return errors.New("relevo terminado abruptamente al cerrar")
			}
			return nil
		})
		if err != nil {
			_ = c2pW.Close()
			_ = p2cR.Close()
			closeProxyPipes()
			<-proxyDone
			<-srvDone
			return nil, err
		}
		return sess, nil
	}
}

func newRelayFaultOpener(t *testing.T, matchArgs func(op string, args []string) bool, matchReq func(req relayWireRequest) bool) func(context.Context, local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
	t.Helper()
	return newRelayProxyOpener(t, relayFaultConfig{
		shouldKill: func(_ int32, req relayWireRequest) bool {
			if matchArgs != nil && matchArgs(req.Op, req.argsStrings()) {
				return true
			}
			if matchReq != nil && matchReq(req) {
				return true
			}
			return false
		},
	})
}

// faultRun es una ejecución de un escenario: k = 0 no corta; con k > 0 corta
// antes de reenviar el mensaje k o, con after, después de reenviarlo y sin
// entregar la respuesta (design.md, Tests → "Test de fallo del relevo").
type faultRun struct {
	killAt int32
	// kind y occurrence, en el modo por defecto, identifican el mensaje que se
	// corta por su tipo y su número de aparición en la ejecución base, en vez
	// de por su posición absoluta: la cantidad de proc.read previos depende de
	// los tiempos y correría la posición. killAt es entonces solo el k de la
	// base, para el rótulo.
	kind       string
	occurrence int
	after      bool
	active     *atomic.Int32
	counted    *atomic.Int32
	cut        *atomic.Bool
	// seq, si no es nil, registra el tipo de cada mensaje contado.
	seq *relaySeq
}

func (f faultRun) config() relayFaultConfig {
	cfg := relayFaultConfig{
		killAt:        f.killAt,
		cutAfter:      f.after,
		cut:           f.cut,
		activeServers: f.active,
		countedMsgs:   f.counted,
	}
	if f.seq != nil {
		cfg.trace = f.seq.add
	}
	if f.kind != "" {
		cfg.killAt = 0
		seen := 0
		cfg.killWhen = func(req relayWireRequest) bool {
			if relayMsgKind(req) != f.kind {
				return false
			}
			seen++
			return seen == f.occurrence
		}
	}
	return cfg
}

// relaySeq es la secuencia de tipos de los mensajes contados de una
// ejecución, en orden: el mensaje k es kinds()[k-1].
type relaySeq struct {
	mu    sync.Mutex
	items []string
}

func (s *relaySeq) add(req relayWireRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, relayMsgKind(req))
}

func (s *relaySeq) kinds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.items)
}

// relayMsgKind es el tipo de un mensaje del relevo: su operación y, en `git`,
// el subcomando, que es el primer argumento que no es una opción ni el valor
// de un `-c` (design.md, "Dos modos").
func relayMsgKind(req relayWireRequest) string {
	if req.Op != "git" {
		return req.Op
	}
	args := req.argsStrings()
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-c":
			i++
		case strings.HasPrefix(args[i], "-"):
		default:
			return "git " + args[i]
		}
	}
	return "git"
}

// relayOccurrence es el número de aparición del mensaje k en seq entre los
// de su tipo: 1 para el primero.
func relayOccurrence(seq []string, k int32) int {
	n := 0
	for _, kind := range seq[:k] {
		if kind == seq[k-1] {
			n++
		}
	}
	return n
}

// relayProcRead es el tipo de mensaje que se repite según los tiempos.
const relayProcRead = "proc.read"

// representativeKs elige, de forma mecánica, los k en que el modo por
// defecto corta el relevo, a partir de la secuencia de la ejecución base: el
// primero de cada tipo (con él, k = 1) y el último. Un `proc.read` repetido
// nunca se elige, porque su cantidad depende de los tiempos; si el último
// mensaje es uno de ellos, el último es el anterior que no lo sea
// (design.md, "Dos modos"). Devuelve los k en orden creciente, sin repetir.
func representativeKs(seq []string) []int32 {
	var ks []int32
	seen := map[string]bool{}
	last := -1
	for i, kind := range seq {
		first := !seen[kind]
		seen[kind] = true
		if first {
			ks = append(ks, int32(i+1))
		}
		if kind != relayProcRead || first {
			last = i
		}
	}
	if last >= 0 && !slices.Contains(ks, int32(last+1)) {
		ks = append(ks, int32(last+1))
	}
	return ks
}

func (f faultRun) label(kind string) string {
	mode := "antes de reenviar"
	if f.after {
		mode = "después de reenviar, sin respuesta"
	}
	if f.kind != "" {
		return fmt.Sprintf("k=%d [%s n.º %d] (%s, %s)", f.killAt, f.kind, f.occurrence, kind, mode)
	}
	return fmt.Sprintf("k=%d (%s, %s)", f.killAt, kind, mode)
}

// laneWorktreeRegistered dice si `git worktree list` de repoDir registra el
// worktree de la lane para ese repo.
func laneWorktreeRegistered(t *testing.T, repoDir, wsDir, lane, repo string) bool {
	t.Helper()
	want := []string{filepath.Clean(filepath.Join(wsDir, "lanes", lane, repo))}
	if resolvedWS, err := filepath.EvalSymlinks(wsDir); err == nil {
		want = append(want, filepath.Join(resolvedWS, "lanes", lane, repo))
	}
	out := runGitTest(t, repoDir, "worktree", "list", "--porcelain")
	for _, line := range strings.Split(out, "\n") {
		path, ok := strings.CutPrefix(line, "worktree ")
		if ok && slices.Contains(want, filepath.Clean(path)) {
			return true
		}
	}
	return false
}

func TestLaneRelayFaultMechanicalControl(t *testing.T) {
	requireTestGitRelativeWorktrees(t)
	ctx := context.Background()

	// El entorno aislado se fija una vez aquí: los escenarios corren en
	// paralelo y crean sus fixtures sin tocar el entorno del proceso.
	setupIsolatedEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))

	// Intentos por k cuando la ejecución termina antes de llegar a k (N estable).
	const maxAttemptsPerK = 5
	// Ejecuciones sin corte para fijar N como el máximo observado.
	const baseRunsForN = 3

	type scenarioResult struct {
		err        error
		listRes    LaneListResult
		diffRes    LaneDiffResult
		applyRes   LaneApplyResult
		closeRes   LaneCloseResult
		openRes    LaneOpenResult
		attachRes  AttachResult
		wsDir      string
		apiDir     string
		sharedDir  string
		apiBefore  string
		shBefore   string
		sessions   *fakeLaneSessionStore
		laneName   string
		kind       string // "list", "diff", "apply", "close", "open", "attach"
		casVisited *atomic.Bool
	}

	assertNoActiveServers := func(t *testing.T, active *atomic.Int32) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for active.Load() != 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if got := active.Load(); got != 0 {
			t.Fatalf("quedaron %d servidores de relevo vivos", got)
		}
	}

	assertApplyCriteria := func(t *testing.T, at string, ce *Error, base, sr scenarioResult) {
		t.Helper()
		details, hasDetails := ce.Details.(LaneApplyResult)
		if hasDetails && len(details.Applied) > 0 {
			if ce.Code != "lane.partial_apply" {
				t.Fatalf("%s (apply parcial): código = %q, esperaba lane.partial_apply (%v)", at, ce.Code, sr.err)
			}
			if !strings.Contains(strings.ToLower(sr.err.Error()), "contenedor de git") {
				t.Errorf("%s (apply parcial): el error debía señalar el contenedor de Git: %v", at, sr.err)
			}
		} else if ce.Code != "lane.git_container_failed" && ce.Code != "docker.unavailable" {
			t.Fatalf("%s (apply sin integrados): código = %q, esperaba lane.git_container_failed o docker.unavailable: %v", at, ce.Code, sr.err)
		}

		heads := map[string][2]string{
			"api":    {sr.apiDir, sr.apiBefore},
			"shared": {sr.sharedDir, sr.shBefore},
		}
		headNow := func(name string) (now, before string) {
			h := heads[name]
			return runGitTest(t, h[0], "rev-parse", "HEAD"), h[1]
		}

		if !hasDetails {
			// Sin detalle, el corte fue antes de integrar: ningún repo avanzó.
			for name := range heads {
				if now, before := headNow(name); now != before {
					t.Errorf("%s (apply sin detalle): %s avanzó de %s a %s sin figurar integrado ni sin verificar", at, name, before, now)
				}
			}
			return
		}

		// B2-A3: Skipped es el de k = 0. Un corte nunca se convierte en un estado
		// de repo (sin_rama, conflicto, pendiente, bloqueada…).
		if !slices.Equal(details.Skipped, base.applyRes.Skipped) {
			t.Errorf("%s (apply): Skipped = %+v, esperaba el de k=0 %+v", at, details.Skipped, base.applyRes.Skipped)
		}

		// B2-M3: Applied, Unverified y Pending reparten, sin repetir, los repos
		// que k = 0 integró.
		seen := map[string]string{}
		mark := func(repo, where string) {
			if prev, dup := seen[repo]; dup {
				t.Errorf("%s (apply): %s figura en %s y en %s", at, repo, prev, where)
			}
			seen[repo] = where
		}
		for _, a := range details.Applied {
			mark(a.Repository, "Applied")
		}
		for _, u := range details.Unverified {
			mark(u.Repository, "Unverified")
			// B2-R2: un repo sin verificar siempre lleva su rama y el commit creado.
			if u.TargetBranch == "" || u.Commit == "" {
				t.Errorf("%s (apply): %s sin verificar sin rama o sin commit: %+v", at, u.Repository, u)
			}
			// B2-B3: el commit sin verificar, si avanzó, es el HEAD en disco.
			if now, before := headNow(u.Repository); now != before && u.Commit != now {
				t.Errorf("%s (apply): %s sin verificar con commit %q pero HEAD avanzó a %s", at, u.Repository, u.Commit, now)
			}
		}
		for _, p := range details.Pending {
			mark(p, "Pending")
		}
		for _, a := range base.applyRes.Applied {
			if _, ok := seen[a.Repository]; !ok {
				t.Errorf("%s (apply): %s, integrado en k=0, no figura en Applied, Unverified ni Pending: %+v", at, a.Repository, details)
			}
		}
		if len(seen) != len(base.applyRes.Applied) {
			t.Errorf("%s (apply): el detalle nombra %d repos y k=0 integró %d: %+v", at, len(seen), len(base.applyRes.Applied), details)
		}

		// Contra HEAD en disco.
		for _, a := range details.Applied {
			if now, _ := headNow(a.Repository); now != a.Commit {
				t.Errorf("%s (apply): %s figura integrado en %s pero HEAD es %s", at, a.Repository, a.Commit, now)
			}
		}
		for _, p := range details.Pending {
			if now, before := headNow(p); now != before {
				t.Errorf("%s (apply): %s figura pendiente pero avanzó de %s a %s", at, p, before, now)
			}
		}
		if len(details.Unverified) > 0 && !strings.Contains(sr.err.Error(), "lane diff") {
			t.Errorf("%s (apply): %v sin verificar pero el error no sugiere lane diff: %v", at, details.Unverified, sr.err)
		}
		for name := range heads {
			if now, before := headNow(name); now != before && seen[name] != "Applied" && seen[name] != "Unverified" {
				t.Errorf("%s (apply): %s avanzó de %s a %s pero no figura integrado ni sin verificar (%+v)", at, name, before, now, details)
			}
		}
	}

	assertCloseCriteria := func(t *testing.T, at string, ce *Error, sr scenarioResult) {
		t.Helper()
		if ce.Code != "lane.git_container_failed" && ce.Code != "docker.unavailable" {
			t.Fatalf("%s (close): código = %q, esperaba lane.git_container_failed o docker.unavailable (nunca lane.close_failed): %v", at, ce.Code, sr.err)
		}
		details, hasDetails := ce.Details.(LaneCloseResult)
		sessionWasStopped := sr.sessions != nil && sr.sessions.stateBySock[sr.sessions.sockByLane[sr.laneName]] == ""
		if sessionWasStopped && (!hasDetails || !details.SessionStopped) {
			t.Errorf("%s (close): sesión ya detenida pero falta detalle parcial con SessionStopped=true: %#v", at, ce.Details)
		}
		if hasDetails && details.SessionStopped && !sessionWasStopped {
			t.Errorf("%s (close): SessionStopped=true pero la sesión fake sigue activa", at)
		}

		// B2-M2: lo retirado en disco (`git worktree list`) coincide con lo que
		// informa el resultado.
		removed := map[string]bool{}
		pending := map[string]bool{}
		if hasDetails {
			for _, r := range details.RemovedWorktrees {
				removed[r.Repository] = true
			}
			for _, p := range details.PendingWorktrees {
				if removed[p.Repository] {
					t.Errorf("%s (close): %s figura retirado y pendiente a la vez", at, p.Repository)
				}
				pending[p.Repository] = true
			}
		}
		for repo, dir := range map[string]string{"api": sr.apiDir, "shared": sr.sharedDir} {
			registered := laneWorktreeRegistered(t, dir, sr.wsDir, sr.laneName, repo)
			switch {
			case removed[repo] && registered:
				t.Errorf("%s (close): %s figura retirado pero `git worktree list` lo conserva", at, repo)
			case !removed[repo] && !registered:
				t.Errorf("%s (close): %s se retiró en disco pero el resultado no lo informa retirado (pendiente=%v, detalle=%v)", at, repo, pending[repo], hasDetails)
			case hasDetails && !removed[repo] && !pending[repo]:
				t.Errorf("%s (close): %s no figura ni retirado ni pendiente en el detalle parcial %+v", at, repo, details)
			}
		}
	}

	assertFaultCriteria := func(t *testing.T, fr faultRun, base, sr scenarioResult) {
		t.Helper()
		at := fr.label(sr.kind)
		if sr.err == nil {
			t.Fatalf("%s: el comando no podía terminar bien tras cortar el relevo", at)
		}
		var ce *Error
		if !errors.As(sr.err, &ce) {
			t.Fatalf("%s: esperaba *Error, obtuvo %T: %v", at, sr.err, sr.err)
		}
		if ce.Category != CategoryGeneral {
			t.Fatalf("%s: esperaba CategoryGeneral (código 1), obtuvo %v (%s)", at, ce.Category, ce.Code)
		}

		switch sr.kind {
		case "apply":
			assertApplyCriteria(t, at, ce, base, sr)
		case "close":
			assertCloseCriteria(t, at, ce, sr)
		default:
			if ce.Code != "lane.git_container_failed" && ce.Code != "docker.unavailable" {
				t.Fatalf("%s: código = %q, esperaba lane.git_container_failed o docker.unavailable: %v", at, ce.Code, sr.err)
			}
			if sr.kind == "list" && len(sr.listRes.Lanes) != 0 {
				t.Errorf("%s: no debía devolver lanes (%+v) tras corte del relevo", at, sr.listRes.Lanes)
			}
			if sr.kind == "diff" && len(sr.diffRes.Repos) != 0 {
				t.Errorf("%s: no debía devolver repos (%+v) tras corte del relevo", at, sr.diffRes.Repos)
			}
		}
	}

	// Fixture base con dos repos e identidad local lista, sin tocar el entorno.
	setupBase := func(t *testing.T) (openFixture, string, string, *fakeLaneSessionStore, openDeps) {
		t.Helper()
		fx := setupOpenFixtureFiles(t, filepath.Join(t.TempDir(), "xdg"), "", "", "")
		fx, apiDir, sharedDir, sessions, deps, _, _ := setupTwoRepoLaneFixtureFrom(t, fx)
		runGitTest(t, apiDir, "config", "--local", "user.name", "Tester")
		runGitTest(t, apiDir, "config", "--local", "user.email", "t@example.test")
		runGitTest(t, sharedDir, "config", "--local", "user.name", "Tester")
		runGitTest(t, sharedDir, "config", "--local", "user.email", "t@example.test")
		return fx, apiDir, sharedDir, sessions, deps
	}

	commitInLane := func(t *testing.T, wsDir, lane, repo, filename, content string) {
		t.Helper()
		wt := filepath.Join(wsDir, "lanes", lane, repo)
		if err := os.WriteFile(filepath.Join(wt, filename), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, wt, "add", filename)
		runGitTest(t, wt, "commit", "-m", "cambio "+repo+" "+filename)
	}

	type scenarioSpec struct {
		name string
		run  func(t *testing.T, fr faultRun) scenarioResult
		// checkBase comprueba la ejecución k = 0.
		checkBase func(t *testing.T, base scenarioResult)
		// wantPartial exige que algún k termine en lane.partial_apply.
		wantPartial bool
	}

	scenarios := []scenarioSpec{
		{
			name: "lane list con lanes abiertas y cerradas",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "abierta"}, deps); err != nil {
					t.Fatal(err)
				}
				commitInLane(t, fx.wsDir, "abierta", "api", "a.txt", "1\n")
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "cerrada"}, deps); err != nil {
					t.Fatal(err)
				}
				commitInLane(t, fx.wsDir, "cerrada", "api", "c.txt", "2\n")
				if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "cerrada"}, deps); err != nil {
					t.Fatal(err)
				}

				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
				return scenarioResult{err: err, listRes: res, wsDir: fx.wsDir, apiDir: apiDir, sharedDir: sharedDir, sessions: sessions, kind: "list"}
			},
		},
		{
			name: "lane diff",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "diff-lane"}, deps); err != nil {
					t.Fatal(err)
				}
				commitInLane(t, fx.wsDir, "diff-lane", "api", "d1.txt", "a\n")
				commitInLane(t, fx.wsDir, "diff-lane", "shared", "d2.txt", "s\n")

				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "diff-lane"}, d)
				return scenarioResult{err: err, diffRes: res, wsDir: fx.wsDir, apiDir: apiDir, sharedDir: sharedDir, sessions: sessions, kind: "diff"}
			},
		},
		{
			name: "lane apply con 1 repo",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "apply-1"}, deps); err != nil {
					t.Fatal(err)
				}
				commitInLane(t, fx.wsDir, "apply-1", "api", "one.txt", "1\n")
				apiBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")
				shBefore := runGitTest(t, sharedDir, "rev-parse", "HEAD")

				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "apply-1"}, d)
				return scenarioResult{
					err: err, applyRes: res, wsDir: fx.wsDir,
					apiDir: apiDir, sharedDir: sharedDir,
					apiBefore: apiBefore, shBefore: shBefore,
					sessions: sessions, kind: "apply",
				}
			},
			checkBase: func(t *testing.T, base scenarioResult) {
				if len(base.applyRes.Applied) != 1 || base.applyRes.Applied[0].Repository != "api" {
					t.Fatalf("k=0 debía integrar solo api: %+v", base.applyRes)
				}
				if len(base.applyRes.Skipped) == 0 {
					t.Fatalf("k=0 debía omitir shared, sin cambios: %+v", base.applyRes)
				}
			},
		},
		{
			name: "lane apply con 2 repos",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "apply-2"}, deps); err != nil {
					t.Fatal(err)
				}
				commitInLane(t, fx.wsDir, "apply-2", "api", "two-a.txt", "a\n")
				commitInLane(t, fx.wsDir, "apply-2", "shared", "two-s.txt", "s\n")
				apiBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")
				shBefore := runGitTest(t, sharedDir, "rev-parse", "HEAD")

				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "apply-2"}, d)
				return scenarioResult{
					err: err, applyRes: res, wsDir: fx.wsDir,
					apiDir: apiDir, sharedDir: sharedDir,
					apiBefore: apiBefore, shBefore: shBefore,
					sessions: sessions, kind: "apply",
				}
			},
			// B2-M3: k = 0 integra los dos repos, y algún corte deja la
			// integración parcial.
			checkBase: func(t *testing.T, base scenarioResult) {
				if len(base.applyRes.Applied) != 2 {
					t.Fatalf("k=0 debía integrar los 2 repos: %+v", base.applyRes)
				}
			},
			wantPartial: true,
		},
		{
			name: "lane apply con recuperación del lock",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "apply-lock"}, deps); err != nil {
					t.Fatal(err)
				}
				commitInLane(t, fx.wsDir, "apply-lock", "api", "lock.txt", "lock\n")
				apiBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")
				shBefore := runGitTest(t, sharedDir, "rev-parse", "HEAD")
				apiBranch := runGitTest(t, apiDir, "symbolic-ref", "--short", "HEAD")
				lockPath := filepath.Join(apiDir, ".git", "refs", "heads", apiBranch+".lock")

				var plantedLock atomic.Bool
				var casVisited atomic.Bool
				cfg := fr.config()
				cfg.onRequest = func(req relayWireRequest) {
					args := req.argsStrings()
					if req.Op == "proc.start" && slices.Contains(args, "update-ref") && slices.Contains(args, "--no-deref") {
						casVisited.Store(true)
					}
				}
				cfg.beforeForward = func(req relayWireRequest) func() {
					args := req.argsStrings()
					if req.Op == "git" && string(req.Dir) == apiDir && slices.Contains(args, "merge") && slices.Contains(args, "--ff-only") {
						if plantedLock.CompareAndSwap(false, true) {
							if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err == nil {
								_ = os.WriteFile(lockPath, []byte("lock"), 0o644)
							}
							return func() { _ = os.Remove(lockPath) }
						}
					}
					return nil
				}
				d := deps
				d.openGitRelay = newRelayProxyOpener(t, cfg)
				res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "apply-lock"}, d)
				return scenarioResult{
					err: err, applyRes: res, wsDir: fx.wsDir,
					apiDir: apiDir, sharedDir: sharedDir,
					apiBefore: apiBefore, shBefore: shBefore,
					sessions: sessions, kind: "apply",
					casVisited: &casVisited,
				}
			},
			checkBase: func(t *testing.T, base scenarioResult) {
				if !base.casVisited.Load() {
					t.Fatal("k=0 no ejecutó UpdateRefCASIfHead")
				}
				if len(base.applyRes.Applied) != 1 || base.applyRes.Applied[0].Repository != "api" {
					t.Fatalf("k=0 debía integrar api tras recuperar el lock: %+v", base.applyRes)
				}
			},
		},
		{
			name: "lane close con sesión activa y 2 repos",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "close-2"}, deps); err != nil {
					t.Fatal(err)
				}

				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "close-2"}, d)
				return scenarioResult{
					err: err, closeRes: res, wsDir: fx.wsDir,
					apiDir: apiDir, sharedDir: sharedDir,
					sessions: sessions, laneName: "close-2", kind: "close",
				}
			},
			checkBase: func(t *testing.T, base scenarioResult) {
				if len(base.closeRes.RemovedWorktrees) != 2 || !base.closeRes.SessionStopped {
					t.Fatalf("k=0 debía detener la sesión y retirar los 2 worktrees: %+v", base.closeRes)
				}
			},
		},
		{
			name: "lane open nuevo",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "open-new"}, d)
				return scenarioResult{err: err, openRes: res, wsDir: fx.wsDir, apiDir: apiDir, sharedDir: sharedDir, sessions: sessions, kind: "open"}
			},
		},
		{
			name: "lane open --resume",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "open-res"}, deps); err != nil {
					t.Fatal(err)
				}
				commitInLane(t, fx.wsDir, "open-res", "api", "res.txt", "ok\n")
				// Cerrar la lane conservando las ramas para que --resume observe,
				// recree ambos worktrees (con worktree.pin y worktree.release) y reabra.
				if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "open-res"}, deps); err != nil {
					t.Fatal(err)
				}

				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "open-res", Resume: true}, d)
				return scenarioResult{err: err, openRes: res, wsDir: fx.wsDir, apiDir: apiDir, sharedDir: sharedDir, sessions: sessions, kind: "open"}
			},
		},
		{
			name: "attach --lane",
			run: func(t *testing.T, fr faultRun) scenarioResult {
				fx, apiDir, sharedDir, sessions, deps := setupBase(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "att-lane"}, deps); err != nil {
					t.Fatal(err)
				}

				d := deps
				d.openGitRelay = newRelayProxyOpener(t, fr.config())
				res, err := attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "att-lane"}, d)
				return scenarioResult{err: err, attachRes: res, wsDir: fx.wsDir, apiDir: apiDir, sharedDir: sharedDir, sessions: sessions, kind: "attach"}
			},
		},
	}

	// Modo por defecto: una ejecución base y solo los k representativos. Con
	// YOBY_EXHAUSTIVE=1, el barrido completo con N estable (design.md, "Dos
	// modos").
	exhaustive := os.Getenv("YOBY_EXHAUSTIVE") == "1"

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()

			// k = 0, sin corte: confirma que el escenario pasa y da N y la
			// secuencia de mensajes.
			var active, counted atomic.Int32
			var cut atomic.Bool
			var baseSeq relaySeq
			base := sc.run(t, faultRun{active: &active, counted: &counted, cut: &cut, seq: &baseSeq})
			assertNoActiveServers(t, &active)
			if base.err != nil {
				t.Fatalf("ejecución base (k=0) de %q falló: %v", sc.name, base.err)
			}
			if cut.Load() {
				t.Fatalf("la ejecución base (k=0) de %q no debía cortar", sc.name)
			}
			if sc.checkBase != nil {
				sc.checkBase(t, base)
			}
			n := counted.Load()
			if n <= 0 {
				t.Fatalf("escenario %q no contó mensajes del relevo (N=%d)", sc.name, n)
			}
			seq := baseSeq.kinds()
			if int32(len(seq)) != n {
				t.Fatalf("escenario %q: la secuencia registró %d mensajes y se contaron %d", sc.name, len(seq), n)
			}
			// Los k en que se corta, en los dos modos.
			var ks []int32
			if exhaustive {
				// N estable: la cantidad de proc.read depende de los tiempos,
				// así que N es el máximo de varias ejecuciones sin corte. Una
				// ejecución con corte se detiene en k y no puede mostrar un N
				// mayor.
				for range baseRunsForN - 1 {
					var a, c atomic.Int32
					var noCut atomic.Bool
					again := sc.run(t, faultRun{active: &a, counted: &c, cut: &noCut})
					assertNoActiveServers(t, &a)
					if again.err != nil || noCut.Load() {
						t.Fatalf("ejecución sin corte de %q falló (corte=%v): %v", sc.name, noCut.Load(), again.err)
					}
					n = max(n, c.Load())
				}
				for k := int32(1); k <= n; k++ {
					ks = append(ks, k)
				}
			} else {
				ks = representativeKs(seq)
			}

			t.Run("cortes", func(t *testing.T) {
				for _, after := range []bool{false, true} {
					mode := "antes de reenviar"
					if after {
						mode = "después de reenviar"
					}
					t.Run(mode, func(t *testing.T) {
						t.Parallel()
						// Una ejecución que terminó antes de llegar a k no cuenta
						// como fallo: se repite, y si nunca llega, k queda sin
						// alcanzar.
						var unreached, reachedKs []int32
						var reachedCount int
						// B2-R1: partialSeen es de cada modo.
						partialSeen := false
						for _, k := range ks {
							reached := false
							for attempt := 1; attempt <= maxAttemptsPerK && !reached; attempt++ {
								var kActive, kCounted atomic.Int32
								var kCut atomic.Bool
								fr := faultRun{killAt: k, after: after, active: &kActive, counted: &kCounted, cut: &kCut}
								if !exhaustive {
									fr.kind = seq[k-1]
									fr.occurrence = relayOccurrence(seq, k)
								}
								sr := sc.run(t, fr)
								assertNoActiveServers(t, &kActive)
								if kCut.Load() {
									reached = true
									reachedCount++
									reachedKs = append(reachedKs, k)
									assertFaultCriteria(t, fr, base, sr)
									var ce *Error
									if errors.As(sr.err, &ce) && ce.Code == "lane.partial_apply" {
										partialSeen = true
									}
									continue
								}
								// Sin corte: terminó antes de llegar a k, igual que k = 0.
								if sr.err != nil {
									t.Fatalf("%s: sin corte (%d mensajes) el comando falló: %v", fr.label(sr.kind), kCounted.Load(), sr.err)
								}
							}
							if !reached {
								unreached = append(unreached, k)
							}
						}
						if exhaustive {
							t.Logf("%s, %s: exhaustivo, N=%d; k sin alcanzar tras %d intentos: %v", sc.name, mode, n, maxAttemptsPerK, unreached)
						} else {
							cutKinds := make([]string, len(reachedKs))
							for i, k := range reachedKs {
								cutKinds[i] = fmt.Sprintf("%d:%s#%d", k, seq[k-1], relayOccurrence(seq, k))
							}
							t.Logf("%s, %s: por defecto, N=%d; cortó %d de %d k representativos %v; sin alcanzar tras %d intentos: %v",
								sc.name, mode, n, len(reachedKs), len(ks), cutKinds, maxAttemptsPerK, unreached)
						}
						// B2-R1: un modo que nunca corta no prueba nada.
						if reachedCount == 0 {
							t.Fatalf("%s, %s: ningún k de %v llegó a cortar el relevo", sc.name, mode, ks)
						}
						if sc.wantPartial && !partialSeen {
							t.Errorf("%s, %s: ningún k terminó en lane.partial_apply", sc.name, mode)
						}
					})
				}
			})
		})
	}

	// Caso aparte: corte durante la limpieza (`worktree.release` y cierre de la sesión)
	// de una ejecución correcta -> mismo resultado correcto y cero relevos vivos.
	t.Run("corte durante la limpieza (worktree.release y cierre de sesión)", func(t *testing.T) {
		t.Parallel()
		t.Run("corte en worktree.release durante lane open", func(t *testing.T) {
			fx, _, _, _, deps := setupBase(t)
			var active, releaseSeen atomic.Int32
			d := deps
			d.openGitRelay = newRelayProxyOpener(t, relayFaultConfig{
				killOnRelease: true,
				activeServers: &active,
				releaseSeen:   &releaseSeen,
			})
			res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "clean-release"}, d)
			assertNoActiveServers(t, &active)
			if err != nil {
				t.Fatalf("laneOpenAt debía tener éxito si el relevo muere en worktree.release: %v", err)
			}
			if releaseSeen.Load() == 0 {
				t.Fatalf("no se observó ningún mensaje worktree.release en laneOpenAt")
			}
			if res.Lane != "clean-release" || res.Mode != "create" || len(res.Worktrees) != 2 {
				t.Errorf("resultado inesperado tras corte en worktree.release: %+v", res)
			}
		})

		t.Run("corte al cerrar la sesión en lane list y lane apply", func(t *testing.T) {
			fx, _, _, _, deps := setupBase(t)
			if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "clean-close"}, deps); err != nil {
				t.Fatal(err)
			}
			commitInLane(t, fx.wsDir, "clean-close", "api", "cc.txt", "ok\n")

			var active1 atomic.Int32
			dList := deps
			dList.openGitRelay = newRelayProxyOpener(t, relayFaultConfig{
				killOnClose:   true,
				activeServers: &active1,
			})
			listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, dList)
			assertNoActiveServers(t, &active1)
			if err != nil {
				t.Fatalf("laneListAt debía tener éxito si el relevo muere al cerrar la sesión: %v", err)
			}
			if len(listRes.Lanes) != 1 || listRes.Lanes[0].Name != "clean-close" {
				t.Errorf("resultado de laneListAt inesperado: %+v", listRes)
			}

			var active2 atomic.Int32
			dApply := deps
			dApply.openGitRelay = newRelayProxyOpener(t, relayFaultConfig{
				killOnClose:   true,
				activeServers: &active2,
			})
			applyRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "clean-close"}, dApply)
			assertNoActiveServers(t, &active2)
			if err != nil {
				t.Fatalf("laneApplyAt debía tener éxito si el relevo muere al cerrar la sesión: %v", err)
			}
			if len(applyRes.Applied) != 1 || applyRes.Applied[0].Repository != "api" {
				t.Errorf("resultado de laneApplyAt inesperado: %+v", applyRes)
			}
		})
	})
}

// setRelayProbe reemplaza la consulta al daemon de una sesión del relevo en
// el proceso. DialGitRelay deja una consulta que siempre responde, y el campo
// no es exportado: se escribe por reflexión, solo en este test, para simular
// un `docker info` que bloquea hasta que se cancela (B3R3-M1). Al terminar el
// test se restaura la consulta original (B3R4-B1).
func setRelayProbe(t *testing.T, sess *local.GitRelaySession, probe func(context.Context) error) {
	t.Helper()
	f := reflect.ValueOf(sess).Elem().FieldByName("probeDaemon")
	if !f.IsValid() {
		t.Fatal("GitRelaySession ya no tiene el campo probeDaemon")
	}
	field := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
	original := reflect.ValueOf(field.Interface())
	t.Cleanup(func() { field.Set(original) })
	field.Set(reflect.ValueOf(probe))
}

// Fallo en el segundo worktree (spec lanes, "Fallos y recuperación de una
// lane"): se crea api, el relevo se corta en el worktree.pin de shared y el
// deshacer de api falla porque el relevo ya no responde. El mensaje debe
// informar la ruta y la rama de api, también si se cancela el comando durante
// la consulta al daemon (B3R3-M1).
func TestLaneOpenSecondWorktreeCutReportsLeftovers(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cancelProbe bool
		wantInMsg   string
	}{
		{name: "sin cancelar", wantInMsg: "relevo"},
		{name: "cancelando durante la consulta al daemon", cancelProbe: true, wantInMsg: context.Canceled.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			fx := setupOpenFixtureFiles(t, filepath.Join(t.TempDir(), "xdg"), "", "", "")
			fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixtureFrom(t, fx)
			for _, dir := range []string{apiDir, sharedDir} {
				runGitTest(t, dir, "config", "--local", "user.name", "Tester")
				runGitTest(t, dir, "config", "--local", "user.email", "t@example.test")
			}

			var cut atomic.Bool
			var probed atomic.Bool
			// worktree.pin no trae la ruta: es el de shared si la última orden
			// de Git del relevo corrió en el repo shared.
			var lastGitDir string
			open := newRelayProxyOpener(t, relayFaultConfig{
				cut: &cut,
				shouldKill: func(_ int32, req relayWireRequest) bool {
					if req.Op == "git" {
						lastGitDir = string(req.Dir)
					}
					return req.Op == "worktree.pin" && lastGitDir == sharedDir
				},
			})
			deps.openGitRelay = func(octx context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
				sess, err := open(octx, opts)
				if err != nil || !tc.cancelProbe {
					return sess, err
				}
				setRelayProbe(t, sess, func(pctx context.Context) error {
					probed.Store(true)
					cancel()
					<-pctx.Done()
					return pctx.Err()
				})
				return sess, nil
			}

			_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "review"}, deps)
			if !cut.Load() {
				t.Fatalf("el relevo debía cortarse en el worktree.pin de shared: %v", err)
			}
			if tc.cancelProbe && !probed.Load() {
				t.Fatalf("la clasificación debía consultar al daemon: %v", err)
			}
			var cmdErr *Error
			if !errors.As(err, &cmdErr) {
				t.Fatalf("esperaba un *Error: %v", err)
			}
			if cmdErr.Code != "lane.git_container_failed" {
				t.Fatalf("código = %q, esperaba lane.git_container_failed: %v", cmdErr.Code, err)
			}

			lane := mustCatalogID(t, "review")
			apiWT := workspace.LaneRepoDir(fx.wsDir, lane, "api")
			if _, statErr := os.Stat(filepath.Join(apiWT, ".git")); statErr != nil {
				t.Fatalf("el deshacer de api debía fallar y dejar %s: %v", apiWT, statErr)
			}
			// La rama de api también queda: el deshacer no llegó a borrarla.
			runGitTest(t, apiDir, "show-ref", "--verify", "--quiet", workspace.LaneFullRef(lane))

			raw, mErr := json.Marshal(ErrorEnvelope{Error: cmdErr})
			if mErr != nil {
				t.Fatal(mErr)
			}
			var decoded ErrorEnvelope
			if uErr := json.Unmarshal(raw, &decoded); uErr != nil {
				t.Fatal(uErr)
			}
			if decoded.Error.Code != "lane.git_container_failed" {
				t.Errorf("el código en JSON debía ser lane.git_container_failed: %s", raw)
			}
			const cleanupMark = "además falló la limpieza de:"
			for name, msg := range map[string]string{"texto": cmdErr.Message, "JSON": decoded.Error.Message} {
				if !strings.Contains(msg, tc.wantInMsg) {
					t.Errorf("el mensaje (%s) debía contener la causa %q:\n%s", name, tc.wantInMsg, msg)
				}
				if n := strings.Count(msg, cleanupMark); n != 1 {
					t.Errorf("el mensaje (%s) debía traer la lista de fallos una sola vez, no %d:\n%s", name, n, msg)
					continue
				}
				// La rama se busca en el fallo de api, no en todo el
				// mensaje: la causa (el paso de shared) también la nombra.
				failures := msg[strings.Index(msg, cleanupMark)+len(cleanupMark):]
				entry, ok := cleanupEntry(failures, apiWT, fx.wsDir)
				if !ok {
					t.Errorf("la lista de fallos (%s) debía traer %s:\n%s", name, apiWT, msg)
					continue
				}
				if want := "(rama " + workspace.LaneBranch(lane) + ")"; !strings.Contains(entry, want) {
					t.Errorf("el fallo de %s (%s) debía nombrar la rama con %q: %q", apiWT, name, want, entry)
				}
			}
		})
	}
}

// cleanupEntry devuelve, de la lista de fallos de limpieza, el texto del
// fallo de path: desde "<path> (" hasta el fallo siguiente, que empieza con
// "; <wsDir>/", o hasta el final.
func cleanupEntry(failures, path, wsDir string) (string, bool) {
	i := strings.Index(failures, " "+path+" (")
	if i < 0 {
		return "", false
	}
	entry := failures[i+1+len(path):]
	if end := strings.Index(entry, "; "+wsDir+"/"); end >= 0 {
		entry = entry[:end]
	}
	return entry, true
}

// TestRelayFaultRepresentativeKs prueba la elección mecánica de los k del
// modo por defecto con una secuencia sintética (design.md, "Dos modos").
func TestRelayFaultRepresentativeKs(t *testing.T) {
	t.Run("tipo de un mensaje git", func(t *testing.T) {
		for _, c := range []struct {
			req  relayWireRequest
			want string
		}{
			{relayWireRequest{Op: "git", Args: [][]byte{[]byte("-c"), []byte("core.hooksPath=/dev/null"), []byte("merge"), []byte("--ff-only")}}, "git merge"},
			{relayWireRequest{Op: "git", Args: [][]byte{[]byte("--no-pager"), []byte("rev-parse"), []byte("HEAD")}}, "git rev-parse"},
			{relayWireRequest{Op: "git", Args: [][]byte{[]byte("-c"), []byte("x=y")}}, "git"},
			{relayWireRequest{Op: "proc.start", Args: [][]byte{[]byte("update-ref"), []byte("--stdin")}}, "proc.start"},
			{relayWireRequest{Op: "worktree.pin"}, "worktree.pin"},
		} {
			if got := relayMsgKind(c.req); got != c.want {
				t.Errorf("relayMsgKind(%+v) = %q, esperaba %q", c.req, got, c.want)
			}
		}
	})

	check := func(t *testing.T, seq []string, want []int32) {
		t.Helper()
		ks := representativeKs(seq)
		if !slices.Equal(ks, want) {
			t.Errorf("representativeKs = %v, esperaba %v", ks, want)
		}
		if !slices.IsSorted(ks) || len(slices.Compact(slices.Clone(ks))) != len(ks) {
			t.Errorf("los k no están en orden creciente sin repetir: %v", ks)
		}
		if len(ks) == 0 || ks[0] != 1 {
			t.Errorf("falta k=1: %v", ks)
		}
		// Cada tipo de la secuencia figura en algún k.
		chosen := map[string]bool{}
		reads := 0
		for _, k := range ks {
			chosen[seq[k-1]] = true
			if seq[k-1] == relayProcRead {
				reads++
			}
		}
		for _, kind := range seq {
			if !chosen[kind] {
				t.Errorf("el tipo %q no figura en los k %v", kind, ks)
			}
		}
		// Un proc.read repetido nunca se corta: a lo sumo el primero.
		if first := int32(slices.Index(seq, relayProcRead) + 1); reads > 1 || (reads == 1 && !slices.Contains(ks, first)) {
			t.Errorf("los k %v cortan un proc.read repetido (primero en %d)", ks, first)
		}
		// El último mensaje que no es un proc.read repetido figura.
		last := len(seq)
		for last > 0 && seq[last-1] == relayProcRead && slices.Index(seq, relayProcRead) != last-1 {
			last--
		}
		if !slices.Contains(ks, int32(last)) {
			t.Errorf("falta el último k=%d: %v", last, ks)
		}
	}

	t.Run("último mensaje de un tipo ya visto", func(t *testing.T) {
		seq := []string{
			"git rev-parse", "git status", "proc.start", "proc.read", "proc.read", "proc.read",
			"proc.wait", "git rev-parse", "git merge", "proc.start", "proc.read", "proc.read", "proc.wait", "git status",
		}
		check(t, seq, []int32{1, 2, 3, 4, 7, 9, 14})
	})
	t.Run("último mensaje, un proc.read repetido", func(t *testing.T) {
		seq := []string{"git rev-parse", "proc.start", "proc.read", "proc.write", "proc.read", "proc.read"}
		check(t, seq, []int32{1, 2, 3, 4})
	})
	t.Run("un solo mensaje", func(t *testing.T) {
		check(t, []string{"worktree.pin"}, []int32{1})
	})
	// El modo por defecto corta el mensaje por su tipo y su aparición, que
	// no dependen de cuántos proc.read hubo antes.
	t.Run("aparición del mensaje k", func(t *testing.T) {
		seq := []string{"git rev-parse", "proc.read", "proc.read", "git rev-parse", "git status", "git rev-parse"}
		for k, want := range map[int32]int{1: 1, 3: 2, 4: 2, 5: 1, 6: 3} {
			if got := relayOccurrence(seq, k); got != want {
				t.Errorf("relayOccurrence(k=%d) = %d, esperaba %d", k, got, want)
			}
		}
	})
}
