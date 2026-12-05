package experience

import (
	"reflect"
	"testing"
)

func TestToolName(t *testing.T) {
	cases := map[string]string{
		"jq":                                "jq",
		"JQ":                                "jq",
		"aqua:zellij-org/zellij":            "zellij",
		"ubi:zellij-org/zellij[exe=zellij]": "zellij",
		"ubi:BurntSushi/ripgrep[exe=rg,matching=musl]": "ripgrep",
		"npm:@scope/Herramienta":                       "herramienta",
		"npm:prettier":                                 "prettier",
		"cargo:ripgrep":                                "ripgrep",
		"go:github.com/org/repo/cmd/tool":              "tool",
		"asdf:zellij":                                  "zellij",
		"asdf:mise-plugins/mise-zellij":                "mise-zellij",
		"vfox:version-fox/vfox-nodejs":                 "vfox-nodejs",
		"core:node":                                    "node",
		" git ":                                        "git",
	}
	for key, want := range cases {
		if got := ToolName(key); got != want {
			t.Errorf("ToolName(%q) = %q, se esperaba %q", key, got, want)
		}
	}
}

func TestCompareExperiences(t *testing.T) {
	oldVersions, err := ParseToolVersions([]byte(`
[[tools."aqua:neovim/neovim"]]
version = "0.12.7"
[[tools."ubi:neovim/neovim[exe=nvim]"]]
version = "0.12.7"
[[tools.npm]]
version = "11"
[[tools.npm]]
version = "10"
`))
	if err != nil {
		t.Fatal(err)
	}
	newVersions, err := ParseToolVersions([]byte(`
[[tools.neovim]]
version = "0.13.0"
[[tools.npm]]
version = "10"
[[tools.npm]]
version = "11"
[[tools.rd]]
version = "1.0"
`))
	if err != nil {
		t.Fatal(err)
	}
	before := Metadata{Contract: "3", Tools: []string{"neovim", "JQ", "npm", "scratch"}, Versions: oldVersions}
	after := Metadata{Contract: "4", Tools: []string{"NVIM/neovim", "RD", "npm", "scratch", "zellij"}, Versions: newVersions}
	want := Diff{
		ContractBefore: "3", ContractAfter: "4", ContractChanged: true,
		SourceToolsKnown: true, SourceVersionsKnown: true, DestinationVersionsKnown: true,
		Added:   []Tool{{Name: "rd", Versions: []string{"1.0"}}, {Name: "zellij"}},
		Removed: []Tool{{Name: "jq"}},
		Changed: []VersionChange{{Name: "neovim", Before: []string{"0.12.7"}, After: []string{"0.13.0"}}},
	}
	if got := Compare(before, after); !reflect.DeepEqual(got, want) {
		t.Fatalf("diff = %+v, se esperaba %+v", got, want)
	}
}

func TestCompareUnknownSource(t *testing.T) {
	after := Metadata{Contract: "3", Tools: []string{"jq"}, Versions: map[string][]string{"jq": {"1.8"}}}
	if got := Compare(Metadata{}, after); got.SourceToolsKnown || got.SourceVersionsKnown || len(got.Added) > 0 || got.ContractChanged {
		t.Fatalf("origen desconocido = %+v", got)
	}
	before := Metadata{Contract: "3", Tools: []string{"git"}}
	if got := Compare(before, after); !got.SourceToolsKnown || got.SourceVersionsKnown || len(got.Added) != 1 || len(got.Removed) != 1 || len(got.Changed) > 0 {
		t.Fatalf("lockfile de origen desconocido = %+v", got)
	}
}

func TestParseToolVersionsRejectsInvalidLockfile(t *testing.T) {
	for _, data := range []string{"[[tools.jq", "[[tools.jq]]\nversion = 1\n", "[[tools.jq]]\n"} {
		if got, err := ParseToolVersions([]byte(data)); err == nil || got != nil {
			t.Errorf("ParseToolVersions(%q) = %v, %v", data, got, err)
		}
	}
}
