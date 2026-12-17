package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type stubRunner struct {
	runFn       func(ctx context.Context, opts RunOptions) (string, error)
	startProcFn func(ctx context.Context, opts ProcOptions) (Proc, error)
}

func (s *stubRunner) Run(ctx context.Context, opts RunOptions) (string, error) {
	if s.runFn == nil {
		return "", errors.New("stubRunner.Run no configurado")
	}
	return s.runFn(ctx, opts)
}

func (s *stubRunner) StartProc(ctx context.Context, opts ProcOptions) (Proc, error) {
	if s.startProcFn == nil {
		return nil, errors.New("stubRunner.StartProc no configurado")
	}
	return s.startProcFn(ctx, opts)
}

type stubProc struct {
	writeFn      func(ctx context.Context, data []byte) error
	readFn       func(ctx context.Context) ([]byte, error)
	closeStdinFn func(ctx context.Context) error
	waitFn       func(ctx context.Context) (ProcWaitResult, error)
	killFn       func(ctx context.Context) error
}

func (p *stubProc) Write(ctx context.Context, data []byte) error {
	if p.writeFn != nil {
		return p.writeFn(ctx, data)
	}
	return nil
}

func (p *stubProc) Read(ctx context.Context) ([]byte, error) {
	if p.readFn != nil {
		return p.readFn(ctx)
	}
	return nil, io.EOF
}

func (p *stubProc) CloseStdin(ctx context.Context) error {
	if p.closeStdinFn != nil {
		return p.closeStdinFn(ctx)
	}
	return nil
}

func (p *stubProc) Wait(ctx context.Context) (ProcWaitResult, error) {
	if p.waitFn != nil {
		return p.waitFn(ctx)
	}
	return ProcWaitResult{}, nil
}

func (p *stubProc) Kill(ctx context.Context) error {
	if p.killFn != nil {
		return p.killFn(ctx)
	}
	return nil
}

func TestExposedRepoWithoutRunnerReturnsError(t *testing.T) {
	repo := t.TempDir()
	oid := strings.Repeat("a", 40)
	oid2 := strings.Repeat("b", 40)

	// Incluso si el contexto tuviera permiso del target, sin ejecutor adjunto
	// una operación sobre un repo expuesto debe fallar con ErrMissingRunner.
	ctxs := []struct {
		name string
		ctx  context.Context
	}{
		{"contexto vacío", context.Background()},
		{"solo permiso del target sin ejecutor", AllowTargetExecution(context.Background())},
	}

	for _, tc := range ctxs {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ListWorktrees(tc.ctx, repo); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("ListWorktrees = %v, esperaba ErrMissingRunner", err)
			}
			if _, err := ResolveCommit(tc.ctx, repo, "HEAD"); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("ResolveCommit = %v, esperaba ErrMissingRunner", err)
			}
			if _, err := ResolveTree(tc.ctx, repo, "HEAD"); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("ResolveTree = %v, esperaba ErrMissingRunner", err)
			}
			if _, err := IsCommitAncestor(tc.ctx, repo, oid, oid2); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("IsCommitAncestor = %v, esperaba ErrMissingRunner", err)
			}
			if _, _, err := LookupRef(tc.ctx, repo, "refs/heads/main"); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("LookupRef = %v, esperaba ErrMissingRunner", err)
			}
			if _, err := InspectWorktreeStatus(tc.ctx, repo); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("InspectWorktreeStatus = %v, esperaba ErrMissingRunner", err)
			}
			if _, err := CommitTreeWithMessage(tc.ctx, repo, oid, oid2, "msg"); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("CommitTreeWithMessage = %v, esperaba ErrMissingRunner", err)
			}
			if err := MergeFFOnly(tc.ctx, repo, oid); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("MergeFFOnly = %v, esperaba ErrMissingRunner", err)
			}
			if _, err := WriteIndexTree(tc.ctx, repo); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("WriteIndexTree = %v, esperaba ErrMissingRunner", err)
			}
			if err := UpdateRefCASIfHead(tc.ctx, repo, "refs/heads/main", oid, oid2, nil); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("UpdateRefCASIfHead = %v, esperaba ErrMissingRunner", err)
			}
			if _, _, err := VerifyHeadLocked(tc.ctx, repo, oid, nil); !errors.Is(err, ErrMissingRunner) {
				t.Errorf("VerifyHeadLocked = %v, esperaba ErrMissingRunner", err)
			}
		})
	}
}

func TestTargetRunnerRequiresExplicitPermission(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	oid := strings.Repeat("a", 40)
	oid2 := strings.Repeat("b", 40)

	// El ejecutor del target sin AllowTargetExecution debe rechazar tanto Run como StartProc.
	if _, err := TargetRunner().Run(ctx, RunOptions{Args: []string{"--version"}}); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("TargetRunner.Run sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}
	if _, err := TargetRunner().StartProc(ctx, ProcOptions{Dir: repo, Args: []string{"update-ref", "--stdin"}}); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("TargetRunner.StartProc sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}

	// Operaciones del target sin permiso explícito en el contexto.
	if err := Init(ctx, filepath.Join(repo, "cat")); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("Init sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}
	if err := Clone(ctx, "file:///no-existe", filepath.Join(repo, "dst")); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("Clone sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}
	if err := CheckBranchName(ctx, "main"); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("CheckBranchName sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}
	if err := CheckIdentity(ctx); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("CheckIdentity sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}

	// Un repo expuesto con TargetRunner en el contexto pero sin AllowTargetExecution también falla.
	noPermCtx := WithRunner(ctx, TargetRunner())
	if _, err := ResolveCommit(noPermCtx, repo, "HEAD"); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("ResolveCommit con TargetRunner sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}
	if err := UpdateRefCASIfHead(noPermCtx, repo, "refs/heads/main", oid, oid2, nil); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("UpdateRefCASIfHead con TargetRunner sin permiso = %v, esperaba ErrTargetNotAllowed", err)
	}
}

func TestExitErrorAndIsAllowedExit(t *testing.T) {
	ctx := context.Background()

	// *ExitError directo y envuelto con %w.
	for _, tc := range []struct {
		name string
		err  error
		code int
		want bool
	}{
		{"coincide directo", &ExitError{Code: 1, Detail: "no encontrado"}, 1, true},
		{"coincide sin detalle", &ExitError{Code: 2}, 2, true},
		{"envuelto coincide", fmt.Errorf("relevo: %w", &ExitError{Code: 5}), 5, true},
		{"código distinto", &ExitError{Code: 128, Detail: "fatal"}, 1, false},
		{"error sin ExitError", errors.New("fallo genérico"), 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed, ferr := isAllowedExit(ctx, tc.err, "git test", tc.code)
			if allowed != tc.want {
				t.Fatalf("isAllowedExit = (%v, %v), esperaba allowed=%v", allowed, ferr, tc.want)
			}
			if tc.want && ferr != nil {
				t.Fatalf("esperaba ferr=nil cuando allowed=true, obtuvo %v", ferr)
			}
			if !tc.want && ferr == nil {
				t.Fatalf("esperaba error cuando allowed=false")
			}
		})
	}

	// ErrRelay nunca se acepta como salida permitida aunque se envuelva junto a un ExitError.
	relayErr := fmt.Errorf("conexión cerrada: %w", ErrRelay)
	if allowed, ferr := isAllowedExit(ctx, relayErr, "git config", 1); allowed || !errors.Is(ferr, ErrRelay) {
		t.Fatalf("isAllowedExit con ErrRelay = (%v, %v), esperaba (false, ErrRelay)", allowed, ferr)
	}

	// Con contexto cancelado, incluso un ExitError permitido falla.
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if allowed, ferr := isAllowedExit(cancelCtx, &ExitError{Code: 1}, "git config", 1); allowed || ferr == nil {
		t.Fatalf("isAllowedExit con ctx cancelado = (%v, %v), esperaba allowed=false y error", allowed, ferr)
	}

	// TargetRunner devuelve *ExitError cuando git sale con código distinto de cero.
	_, err := TargetRunner().Run(AllowTargetExecution(ctx), RunOptions{
		Args: []string{"check-ref-format", "--branch", "rama..invalida"},
	})
	code, ok := exitCodeOf(err)
	if !ok || code == 0 {
		t.Fatalf("exitCodeOf(err) = (%d, %v) para err=%v; esperaba código != 0 en *ExitError", code, ok, err)
	}
	var ee *ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("esperaba *ExitError desde TargetRunner, obtuvo %T (%v)", err, err)
	}
}

func TestErrRelayPropagatesThroughGitLayers(t *testing.T) {
	relayBoom := fmt.Errorf("relevo desconectado: %w", ErrRelay)
	// Incluye texto que en un error normal dispararía ErrMissingIdentity o ErrIncompatible,
	// para comprobar que ErrRelay tiene precedencia absoluta.
	trickyRelay := fmt.Errorf("unknown repository extension relativeworktrees; author identity unknown: %w", ErrRelay)

	oid1 := strings.Repeat("1", 40)
	oid2 := strings.Repeat("2", 40)
	repo := t.TempDir()

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"ErrRelay simple", relayBoom},
		{"ErrRelay con texto engañoso", trickyRelay},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &stubRunner{
				runFn: func(context.Context, RunOptions) (string, error) {
					return "", tc.err
				},
				startProcFn: func(context.Context, ProcOptions) (Proc, error) {
					return nil, tc.err
				},
			}
			ctx := WithRunner(context.Background(), r)

			// ResolveCommit: debe devolver ErrRelay y NO ErrRevisionNotFound.
			if _, err := ResolveCommit(ctx, repo, oid1); !errors.Is(err, ErrRelay) || errors.Is(err, ErrRevisionNotFound) {
				t.Errorf("ResolveCommit = %v; esperaba ErrRelay y NO ErrRevisionNotFound", err)
			}

			// ResolveTree: debe devolver ErrRelay y NO ErrRevisionNotFound.
			if _, err := ResolveTree(ctx, repo, oid1); !errors.Is(err, ErrRelay) || errors.Is(err, ErrRevisionNotFound) {
				t.Errorf("ResolveTree = %v; esperaba ErrRelay y NO ErrRevisionNotFound", err)
			}

			// IsCommitAncestor: no debe devolver (false, nil), sino propagar ErrRelay.
			if anc, err := IsCommitAncestor(ctx, repo, oid1, oid2); anc || !errors.Is(err, ErrRelay) {
				t.Errorf("IsCommitAncestor = (%v, %v); esperaba (false, ErrRelay)", anc, err)
			}

			// IsAncestor, ReadLaneBase, LookupRef, ReadHeadSymbolicRef, MergeTree.
			if _, err := IsAncestor(ctx, repo, oid1, oid2); !errors.Is(err, ErrRelay) {
				t.Errorf("IsAncestor = %v, esperaba ErrRelay", err)
			}
			if _, _, err := ReadLaneBase(ctx, repo, "lane/x"); !errors.Is(err, ErrRelay) {
				t.Errorf("ReadLaneBase = %v, esperaba ErrRelay", err)
			}
			if _, _, err := LookupRef(ctx, repo, "refs/heads/main"); !errors.Is(err, ErrRelay) {
				t.Errorf("LookupRef = %v, esperaba ErrRelay", err)
			}
			if _, _, err := ReadHeadSymbolicRef(ctx, repo); !errors.Is(err, ErrRelay) {
				t.Errorf("ReadHeadSymbolicRef = %v, esperaba ErrRelay", err)
			}
			if _, err := MergeTree(ctx, repo, oid1, oid2); !errors.Is(err, ErrRelay) {
				t.Errorf("MergeTree = %v, esperaba ErrRelay", err)
			}

			// CheckCommitIdentity y CommitTreeWithMessage: no deben convertirse en ErrMissingIdentity.
			if err := CheckCommitIdentity(ctx, repo); !errors.Is(err, ErrRelay) || errors.Is(err, ErrMissingIdentity) {
				t.Errorf("CheckCommitIdentity = %v; esperaba ErrRelay y NO ErrMissingIdentity", err)
			}
			if _, err := CommitTreeWithMessage(ctx, repo, oid1, oid2, "msg"); !errors.Is(err, ErrRelay) || errors.Is(err, ErrMissingIdentity) {
				t.Errorf("CommitTreeWithMessage = %v; esperaba ErrRelay y NO ErrMissingIdentity", err)
			}

			// MergeFFOnly: no debe convertirse en *RefLockError ni tragar ErrRelay.
			if err := MergeFFOnly(ctx, repo, oid1); !errors.Is(err, ErrRelay) {
				t.Errorf("MergeFFOnly = %v, esperaba ErrRelay", err)
			}

			// UpdateRefCASIfHead y VerifyHeadLocked (fallo en StartProc).
			if err := UpdateRefCASIfHead(ctx, repo, "refs/heads/main", oid2, oid1, nil); !errors.Is(err, ErrRelay) {
				t.Errorf("UpdateRefCASIfHead = %v, esperaba ErrRelay", err)
			}
			if _, _, err := VerifyHeadLocked(ctx, repo, oid1, nil); !errors.Is(err, ErrRelay) {
				t.Errorf("VerifyHeadLocked = %v, esperaba ErrRelay", err)
			}
		})
	}

	// Caso específico: Wait devuelve ErrRelay junto con stderr no vacío (detail != "").
	t.Run("UpdateRefCASIfHead y VerifyHeadLocked preservan ErrRelay aunque haya stderr", func(t *testing.T) {
		makeRunner := func() Runner {
			return &stubRunner{
				runFn: func(context.Context, RunOptions) (string, error) {
					return "refs/heads/main\n", nil
				},
				startProcFn: func(context.Context, ProcOptions) (Proc, error) {
					return &stubProc{
						readFn: func(context.Context) ([]byte, error) {
							return nil, io.EOF
						},
						waitFn: func(context.Context) (ProcWaitResult, error) {
							return ProcWaitResult{Stderr: "fatal: algo en stderr"}, relayBoom
						},
					}, nil
				},
			}
		}

		ctx := WithRunner(context.Background(), makeRunner())
		if err := UpdateRefCASIfHead(ctx, repo, "refs/heads/main", oid2, oid1, nil); !errors.Is(err, ErrRelay) {
			t.Errorf("UpdateRefCASIfHead con stderr+ErrRelay = %v, esperaba ErrRelay", err)
		}
		if _, _, err := VerifyHeadLocked(ctx, repo, oid1, nil); !errors.Is(err, ErrRelay) {
			t.Errorf("VerifyHeadLocked con stderr+ErrRelay = %v, esperaba ErrRelay", err)
		}
	})
}

func TestCheckRefFormatIgnoresGITDIRAndWorkingDirectory(t *testing.T) {
	// Crear un GIT_DIR con config rota para demostrar que git crudo falla al leerlo,
	// pero CheckBranchName lo ignora al limpiar GIT_DIR y fijar cmd.Dir = "/".
	base := t.TempDir()
	badGitDir := filepath.Join(base, "badgit")
	for _, sub := range []string{"objects", "refs"} {
		if err := os.MkdirAll(filepath.Join(badGitDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(badGitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badGitDir, "config"), []byte("[core\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Control: sin limpiar GIT_DIR, `git check-ref-format --branch` sí falla leyendo badgit/config.
	raw := exec.Command("git", "check-ref-format", "--branch", "feature-ok")
	raw.Dir = "/"
	raw.Env = append(os.Environ(), "GIT_DIR="+badGitDir)
	if out, err := raw.CombinedOutput(); err == nil {
		t.Fatalf("control falló: esperaba que git crudo fallara con GIT_DIR roto, salió bien (%q)", out)
	}

	// Con GIT_DIR roto en el entorno, CheckBranchName debe ignorarlo y aceptar la rama.
	t.Setenv("GIT_DIR", badGitDir)
	ctx := AllowTargetExecution(context.Background())
	if err := CheckBranchName(ctx, "feature-ok"); err != nil {
		t.Fatalf("CheckBranchName falló con GIT_DIR en el entorno: %v", err)
	}

	// También con cwd dentro de un repo cuyo .git/config está roto (cmd.Dir = "/").
	brokenRepo := filepath.Join(base, "repo")
	for _, sub := range []string{".git/objects", ".git/refs"} {
		if err := os.MkdirAll(filepath.Join(brokenRepo, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(brokenRepo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenRepo, ".git", "config"), []byte("[core\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(brokenRepo)
	if err := CheckBranchName(ctx, "feature-ok"); err != nil {
		t.Fatalf("CheckBranchName falló con cwd en repo roto (cmd.Dir debe ser /): %v", err)
	}
}

func TestCloneBlocksExtProtocolEvenWithEnvAllow(t *testing.T) {
	isolateGitConfig(t, true)
	marker := filepath.Join(t.TempDir(), "ext-executed")
	dst := filepath.Join(t.TempDir(), "dst")

	// Aunque el entorno tenga GIT_ALLOW_PROTOCOL=ext y GIT_CONFIG_* habilitando ext,
	// Clone debe quitar esas variables y pasar `-c protocol.ext.allow=never`.
	t.Setenv("GIT_ALLOW_PROTOCOL", "ext")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.ext.allow")
	t.Setenv("GIT_CONFIG_VALUE_0", "always")

	ctx := AllowTargetExecution(context.Background())
	err := Clone(ctx, "ext::sh -c 'touch "+marker+"'", dst)
	if err == nil {
		t.Fatal("esperaba que Clone rechazara ext:: con GIT_ALLOW_PROTOCOL=ext")
	}
	if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("ext:: se ejecutó pese a las defensas (stat=%v, clone err=%v)", statErr, err)
	}
}

func TestSanitizeTargetGitEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"GIT_DIR=/evil/.git",
		"GIT_WORK_TREE=/evil",
		"GIT_COMMON_DIR=/evil/.git",
		"GIT_INDEX_FILE=/evil/index",
		"GIT_OBJECT_DIRECTORY=/evil/objects",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=/evil/alt",
		"GIT_NAMESPACE=evil",
		"GIT_CONFIG_PARAMETERS='core.fsmonitor=evil'",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=protocol.ext.allow",
		"GIT_CONFIG_VALUE_0=always",
		"GIT_CONFIG=/evil/config",
		"GIT_ALLOW_PROTOCOL=ext",
		"GIT_CONFIG_GLOBAL=/home/user/.gitconfig",
		"GIT_CONFIG_SYSTEM=/etc/gitconfig",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TEMPLATE_DIR=/home/user/templates",
	}

	got := sanitizeTargetGitEnv(base, map[string]string{
		"GIT_TERMINAL_PROMPT": "0",
	})

	for _, forbidden := range []string{
		"GIT_DIR=",
		"GIT_WORK_TREE=",
		"GIT_COMMON_DIR=",
		"GIT_INDEX_FILE=",
		"GIT_OBJECT_DIRECTORY=",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=",
		"GIT_NAMESPACE=",
		"GIT_CONFIG_PARAMETERS=",
		"GIT_CONFIG_COUNT=",
		"GIT_CONFIG_KEY_0=",
		"GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG=",
		"GIT_ALLOW_PROTOCOL=",
	} {
		for _, entry := range got {
			if strings.HasPrefix(entry, forbidden) {
				t.Errorf("sanitizeTargetGitEnv conservó variable prohibida %q", entry)
			}
		}
	}

	for _, kept := range []string{
		"PATH=/usr/bin",
		"GIT_CONFIG_GLOBAL=/home/user/.gitconfig",
		"GIT_CONFIG_SYSTEM=/etc/gitconfig",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TEMPLATE_DIR=/home/user/templates",
		"GIT_TERMINAL_PROMPT=0",
	} {
		if !slices.Contains(got, kept) {
			t.Errorf("sanitizeTargetGitEnv perdió variable conservada %q (got=%v)", kept, got)
		}
	}
}

func TestReadGlobalIdentity(t *testing.T) {
	t.Run("sin permiso del target rechaza con ErrTargetNotAllowed", func(t *testing.T) {
		if _, err := ReadGlobalIdentity(context.Background()); !errors.Is(err, ErrTargetNotAllowed) {
			t.Fatalf("esperaba ErrTargetNotAllowed, obtuvo %v", err)
		}
	})

	t.Run("código 1 (sin config global o sin claves) cuenta como vacío", func(t *testing.T) {
		base := t.TempDir()
		t.Setenv("HOME", base)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "xdg"))
		t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(base, "no-existe.gitconfig"))
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

		id, err := ReadGlobalIdentity(AllowTargetExecution(context.Background()))
		if err != nil {
			t.Fatalf("ReadGlobalIdentity sin config global falló: %v", err)
		}
		if id != (GlobalIdentity{}) {
			t.Fatalf("esperaba identidad vacía, obtuvo %+v", id)
		}

		// Archivo existente pero solo con claves no identitarias -> código 1 -> vacío.
		otherCfg := filepath.Join(base, "other.gitconfig")
		if err := os.WriteFile(otherCfg, []byte("[core]\n\teditor = false\n[user]\n\tsigningkey = ABC\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", otherCfg)
		id, err = ReadGlobalIdentity(AllowTargetExecution(context.Background()))
		if err != nil {
			t.Fatalf("ReadGlobalIdentity sin claves de identidad falló: %v", err)
		}
		if id != (GlobalIdentity{}) {
			t.Fatalf("esperaba identidad vacía, obtuvo %+v", id)
		}
	})

	t.Run("lee las 6 claves con --null, última coincidencia, saltos de línea y entorno limpio desde /", func(t *testing.T) {
		base := t.TempDir()
		globalCfg := filepath.Join(base, "global.gitconfig")
		content := `[user]
	name = Primer Nombre
	name = "Ana ] \"B\"\nsegunda línea"
	email = primero@example.test
	email = ana@example.test
	signingkey = NO_INCLUIR
[author]
	name = Autor Uno
	name = Autor Final
	email = author@example.test
[committer]
	name = Committer Final
	email = committer1@example.test
	email = committer2@example.test
[core]
	fsmonitor = /bin/false
[filter "evil"]
	clean = /bin/false
`
		if err := os.WriteFile(globalCfg, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		// Repo roto en cwd + variables GIT_DIR/GIT_CONFIG/GIT_CONFIG_PARAMETERS/GIT_CONFIG_COUNT en el entorno:
		// ReadGlobalIdentity corre desde / y limpia esas variables.
		brokenRepo := filepath.Join(base, "broken-repo")
		for _, sub := range []string{".git/objects", ".git/refs"} {
			if err := os.MkdirAll(filepath.Join(brokenRepo, sub), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(brokenRepo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(brokenRepo, ".git", "config"), []byte("[user]\n\tname = RepoEvil\n[core\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(brokenRepo)

		t.Setenv("HOME", base)
		t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		t.Setenv("GIT_DIR", filepath.Join(brokenRepo, ".git"))
		t.Setenv("GIT_CONFIG", filepath.Join(brokenRepo, ".git", "config"))
		t.Setenv("GIT_CONFIG_PARAMETERS", "'user.name=Inyectado'")
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "user.email")
		t.Setenv("GIT_CONFIG_VALUE_0", "inyectado@evil.test")

		id, err := ReadGlobalIdentity(AllowTargetExecution(context.Background()))
		if err != nil {
			t.Fatalf("ReadGlobalIdentity falló: %v", err)
		}
		want := GlobalIdentity{
			UserName:       "Ana ] \"B\"\nsegunda línea",
			UserEmail:      "ana@example.test",
			AuthorName:     "Autor Final",
			AuthorEmail:    "author@example.test",
			CommitterName:  "Committer Final",
			CommitterEmail: "committer2@example.test",
		}
		if id != want {
			t.Fatalf("ReadGlobalIdentity:\nobtuvo: %#v\nquería: %#v", id, want)
		}
	})

	// B2-A1: con --global, Git no sigue los include salvo con --includes, y la
	// identidad suele vivir en un archivo incluido (~/.gitconfig.local).
	t.Run("B2-A1: sigue los include de la config global", func(t *testing.T) {
		base := t.TempDir()
		globalCfg := filepath.Join(base, "global.gitconfig")
		localCfg := filepath.Join(base, "gitconfig.local")
		nestedCfg := filepath.Join(base, "anidado", "identidad.gitconfig")
		if err := os.MkdirAll(filepath.Dir(nestedCfg), 0o755); err != nil {
			t.Fatal(err)
		}
		// Antes del include: lo pisa el archivo incluido (vale la última).
		// Después del include: pisa lo incluido.
		global := "[user]\n\tname = Antes Del Include\n" +
			"[include]\n\tpath = gitconfig.local\n" +
			"[committer]\n\temail = despues@example.test\n"
		local := "[user]\n\tname = Ana Incluida\n\temail = ana@incluida.test\n" +
			"[include]\n\tpath = anidado/identidad.gitconfig\n"
		nested := "[author]\n\tname = Autor Anidado\n\temail = autor@anidado.test\n" +
			"[committer]\n\temail = antes@example.test\n"
		for path, content := range map[string]string{globalCfg: global, localCfg: local, nestedCfg: nested} {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("HOME", base)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "xdg"))
		t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

		id, err := ReadGlobalIdentity(AllowTargetExecution(context.Background()))
		if err != nil {
			t.Fatalf("ReadGlobalIdentity falló: %v", err)
		}
		want := GlobalIdentity{
			UserName:       "Ana Incluida",
			UserEmail:      "ana@incluida.test",
			AuthorName:     "Autor Anidado",
			AuthorEmail:    "autor@anidado.test",
			CommitterEmail: "despues@example.test",
		}
		if id != want {
			t.Fatalf("ReadGlobalIdentity con include:\nobtuvo: %#v\nquería: %#v", id, want)
		}
	})

	t.Run("config global mal formada devuelve error (exit != 1)", func(t *testing.T) {
		base := t.TempDir()
		badCfg := filepath.Join(base, "bad.gitconfig")
		if err := os.WriteFile(badCfg, []byte("[user\n\tname = roto\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", badCfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

		if _, err := ReadGlobalIdentity(AllowTargetExecution(context.Background())); err == nil {
			t.Fatal("esperaba error ante configuración global sintácticamente inválida")
		}
	})
}
