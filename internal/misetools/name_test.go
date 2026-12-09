package misetools

import "testing"

func TestName(t *testing.T) {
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
		if got := Name(key); got != want {
			t.Errorf("Name(%q) = %q, se esperaba %q", key, got, want)
		}
	}
}

func TestIsSimpleKey(t *testing.T) {
	valid := []string{"node", "jq", "Node", "go-task", "python3.12", "dotnet_core", "1password"}
	invalid := []string{"", "-node", ".node", "_node", "aqua:jq", "ubi:a/b", "node[exe=x]", "a/b", "no de", "nodé"}
	for _, k := range valid {
		if !IsSimpleKey(k) {
			t.Errorf("IsSimpleKey(%q) = false, se esperaba true", k)
		}
	}
	for _, k := range invalid {
		if IsSimpleKey(k) {
			t.Errorf("IsSimpleKey(%q) = true, se esperaba false", k)
		}
	}
}

func TestIsImportableRequest(t *testing.T) {
	valid := []string{"22", "22.1", "1.7.1", "0", "latest", "lts"}
	invalid := []string{"", "v22", "22.", ".1", "1..2", "22.x", "^22", "path:./tools/node", "prefix:22", "ref:main", "sub-1:latest", "system", "Latest", "22 ", "1.7.1-rc1"}
	for _, r := range valid {
		if !IsImportableRequest(r) {
			t.Errorf("IsImportableRequest(%q) = false, se esperaba true", r)
		}
	}
	for _, r := range invalid {
		if IsImportableRequest(r) {
			t.Errorf("IsImportableRequest(%q) = true, se esperaba false", r)
		}
	}
}
