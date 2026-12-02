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
		RuntimeInstallStep{
			Name:            "node",
			URL:             "https://nodejs.org/dist/v26.13.1/node-v26.13.1-linux-x64.tar.gz",
			Checksum:        "sha256:518674de2b621728a5e4486f5fb3b7d2900bb3cc4aa97969edaa463db99f9778",
			CacheFile:       "/cache/node.tar.gz",
			DestDir:         "/root/user/runtime/node-v26.13.1-linux-x64",
			StripComponents: 1,
			VerifyCmd:       []string{"/root/user/runtime/node-v26.13.1-linux-x64/bin/node", "--version"},
			ExpectedVersion: "v26.13.1",
		},
		DevcontainerUpStep{
			NodeBin:         "/root/user/runtime/node/bin/node",
			CLIScript:       "/root/user/runtime/cli/package/devcontainer.js",
			WorkspaceFolder: "/root/workspaces/api-fix/.yoby",
			OverrideConfig:  "/root/workspaces/api-fix/.yoby/devcontainer.json",
			IDLabels: map[string]string{
				"yoby.workspace": "api-fix",
				"yoby.project":   "api",
				"yoby.owner":     "1000",
			},
			Recreate: true,
		},
		AttachStep{
			NodeBin:         "/root/user/runtime/node/bin/node",
			CLIScript:       "/root/user/runtime/cli/package/devcontainer.js",
			WorkspaceFolder: "/root/workspaces/api-fix/.yoby",
			OverrideConfig:  "/root/workspaces/api-fix/.yoby/devcontainer.json",
			IDLabels: map[string]string{
				"yoby.workspace": "api-fix",
				"yoby.project":   "api",
				"yoby.owner":     "1000",
			},
			SessionName: "api-fix",
		},
		ComposeUpStep{
			Project:    "yoby-1000-api-fix",
			File:       "/root/workspaces/api-fix/.yoby/compose.json",
			EnvFile:    "/root/workspaces/api-fix/.yoby/compose.env",
			ProjectDir: "/root/workspaces/api-fix/.yoby",
			Recreate:   true,
		},
		ContainerRemoveStep{Container: "0123456789abcdef"},
		ImageRemoveStep{ImageRef: "vsc-yoby-0123-uid", ImageIDs: []string{"sha256:abcdef", "sha256:012345"}},
		ContainerAttachStep{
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
		ContainerRemoveStep{Container: "legacy"},
		ImageRemoveStep{ImageRef: "vsc-yoby-x-uid", ImageIDs: []string{"sha256:1"}},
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

// La ida y vuelta no detecta un cambio de clave hecho en los dos sentidos: se
// fija la representación literal de ImageRemoveStep, con `image_ids` como lista.
func TestImageRemoveStepJSONLiteral(t *testing.T) {
	const literal = `{"kind":"image_remove","image_ref":"vsc-yoby-0123-uid","image_ids":["sha256:abcdef","sha256:012345"]}`
	step := ImageRemoveStep{ImageRef: "vsc-yoby-0123-uid", ImageIDs: []string{"sha256:abcdef", "sha256:012345"}}

	raw, err := MarshalStep(step)
	if err != nil {
		t.Fatalf("MarshalStep falló: %v", err)
	}
	if string(raw) != literal {
		t.Errorf("JSON:\n got  %s\n want %s", raw, literal)
	}
	got, err := UnmarshalStep([]byte(literal))
	if err != nil {
		t.Fatalf("UnmarshalStep falló: %v", err)
	}
	if !reflect.DeepEqual(got, step) {
		t.Errorf("paso leído:\n got  %#v\n want %#v", got, step)
	}
}

func TestUnmarshalUnknownStepKindFails(t *testing.T) {
	_, err := UnmarshalStep([]byte(`{"kind":"rm_rf","path":"/"}`))
	if err == nil {
		t.Fatal("esperaba error para tipo de paso desconocido")
	}
}
