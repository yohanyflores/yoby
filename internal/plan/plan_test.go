package plan

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestPlanRoundTripJSON(t *testing.T) {
	var original Plan
	original.Add(
		MkdirStep{Path: "/tmp/root", Perm: 0o700},
		WriteFileStep{Path: "/tmp/cat/yoby.toml", Content: "format = 1\n", Perm: 0o644},
		RemoveStep{Path: "/tmp/root/user/ssh-agents/cliente/agent-local.sock"},
		AgentStartStep{SocketPath: "/tmp/root/user/ssh-agents/cliente/agent-local.sock", LifetimeSeconds: 900},
		SymlinkStep{Target: "agent-local.sock", Link: "/tmp/root/user/ssh-agents/cliente/agent.sock"},
		AgentAddKeyStep{SocketPath: "/tmp/root/user/ssh-agents/cliente/agent.sock", KeyPath: "/home/ana/.ssh/cliente"},
		GitInitStep{Dir: "/tmp/cat"},
		GitCloneStep{
			URL: "ssh://git@example.com/org/api.git",
			Dir: "/tmp/root/workspaces/api-fix/repositories/api",
			Env: map[string]string{
				"GIT_SSH_COMMAND": "ssh -F '/tmp/yoby-ssh/config'",
				"SSH_AUTH_SOCK":   "/tmp/root/user/ssh-agents/cliente/agent.sock",
			},
		},
		GitSwitchBranchStep{Dir: "/tmp/root/workspaces/api-fix/repositories/api", Branch: "fix-login"},
		GitCommitStep{
			Dir:     "/tmp/cat",
			Files:   []string{"workspaces/api-fix.toml"},
			Message: "feat(catalog): crear workspace api-fix",
		},
	)
	original.AddAlways(
		AgentStopStep{
			SocketPath: "/tmp/root/user/ssh-agents/cliente/agent-local.sock",
		},
		RemoveStep{Path: "/tmp/yoby-ssh", Recursive: true},
	)

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("json.Marshal(Plan) falló: %v", err)
	}

	var decoded Plan
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(Plan) falló: %v", err)
	}

	if !reflect.DeepEqual(decoded, original) {
		t.Fatalf("Plan tras round-trip difiere:\nobtuvo:   %#v\nesperaba: %#v", decoded, original)
	}
}

var testAccount = AgentAccountRef{Root: "/r", Identity: "cliente", Agent: "claude", Account: "personal"}

func TestStepRoundTripJSON(t *testing.T) {
	steps := []Step{
		MkdirStep{Path: "/a/b", Perm: 0o700},
		WriteFileStep{Path: "/a/b/c.toml", Content: "k = \"v\"\n", Perm: 0o600, Atomic: true},
		SymlinkStep{Target: "agent-local.sock", Link: "/a/agent.sock"},
		RemoveStep{Path: "/a/tmp", Recursive: true},
		AgentStartStep{SocketPath: "/a/agent-local.sock", LifetimeSeconds: 900},
		AgentAddKeyStep{SocketPath: "/a/agent.sock", KeyPath: "/home/u/.ssh/id"},
		AgentStartStep{SocketPath: "/a/agent-local.sock"},
		AgentStopStep{SocketPath: "/a/agent-local.sock"},
		AgentStopStep{SocketPath: "/a/agent-local.sock", ByPID: true},
		AgentReadyStep{SocketPath: "/a/agent-local.sock"},
		AgentLinkStep{Dir: "/a", Prefer: "agent-local.sock"},
		AgentLinkStep{Dir: "/a", Exclude: "agent-1a2b3c.sock"},
		GitInitStep{Dir: "/a/b"},
		GitCloneStep{URL: "/origen/repo", Dir: "/destino/repo", Env: map[string]string{"SSH_AUTH_SOCK": "/a/agent.sock"}},
		GitSwitchBranchStep{Dir: "/destino/repo", Branch: "fix-1"},
		GitCommitStep{Dir: "/a/b", Files: []string{"c.toml"}, Message: "feat: agregar c"},
		CheckpointStep{Label: "estructura"},
		ComposeUpStep{
			Project:    "yoby-1000-api-fix",
			File:       "/root/workspaces/api-fix/.yoby/compose.json",
			EnvFile:    "/root/workspaces/api-fix/.yoby/compose.env",
			ProjectDir: "/root/workspaces/api-fix/.yoby",
			Recreate:   true,
		},
		AttachStep{
			Container:   "fedcba9876543210",
			User:        "yoby",
			WorkDir:     "/workspace/repositories/api",
			SessionName: "api-fix",
		},
		TerminalLaunchStep{
			Binary: "/usr/bin/kitty",
			Args:   []string{"--session", "-"},
			Env:    map[string]string{"YOBY_WORKSPACE": "api-fix"},
			Stdin:  "os_window_class dev.yoby.ws-api-fix\nlaunch '/usr/local/bin/yoby' 'attach' 'api-fix'\n",
		},
		WindowFocusStep{Address: "0x55d3f1a2b3c0"},
		KittyTabStep{Binary: "/usr/bin/kitty", Socket: "/run/s.sock", Title: "reenvío 5173", Mark: "5173", Args: []string{"/abs/yoby", "forward", "--keep", "5173"},
			Group: "forwards", GroupTitle: "🔌 reenvíos"},
		KittyTabColorStep{Binary: "/usr/bin/kitty", Socket: "/run/s.sock", Vars: []string{"yoby_tab"}, Red: true},
		WindowsCloseStep{Binary: "/usr/bin/kitty", Class: "dev.yoby.ws-api-fix", Workspace: "api-fix", Sockets: []string{"/run/user/1000/yoby/kitty/api-fix-42.sock"}, PIDs: []int{77}},
		ExecStep{
			Container: "c0ffee",
			User:      "yoby",
			WorkDir:   "/workspace",
			Env:       map[string]string{"A": "1"},
			Args:      []string{"mise", "dot", "apply", "--yes", "--force"},
		},
		MiseLockStep{Image: "localhost/yoby/experience:dev", Dir: "/tmp/yoby-lock-1", UID: 0, GID: 0, PassEnv: []string{"GITHUB_TOKEN"}, Env: map[string]string{"YOBY_PASSWORD": "x"}},
		WriteBytesStep{Path: "/r/user/profile/bin/hola", Data: []byte{0xff, 0xfe, 0x00, 'a'}, Perm: 0o755},
		WriteBytesStep{Path: "/r/user/profile/vacio", Data: []byte{}, Perm: 0o644},
		AnchoredMkdirStep{Root: "/r", Rel: "workspaces/ws/mise/imported", Perm: 0o755},
		AnchoredWriteStep{Root: "/r", Rel: "workspaces/ws/mise/config.toml", Data: []byte("x"), Perm: 0o644},
		AnchoredWriteStep{Root: "/r", Rel: "workspaces/ws/mise/vacio", Data: []byte{}, Perm: 0o644},
		AnchoredRemoveStep{Root: "/r", Rel: "workspaces/ws/mise/mise.lock"},
		ImagePullStep{Image: "ghcr.io/yohanyflores/yoby-experience:main"},
		ImagePullStep{Image: "gvenzl/oracle-free", Platform: "linux/amd64"},
		ContainerRemoveStep{Container: "c0ffee"},
		ContainerRemoveStep{Container: "c0ffee", Volumes: true},
		ComposeServiceUpStep{Project: "yoby-1000-api-fix", File: "f", EnvFile: "e", ProjectDir: "d", Service: "postgres", Recreate: true},
		VolumeRemoveStep{Volume: "yoby-1000-api-fix_pg", Labels: map[string]string{"yoby.root": "abc"}},
		ImageRemoveStep{Image: "sha256:4c03"},
		ContainerStopStep{Container: "c0ffee"},
		NetworkRemoveStep{Project: "yoby-1000-api-fix"},
		DiscardDirStep{Root: "/r/workspaces", Name: "api-fix", Aside: ".deleting-api-fix"},
		RenameStep{From: "/c/projects/viejo", To: "/c/projects/.borrado-viejo"},
		SymlinkStep{Target: "releases/3", Link: "/r/user/agents/claude/current", Replace: true},
		AgentInstallStep{
			Image: "localhost/yoby/experience:dev", UID: 1234, GID: 1234,
			Dir:     "/r/user/agents/pi/releases/2",
			MountAt: "/home/yoby/.local/share/yoby/agents/pi/releases/2",
			ReadOnly: []Mount{{Source: "/r/user/agents/runtimes/node/current",
				Target: "/home/yoby/.local/share/yoby/agents/runtimes/node/current", ReadOnly: true}},
			Env:    map[string]string{"PATH": "/usr/bin:/bin", "HOME": "/x"},
			Script: "curl -fsSL https://pi.dev/install.sh | sh",
		},
		AgentVersionStep{
			Image: "localhost/yoby/experience:dev", UID: 0, GID: 0,
			Dir:     "/r/user/agents/pi/releases/2",
			MountAt: "/home/yoby/.local/share/yoby/agents/pi/releases/2",
			Env:     map[string]string{"HOME": "/tmp"},
			Args:    []string{"/home/yoby/.local/share/yoby/agents/pi/releases/2/bin/pi", "--version"},
			Output:  "/r/user/agents/pi/releases/2/.yoby-version-output",
		},
		AgentAccountSaveStep{AgentAccountRef: testAccount, Session: "ab"},
		AgentAccountRenameStep{AgentAccountRef: testAccount, NewAccount: "trabajo", Print: "ab"},
		AgentAccountActivateStep{AgentAccountRef: testAccount, Print: "ab", Session: "cd"},
		AgentAccountActivateStep{AgentAccountRef: testAccount, Print: "ab"},
		AgentAccountSignOutStep{AgentAccountRef: testAccount, Session: "ab"},
		AgentAccountLabelStep{AgentAccountRef: testAccount, Print: "ab"},
		GitWorktreeAddStep{
			RepoDir:      "/r/ws/repositories/api",
			WorktreeDir:  "/r/ws/lanes/fix/api",
			Branch:       "lane/fix",
			CreateBranch: true,
			StartCommit:  "abcdef123456",
			RecordBase:   true,
		},
		GitLaneIntegrateStep{
			RepoDir:           "/r/ws/repositories/api",
			TargetBranch:      "develop",
			ExpectedCommit:    "1111111111111111111111111111111111111111",
			ExpectedIndexTree: "2222222222222222222222222222222222222222",
			TreeOID:           "3333333333333333333333333333333333333333",
			Message:           "Integra la lane fix\n\nYoby-Lane: fix aaaa bbbb\n",
		},
	}

	for _, want := range steps {
		t.Run(string(want.Kind()), func(t *testing.T) {
			if want.Describe() == "" {
				t.Errorf("Describe() no debe estar vacío")
			}
			raw, err := MarshalStep(want)
			if err != nil {
				t.Fatalf("MarshalStep falló: %v", err)
			}
			got, err := UnmarshalStep(raw)
			if err != nil {
				t.Fatalf("UnmarshalStep falló: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("paso difiere:\nobtuvo:   %#v\nesperaba: %#v", got, want)
			}
		})
	}
}

func TestPlanRoundTripJSONComposeEngine(t *testing.T) {
	var original Plan
	original.Add(
		MkdirStep{Path: "/r/workspaces/api-fix/.yoby", Perm: 0o755},
		WriteFileStep{Path: "/r/workspaces/api-fix/.yoby/compose.json", Content: "{}\n", Perm: 0o644, Atomic: true},
		WriteFileStep{Path: "/r/workspaces/api-fix/.yoby/compose.env", Perm: 0o644, Atomic: true},
		ComposeUpStep{Project: "yoby-1000-api-fix", File: "f", EnvFile: "e", ProjectDir: "d"},
	)
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Plan
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, original) {
		t.Fatalf("Plan tras round-trip difiere:\nobtuvo:   %#v\nesperaba: %#v", decoded, original)
	}
}

// El paso de conexión con `docker exec` se llama `attach` desde la 7.1.
func TestAttachStepJSONLiteral(t *testing.T) {
	const literal = `{"kind":"attach","session_name":"api-fix","container":"c0ffee","user":"yoby","work_dir":"/workspace/repositories/api"}`
	step := AttachStep{Container: "c0ffee", User: "yoby", WorkDir: "/workspace/repositories/api", SessionName: "api-fix"}

	raw, err := MarshalStep(step)
	if err != nil {
		t.Fatalf("MarshalStep falló: %v", err)
	}
	if string(raw) != literal {
		t.Errorf("JSON:\n got  %s\n want %s", raw, literal)
	}
}

// El paso que cierra las ventanas es parte de la forma de `--json` del plan
// (ADR-0045).
func TestWindowsCloseStepJSONLiteral(t *testing.T) {
	const literal = `{"kind":"windows_close","sockets":["/run/s/api-42.sock"],"class":"dev.yoby.ws-api","pids":[77,78],"binary":"/usr/bin/kitty"}`
	raw, err := MarshalStep(WindowsCloseStep{Binary: "/usr/bin/kitty", Class: "dev.yoby.ws-api", Sockets: []string{"/run/s/api-42.sock"}, PIDs: []int{77, 78}})
	if err != nil {
		t.Fatalf("MarshalStep falló: %v", err)
	}
	if string(raw) != literal {
		t.Errorf("JSON:\n got  %s\n want %s", raw, literal)
	}
}

// El paso de foco es parte de la forma de `--json` del plan (ADR-0041).
func TestWindowFocusStepJSONLiteral(t *testing.T) {
	const literal = `{"kind":"window_focus","address":"0x55d3f1a2b3c0"}`
	step := WindowFocusStep{Address: "0x55d3f1a2b3c0"}
	raw, err := MarshalStep(step)
	if err != nil {
		t.Fatalf("MarshalStep falló: %v", err)
	}
	if string(raw) != literal {
		t.Errorf("JSON:\n got  %s\n want %s", raw, literal)
	}
	if got := step.Describe(); got != "window_focus 0x55d3f1a2b3c0" {
		t.Errorf("Describe() = %q", got)
	}
}

func TestUnmarshalUnknownStepKindFails(t *testing.T) {
	_, err := UnmarshalStep([]byte(`{"kind":"rm_rf","path":"/"}`))
	if err == nil {
		t.Fatal("esperaba error para tipo de paso desconocido")
	}
}

// Literales JSON de los pasos de las capas de mise (ADR-0014): son parte del
// formato del plan que H4 lleva por SSH.
func TestMiseStepsJSONLiterals(t *testing.T) {
	cases := []struct {
		name    string
		step    Step
		literal string
	}{
		{
			"exec",
			ExecStep{Container: "c0ffee", User: "yoby", WorkDir: "/workspace", Args: []string{"mise", "install", "--locked"}},
			`{"kind":"exec","args":["mise","install","--locked"],"container":"c0ffee","user":"yoby","work_dir":"/workspace"}`,
		},
		{
			"mise_lock",
			MiseLockStep{Image: "localhost/yoby/experience:dev", Dir: "/tmp/yoby-lock-1", UID: 1000, GID: 1000, PassEnv: []string{"GITHUB_TOKEN", "MISE_GITHUB_TOKEN"}},
			`{"kind":"mise_lock","dir":"/tmp/yoby-lock-1","image":"localhost/yoby/experience:dev","uid":1000,"gid":1000,"pass_env":["GITHUB_TOKEN","MISE_GITHUB_TOKEN"]}`,
		},
		{
			"mise_lock con root",
			MiseLockStep{Image: "img", Dir: "/tmp/l", UID: 0, GID: 0},
			`{"kind":"mise_lock","dir":"/tmp/l","image":"img","uid":0,"gid":0}`,
		},
		{
			"write_bytes con bytes que no son UTF-8",
			WriteBytesStep{Path: "/r/user/profile/bin/hola", Data: []byte{0xff, 0xfe, 0x00, 'a'}, Perm: 0o755},
			`{"kind":"write_bytes","path":"/r/user/profile/bin/hola","perm":493,"data":"//4AYQ=="}`,
		},
		{
			"git_worktree_add nueva rama",
			GitWorktreeAddStep{RepoDir: "/r/ws/repositories/api", WorktreeDir: "/r/ws/lanes/fix/api", Branch: "lane/fix", CreateBranch: true, StartCommit: "abcdef123456"},
			`{"kind":"git_worktree_add","branch":"lane/fix","repo_dir":"/r/ws/repositories/api","worktree_dir":"/r/ws/lanes/fix/api","create_branch":true,"start_commit":"abcdef123456"}`,
		},
		{
			"git_worktree_remove",
			GitWorktreeRemoveStep{RepoDir: "/r/ws/repositories/api", WorktreeDir: "/r/ws/lanes/fix/api"},
			`{"kind":"git_worktree_remove","repo_dir":"/r/ws/repositories/api","worktree_dir":"/r/ws/lanes/fix/api"}`,
		},
		{
			"git_worktree_remove_locked",
			GitWorktreeRemoveStep{RepoDir: "/r/ws/repositories/api", WorktreeDir: "/r/ws/worktrees/fix/api", Force: true, Locked: true},
			`{"kind":"git_worktree_remove","force":true,"locked":true,"repo_dir":"/r/ws/repositories/api","worktree_dir":"/r/ws/worktrees/fix/api"}`,
		},
		{
			"anchored_rmdir",
			AnchoredRmdirStep{Root: "/r", Rel: "workspaces/ws/lanes/fix", IgnoreNotEmpty: true},
			`{"kind":"anchored_rmdir","root":"/r","rel":"workspaces/ws/lanes/fix","ignore_not_empty":true}`,
		},
		{
			"mkdir exclusivo",
			MkdirStep{Path: "/r/workspaces/ws", Perm: 0o755, Exclusive: true},
			`{"kind":"mkdir","path":"/r/workspaces/ws","perm":493,"exclusive":true}`,
		},
		{
			"prepare_clones",
			PrepareClonesStep{Root: "/r", Rel: "workspaces/ws"},
			`{"kind":"prepare_clones","root":"/r","rel":"workspaces/ws"}`,
		},
		{
			"publish_repo",
			PublishRepoStep{Root: "/r", Rel: "workspaces/ws", Clone: "api-1a2b3c", Name: "api"},
			`{"kind":"publish_repo","root":"/r","rel":"workspaces/ws","clone":"api-1a2b3c","name":"api"}`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, err := MarshalStep(c.step)
			if err != nil {
				t.Fatalf("MarshalStep falló: %v", err)
			}
			if string(raw) != c.literal {
				t.Errorf("JSON:\n got  %s\n want %s", raw, c.literal)
			}
			got, err := UnmarshalStep([]byte(c.literal))
			if err != nil {
				t.Fatalf("UnmarshalStep falló: %v", err)
			}
			if !reflect.DeepEqual(got, c.step) {
				t.Fatalf("paso difiere:\nobtuvo:   %#v\nesperaba: %#v", got, c.step)
			}
		})
	}
}

func TestMiseLockStepRequiresUIDAndGID(t *testing.T) {
	if _, err := UnmarshalStep([]byte(`{"kind":"mise_lock","dir":"/tmp/l","image":"img"}`)); err == nil {
		t.Fatal("se esperaba error sin uid ni gid")
	}
}

func TestLaneIntegrationStepsJSONAndDescribe(t *testing.T) {
	integrateMsg := "Integra la lane fix-login\n\n- corrige token\n\nYoby-Lane: fix-login 4444444444444444444444444444444444444444 0000000000000000000000000000000000000000\n"
	cases := []struct {
		name     string
		step     Step
		kind     StepKind
		describe string
		literal  string
	}{
		{
			name: "git_worktree_add con registro de base",
			step: GitWorktreeAddStep{
				RepoDir:      "/r/ws/repositories/api",
				WorktreeDir:  "/r/ws/lanes/fix/api",
				Branch:       "lane/fix",
				CreateBranch: true,
				StartCommit:  "abcdef123456",
				RecordBase:   true,
			},
			kind:     KindGitWorktreeAdd,
			describe: "git_worktree_add /r/ws/lanes/fix/api (lane/fix)",
			literal:  `{"kind":"git_worktree_add","branch":"lane/fix","repo_dir":"/r/ws/repositories/api","worktree_dir":"/r/ws/lanes/fix/api","create_branch":true,"start_commit":"abcdef123456","record_base":true}`,
		},
		{
			name: "git_worktree_add sin registro de base en resume",
			step: GitWorktreeAddStep{
				RepoDir:      "/r/ws/repositories/api",
				WorktreeDir:  "/r/ws/lanes/fix/api",
				Branch:       "lane/fix",
				CreateBranch: false,
			},
			kind:     KindGitWorktreeAdd,
			describe: "git_worktree_add /r/ws/lanes/fix/api (lane/fix)",
			literal:  `{"kind":"git_worktree_add","branch":"lane/fix","repo_dir":"/r/ws/repositories/api","worktree_dir":"/r/ws/lanes/fix/api"}`,
		},
		{
			name:     "git_worktree_mark",
			step:     GitWorktreeMarkStep{RepoDir: "/r/ws/repositories/api", Branch: "fix", Worktree: "fix"},
			kind:     KindGitWorktreeMark,
			describe: "git_worktree_mark /r/ws/repositories/api (fix)",
			literal:  `{"kind":"git_worktree_mark","branch":"fix","mark":"fix","repo_dir":"/r/ws/repositories/api"}`,
		},
		{
			name:     "git_worktree_unmark",
			step:     GitWorktreeUnmarkStep{RepoDir: "/r/ws/repositories/api", Branch: "fix"},
			kind:     KindGitWorktreeUnmark,
			describe: "git_worktree_unmark /r/ws/repositories/api (fix)",
			literal:  `{"kind":"git_worktree_unmark","branch":"fix","repo_dir":"/r/ws/repositories/api"}`,
		},
		{
			name:     "git_branch_delete",
			step:     GitBranchDeleteStep{RepoDir: "/r/ws/repositories/api", Branch: "fix", ExpectedCommit: "1111111111111111111111111111111111111111"},
			kind:     KindGitBranchDelete,
			describe: "git_branch_delete /r/ws/repositories/api (fix)",
			literal:  `{"kind":"git_branch_delete","branch":"fix","repo_dir":"/r/ws/repositories/api","expected_commit":"1111111111111111111111111111111111111111"}`,
		},
		{
			name: "git_lane_integrate completo",
			step: GitLaneIntegrateStep{
				RepoDir:           "/r/ws/repositories/api",
				TargetBranch:      "develop",
				ExpectedCommit:    "1111111111111111111111111111111111111111",
				ExpectedIndexTree: "2222222222222222222222222222222222222222",
				TreeOID:           "3333333333333333333333333333333333333333",
				Message:           integrateMsg,
			},
			kind:     KindGitLaneIntegrate,
			describe: "git_lane_integrate /r/ws/repositories/api (develop)",
			literal:  `{"kind":"git_lane_integrate","message":"Integra la lane fix-login\n\n- corrige token\n\nYoby-Lane: fix-login 4444444444444444444444444444444444444444 0000000000000000000000000000000000000000\n","repo_dir":"/r/ws/repositories/api","target_branch":"develop","expected_commit":"1111111111111111111111111111111111111111","expected_index_tree":"2222222222222222222222222222222222222222","tree_oid":"3333333333333333333333333333333333333333"}`,
		},
		{
			name: "git_lane_integrate con identidad anclada",
			step: GitLaneIntegrateStep{
				RepoDir:                "/r/ws/repositories/api",
				TargetBranch:           "develop",
				ExpectedCommit:         "1111111111111111111111111111111111111111",
				ExpectedIndexTree:      "2222222222222222222222222222222222222222",
				ExpectedRepoIdentity:   "42:1001",
				ExpectedGitDirIdentity: "42:1002",
				TreeOID:                "3333333333333333333333333333333333333333",
				Message:                integrateMsg,
			},
			kind:     KindGitLaneIntegrate,
			describe: "git_lane_integrate /r/ws/repositories/api (develop)",
			literal:  `{"kind":"git_lane_integrate","message":"Integra la lane fix-login\n\n- corrige token\n\nYoby-Lane: fix-login 4444444444444444444444444444444444444444 0000000000000000000000000000000000000000\n","repo_dir":"/r/ws/repositories/api","target_branch":"develop","expected_commit":"1111111111111111111111111111111111111111","expected_index_tree":"2222222222222222222222222222222222222222","expected_repo_identity":"42:1001","expected_git_dir_identity":"42:1002","tree_oid":"3333333333333333333333333333333333333333"}`,
		},
	}

	var p Plan
	for _, c := range cases {
		p.Add(c.step)
		t.Run(c.name, func(t *testing.T) {
			if got := c.step.Kind(); got != c.kind {
				t.Errorf("Kind() = %q, esperaba %q", got, c.kind)
			}
			if got := c.step.Describe(); got != c.describe {
				t.Errorf("Describe() = %q, esperaba %q", got, c.describe)
			}
			raw, err := MarshalStep(c.step)
			if err != nil {
				t.Fatalf("MarshalStep falló: %v", err)
			}
			if string(raw) != c.literal {
				t.Errorf("JSON:\n got  %s\n want %s", raw, c.literal)
			}
			got, err := UnmarshalStep([]byte(c.literal))
			if err != nil {
				t.Fatalf("UnmarshalStep falló: %v", err)
			}
			if !reflect.DeepEqual(got, c.step) {
				t.Fatalf("paso difiere:\nobtuvo:   %#v\nesperaba: %#v", got, c.step)
			}
		})
	}

	rawPlan, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("json.Marshal(Plan) falló: %v", err)
	}
	var decoded Plan
	if err := json.Unmarshal(rawPlan, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(Plan) falló: %v", err)
	}
	if !reflect.DeepEqual(decoded, p) {
		t.Fatalf("Plan tras round-trip difiere:\nobtuvo:   %#v\nesperaba: %#v", decoded, p)
	}
}
