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

func TestUnmarshalUnknownStepKindFails(t *testing.T) {
	_, err := UnmarshalStep([]byte(`{"kind":"rm_rf","path":"/"}`))
	if err == nil {
		t.Fatal("esperaba error para tipo de paso desconocido")
	}
}
