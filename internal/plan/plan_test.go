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
		RemoveStep{Path: "/tmp/root/user/identities/cliente/agent/agent-local.sock"},
		AgentStartStep{SocketPath: "/tmp/root/user/identities/cliente/agent/agent-local.sock", LifetimeSeconds: 900},
		SymlinkStep{Target: "agent-local.sock", Link: "/tmp/root/user/identities/cliente/agent/agent.sock"},
		AgentAddKeyStep{SocketPath: "/tmp/root/user/identities/cliente/agent/agent.sock", KeyPath: "/home/ana/.ssh/cliente"},
		GitInitStep{Dir: "/tmp/cat"},
		GitCloneStep{
			URL: "ssh://git@example.com/org/api.git",
			Dir: "/tmp/root/workspaces/api-fix/repositories/api",
			Env: map[string]string{
				"GIT_SSH_COMMAND": "ssh -F '/tmp/yoby-ssh/config'",
				"SSH_AUTH_SOCK":   "/tmp/root/user/identities/cliente/agent/agent.sock",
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
			SocketPath: "/tmp/root/user/identities/cliente/agent/agent-local.sock",
			LinkPath:   "/tmp/root/user/identities/cliente/agent/agent.sock",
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

func TestStepRoundTripJSON(t *testing.T) {
	steps := []Step{
		MkdirStep{Path: "/a/b", Perm: 0o700},
		WriteFileStep{Path: "/a/b/c.toml", Content: "k = \"v\"\n", Perm: 0o600, Atomic: true},
		SymlinkStep{Target: "agent-local.sock", Link: "/a/agent.sock"},
		RemoveStep{Path: "/a/tmp", Recursive: true},
		AgentStartStep{SocketPath: "/a/agent-local.sock", LifetimeSeconds: 900},
		AgentAddKeyStep{SocketPath: "/a/agent.sock", KeyPath: "/home/u/.ssh/id"},
		AgentStopStep{SocketPath: "/a/agent-local.sock", LinkPath: "/a/agent.sock"},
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
			Args:   []string{"--class", "dev.yoby.ws-api-fix", "--title", "yoby · api-fix", "/usr/local/bin/yoby", "attach", "api-fix"},
			Env:    map[string]string{"YOBY_WORKSPACE": "api-fix"},
		},
		ExecStep{
			Container: "c0ffee",
			User:      "yoby",
			WorkDir:   "/workspace",
			Env:       map[string]string{"A": "1"},
			Args:      []string{"mise", "dot", "apply", "--yes", "--force"},
		},
		MiseLockStep{Image: "localhost/yoby/experience:dev", Dir: "/tmp/yoby-lock-1", UID: 0, GID: 0, PassEnv: []string{"GITHUB_TOKEN"}},
		WriteBytesStep{Path: "/r/user/profile/bin/hola", Data: []byte{0xff, 0xfe, 0x00, 'a'}, Perm: 0o755},
		WriteBytesStep{Path: "/r/user/profile/vacio", Data: []byte{}, Perm: 0o644},
		AnchoredMkdirStep{Root: "/r", Rel: "workspaces/ws/mise/imported", Perm: 0o755},
		AnchoredWriteStep{Root: "/r", Rel: "workspaces/ws/mise/config.toml", Data: []byte("x"), Perm: 0o644},
		AnchoredWriteStep{Root: "/r", Rel: "workspaces/ws/mise/vacio", Data: []byte{}, Perm: 0o644},
		AnchoredRemoveStep{Root: "/r", Rel: "workspaces/ws/mise/mise.lock"},
		ImagePullStep{Image: "ghcr.io/yohanyflores/yoby-experience:main"},
		ContainerRemoveStep{Container: "c0ffee"},
		ImageRemoveStep{Image: "sha256:4c03"},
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
			"anchored_rmdir",
			AnchoredRmdirStep{Root: "/r", Rel: "workspaces/ws/lanes/fix", IgnoreNotEmpty: true},
			`{"kind":"anchored_rmdir","root":"/r","rel":"workspaces/ws/lanes/fix","ignore_not_empty":true}`,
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
