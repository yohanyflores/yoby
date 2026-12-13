package workspace

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// --- Helpers con Git real (solo en tests) para alimentar el núcleo puro y comprobar el árbol resultante ---

func wsIsolatedEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_COUNT",
			"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL":
			continue
		default:
			if strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") {
				continue
			}
			env = append(env, kv)
		}
	}
	return append(env,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Tester",
		"GIT_AUTHOR_EMAIL=tester@example.test",
		"GIT_COMMITTER_NAME=Tester",
		"GIT_COMMITTER_EMAIL=tester@example.test",
	)
}

func wsGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = wsIsolatedEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v falló en %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func wsGitOK(dir string, args ...string) (string, bool) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = wsIsolatedEnv()
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err == nil
}

func wsInitRepo(t *testing.T, branch string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	wsGit(t, repo, "init", "-b", branch)
	return repo
}

func wsCommit(t *testing.T, repo string, files map[string]string, msg string) string {
	t.Helper()
	for rel, body := range files {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wsGit(t, repo, "add", "-A")
	wsGit(t, repo, "commit", "--allow-empty", "-m", msg)
	return wsGit(t, repo, "rev-parse", "HEAD")
}

func wsTreeFile(t *testing.T, repo, treeOID, rel string) string {
	t.Helper()
	return wsGit(t, repo, "show", fmt.Sprintf("%s:%s", treeOID, rel))
}

func wsTreeHas(repo, treeOID, rel string) bool {
	_, ok := wsGitOK(repo, "cat-file", "-e", fmt.Sprintf("%s:%s", treeOID, rel))
	return ok
}

func wsIsAncestor(repo, anc, desc string) bool {
	if anc == "" || desc == "" {
		return false
	}
	if _, ok := wsGitOK(repo, "rev-parse", "--verify", anc+"^{commit}"); !ok {
		return false
	}
	_, ok := wsGitOK(repo, "merge-base", "--is-ancestor", anc, desc)
	return ok
}

func wsMergeBases(t *testing.T, repo, a, b string) []string {
	t.Helper()
	out, ok := wsGitOK(repo, "merge-base", "--all", a, b)
	if !ok || out == "" {
		return nil
	}
	var bases []string
	for _, line := range strings.Split(out, "\n") {
		if oid := strings.TrimSpace(line); oid != "" {
			bases = append(bases, oid)
		}
	}
	return bases
}

func wsObserveMarks(t *testing.T, repo, targetOID, baseOID, laneName, laneTip string) []LaneMarkObservation {
	t.Helper()
	args := []string{"log", "--fixed-strings", "--grep", "Yoby-Lane: " + laneName + " ", "-z", "--format=%H%x00%B", targetOID}
	for _, mb := range wsMergeBases(t, repo, targetOID, baseOID) {
		args = append(args, "^"+mb)
	}
	out := wsGit(t, repo, args...)
	if out == "" {
		return nil
	}
	tokens := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var marks []LaneMarkObservation
	for i := 0; i+1 < len(tokens); i += 2 {
		sOID := tokens[i]
		body := strings.ReplaceAll(tokens[i+1], "\r\n", "\n")
		var paras [][]string
		var cur []string
		for _, ln := range strings.Split(body, "\n") {
			if strings.TrimSpace(ln) == "" {
				if len(cur) > 0 {
					paras = append(paras, cur)
					cur = nil
				}
				continue
			}
			cur = append(cur, ln)
		}
		if len(cur) > 0 {
			paras = append(paras, cur)
		}
		if len(paras) < 2 {
			continue
		}
		for _, ln := range paras[len(paras)-1] {
			rest, ok := strings.CutPrefix(ln, "Yoby-Lane: ")
			if !ok {
				continue
			}
			fields := strings.Fields(rest)
			if len(fields) != 3 {
				continue
			}
			marks = append(marks, LaneMarkObservation{
				IntegrationCommit:    sOID,
				Lane:                 fields[0],
				LaneCommit:           fields[1],
				BaseCommit:           fields[2],
				LaneCommitIsAncestor: wsIsAncestor(repo, fields[1], laneTip),
				IntegrationIsInLane:  wsIsAncestor(repo, sOID, laneTip),
			})
		}
	}
	return marks
}

type realGitHistoryOpts struct {
	repo         string
	repoName     string
	laneName     string
	targetBranch string
	targetOID    string
	laneTipOID   string
	baseFlagRev  string
	regBase      string
	reflogBase   string
}

// observeAndAnalyzeRepo observa un repo Git real y ejecuta el núcleo puro
// (ResolveLaneBase + RequiredLaneAncestryQueries + AnalyzeLaneHistory + ValidateCaseBLinearity)
// antes de construir cualquier destino virtual o ejecutar merge-tree.
func observeAndAnalyzeRepo(t *testing.T, opts realGitHistoryOpts) (LaneHistoryAnalysis, string, bool) {
	t.Helper()
	laneID, err := catalog.ParseID(opts.laneName)
	if err != nil {
		t.Fatalf("ParseID(%q): %v", opts.laneName, err)
	}
	if opts.repoName == "" {
		opts.repoName = "api"
	}

	in := LaneHistoryInput{
		Repository:   opts.repoName,
		Lane:         laneID,
		TargetBranch: opts.targetBranch,
		TargetOID:    opts.targetOID,
		LaneTipOID:   opts.laneTipOID,
	}
	if opts.baseFlagRev != "" {
		in.BaseFlagSet = true
		in.BaseFlagRev = opts.baseFlagRev
		if oid, ok := wsGitOK(opts.repo, "rev-parse", "--verify", opts.baseFlagRev+"^{commit}"); ok {
			in.BaseFlagCommit = oid
		} else {
			in.BaseFlagMissing = true
		}
	}
	if opts.regBase != "" {
		in.RegisteredBaseSet = true
		if oid, ok := wsGitOK(opts.repo, "rev-parse", "--verify", opts.regBase+"^{commit}"); ok {
			in.RegisteredBaseCommit = oid
		} else {
			in.RegisteredBaseInvalid = true
		}
	}
	if opts.reflogBase != "" {
		in.ReflogBaseSet = true
		if oid, ok := wsGitOK(opts.repo, "rev-parse", "--verify", opts.reflogBase+"^{commit}"); ok {
			in.ReflogBaseCommit = oid
		} else {
			in.ReflogBaseInvalid = true
		}
	}

	// Primera pasada: resolver base candidata para consultar ascendencia y marcas.
	resolvedBase := ResolveLaneBase(in)
	if resolvedBase.Blocked == nil {
		baseOID := resolvedBase.Commit
		in.BaseIsAncestorOfLane = wsIsAncestor(opts.repo, baseOID, opts.laneTipOID)
		in.TargetContainsBase = wsIsAncestor(opts.repo, baseOID, opts.targetOID)
		in.LaneIsAncestorOfTarget = wsIsAncestor(opts.repo, opts.laneTipOID, opts.targetOID)
		in.TargetLaneMergeBases = wsMergeBases(t, opts.repo, opts.targetOID, opts.laneTipOID)
		in.Marks = wsObserveMarks(t, opts.repo, opts.targetOID, baseOID, opts.laneName, opts.laneTipOID)

		var pendingL []string
		for _, m := range in.Marks {
			if m.Lane == opts.laneName && m.BaseCommit == baseOID && m.LaneCommitIsAncestor && !m.IntegrationIsInLane {
				pendingL = append(pendingL, m.LaneCommit)
			}
		}
		for _, q := range RequiredLaneAncestryQueries(baseOID, in.TargetLaneMergeBases, pendingL) {
			if wsIsAncestor(opts.repo, q.Ancestor, q.Descendant) {
				in.Ancestry = append(in.Ancestry, q)
			}
		}
	}

	analysis := AnalyzeLaneHistory(in)
	if analysis.ShortCircuit != "" || (analysis.Blocked != nil && isBaseErrorCode(analysis.Blocked.Code)) {
		return analysis, "", false
	}

	// Caso B: exigir linealidad ANTES de elegir lane.ambiguous, crear destino virtual o merge-tree (M5).
	if analysis.Case == LaneMergeCaseB {
		revArgs := []string{"rev-list", "--merges", opts.laneTipOID}
		for _, ex := range analysis.LinearityExcludeOIDs {
			revArgs = append(revArgs, "^"+ex)
		}
		out := wsGit(t, opts.repo, revArgs...)
		var merges []string
		for _, ln := range strings.Split(out, "\n") {
			if oid := strings.TrimSpace(ln); oid != "" {
				merges = append(merges, oid)
			}
		}
		if len(merges) > 0 {
			in.CaseBMergeCommits = merges
			analysis = AnalyzeLaneHistory(in)
		}
	}
	if analysis.Blocked != nil {
		return analysis, "", false
	}

	// Construir destino virtual (si el núcleo lo pidió) y ejecutar merge-tree real.
	effectiveTarget := opts.targetOID
	if analysis.NeedsVirtualTarget {
		targetTree := wsGit(t, opts.repo, "rev-parse", opts.targetOID+"^{tree}")
		ctArgs := []string{"-c", "commit.gpgSign=false", "commit-tree", "--no-gpg-sign", targetTree}
		for _, p := range analysis.VirtualTargetParents {
			ctArgs = append(ctArgs, "-p", p)
		}
		ctArgs = append(ctArgs, "-m", "yoby virtual target")
		effectiveTarget = wsGit(t, opts.repo, ctArgs...)
	}
	mtOut, ok := wsGitOK(opts.repo, "-c", "merge.renames=true", "-c", "merge.directoryRenames=conflict", "merge-tree", "--write-tree", effectiveTarget, opts.laneTipOID)
	treeOID := strings.SplitN(mtOut, "\n", 2)[0]
	return analysis, treeOID, !ok
}

func TestLaneHistoryPureBasePriorityAndErrors(t *testing.T) {
	laneID, _ := catalog.ParseID("fix-login")

	t.Run("prioridad flag > config > reflog", func(t *testing.T) {
		base := ResolveLaneBase(LaneHistoryInput{
			Repository:           "api",
			Lane:                 laneID,
			BaseFlagSet:          true,
			BaseFlagRev:          "D5",
			BaseFlagCommit:       "5555555555555555555555555555555555555555",
			RegisteredBaseSet:    true,
			RegisteredBaseCommit: "1111111111111111111111111111111111111111",
			ReflogBaseSet:        true,
			ReflogBaseCommit:     "2222222222222222222222222222222222222222",
		})
		if base.Blocked != nil || base.Source != LaneBaseSourceFlag || base.Commit != "5555555555555555555555555555555555555555" {
			t.Fatalf("flag debía ganar prioridad: %+v", base)
		}

		baseCfg := ResolveLaneBase(LaneHistoryInput{
			Repository:           "api",
			Lane:                 laneID,
			RegisteredBaseSet:    true,
			RegisteredBaseCommit: "1111111111111111111111111111111111111111",
			ReflogBaseSet:        true,
			ReflogBaseCommit:     "2222222222222222222222222222222222222222",
		})
		if baseCfg.Blocked != nil || baseCfg.Source != LaneBaseSourceConfig || baseCfg.Commit != "1111111111111111111111111111111111111111" {
			t.Fatalf("config debía ganar sobre reflog: %+v", baseCfg)
		}

		baseReflog := ResolveLaneBase(LaneHistoryInput{
			Repository:       "api",
			Lane:             laneID,
			ReflogBaseSet:    true,
			ReflogBaseCommit: "2222222222222222222222222222222222222222",
		})
		if baseReflog.Blocked != nil || baseReflog.Source != LaneBaseSourceReflog || baseReflog.Commit != "2222222222222222222222222222222222222222" {
			t.Fatalf("reflog debía usarse como respaldo: %+v", baseReflog)
		}
	})

	t.Run("base desconocida sugiere --base repo=rev", func(t *testing.T) {
		res := AnalyzeLaneHistory(LaneHistoryInput{
			Repository: "api",
			Lane:       laneID,
			TargetOID:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			LaneTipOID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		})
		if res.Blocked == nil || res.Blocked.Code != "lane.base_unknown" {
			t.Fatalf("esperaba lane.base_unknown, obtuvo %+v", res.Blocked)
		}
		if !strings.Contains(res.Blocked.Message, "api") || !strings.Contains(res.Blocked.Suggestion, "--base api=") {
			t.Errorf("mensaje/sugerencia inesperados: %+v", res.Blocked)
		}
	})

	t.Run("--base inexistente da lane.base_not_found", func(t *testing.T) {
		res := AnalyzeLaneHistory(LaneHistoryInput{
			Repository:      "api",
			Lane:            laneID,
			BaseFlagSet:     true,
			BaseFlagRev:     "no-existe",
			BaseFlagMissing: true,
		})
		if res.Blocked == nil || res.Blocked.Code != "lane.base_not_found" {
			t.Fatalf("esperaba lane.base_not_found, obtuvo %+v", res.Blocked)
		}
	})

	t.Run("punta reescrita a ancestro del destino con base no ancestro da lane.base_invalid, no integrada", func(t *testing.T) {
		res := AnalyzeLaneHistory(LaneHistoryInput{
			Repository:             "api",
			Lane:                   laneID,
			TargetBranch:           "develop",
			TargetOID:              "dddddddddddddddddddddddddddddddddddddddd",
			LaneTipOID:             "cccccccccccccccccccccccccccccccccccccccc",
			RegisteredBaseSet:      true,
			RegisteredBaseCommit:   "1111111111111111111111111111111111111111",
			BaseIsAncestorOfLane:   false,
			LaneIsAncestorOfTarget: true,
		})
		if res.Blocked == nil || res.Blocked.Code != "lane.base_invalid" {
			t.Fatalf("debía bloquear con lane.base_invalid antes de mirar contención, obtuvo %+v", res)
		}
		if res.ShortCircuit != "" {
			t.Errorf("ShortCircuit debía estar vacío, obtuvo %q", res.ShortCircuit)
		}
	})
}

func TestLaneHistoryScenariosWithRealGit(t *testing.T) {
	t.Run("1. lane --from release (caso B): solo toma H1 sin R1 ni R2", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b0 := wsCommit(t, repo, map[string]string{"shared.txt": "0\n"}, "B0")
		wsGit(t, repo, "checkout", "-b", "release/1.2", b0)
		_ = wsCommit(t, repo, map[string]string{"r1.txt": "r1\n"}, "R1")
		r2 := wsCommit(t, repo, map[string]string{"shared.txt": "release\n"}, "R2")

		wsGit(t, repo, "checkout", "develop")
		d1 := wsCommit(t, repo, map[string]string{"shared.txt": "develop\n"}, "D1")

		wsGit(t, repo, "checkout", "-b", "lane/hotfix", r2)
		h1 := wsCommit(t, repo, map[string]string{"fix.txt": "h1\n"}, "H1")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hotfix", targetBranch: "develop", targetOID: d1, laneTipOID: h1, regBase: r2,
		})
		if an.Blocked != nil || conflict || an.Case != LaneMergeCaseB || !an.NeedsVirtualTarget {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		if !slices.Equal(an.VirtualTargetParents, []string{d1, r2}) {
			t.Errorf("VirtualTargetParents = %v, esperaba [%s %s]", an.VirtualTargetParents, d1, r2)
		}
		if wsTreeHas(repo, tree, "r1.txt") {
			t.Error("r1.txt de release no debía entrar")
		}
		if got := wsTreeFile(t, repo, tree, "shared.txt"); got != "develop" {
			t.Errorf("shared.txt = %q, esperaba develop", got)
		}
		if got := wsTreeFile(t, repo, tree, "fix.txt"); got != "h1" {
			t.Errorf("fix.txt = %q, esperaba h1", got)
		}
	})

	t.Run("2. hotfix integrado que recibe H2: solo entra H2 sin conflicto", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b0 := wsCommit(t, repo, map[string]string{"shared.txt": "0\n"}, "B0")
		wsGit(t, repo, "checkout", "-b", "release", b0)
		r2 := wsCommit(t, repo, map[string]string{"shared.txt": "release\n"}, "R2")

		wsGit(t, repo, "checkout", "-b", "lane/hotfix", r2)
		h1 := wsCommit(t, repo, map[string]string{"h1.txt": "1\n"}, "H1")
		h2 := wsCommit(t, repo, map[string]string{"h2.txt": "2\n"}, "H2")

		wsGit(t, repo, "checkout", "develop")
		_ = wsCommit(t, repo, map[string]string{"shared.txt": "develop\n"}, "D1")
		_ = wsCommit(t, repo, map[string]string{"h1.txt": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: hotfix %s %s", h1, r2))
		devTip := wsCommit(t, repo, map[string]string{"h1.txt": "1-dev\n"}, "develop toca h1")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hotfix", targetBranch: "develop", targetOID: devTip, laneTipOID: h2, regBase: r2,
		})
		if an.Blocked != nil || conflict || an.Case != LaneMergeCaseB {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		if got := wsTreeFile(t, repo, tree, "shared.txt"); got != "develop" {
			t.Errorf("shared.txt = %q, esperaba develop", got)
		}
		if got := wsTreeFile(t, repo, tree, "h1.txt"); got != "1-dev" {
			t.Errorf("h1.txt = %q, esperaba 1-dev", got)
		}
		if got := wsTreeFile(t, repo, tree, "h2.txt"); got != "2" {
			t.Errorf("h2.txt = %q, esperaba 2", got)
		}
	})

	t.Run("3. lane del caso B con merges da lane.unsupported antes de merge-tree", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b0 := wsCommit(t, repo, map[string]string{"a.txt": "0\n"}, "B0")
		wsGit(t, repo, "checkout", "-b", "release", b0)
		r2 := wsCommit(t, repo, map[string]string{"rel.txt": "2\n"}, "R2")
		r3 := wsCommit(t, repo, map[string]string{"rel.txt": "3\n"}, "R3")

		wsGit(t, repo, "checkout", "develop")
		d1 := wsCommit(t, repo, map[string]string{"dev.txt": "1\n"}, "D1")

		wsGit(t, repo, "checkout", "-b", "lane/hotfix", r2)
		_ = wsCommit(t, repo, map[string]string{"h1.txt": "1\n"}, "H1")
		wsGit(t, repo, "merge", "--no-ff", "-m", "incorpora release", r3)
		tip := wsGit(t, repo, "rev-parse", "HEAD")

		an, _, _ := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hotfix", targetBranch: "develop", targetOID: d1, laneTipOID: tip, regBase: r2,
		})
		if an.Blocked == nil || an.Blocked.Code != "lane.unsupported" {
			t.Fatalf("esperaba lane.unsupported en caso B con merge, obtuvo %+v", an)
		}
		if !strings.Contains(an.Blocked.Suggestion, "--base") {
			t.Errorf("la sugerencia debía proponer rehacer sobre el destino con --base: %+v", an.Blocked)
		}
	})

	t.Run("4. release incorporada al destino pasa a caso A y admite merges", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b0 := wsCommit(t, repo, map[string]string{"a.txt": "0\n"}, "B0")
		wsGit(t, repo, "checkout", "-b", "release", b0)
		r2 := wsCommit(t, repo, map[string]string{"rel.txt": "2\n"}, "R2")
		r3 := wsCommit(t, repo, map[string]string{"rel.txt": "3\n"}, "R3")

		wsGit(t, repo, "checkout", "-b", "lane/hotfix", r2)
		_ = wsCommit(t, repo, map[string]string{"h1.txt": "1\n"}, "H1")
		wsGit(t, repo, "merge", "--no-ff", "-m", "incorpora release", r3)
		tip := wsGit(t, repo, "rev-parse", "HEAD")

		wsGit(t, repo, "checkout", "develop")
		wsGit(t, repo, "merge", "--no-ff", "-m", "develop incorpora release", r3)
		devTip := wsGit(t, repo, "rev-parse", "HEAD")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hotfix", targetBranch: "develop", targetOID: devTip, laneTipOID: tip, regBase: r2,
		})
		if an.Blocked != nil || conflict || an.Case != LaneMergeCaseA {
			t.Fatalf("debía pasar a caso A limpio: %+v conflict=%v", an, conflict)
		}
		if got := wsTreeFile(t, repo, tree, "h1.txt"); got != "1" {
			t.Errorf("h1.txt = %q, esperaba 1", got)
		}
	})

	t.Run("5. lane puesta al día con su destino no cuenta cambios del destino", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"a.txt": "0\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "lane/fix", b)
		_ = wsCommit(t, repo, map[string]string{"lane.txt": "1\n"}, "L1")

		wsGit(t, repo, "checkout", "develop")
		c := wsCommit(t, repo, map[string]string{"dev.txt": "d\n"}, "C")

		wsGit(t, repo, "checkout", "lane/fix")
		wsGit(t, repo, "merge", "--no-ff", "-m", "pone al día develop", c)
		tip := wsGit(t, repo, "rev-parse", "HEAD")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "fix", targetBranch: "develop", targetOID: c, laneTipOID: tip, regBase: b,
		})
		if an.Blocked != nil || conflict || an.Case != LaneMergeCaseA || an.NeedsVirtualTarget {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		if diffOut := wsGit(t, repo, "diff", "--name-only", c, tree); diffOut != "lane.txt" {
			t.Errorf("solo debía cambiar lane.txt, cambió: %q", diffOut)
		}
	})

	t.Run("6. conflicto resuelto al incorporar el destino se integra limpio", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"f.txt": "base\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "lane/fix", b)
		_ = wsCommit(t, repo, map[string]string{"f.txt": "lane\n"}, "L1")

		wsGit(t, repo, "checkout", "develop")
		d := wsCommit(t, repo, map[string]string{"f.txt": "develop\n"}, "D1")

		wsGit(t, repo, "checkout", "lane/fix")
		_, _ = wsGitOK(repo, "merge", d) // conflicto intencional
		tip := wsCommit(t, repo, map[string]string{"f.txt": "resuelto-por-lane\n"}, "resuelve conflicto con develop")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "fix", targetBranch: "develop", targetOID: d, laneTipOID: tip, regBase: b,
		})
		if an.Blocked != nil || conflict {
			t.Fatalf("debía integrar limpio tras resolver el conflicto: %+v conflict=%v", an, conflict)
		}
		if got := wsTreeFile(t, repo, tree, "f.txt"); got != "resuelto-por-lane" {
			t.Errorf("f.txt = %q, esperaba resuelto-por-lane", got)
		}
	})

	t.Run("7. conflicto después de una integración anterior: integra resolución y L3", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"f.txt": "base\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "lane/fix", b)
		l1 := wsCommit(t, repo, map[string]string{"a.txt": "1\n"}, "L1")
		_ = wsCommit(t, repo, map[string]string{"f.txt": "l2\n"}, "L2")

		wsGit(t, repo, "checkout", "develop")
		_ = wsCommit(t, repo, map[string]string{"a.txt": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: fix %s %s", l1, b))
		d2 := wsCommit(t, repo, map[string]string{"f.txt": "dev2\n"}, "D2")

		wsGit(t, repo, "checkout", "lane/fix")
		_, _ = wsGitOK(repo, "merge", d2)
		_ = wsCommit(t, repo, map[string]string{"f.txt": "resuelto-l2\n"}, "resuelve conflicto tras S1")
		l3 := wsCommit(t, repo, map[string]string{"l3.txt": "3\n"}, "L3")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "fix", targetBranch: "develop", targetOID: d2, laneTipOID: l3, regBase: b,
		})
		if an.Blocked != nil || conflict {
			t.Fatalf("debía integrar resolución y L3 limpio: %+v conflict=%v", an, conflict)
		}
		if !slices.Contains(an.CommitListExcludeOIDs, l1) {
			t.Errorf("CommitListExcludeOIDs debía excluir L1 ya integrado: %v", an.CommitListExcludeOIDs)
		}
		if got := wsTreeFile(t, repo, tree, "f.txt"); got != "resuelto-l2" {
			t.Errorf("f.txt = %q, esperaba resuelto-l2", got)
		}
		if got := wsTreeFile(t, repo, tree, "l3.txt"); got != "3" {
			t.Errorf("l3.txt = %q, esperaba 3", got)
		}
	})

	t.Run("8. cambio revertido dentro de la lane conserva cambio igual del destino", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"f.txt": "orig\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "lane/rev", b)
		_ = wsCommit(t, repo, map[string]string{"f.txt": "nuevo\n"}, "cambia")
		tip := wsCommit(t, repo, map[string]string{"f.txt": "orig\n"}, "revierte")

		wsGit(t, repo, "checkout", "develop")
		d := wsCommit(t, repo, map[string]string{"f.txt": "nuevo\n"}, "develop hace mismo cambio")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "rev", targetBranch: "develop", targetOID: d, laneTipOID: tip, regBase: b,
		})
		if an.Blocked != nil || conflict {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		if got := wsTreeFile(t, repo, tree, "f.txt"); got != "nuevo" {
			t.Errorf("f.txt = %q, esperaba nuevo (cambio de develop)", got)
		}
	})

	t.Run("9. lane que incorporó otra rama incluye los cambios de esa rama", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"a.txt": "0\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "feature-x", b)
		fx := wsCommit(t, repo, map[string]string{"fx.txt": "x\n"}, "feature-x")

		wsGit(t, repo, "checkout", "-b", "lane/fix", b)
		wsGit(t, repo, "merge", "--no-ff", "-m", "incorpora feature-x", fx)
		tip := wsGit(t, repo, "rev-parse", "HEAD")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "fix", targetBranch: "develop", targetOID: b, laneTipOID: tip, regBase: b,
		})
		if an.Blocked != nil || conflict {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		if got := wsTreeFile(t, repo, tree, "fx.txt"); got != "x" {
			t.Errorf("fx.txt = %q, esperaba x", got)
		}
	})

	t.Run("10. copia principal en otra rama (caso B lineal)", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b0 := wsCommit(t, repo, map[string]string{"base.txt": "0\n"}, "B0")
		b := wsCommit(t, repo, map[string]string{"dev-only.txt": "dev\n"}, "B en develop")
		wsGit(t, repo, "checkout", "-b", "lane/fix", b)
		l1 := wsCommit(t, repo, map[string]string{"lane.txt": "1\n"}, "L1")

		wsGit(t, repo, "checkout", "-b", "feature-x", b0)
		fx := wsCommit(t, repo, map[string]string{"fx.txt": "x\n"}, "FX")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "fix", targetBranch: "feature-x", targetOID: fx, laneTipOID: l1, regBase: b,
		})
		if an.Blocked != nil || conflict || an.Case != LaneMergeCaseB {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		if wsTreeHas(repo, tree, "dev-only.txt") {
			t.Error("dev-only.txt de develop no debía arrastrarse a feature-x")
		}
		if got := wsTreeFile(t, repo, tree, "lane.txt"); got != "1" {
			t.Errorf("lane.txt = %q, esperaba 1", got)
		}
	})

	t.Run("11. integración incremental solo integra L3", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"a.txt": "0\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "lane/inc", b)
		_ = wsCommit(t, repo, map[string]string{"a.txt": "1\n"}, "L1")
		l2 := wsCommit(t, repo, map[string]string{"a.txt": "2\n"}, "L2")
		l3 := wsCommit(t, repo, map[string]string{"l3.txt": "3\n"}, "L3")

		wsGit(t, repo, "checkout", "develop")
		_ = wsCommit(t, repo, map[string]string{"a.txt": "2\n"}, fmt.Sprintf("S2\n\nYoby-Lane: inc %s %s", l2, b))
		devTip := wsCommit(t, repo, map[string]string{"a.txt": "dev-edit\n"}, "develop edita a.txt")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "inc", targetBranch: "develop", targetOID: devTip, laneTipOID: l3, regBase: b,
		})
		if an.Blocked != nil || conflict || !an.NeedsVirtualTarget {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		if !slices.Equal(an.PendingLaneCommits, []string{l2}) {
			t.Errorf("PendingLaneCommits = %v, esperaba [%s]", an.PendingLaneCommits, l2)
		}
		if got := wsTreeFile(t, repo, tree, "a.txt"); got != "dev-edit" {
			t.Errorf("a.txt = %q, esperaba dev-edit", got)
		}
		if got := wsTreeFile(t, repo, tree, "l3.txt"); got != "3" {
			t.Errorf("l3.txt = %q, esperaba 3", got)
		}
	})

	t.Run("12. marcas no ordenables A1 A2 X Y", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"f1": "0\n", "f2": "0\n", "f3": "0\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "br-a", b)
		a1 := wsCommit(t, repo, map[string]string{"f1": "a1\n"}, "A1")
		a2 := wsCommit(t, repo, map[string]string{"f1": "a2\n"}, "A2")
		wsGit(t, repo, "checkout", "-b", "br-x", b)
		x := wsCommit(t, repo, map[string]string{"f2": "x\n"}, "X")
		wsGit(t, repo, "checkout", "-b", "br-y", b)
		y := wsCommit(t, repo, map[string]string{"f3": "y\n"}, "Y")

		wsGit(t, repo, "checkout", "-b", "lane/multi", a2)
		wsGit(t, repo, "merge", "--no-ff", "-m", "une X", x)
		wsGit(t, repo, "merge", "--no-ff", "-m", "une Y", y)
		tip := wsCommit(t, repo, map[string]string{"new": "ok\n"}, "L_new")

		wsGit(t, repo, "checkout", "develop")
		_ = wsCommit(t, repo, map[string]string{"f1": "a1\n"}, fmt.Sprintf("SA1\n\nYoby-Lane: multi %s %s", a1, b))
		_ = wsCommit(t, repo, map[string]string{"f1": "a2\n"}, fmt.Sprintf("SA2\n\nYoby-Lane: multi %s %s", a2, b))
		_ = wsCommit(t, repo, map[string]string{"f2": "x\n"}, fmt.Sprintf("SX\n\nYoby-Lane: multi %s %s", x, b))
		_ = wsCommit(t, repo, map[string]string{"f3": "y\n"}, fmt.Sprintf("SY\n\nYoby-Lane: multi %s %s", y, b))
		devTip := wsCommit(t, repo, map[string]string{"f1": "d1\n", "f2": "d2\n", "f3": "d3\n"}, "dev edita todo")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "multi", targetBranch: "develop", targetOID: devTip, laneTipOID: tip, regBase: b,
		})
		if an.Blocked != nil || conflict {
			t.Fatalf("análisis inesperado: %+v conflict=%v", an, conflict)
		}
		// Máximos pendientes deben ser {A2, X, Y}, sin A1.
		if len(an.MaximalPendingCommits) != 3 || slices.Contains(an.MaximalPendingCommits, a1) ||
			!slices.Contains(an.MaximalPendingCommits, a2) || !slices.Contains(an.MaximalPendingCommits, x) || !slices.Contains(an.MaximalPendingCommits, y) {
			t.Errorf("MaximalPendingCommits = %v, esperaba {A2, X, Y}", an.MaximalPendingCommits)
		}
		if got := wsTreeFile(t, repo, tree, "new"); got != "ok" {
			t.Errorf("new = %q, esperaba ok", got)
		}
		if got := wsTreeFile(t, repo, tree, "f1"); got != "d1" {
			t.Errorf("f1 = %q, esperaba d1", got)
		}
	})

	t.Run("13-15. base no ancestro, lane recreada y lane rehecha sobre destino con --base y marcas viejas", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b0 := wsCommit(t, repo, map[string]string{"a.txt": "0\n"}, "B0")
		wsGit(t, repo, "checkout", "-b", "release", b0)
		r2 := wsCommit(t, repo, map[string]string{"r.txt": "2\n"}, "R2")

		wsGit(t, repo, "checkout", "-b", "lane/hotfix", r2)
		h1 := wsCommit(t, repo, map[string]string{"h.txt": "1\n"}, "H1")

		wsGit(t, repo, "checkout", "develop")
		_ = wsCommit(t, repo, map[string]string{"h.txt": "1\n"}, fmt.Sprintf("S1 vieja\n\nYoby-Lane: hotfix %s %s", h1, r2))
		d5 := wsCommit(t, repo, map[string]string{"d.txt": "5\n"}, "D5")

		// Rehacer hotfix sobre D5: su base registrada R2 ya no es ancestro -> lane.base_invalid.
		wsGit(t, repo, "checkout", "-B", "lane/hotfix", d5)
		newCommit := wsCommit(t, repo, map[string]string{"h.txt": "rehecho\n"}, "H nuevo")

		anInvalid, _, _ := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hotfix", targetBranch: "develop", targetOID: d5, laneTipOID: newCommit, regBase: r2,
		})
		if anInvalid.Blocked == nil || anInvalid.Blocked.Code != "lane.base_invalid" {
			t.Fatalf("sin --base debía dar lane.base_invalid, obtuvo %+v", anInvalid)
		}

		// Con --base api=D5: ignora la base vieja y sus marcas viejas, entra en caso A y trae solo H nuevo.
		anFlag, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hotfix", targetBranch: "develop", targetOID: d5, laneTipOID: newCommit, baseFlagRev: d5, regBase: r2,
		})
		if anFlag.Blocked != nil || conflict || anFlag.Base.Source != LaneBaseSourceFlag || anFlag.Case != LaneMergeCaseA {
			t.Fatalf("con --base D5 debía funcionar en caso A: %+v conflict=%v", anFlag, conflict)
		}
		if len(anFlag.ValidMarks) != 0 {
			t.Errorf("las marcas viejas con base R2 no debían contar: %+v", anFlag.ValidMarks)
		}
		if got := wsTreeFile(t, repo, tree, "h.txt"); got != "rehecho" {
			t.Errorf("h.txt = %q, esperaba rehecho", got)
		}

		// Lane recreada con mismo nombre desde D5 (nueva base registrada D5): las marcas de R2 tampoco cuentan.
		anRecreated, treeRec, conflictRec := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hotfix", targetBranch: "develop", targetOID: d5, laneTipOID: newCommit, regBase: d5,
		})
		if anRecreated.Blocked != nil || conflictRec || len(anRecreated.ValidMarks) != 0 {
			t.Fatalf("lane recreada debía ignorar marcas anteriores: %+v conflict=%v", anRecreated, conflictRec)
		}
		if got := wsTreeFile(t, repo, treeRec, "h.txt"); got != "rehecho" {
			t.Errorf("h.txt = %q", got)
		}
	})

	t.Run("16. merges cruzados sin marcas con borrado en destino: no bloquea y mantiene borrado", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"b.txt": "b\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "br-a", b)
		aC := wsCommit(t, repo, map[string]string{"oa.txt": "1\n"}, "A")
		wsGit(t, repo, "checkout", "-b", "br-z", b)
		zC := wsCommit(t, repo, map[string]string{"oz.txt": "1\n"}, "Z")

		wsGit(t, repo, "checkout", "-B", "develop", aC)
		wsGit(t, repo, "merge", "--no-ff", "-m", "dev une Z", zC)
		wsGit(t, repo, "rm", "oa.txt")
		wsGit(t, repo, "commit", "-m", "dev borra oa.txt (introducido solo en A)")
		devOID := wsGit(t, repo, "rev-parse", "HEAD")

		wsGit(t, repo, "checkout", "-b", "lane/criss", zC)
		wsGit(t, repo, "merge", "--no-ff", "-m", "lane une A", aC)
		laneOID := wsCommit(t, repo, map[string]string{"b.txt": "b2\n"}, "lane edita b")

		an, tree, conflict := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "criss", targetBranch: "develop", targetOID: devOID, laneTipOID: laneOID, regBase: b,
		})
		if an.Blocked != nil || conflict {
			t.Fatalf("merges cruzados sin marcas no debía bloquear: %+v conflict=%v", an, conflict)
		}
		if wsTreeHas(repo, tree, "oa.txt") {
			t.Error("oa.txt debía permanecer borrado")
		}
		if got := wsTreeFile(t, repo, tree, "b.txt"); got != "b2" {
			t.Errorf("b.txt = %q, esperaba b2", got)
		}
	})

	t.Run("M5: caso B con ambigüedad y merge en el tramo nuevo prioriza lane.unsupported sobre lane.ambiguous", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		root := wsCommit(t, repo, map[string]string{"base.txt": "0\n"}, "root")
		wsGit(t, repo, "checkout", "-b", "release", root)
		r1 := wsCommit(t, repo, map[string]string{"rel.txt": "r1\n"}, "R1")

		wsGit(t, repo, "checkout", "develop")
		d1 := wsCommit(t, repo, map[string]string{"dev.txt": "d1\n"}, "D1")
		wsGit(t, repo, "checkout", "-b", "side", d1)
		sideC := wsCommit(t, repo, map[string]string{"side.txt": "s\n"}, "SIDE")

		wsGit(t, repo, "checkout", "-b", "lane/hb", r1)
		h1 := wsCommit(t, repo, map[string]string{"hot.txt": "h1\n"}, "H1")

		// Integrar H1 en develop como S1 y luego unir side en develop.
		wsGit(t, repo, "checkout", "develop")
		_ = wsCommit(t, repo, map[string]string{"hot.txt": "h1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: hb %s %s", h1, r1))
		wsGit(t, repo, "merge", "--no-ff", "-m", "dev une side", sideC)
		devOID := wsGit(t, repo, "rev-parse", "HEAD")

		// La lane une side después de H1 (merge en tramo nuevo + crea base común `side` fuera de R1/H1).
		wsGit(t, repo, "checkout", "lane/hb")
		wsGit(t, repo, "merge", "--no-ff", "-m", "lane une side", sideC)
		laneOID := wsCommit(t, repo, map[string]string{"hot2.txt": "h2\n"}, "H2")

		an, _, _ := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "hb", targetBranch: "develop", targetOID: devOID, laneTipOID: laneOID, regBase: r1,
		})
		if an.Case != LaneMergeCaseB {
			t.Fatalf("Case = %q, esperaba B", an.Case)
		}
		if an.Blocked == nil || an.Blocked.Code != "lane.unsupported" {
			t.Fatalf("esperaba lane.unsupported (M5), obtuvo %+v", an.Blocked)
		}
		if !strings.Contains(an.Blocked.Suggestion, "--base api=") {
			t.Errorf("la sugerencia debía pedir rehacer con --base, obtuvo %q", an.Blocked.Suggestion)
		}
	})

	t.Run("17. ambigüedad ronda 5 (directo), ronda 6 (rama lateral X), recepción previa y salida", func(t *testing.T) {
		// 17a. Directo (ronda 5) -> bloquea lane.ambiguous y sugiere revisar el merge aunque sea limpio.
		repo5 := wsInitRepo(t, "develop")
		b := wsCommit(t, repo5, map[string]string{"f": "0\n"}, "B")
		wsGit(t, repo5, "checkout", "-b", "lane/r5", b)
		l1 := wsCommit(t, repo5, map[string]string{"f": "1\n"}, "L1")
		l2 := wsCommit(t, repo5, map[string]string{"f": "0\n"}, "L2")

		wsGit(t, repo5, "checkout", "develop")
		s1 := wsCommit(t, repo5, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: r5 %s %s", l1, b))
		_ = wsCommit(t, repo5, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: r5 %s %s", l2, b))
		dF1 := wsCommit(t, repo5, map[string]string{"f": "1\n"}, "D f=1")

		wsGit(t, repo5, "checkout", "-B", "lane/r5", l1)
		wsGit(t, repo5, "merge", "--no-ff", "-m", "une S1", s1)
		wsGit(t, repo5, "merge", "--no-ff", "-m", "une L2", l2)
		l3 := wsCommit(t, repo5, map[string]string{"g": "1\n"}, "L3")

		an5, _, _ := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo5, laneName: "r5", targetBranch: "develop", targetOID: dF1, laneTipOID: l3, regBase: b,
		})
		if an5.Blocked == nil || an5.Blocked.Code != "lane.ambiguous" {
			t.Fatalf("ronda 5 debía bloquear con lane.ambiguous, obtuvo %+v", an5)
		}
		if !strings.Contains(an5.Blocked.Suggestion, "git merge develop") || !strings.Contains(an5.Blocked.Suggestion, "revisa") {
			t.Errorf("sugerencia de lane.ambiguous debía pedir incorporar develop y revisar el merge aunque sea limpio: %q", an5.Blocked.Suggestion)
		}
		// Salida al incorporar develop actual.
		wsGit(t, repo5, "merge", "--no-ff", "-m", "incorpora develop", dF1)
		l4 := wsCommit(t, repo5, map[string]string{"f": "1\n"}, "revisa f=1")
		an5Exit, tree5, conf5 := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo5, laneName: "r5", targetBranch: "develop", targetOID: dF1, laneTipOID: l4, regBase: b,
		})
		if an5Exit.Blocked != nil || conf5 || wsTreeFile(t, repo5, tree5, "f") != "1" || wsTreeFile(t, repo5, tree5, "g") != "1" {
			t.Fatalf("salida ronda 5 falló: %+v conf=%v", an5Exit, conf5)
		}

		// 17b. Rama lateral X (ronda 6) -> bloquea lane.ambiguous y sale al incorporar develop.
		repo6 := wsInitRepo(t, "develop")
		b6 := wsCommit(t, repo6, map[string]string{"f": "0\n"}, "B")
		wsGit(t, repo6, "checkout", "-b", "lane/r6", b6)
		l1_6 := wsCommit(t, repo6, map[string]string{"f": "1\n"}, "L1")
		l2_6 := wsCommit(t, repo6, map[string]string{"f": "0\n"}, "L2")
		wsGit(t, repo6, "checkout", "develop")
		s1_6 := wsCommit(t, repo6, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: r6 %s %s", l1_6, b6))
		_ = wsCommit(t, repo6, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: r6 %s %s", l2_6, b6))
		wsGit(t, repo6, "checkout", "-b", "side-x", s1_6)
		x6 := wsCommit(t, repo6, map[string]string{"x": "1\n"}, "X")
		wsGit(t, repo6, "checkout", "develop")
		_ = wsCommit(t, repo6, map[string]string{"x": "1\n"}, fmt.Sprintf("Sx\n\nYoby-Lane: r6 %s %s", x6, b6))
		d6 := wsCommit(t, repo6, map[string]string{"f": "1\n"}, "D f=1")

		wsGit(t, repo6, "checkout", "-B", "lane/r6", l1_6)
		wsGit(t, repo6, "merge", "--no-ff", "-m", "une X", x6)
		wsGit(t, repo6, "merge", "--no-ff", "-m", "une L2", l2_6)
		l3_6 := wsCommit(t, repo6, map[string]string{"g": "1\n"}, "L3")

		an6, _, _ := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo6, laneName: "r6", targetBranch: "develop", targetOID: d6, laneTipOID: l3_6, regBase: b6,
		})
		if an6.Blocked == nil || an6.Blocked.Code != "lane.ambiguous" {
			t.Fatalf("ronda 6 (rama lateral X) debía bloquear con lane.ambiguous, obtuvo %+v", an6)
		}
		wsGit(t, repo6, "merge", "--no-ff", "-m", "incorpora develop", d6)
		l4_6 := wsCommit(t, repo6, map[string]string{"f": "1\n"}, "revisa f=1")
		an6Exit, tree6, conf6 := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo6, laneName: "r6", targetBranch: "develop", targetOID: d6, laneTipOID: l4_6, regBase: b6,
		})
		if an6Exit.Blocked != nil || conf6 || wsTreeFile(t, repo6, tree6, "f") != "1" || wsTreeFile(t, repo6, tree6, "g") != "1" {
			t.Fatalf("salida ronda 6 falló: %+v conf=%v", an6Exit, conf6)
		}

		// 17c. Recibir S1 antes de crear L2 -> NO es ambigua.
		repoOk := wsInitRepo(t, "develop")
		bOk := wsCommit(t, repoOk, map[string]string{"f": "0\n"}, "B")
		wsGit(t, repoOk, "checkout", "-b", "lane/ok", bOk)
		l1Ok := wsCommit(t, repoOk, map[string]string{"f": "1\n"}, "L1")
		wsGit(t, repoOk, "checkout", "develop")
		s1Ok := wsCommit(t, repoOk, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: ok %s %s", l1Ok, bOk))
		wsGit(t, repoOk, "checkout", "lane/ok")
		wsGit(t, repoOk, "merge", "--no-ff", "-m", "recibe S1 antes de L2", s1Ok)
		l2Ok := wsCommit(t, repoOk, map[string]string{"f": "0\n"}, "L2")
		l3Ok := wsCommit(t, repoOk, map[string]string{"g": "1\n"}, "L3")
		wsGit(t, repoOk, "checkout", "develop")
		_ = wsCommit(t, repoOk, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: ok %s %s", l2Ok, bOk))
		dOk := wsCommit(t, repoOk, map[string]string{"f": "1\n"}, "D f=1")

		anOk, treeOk, confOk := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repoOk, laneName: "ok", targetBranch: "develop", targetOID: dOk, laneTipOID: l3Ok, regBase: bOk,
		})
		if anOk.Blocked != nil || confOk || wsTreeFile(t, repoOk, treeOk, "f") != "1" || wsTreeFile(t, repoOk, treeOk, "g") != "1" {
			t.Fatalf("recibir S1 antes de L2 no debía ser ambiguo: %+v conf=%v", anOk, confOk)
		}
	})

	t.Run("18, 21, 22. rama nacida en L1 (guarda de bases cruzadas), sugerencia y reintento tras corregir f=1", func(t *testing.T) {
		repo := wsInitRepo(t, "develop")
		b := wsCommit(t, repo, map[string]string{"f": "0\n"}, "B")
		wsGit(t, repo, "checkout", "-b", "lane/r7", b)
		l1 := wsCommit(t, repo, map[string]string{"f": "1\n"}, "L1")
		l2 := wsCommit(t, repo, map[string]string{"f": "0\n"}, "L2")
		wsGit(t, repo, "checkout", "-b", "side-l1", l1)
		xL1 := wsCommit(t, repo, map[string]string{"x": "1\n"}, "X desde L1")

		wsGit(t, repo, "checkout", "develop")
		_ = wsCommit(t, repo, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: r7 %s %s", l1, b))
		s2 := wsCommit(t, repo, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: r7 %s %s", l2, b))
		_ = wsCommit(t, repo, map[string]string{"f": "1\n"}, "D vuelve f=1")
		wsGit(t, repo, "merge", "--no-ff", "-m", "develop une rama desde L1", xL1)
		dMerge := wsGit(t, repo, "rev-parse", "HEAD")

		wsGit(t, repo, "checkout", "lane/r7")
		wsGit(t, repo, "merge", "--no-ff", "-m", "lane une S2", s2)
		l3 := wsCommit(t, repo, map[string]string{"g": "1\n"}, "L3")

		an, _, _ := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "r7", targetBranch: "develop", targetOID: dMerge, laneTipOID: l3, regBase: b,
		})
		if an.Blocked == nil || an.Blocked.Code != "lane.ambiguous" {
			t.Fatalf("rama nacida en L1 debía bloquear con lane.ambiguous, obtuvo %+v", an)
		}
		if !strings.Contains(an.Blocked.Suggestion, "aunque no tenga conflictos") {
			t.Errorf("la sugerencia debe pedir revisar el merge aunque no tenga conflictos: %q", an.Blocked.Suggestion)
		}

		// Incorporar develop en la lane (merge limpio deja f=0), corregir a f=1 y reintentar: conserva f=1, g y x.
		wsGit(t, repo, "merge", "--no-ff", "-m", "lane incorpora develop", dMerge)
		if raw, _ := os.ReadFile(filepath.Join(repo, "f")); strings.TrimSpace(string(raw)) != "0" {
			t.Fatalf("el merge automático debía dejar f=0, obtuvo %q", string(raw))
		}
		l4 := wsCommit(t, repo, map[string]string{"f": "1\n"}, "corrige f=1")

		anRetry, treeRetry, confRetry := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repo, laneName: "r7", targetBranch: "develop", targetOID: dMerge, laneTipOID: l4, regBase: b,
		})
		if anRetry.Blocked != nil || confRetry {
			t.Fatalf("reintento tras corregir f=1 falló: %+v conf=%v", anRetry, confRetry)
		}
		if wsTreeFile(t, repo, treeRetry, "f") != "1" || wsTreeFile(t, repo, treeRetry, "g") != "1" || wsTreeFile(t, repo, treeRetry, "x") != "1" {
			t.Errorf("esperaba f=1, g=1, x=1; obtuvo f=%q g=%q x=%q",
				wsTreeFile(t, repo, treeRetry, "f"), wsTreeFile(t, repo, treeRetry, "g"), wsTreeFile(t, repo, treeRetry, "x"))
		}
	})

	t.Run("19, 20, 23. rama compartida Y (bloqueo y salida) frente a hotfix B con bases cruzadas y solo pendientes", func(t *testing.T) {
		// Parte A: rama compartida Y nacida antes de S1 -> bloquea y sale al incorporar develop.
		repoY := wsInitRepo(t, "develop")
		b := wsCommit(t, repoY, map[string]string{"base.txt": "0\n"}, "B")
		wsGit(t, repoY, "checkout", "-b", "shared-y", b)
		y1 := wsCommit(t, repoY, map[string]string{"y.txt": "1\n"}, "Y1")

		wsGit(t, repoY, "checkout", "-b", "lane/y", b)
		l1 := wsCommit(t, repoY, map[string]string{"a.txt": "1\n"}, "L1")

		wsGit(t, repoY, "checkout", "develop")
		s1 := wsCommit(t, repoY, map[string]string{"a.txt": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: y %s %s", l1, b))
		wsGit(t, repoY, "merge", "--no-ff", "-m", "dev une Y", y1)
		dY := wsGit(t, repoY, "rev-parse", "HEAD")

		wsGit(t, repoY, "checkout", "lane/y")
		wsGit(t, repoY, "merge", "--no-ff", "-m", "lane une S1", s1)
		wsGit(t, repoY, "merge", "--no-ff", "-m", "lane une Y", y1)
		l2 := wsCommit(t, repoY, map[string]string{"b.txt": "1\n"}, "L2")

		anY, _, _ := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repoY, laneName: "y", targetBranch: "develop", targetOID: dY, laneTipOID: l2, regBase: b,
		})
		if anY.Blocked == nil || anY.Blocked.Code != "lane.ambiguous" {
			t.Fatalf("rama compartida Y debía bloquear con lane.ambiguous, obtuvo %+v", anY)
		}

		// Salida de Y: incorporar develop actual deja una sola base máxima [D_Y] (aunque sigan existiendo varios ancestros comunes).
		wsGit(t, repoY, "merge", "--no-ff", "-m", "incorpora develop actual", dY)
		l3 := wsGit(t, repoY, "rev-parse", "HEAD")
		anYExit, treeY, confY := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repoY, laneName: "y", targetBranch: "develop", targetOID: dY, laneTipOID: l3, regBase: b,
		})
		if anYExit.Blocked != nil || confY {
			t.Fatalf("salida de Y debía desbloquearse: %+v conf=%v", anYExit, confY)
		}
		if got := wsTreeFile(t, repoY, treeY, "b.txt"); got != "1" {
			t.Errorf("b.txt = %q, esperaba 1", got)
		}

		// Parte B: hotfix del caso B con bases cruzadas entre release y destino y SOLO marcas pendientes -> NO bloquea.
		repoB := wsInitRepo(t, "develop")
		b0 := wsCommit(t, repoB, map[string]string{"base.txt": "0\n"}, "B0")
		wsGit(t, repoB, "checkout", "-b", "m1", b0)
		m1 := wsCommit(t, repoB, map[string]string{"m1.txt": "1\n"}, "M1")
		wsGit(t, repoB, "checkout", "-b", "m2", b0)
		m2 := wsCommit(t, repoB, map[string]string{"m2.txt": "1\n"}, "M2")

		wsGit(t, repoB, "checkout", "-b", "release", m1)
		wsGit(t, repoB, "merge", "--no-ff", "-m", "release une M2", m2)
		r2 := wsCommit(t, repoB, map[string]string{"shared.txt": "release\n"}, "R2")

		wsGit(t, repoB, "checkout", "-B", "develop", m2)
		wsGit(t, repoB, "merge", "--no-ff", "-m", "develop une M1", m1)
		_ = wsCommit(t, repoB, map[string]string{"shared.txt": "develop\n"}, "D2")

		wsGit(t, repoB, "checkout", "-b", "lane/hotfix", r2)
		h1 := wsCommit(t, repoB, map[string]string{"h1.txt": "1\n"}, "H1")
		h2 := wsCommit(t, repoB, map[string]string{"h2.txt": "1\n"}, "H2")
		h3 := wsCommit(t, repoB, map[string]string{"h3.txt": "1\n"}, "H3")

		wsGit(t, repoB, "checkout", "develop")
		_ = wsCommit(t, repoB, map[string]string{"h1.txt": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: hotfix %s %s", h1, r2))
		_ = wsCommit(t, repoB, map[string]string{"h2.txt": "1\n"}, fmt.Sprintf("S2\n\nYoby-Lane: hotfix %s %s", h2, r2))
		devTip := wsCommit(t, repoB, map[string]string{"h1.txt": "dev-h1\n", "h2.txt": "dev-h2\n"}, "develop cambia h1 y h2")

		anB, treeB, confB := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repoB, laneName: "hotfix", targetBranch: "develop", targetOID: devTip, laneTipOID: h3, regBase: r2,
		})
		if anB.Blocked != nil || confB || anB.Case != LaneMergeCaseB {
			t.Fatalf("hotfix caso B con bases cruzadas y solo marcas pendientes NO debía bloquear: %+v conf=%v", anB, confB)
		}
		if len(anB.ReceivedMarks) != 0 || len(anB.PendingMarks) != 2 {
			t.Errorf("esperaba 0 recibidas y 2 pendientes, obtuvo rec=%d pend=%d", len(anB.ReceivedMarks), len(anB.PendingMarks))
		}
		if got := wsTreeFile(t, repoB, treeB, "h3.txt"); got != "1" {
			t.Errorf("h3.txt = %q, esperaba 1", got)
		}
		if got := wsTreeFile(t, repoB, treeB, "h1.txt"); got != "dev-h1" {
			t.Errorf("h1.txt = %q, esperaba dev-h1", got)
		}
		if got := wsTreeFile(t, repoB, treeB, "shared.txt"); got != "develop" {
			t.Errorf("shared.txt = %q, esperaba develop", got)
		}
	})
}

// --- Tests de las tareas 3.2 y 3.3: estados en diff, PlanLaneApply, precedencia y lane list ---

func makePendingRepoObs(name string, isPrimary bool) LaneIntegrationRepoObservation {
	return LaneIntegrationRepoObservation{
		Repository:               name,
		RepoDir:                  "/ws/repositories/" + name,
		IsPrimary:                isPrimary,
		HasLaneBranch:            true,
		TargetBranch:             "develop",
		TargetOID:                "1111111111111111111111111111111111111111",
		TargetTreeOID:            "2222222222222222222222222222222222222222",
		TargetIndexTreeOID:       "2222222222222222222222222222222222222222",
		OriginDefaultBranchKnown: true,
		OriginDefaultBranch:      "main",
		LaneTipOID:               "3333333333333333333333333333333333333333",
		TargetContainedInLane:    true,
		History: LaneHistoryAnalysis{
			Base: LaneResolvedBase{
				Commit: "0000000000000000000000000000000000000000",
				Source: LaneBaseSourceConfig,
			},
			Case: LaneMergeCaseA,
		},
		Commits: []LaneIntegrationCommit{
			{OID: "3333333333333333333333333333333333333333", Subject: "feat: cambio en " + name},
		},
		Files: []LaneIntegrationFile{
			{Status: "M", Path: "file.go"},
		},
		FinalTreeOID: "4444444444444444444444444444444444444444",
	}
}

func TestBuildLaneDiffAndRepoPriority(t *testing.T) {
	laneID, _ := catalog.ParseID("fix-login")

	t.Run("lane sin rama en ningún repo da lane.not_found", func(t *testing.T) {
		_, err := BuildLaneDiff(LaneDiffInput{
			Lane: laneID,
			Repos: []LaneIntegrationRepoObservation{
				{Repository: "api", IsPrimary: true, HasLaneBranch: false},
				{Repository: "shared", HasLaneBranch: false},
			},
		})
		requireLaneErr(t, err, "lane.not_found")
	})

	t.Run("orden de prioridad por repo: base inválida antes que contención, base antes que integrada, marcada igual a destino es integrada, merge-resolución sola es pendiente", func(t *testing.T) {
		// 1. sin_rama
		noBranch := LaneIntegrationRepoObservation{Repository: "no-branch", HasLaneBranch: false}

		// 2. Punta reescrita a ancestro del destino con base inválida -> bloqueada(lane.base_invalid), no integrada.
		rewrittenInvalid := LaneIntegrationRepoObservation{
			Repository:    "rewritten",
			HasLaneBranch: true,
			TargetBranch:  "develop",
			LaneTipOID:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			History: LaneHistoryAnalysis{
				Base:    LaneResolvedBase{Commit: "9999999999999999999999999999999999999999", Source: LaneBaseSourceConfig},
				Blocked: &LaneBlockReason{Code: "lane.base_invalid", Message: "base no ancestro"},
			},
		}

		// 3. Punta en base (aunque base esté en destino) -> sin_cambios.
		atBase := LaneIntegrationRepoObservation{
			Repository:    "at-base",
			HasLaneBranch: true,
			TargetBranch:  "develop",
			History: LaneHistoryAnalysis{
				Base:         LaneResolvedBase{Commit: "0000000000000000000000000000000000000000", Source: LaneBaseSourceConfig},
				Case:         LaneMergeCaseA,
				ShortCircuit: LaneDiffNoChanges,
			},
		}

		// 4. Punta marcada válida con árbol igual al destino -> integrada, no sin_cambios.
		markedEqual := LaneIntegrationRepoObservation{
			Repository:    "marked",
			HasLaneBranch: true,
			TargetBranch:  "develop",
			TargetTreeOID: "2222222222222222222222222222222222222222",
			FinalTreeOID:  "2222222222222222222222222222222222222222",
			History: LaneHistoryAnalysis{
				Base:         LaneResolvedBase{Commit: "0000000000000000000000000000000000000000", Source: LaneBaseSourceConfig},
				Case:         LaneMergeCaseA,
				ShortCircuit: LaneDiffIntegrated,
			},
		}

		// 5. Lane que solo trae la resolución de un merge (sin listar L1 ya integrado) -> pendiente.
		mergeOnly := makePendingRepoObs("merge-only", true)
		mergeOnly.Commits = []LaneIntegrationCommit{
			{OID: "5555555555555555555555555555555555555555", Subject: "Merge branch 'develop' into lane/fix-login", IsMerge: true},
		}

		// 6. Árbol final igual al destino (sin marca) en auxiliar en rama por defecto -> sin_cambios (no bloqueada).
		equalTreeAux := makePendingRepoObs("equal-aux", false)
		equalTreeAux.TargetBranch = "main" // rama por defecto del auxiliar
		equalTreeAux.FinalTreeOID = equalTreeAux.TargetTreeOID

		// 7. Auxiliar con cambios en rama por defecto -> bloqueada(lane.target_branch).
		auxOnDefault := makePendingRepoObs("aux-main", false)
		auxOnDefault.TargetBranch = "main"

		// 8. Auxiliar con cambios sin origin/HEAD -> bloqueada(lane.default_branch_unknown).
		auxUnknownDefault := makePendingRepoObs("aux-no-origin", false)
		auxUnknownDefault.OriginDefaultBranchKnown = false
		auxUnknownDefault.OriginDefaultBranch = ""

		// 9. Submódulo cambiado -> bloqueada(lane.unsupported) con ruta del submódulo.
		withSub := makePendingRepoObs("submod", false)
		withSub.Gitlinks = []string{"vendor/lib"}

		// 10. Conflicto en caso A y caso B con sugerencias distintas.
		confA := makePendingRepoObs("conf-a", false)
		confA.HasConflicts = true
		confA.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"login.go"}}}
		confB := makePendingRepoObs("conf-b", false)
		confB.History.Case = LaneMergeCaseB
		confB.HasConflicts = true
		confB.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"hotfix.go"}}}

		res, err := BuildLaneDiff(LaneDiffInput{
			Lane: laneID,
			Repos: []LaneIntegrationRepoObservation{
				noBranch, rewrittenInvalid, atBase, markedEqual, mergeOnly,
				equalTreeAux, auxOnDefault, auxUnknownDefault, withSub, confA, confB,
			},
		})
		if err != nil {
			t.Fatalf("BuildLaneDiff falló: %v", err)
		}
		byRepo := map[string]LaneDiffRepoResult{}
		for _, r := range res.Repos {
			byRepo[r.Repository] = r
		}

		if r := byRepo["no-branch"]; r.Status != LaneDiffNoBranch {
			t.Errorf("no-branch = %+v", r)
		}
		if r := byRepo["rewritten"]; r.Status != LaneDiffBlocked || r.Code != "lane.base_invalid" {
			t.Errorf("rewritten = %+v, esperaba bloqueada/lane.base_invalid", r)
		}
		if r := byRepo["at-base"]; r.Status != LaneDiffNoChanges {
			t.Errorf("at-base = %+v, esperaba sin_cambios", r)
		}
		if r := byRepo["marked"]; r.Status != LaneDiffIntegrated {
			t.Errorf("marked = %+v, esperaba integrada", r)
		}
		if r := byRepo["merge-only"]; r.Status != LaneDiffPending || len(r.Commits) != 1 || !r.Commits[0].IsMerge {
			t.Errorf("merge-only = %+v, esperaba pendiente con el merge", r)
		}
		if r := byRepo["equal-aux"]; r.Status != LaneDiffNoChanges {
			t.Errorf("equal-aux = %+v, esperaba sin_cambios aunque esté en main", r)
		}
		if r := byRepo["aux-main"]; r.Status != LaneDiffBlocked || r.Code != "lane.target_branch" {
			t.Errorf("aux-main = %+v, esperaba bloqueada/lane.target_branch", r)
		}
		if r := byRepo["aux-no-origin"]; r.Status != LaneDiffBlocked || r.Code != "lane.default_branch_unknown" || !strings.Contains(r.Suggestion, "git remote set-head origin --auto") {
			t.Errorf("aux-no-origin = %+v, esperaba lane.default_branch_unknown con sugerencia", r)
		}
		if r := byRepo["submod"]; r.Status != LaneDiffBlocked || r.Code != "lane.unsupported" || !strings.Contains(r.Message, "vendor/lib") {
			t.Errorf("submod = %+v, esperaba lane.unsupported con vendor/lib", r)
		}
		if r := byRepo["conf-a"]; r.Status != LaneDiffConflict || r.Code != "lane.conflict" || !strings.Contains(r.Suggestion, "git merge develop") {
			t.Errorf("conf-a = %+v, esperaba conflicto caso A sugiriendo git merge develop", r)
		}
		if r := byRepo["conf-b"]; r.Status != LaneDiffConflict || r.Code != "lane.conflict" || !strings.Contains(r.Suggestion, "--base conf-b=") {
			t.Errorf("conf-b = %+v, esperaba conflicto caso B sugiriendo --base", r)
		}

		// M7: auxiliar en main (rama por defecto) con conflicto -> bloqueada/lane.target_branch
		// conservando los conflictos como detalle, sin sugerir mergear main.
		auxMainConflict := makePendingRepoObs("aux-main-conf", false)
		auxMainConflict.TargetBranch = "main"
		auxMainConflict.HasConflicts = true
		auxMainConflict.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"shared.go"}}}
		resM7, err := BuildLaneDiff(LaneDiffInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{auxMainConflict},
		})
		if err != nil {
			t.Fatalf("BuildLaneDiff M7 falló: %v", err)
		}
		if r := resM7.Repos[0]; r.Status != LaneDiffBlocked || r.Code != "lane.target_branch" || len(r.Conflicts) != 1 || strings.Contains(r.Suggestion, "git merge main") {
			t.Errorf("M7 inesperado: %+v", r)
		}

		// M6: --base con revisión inexistente propaga error lane.base_not_found también en BuildLaneDiff.
		missingBaseObs := makePendingRepoObs("api", true)
		missingBaseObs.History = AnalyzeLaneHistory(LaneHistoryInput{
			Repository:      "api",
			Lane:            laneID,
			BaseFlagSet:     true,
			BaseFlagRev:     "no-existe",
			BaseFlagMissing: true,
		})
		_, errM6 := BuildLaneDiff(LaneDiffInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{missingBaseObs},
		})
		var applyErrM6 *LaneApplyError
		if !errors.As(errM6, &applyErrM6) || applyErrM6.Code != "lane.base_not_found" {
			t.Fatalf("M6: esperaba *LaneApplyError lane.base_not_found en BuildLaneDiff, obtuvo %v", errM6)
		}
	})
}

func TestPlanLaneApplyPrecedenceAndRules(t *testing.T) {
	laneID, _ := catalog.ParseID("fix-login")

	t.Run("precedencia: target_dirty (L6) en shared vence a conflict (L11) en api, lista ambos repos y deja plan vacío", func(t *testing.T) {
		api := makePendingRepoObs("api", true)
		api.HasConflicts = true
		api.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"login.go"}}}

		shared := makePendingRepoObs("shared", false)
		shared.TargetStatus = LaneWorktreeStatus{DirtyFiles: []string{"mod.go"}}

		res, err := PlanLaneApply(LaneApplyInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{api, shared},
		})
		if len(res.Plan.Steps) != 0 || len(res.Targets) != 0 {
			t.Fatalf("ante error el plan debía quedar vacío: %+v", res)
		}
		var applyErr *LaneApplyError
		if !errors.As(err, &applyErr) || applyErr.Code != "lane.target_dirty" {
			t.Fatalf("esperaba *LaneApplyError(lane.target_dirty), obtuvo %v", err)
		}
		if len(applyErr.Repos) != 2 || applyErr.Repos[0].Status != LaneDiffConflict {
			t.Fatalf("el error debía listar todos los repos incluido el conflicto de api: %+v", applyErr.Repos)
		}
	})

	t.Run("precedencia: mismo nivel decide el primer repo en el orden del proyecto", func(t *testing.T) {
		api := makePendingRepoObs("api", true)
		api.HasConflicts = true
		api.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"a.go"}}}
		shared := makePendingRepoObs("shared", false)
		shared.HasConflicts = true
		shared.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"s.go"}}}

		_, err := PlanLaneApply(LaneApplyInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{api, shared},
		})
		var applyErr *LaneApplyError
		if !errors.As(err, &applyErr) || applyErr.Code != "lane.conflict" {
			t.Fatalf("esperaba lane.conflict, obtuvo %v", err)
		}
		if !strings.HasPrefix(applyErr.Message, "api:") {
			t.Errorf("el mensaje debía empezar por api (primer repo del proyecto): %q", applyErr.Message)
		}
	})

	t.Run("precedencia: --strict con conflicto da lane.conflict (L11 vence a L12)", func(t *testing.T) {
		api := makePendingRepoObs("api", true)
		api.HasConflicts = true
		api.TargetContainedInLane = false
		api.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"a.go"}}}

		_, err := PlanLaneApply(LaneApplyInput{
			Lane:   laneID,
			Strict: true,
			Repos:  []LaneIntegrationRepoObservation{api},
		})
		var applyErr *LaneApplyError
		if !errors.As(err, &applyErr) || applyErr.Code != "lane.conflict" {
			t.Fatalf("esperaba lane.conflict, obtuvo %v", err)
		}
	})

	t.Run("precedencia completa entre niveles adyacentes (L2..L12)", func(t *testing.T) {
		cases := []struct {
			name     string
			strict   bool
			makeObs  func() []LaneIntegrationRepoObservation
			wantCode string
		}{
			{
				name: "L2 incomplete > L3 repo_unavailable",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := LaneIntegrationRepoObservation{Repository: "api", IsPrimary: true, RepoUnavailable: true, RepoUnavailableReason: "falta clon"}
					r2 := makePendingRepoObs("shared", false)
					r2.WorktreeIncomplete = true
					r2.WorktreeIncompleteReason = "en rama otra"
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.incomplete",
			},
			{
				name: "L3 repo_unavailable > L4 base_unknown",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.History.Blocked = &LaneBlockReason{Code: "lane.base_unknown", Message: "sin base"}
					r2 := LaneIntegrationRepoObservation{Repository: "shared", RepoUnavailable: true, RepoUnavailableReason: "falta"}
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.repo_unavailable",
			},
			{
				name: "L4 base_invalid > L5 dirty",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.LaneWorktreeOpen = true
					r1.LaneStatus = LaneWorktreeStatus{DirtyFiles: []string{"x.go"}}
					r2 := makePendingRepoObs("shared", false)
					r2.History.Blocked = &LaneBlockReason{Code: "lane.base_invalid", Message: "no ancestro"}
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.base_invalid",
			},
			{
				name: "L5 dirty > L6 target_dirty (colisiones)",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.TargetCollisions = []string{"local.log"}
					r2 := makePendingRepoObs("shared", false)
					r2.LaneWorktreeOpen = true
					r2.LaneStatus = LaneWorktreeStatus{DirtyFiles: []string{"sin-commit.go"}}
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.dirty",
			},
			{
				name: "L6 target_dirty (colisiones) > L7 target_branch",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.TargetDetached = true
					r1.TargetBranch = ""
					r2 := makePendingRepoObs("shared", false)
					r2.TargetCollisions = []string{"slot"}
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.target_dirty",
			},
			{
				name: "L7 default_branch_unknown > L8 unsupported",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.Gitlinks = []string{"vendor/lib"}
					r2 := makePendingRepoObs("shared", false)
					r2.OriginDefaultBranchKnown = false
					r2.OriginDefaultBranch = ""
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.default_branch_unknown",
			},
			{
				name: "L8 unsupported > L9 ambiguous",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.History.Blocked = &LaneBlockReason{Code: "lane.ambiguous", Message: "ambigua"}
					r2 := makePendingRepoObs("shared", false)
					r2.History.Blocked = &LaneBlockReason{Code: "lane.unsupported", Message: "caso B con merge"}
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.unsupported",
			},
			{
				name: "L9 ambiguous > L10 identity_missing",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.IdentityMissing = true
					r2 := makePendingRepoObs("shared", false)
					r2.History.Blocked = &LaneBlockReason{Code: "lane.ambiguous", Message: "ambigua"}
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.ambiguous",
			},
			{
				name: "L10 identity_missing > L11 conflict",
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.HasConflicts = true
					r1.Conflicts = []LaneIntegrationConflict{{Type: "content", Paths: []string{"a.go"}}}
					r2 := makePendingRepoObs("shared", false)
					r2.IdentityMissing = true
					return []LaneIntegrationRepoObservation{r1, r2}
				},
				wantCode: "lane.identity_missing",
			},
			{
				name:   "L12 behind solo con --strict",
				strict: true,
				makeObs: func() []LaneIntegrationRepoObservation {
					r1 := makePendingRepoObs("api", true)
					r1.TargetContainedInLane = false
					return []LaneIntegrationRepoObservation{r1}
				},
				wantCode: "lane.behind",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res, err := PlanLaneApply(LaneApplyInput{
					Lane:   laneID,
					Strict: tc.strict,
					Repos:  tc.makeObs(),
				})
				if len(res.Plan.Steps) != 0 || len(res.Targets) != 0 {
					t.Fatalf("plan debía estar vacío ante %s: %+v", tc.wantCode, res)
				}
				var applyErr *LaneApplyError
				if !errors.As(err, &applyErr) || applyErr.Code != tc.wantCode {
					t.Fatalf("esperaba %s, obtuvo %v", tc.wantCode, err)
				}
			})
		}
	})

	t.Run("destino adelantado sin --strict avisa e integra; con --strict solo bloquea pendientes; principal en main integra y auxiliar sin cambios en main no bloquea", func(t *testing.T) {
		api := makePendingRepoObs("api", true)
		api.TargetBranch = "main" // repo principal en rama por defecto -> permitido
		api.TargetContainedInLane = false

		shared := makePendingRepoObs("shared", false)
		shared.TargetBranch = "main" // auxiliar sin cambios en main -> permitido
		shared.TargetContainedInLane = false
		shared.History.ShortCircuit = LaneDiffNoChanges

		integrated := makePendingRepoObs("docs", false)
		integrated.History.ShortCircuit = LaneDiffIntegrated

		// Sin --strict: integra api con aviso, omite shared (sin_cambios) y docs (integrada).
		res, err := PlanLaneApply(LaneApplyInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{api, shared, integrated},
		})
		if err != nil {
			t.Fatalf("PlanLaneApply sin --strict falló: %v", err)
		}
		if len(res.Targets) != 1 || res.Targets[0].Repository != "api" || len(res.Plan.Steps) != 1 {
			t.Fatalf("solo debía planear api: %+v", res)
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "api") {
			t.Errorf("esperaba aviso de destino adelantado para api, obtuvo %v", res.Warnings)
		}
		if len(res.Skipped) != 2 {
			t.Errorf("esperaba 2 repos omitidos, obtuvo %+v", res.Skipped)
		}

		// Con --strict cuando api SÍ contiene el destino y shared (sin_cambios) NO: debe integrar sin error.
		api.TargetContainedInLane = true
		resStrict, err := PlanLaneApply(LaneApplyInput{
			Lane:   laneID,
			Strict: true,
			Repos:  []LaneIntegrationRepoObservation{api, shared, integrated},
		})
		if err != nil {
			t.Fatalf("shared sin_cambios no debía bloquear --strict: %v", err)
		}
		if len(resStrict.Targets) != 1 || len(resStrict.Warnings) != 0 {
			t.Fatalf("resStrict inesperado: %+v", resStrict)
		}
	})

	t.Run("sin repos pendientes termina con éxito y plan vacío", func(t *testing.T) {
		api := makePendingRepoObs("api", true)
		api.History.ShortCircuit = LaneDiffIntegrated
		shared := LaneIntegrationRepoObservation{Repository: "shared", HasLaneBranch: false}

		res, err := PlanLaneApply(LaneApplyInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{api, shared},
		})
		if err != nil {
			t.Fatalf("sin pendientes debía tener éxito: %v", err)
		}
		if len(res.Plan.Steps) != 0 || len(res.Targets) != 0 || len(res.Skipped) != 2 {
			t.Fatalf("resultado inesperado sin pendientes: %+v", res)
		}
	})

	t.Run("M3 y M8: HEAD separado aislado, suciedad en repo sin cambios y resolución sola observada en Git real", func(t *testing.T) {
		// HEAD separado por sí solo (con destino limpio) falla con lane.target_branch.
		detachedOnly := makePendingRepoObs("api", true)
		detachedOnly.TargetDetached = true
		detachedOnly.TargetBranch = ""
		detachedPlan, detachedErr := PlanLaneApply(LaneApplyInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{detachedOnly},
		})
		var detApplyErr *LaneApplyError
		if !errors.As(detachedErr, &detApplyErr) || detApplyErr.Code != "lane.target_branch" || len(detachedPlan.Plan.Steps) != 0 {
			t.Fatalf("HEAD separado aislado debía dar lane.target_branch con plan vacío: err=%v plan=%d", detachedErr, len(detachedPlan.Plan.Steps))
		}

		// M3: api pendiente y shared en su base pero con archivo sin rastrear en destino -> lane.target_dirty.
		apiPendM3 := makePendingRepoObs("api", true)
		sharedAtBaseDirty := makePendingRepoObs("shared", false)
		sharedAtBaseDirty.History.ShortCircuit = LaneDiffNoChanges
		sharedAtBaseDirty.TargetStatus = LaneWorktreeStatus{DirtyFiles: []string{"untracked.txt"}}
		m3Plan, m3Err := PlanLaneApply(LaneApplyInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{apiPendM3, sharedAtBaseDirty},
		})
		var m3ApplyErr *LaneApplyError
		if !errors.As(m3Err, &m3ApplyErr) || m3ApplyErr.Code != "lane.target_dirty" || len(m3Plan.Plan.Steps) != 0 {
			t.Fatalf("M3: esperaba lane.target_dirty en shared y plan vacío, obtuvo err=%v steps=%d", m3Err, len(m3Plan.Plan.Steps))
		}

		// M8: resolución sola de merge observada con Git real excluye L1 tanto en diff como en el mensaje por defecto.
		repoMergeOnly := wsInitRepo(t, "develop")
		bMO := wsCommit(t, repoMergeOnly, map[string]string{"f.txt": "0\n"}, "B")
		wsGit(t, repoMergeOnly, "checkout", "-b", "lane/fix-login", bMO)
		l1MO := wsCommit(t, repoMergeOnly, map[string]string{"f.txt": "1\n"}, "L1 ya integrado")
		wsGit(t, repoMergeOnly, "checkout", "develop")
		s1MO := wsCommit(t, repoMergeOnly, map[string]string{"f.txt": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: fix-login %s %s", l1MO, bMO))
		d2MO := wsCommit(t, repoMergeOnly, map[string]string{"f.txt": "2\n"}, "D2")
		wsGit(t, repoMergeOnly, "checkout", "lane/fix-login")
		wsGit(t, repoMergeOnly, "merge", "--no-ff", "--no-commit", s1MO)
		wsGit(t, repoMergeOnly, "commit", "-m", "merge S1")
		wsGit(t, repoMergeOnly, "merge", "--no-ff", "--no-commit", d2MO)
		if err := os.WriteFile(filepath.Join(repoMergeOnly, "f.txt"), []byte("resuelto\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		wsGit(t, repoMergeOnly, "add", "f.txt")
		wsGit(t, repoMergeOnly, "commit", "-m", "merge resolucion D2")
		laneTipMO := wsGit(t, repoMergeOnly, "rev-parse", "HEAD")

		anMO, treeMO, confMO := observeAndAnalyzeRepo(t, realGitHistoryOpts{
			repo: repoMergeOnly, laneName: "fix-login", targetBranch: "develop", targetOID: d2MO, laneTipOID: laneTipMO, regBase: bMO,
		})
		if anMO.Blocked != nil || confMO {
			t.Fatalf("M8 resolución sola: blocked=%+v conf=%v", anMO.Blocked, confMO)
		}
		revArgs := []string{"rev-list", "--format=%H%x00%P%x00%s", laneTipMO}
		for _, ex := range anMO.CommitListExcludeOIDs {
			revArgs = append(revArgs, "^"+ex)
		}
		rawLog := wsGit(t, repoMergeOnly, revArgs...)
		var observedCommits []LaneIntegrationCommit
		for _, line := range strings.Split(rawLog, "\n") {
			parts := strings.Split(line, "\x00")
			if len(parts) != 3 {
				continue
			}
			observedCommits = append(observedCommits, LaneIntegrationCommit{
				OID:     parts[0],
				Subject: parts[2],
				IsMerge: len(strings.Fields(parts[1])) > 1,
			})
		}
		moObs := LaneIntegrationRepoObservation{
			Repository:         "api",
			RepoDir:            repoMergeOnly,
			IsPrimary:          true,
			HasLaneBranch:      true,
			TargetBranch:       "develop",
			TargetOID:          d2MO,
			TargetTreeOID:      wsGit(t, repoMergeOnly, "rev-parse", d2MO+"^{tree}"),
			TargetIndexTreeOID: wsGit(t, repoMergeOnly, "rev-parse", d2MO+"^{tree}"),
			LaneTipOID:         laneTipMO,
			History:            anMO,
			Commits:            observedCommits,
			FinalTreeOID:       treeMO,
		}
		moDiff, err := BuildLaneDiff(LaneDiffInput{Lane: laneID, Repos: []LaneIntegrationRepoObservation{moObs}})
		if err != nil {
			t.Fatalf("M8 BuildLaneDiff: %v", err)
		}
		if moDiff.Repos[0].Status != LaneDiffPending || len(moDiff.Repos[0].Commits) == 0 {
			t.Fatalf("M8 diff inesperado: %+v", moDiff.Repos[0])
		}
		for _, c := range moDiff.Repos[0].Commits {
			if c.OID == l1MO || strings.Contains(c.Subject, "L1 ya integrado") {
				t.Errorf("M8: L1 ya integrado no debía aparecer en diff: %+v", moDiff.Repos[0].Commits)
			}
		}
		moApply, err := PlanLaneApply(LaneApplyInput{Lane: laneID, Repos: []LaneIntegrationRepoObservation{moObs}})
		if err != nil || len(moApply.Targets) != 1 {
			t.Fatalf("M8 PlanLaneApply: %v %+v", err, moApply)
		}
		if strings.Contains(moApply.Targets[0].Step.Message, "L1 ya integrado") || !strings.Contains(moApply.Targets[0].Step.Message, "merge resolucion D2") {
			t.Errorf("M8 mensaje por defecto inesperado:\n%s", moApply.Targets[0].Step.Message)
		}
	})

	t.Run("mensaje por defecto incluye asunto que empieza con Yoby-Lane: protegido y valida -m", func(t *testing.T) {
		if err := ValidateLaneCommitMessage("fix: normal\n\nCuerpo"); err != nil {
			t.Fatalf("mensaje válido rechazado: %v", err)
		}
		if err := ValidateLaneCommitMessage("fix: intento\n\nYoby-Lane: fake a b"); err == nil {
			t.Fatal("mensaje con línea Yoby-Lane: debía ser rechazado")
		}

		api := makePendingRepoObs("api", true)
		api.Commits = []LaneIntegrationCommit{
			{OID: "3333333333333333333333333333333333333333", Subject: "Yoby-Lane: asunto falso 111 222"},
			{OID: "4444444444444444444444444444444444444444", Subject: "fix: valida token"},
		}
		res, err := PlanLaneApply(LaneApplyInput{
			Lane:  laneID,
			Repos: []LaneIntegrationRepoObservation{api},
		})
		if err != nil {
			t.Fatalf("PlanLaneApply falló: %v", err)
		}
		step := res.Plan.Steps[0].(plan.GitLaneIntegrateStep)
		lines := strings.Split(strings.TrimRight(step.Message, "\n"), "\n")
		if lines[0] != "Integra la lane fix-login" {
			t.Errorf("asunto = %q", lines[0])
		}
		wantTrailer := "Yoby-Lane: fix-login 3333333333333333333333333333333333333333 0000000000000000000000000000000000000000"
		if lines[len(lines)-1] != wantTrailer || lines[len(lines)-2] != "" {
			t.Errorf("trailer final inesperado:\n%s", step.Message)
		}
		yobyLines := 0
		for _, ln := range lines {
			if strings.HasPrefix(ln, "Yoby-Lane:") {
				yobyLines++
			}
		}
		if yobyLines != 1 {
			t.Errorf("solo la marca final debe empezar con Yoby-Lane:, encontró %d en:\n%s", yobyLines, step.Message)
		}
		if !strings.Contains(step.Message, "- Yoby-Lane: asunto falso 111 222\n") {
			t.Errorf("el asunto debía figurar con prefijo '- ': %q", step.Message)
		}
	})

	t.Run("R2-M4: auxiliar en rama por defecto con conflicto conserva el problema en apply sin sugerir git merge main", func(t *testing.T) {
		shared := makePendingRepoObs("shared", false)
		shared.OriginDefaultBranchKnown = true
		shared.OriginDefaultBranch = "main"
		shared.TargetBranch = "main"
		shared.HasConflicts = true
		shared.TargetContainedInLane = false
		shared.Conflicts = []LaneIntegrationConflict{
			{Type: "CONTENT", Paths: []string{"app.go"}, Message: "CONFLICT (content): Merge conflict in app.go"},
		}

		res, err := PlanLaneApply(LaneApplyInput{
			Lane:   laneID,
			Strict: true,
			Repos:  []LaneIntegrationRepoObservation{shared},
		})
		if len(res.Plan.Steps) != 0 {
			t.Fatalf("esperaba plan vacío, obtuvo %d pasos", len(res.Plan.Steps))
		}
		var applyErr *LaneApplyError
		if !errors.As(err, &applyErr) {
			t.Fatalf("esperaba *LaneApplyError, obtuvo %v", err)
		}
		if applyErr.Code != "lane.target_branch" {
			t.Fatalf("code = %q, esperaba lane.target_branch", applyErr.Code)
		}
		if strings.Contains(applyErr.Suggestion, "git merge main") || strings.Contains(applyErr.Suggestion, "incorpora main") {
			t.Errorf("la sugerencia principal no debía aconsejar mergear main: %q", applyErr.Suggestion)
		}

		var sawTargetBranch, sawConflict bool
		for _, p := range applyErr.Problems {
			if p.Code == "lane.target_branch" {
				sawTargetBranch = true
			}
			if p.Code == "lane.conflict" {
				sawConflict = true
				if p.Suggestion != "" {
					t.Errorf("el problema de conflicto en rama por defecto no debía emitir sugerencia, obtuvo %q", p.Suggestion)
				}
			}
			if strings.Contains(p.Suggestion, "git merge main") || strings.Contains(p.Suggestion, "incorpora main") {
				t.Errorf("details.problems no debía sugerir mergear main en %+v", p)
			}
		}
		if !sawTargetBranch || !sawConflict {
			t.Fatalf("esperaba ambos problemas (lane.target_branch y lane.conflict) en details.problems, obtuvo %+v", applyErr.Problems)
		}
	})
}

func TestLaneListIntegration(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	projID, _ := catalog.ParseID("api")
	wsDir := "/tmp/yb/workspaces/api-fix"

	t.Run("estados por repo según commits y orden de agregación", func(t *testing.T) {
		// 1. Integrada (tip marcado) + sin_cambios (tip == base) -> agregada: integrada.
		s1 := ComputeRepoListIntegration(LaneListRepoIntegrationInput{
			HasLaneBranch:        true,
			BaseCommit:           "bbb",
			BaseIsAncestorOfLane: true,
			LaneTipOID:           "lll",
			TipMarkedValid:       true,
		})
		s2 := ComputeRepoListIntegration(LaneListRepoIntegrationInput{
			HasLaneBranch:        true,
			BaseCommit:           "bbb",
			BaseIsAncestorOfLane: true,
			LaneTipOID:           "bbb",
		})
		if s1 != LaneListIntegrationIntegrated || s2 != LaneListIntegrationNoChanges {
			t.Fatalf("s1=%q s2=%q", s1, s2)
		}
		if agg := AggregateLaneListIntegration([]LaneListIntegrationStatus{s1, s2}); agg != LaneListIntegrationIntegrated {
			t.Errorf("agregado(integrada, sin_cambios) = %q", agg)
		}

		// 2. Commits posteriores tras integrarse -> pendiente.
		sAfter := ComputeRepoListIntegration(LaneListRepoIntegrationInput{
			HasLaneBranch:        true,
			BaseCommit:           "bbb",
			BaseIsAncestorOfLane: true,
			LaneTipOID:           "l2",
		})
		if sAfter != LaneListIntegrationPending {
			t.Errorf("commits posteriores = %q, esperaba pendiente", sAfter)
		}

		// 3. Commits reales que se anulan entre sí (árbol igual al destino, pero tip != base ni integrado):
		//    `list` decide por commits sin merge-tree -> pendiente; `diff` (con árbol) -> sin_cambios (M8).
		repoCancel := wsInitRepo(t, "develop")
		bCancel := wsCommit(t, repoCancel, map[string]string{"x.txt": "0\n"}, "B")
		wsGit(t, repoCancel, "checkout", "-b", "lane/cancel", bCancel)
		_ = wsCommit(t, repoCancel, map[string]string{"x.txt": "1\n"}, "cambia x")
		tipCancel := wsCommit(t, repoCancel, map[string]string{"x.txt": "0\n"}, "revierte x")
		if wsGit(t, repoCancel, "rev-parse", tipCancel+"^{tree}") != wsGit(t, repoCancel, "rev-parse", bCancel+"^{tree}") {
			t.Fatal("el árbol tras revertir debía coincidir con la base")
		}
		sCancel := ComputeRepoListIntegration(LaneListRepoIntegrationInput{
			HasLaneBranch:          true,
			BaseCommit:             bCancel,
			BaseIsAncestorOfLane:   wsIsAncestor(repoCancel, bCancel, tipCancel),
			LaneTipOID:             tipCancel,
			LaneIsAncestorOfTarget: wsIsAncestor(repoCancel, tipCancel, bCancel),
		})
		if sCancel != LaneListIntegrationPending {
			t.Errorf("commits reales que se anulan = %q, esperaba pendiente en list (sin merge-tree)", sCancel)
		}

		// 4. Lane adelantada al destino sin commits propios (fast-forward al destino -> tip en destino) -> integrada.
		sFF := ComputeRepoListIntegration(LaneListRepoIntegrationInput{
			HasLaneBranch:          true,
			BaseCommit:             "bbb",
			BaseIsAncestorOfLane:   true,
			LaneTipOID:             "dev-tip",
			LaneIsAncestorOfTarget: true,
		})
		if sFF != LaneListIntegrationIntegrated {
			t.Errorf("fast-forward al destino = %q, esperaba integrada", sFF)
		}

		// 5. Base desconocida o repo no disponible -> desconocida.
		sUnknownBase := ComputeRepoListIntegration(LaneListRepoIntegrationInput{
			HasLaneBranch: true,
			LaneTipOID:    "lll",
		})
		sUnavail := ComputeRepoListIntegration(LaneListRepoIntegrationInput{
			RepoUnavailable: true,
		})
		if sUnknownBase != LaneListIntegrationUnknown || sUnavail != LaneListIntegrationUnknown {
			t.Errorf("desconocida = (%q, %q)", sUnknownBase, sUnavail)
		}

		// 6. Orden de agregación: desconocida > pendiente > integrada > sin_cambios.
		if got := AggregateLaneListIntegration([]LaneListIntegrationStatus{LaneListIntegrationNoChanges, LaneListIntegrationNoChanges}); got != LaneListIntegrationNoChanges {
			t.Errorf("sin_cambios = %q", got)
		}
		if got := AggregateLaneListIntegration([]LaneListIntegrationStatus{LaneListIntegrationNoChanges, LaneListIntegrationIntegrated}); got != LaneListIntegrationIntegrated {
			t.Errorf("integrada > sin_cambios = %q", got)
		}
		if got := AggregateLaneListIntegration([]LaneListIntegrationStatus{LaneListIntegrationIntegrated, LaneListIntegrationPending, LaneListIntegrationNoChanges}); got != LaneListIntegrationPending {
			t.Errorf("pendiente > integrada = %q", got)
		}
		if got := AggregateLaneListIntegration([]LaneListIntegrationStatus{LaneListIntegrationPending, LaneListIntegrationUnknown, LaneListIntegrationIntegrated}); got != LaneListIntegrationUnknown {
			t.Errorf("desconocida > pendiente = %q", got)
		}
	})

	t.Run("conserva descubrimiento por worktrees (lane cerrada omitida) y campo status", func(t *testing.T) {
		// Solo `abierta` tiene worktrees bajo lanes/; `cerrada` solo tendría ramas (sin worktrees).
		lanes := BuildLaneList(LaneListInput{
			WorkspaceDir:      wsDir,
			CanonicalLanesDir: filepath.Join(wsDir, "lanes"),
			Project:           cat.Projects()[projID],
			Repos: []LaneRepoObservation{
				{
					Name: "api", Declared: true,
					Worktrees: []LaneWorktreeEntry{
						{Path: filepath.Join(wsDir, "repositories/api"), Branch: "refs/heads/develop"},
						{Path: filepath.Join(wsDir, "lanes/abierta/api"), Branch: "refs/heads/lane/abierta", HEAD: "l1"},
					},
				},
				{
					Name: "shared", Declared: true,
					Worktrees: []LaneWorktreeEntry{
						{Path: filepath.Join(wsDir, "repositories/shared"), Branch: "refs/heads/main"},
						{Path: filepath.Join(wsDir, "lanes/abierta/shared"), Branch: "refs/heads/lane/abierta", HEAD: "s0"},
					},
				},
			},
		})
		enriched := ApplyLaneListIntegration(lanes, map[string]map[string]LaneListRepoIntegrationInput{
			"abierta": {
				"api":    {HasLaneBranch: true, BaseCommit: "b1", BaseIsAncestorOfLane: true, LaneTipOID: "l1", TipMarkedValid: true},
				"shared": {HasLaneBranch: true, BaseCommit: "s0", BaseIsAncestorOfLane: true, LaneTipOID: "s0"},
			},
			"cerrada": {
				"api": {HasLaneBranch: true, BaseCommit: "b1", BaseIsAncestorOfLane: true, LaneTipOID: "l9"},
			},
		})
		if len(enriched) != 1 || enriched[0].Name != "abierta" {
			t.Fatalf("lane cerrada no debía aparecer en lane list: %+v", enriched)
		}
		if enriched[0].Status != LaneStatusComplete || enriched[0].Integration != LaneListIntegrationIntegrated {
			t.Fatalf("abierta = %+v, esperaba status=complete integration=integrada", enriched[0])
		}
		if enriched[0].Worktrees[0].Integration != LaneListIntegrationIntegrated || enriched[0].Worktrees[1].Integration != LaneListIntegrationNoChanges {
			t.Errorf("integración por worktree inesperada: %+v", enriched[0].Worktrees)
		}
	})
}
