package local

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// ADR-0027: la identidad del host para el workspace es solo user.name y
// user.email de la configuración global, con sus include, sin valores con
// caracteres de control. La del relevo conserva sus seis campos.
func TestReadHostGitIdentity(t *testing.T) {
	cases := []struct {
		name   string
		config string
		extra  map[string]string // otros archivos, relativos a la carpeta del config
		want   HostGitIdentity
	}{
		{
			name:   "las dos claves",
			config: "[user]\n\tname = Ana Pérez\n\temail = ana@host.dev\n[author]\n\tname = Otro\n",
			want:   HostGitIdentity{Name: "Ana Pérez", Email: "ana@host.dev"},
		},
		{
			name:   "una sola",
			config: "[user]\n\temail = ana@host.dev\n",
			want:   HostGitIdentity{Email: "ana@host.dev"},
		},
		{
			name:   "ninguna",
			config: "[core]\n\teditor = vi\n",
		},
		{
			name:   "en un include",
			config: "[include]\n\tpath = identidad.inc\n",
			extra:  map[string]string{"identidad.inc": "[user]\n\tname = Ana\n\temail = ana@inc.dev\n"},
			want:   HostGitIdentity{Name: "Ana", Email: "ana@inc.dev"},
		},
		{
			name:   "valor con salto de línea",
			config: "[user]\n\tname = \"Ana\\n[core]\"\n\temail = ana@host.dev\n",
			want:   HostGitIdentity{Email: "ana@host.dev"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfg := filepath.Join(dir, "gitconfig")
			if err := os.WriteFile(cfg, []byte(tc.config), 0o644); err != nil {
				t.Fatal(err)
			}
			for name, content := range tc.extra {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("GIT_CONFIG_GLOBAL", cfg)
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			got, err := ReadHostGitIdentity(context.Background())
			if err != nil {
				t.Fatalf("ReadHostGitIdentity: %v", err)
			}
			if got != tc.want {
				t.Errorf("ReadHostGitIdentity() = %+v, se esperaba %+v", got, tc.want)
			}
		})
	}

	// Sin GIT_CONFIG_GLOBAL, Git combina $XDG_CONFIG_HOME/git/config y
	// ~/.gitconfig (gana la segunda), sin la configuración de sistema.
	t.Run("las dos fuentes globales", func(t *testing.T) {
		dir := t.TempDir()
		home := filepath.Join(dir, "home")
		xdg := filepath.Join(dir, "xdg")
		files := map[string]string{
			filepath.Join(home, ".gitconfig"):   "[user]\n\tname = Desde Home\n",
			filepath.Join(xdg, "git", "config"): "[user]\n\tname = Desde XDG\n\temail = ana@xdg.dev\n",
			filepath.Join(dir, "sistema"):       "[user]\n\temail = sistema@host.dev\n",
		}
		for path, content := range files {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", xdg)
		t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(dir, "sistema"))
		t.Setenv("GIT_CONFIG_NOSYSTEM", "")
		t.Setenv("GIT_CONFIG_GLOBAL", "")
		os.Unsetenv("GIT_CONFIG_GLOBAL")
		os.Unsetenv("GIT_CONFIG_NOSYSTEM")
		got, err := ReadHostGitIdentity(context.Background())
		if err != nil {
			t.Fatalf("ReadHostGitIdentity: %v", err)
		}
		if want := (HostGitIdentity{Name: "Desde Home", Email: "ana@xdg.dev"}); got != want {
			t.Errorf("ReadHostGitIdentity() = %+v, se esperaba %+v", got, want)
		}

		// Sin correo en las globales, el de sistema no se usa.
		if err := os.WriteFile(filepath.Join(xdg, "git", "config"), []byte("[user]\n\tname = Desde XDG\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err = ReadHostGitIdentity(context.Background())
		if err != nil {
			t.Fatalf("ReadHostGitIdentity: %v", err)
		}
		if want := (HostGitIdentity{Name: "Desde Home"}); got != want {
			t.Errorf("sin correo global, ReadHostGitIdentity() = %+v, se esperaba %+v", got, want)
		}
	})

	t.Run("el relevo conserva los seis campos", func(t *testing.T) {
		cfg := filepath.Join(t.TempDir(), "gitconfig")
		content := "[user]\n\tname = U\n\temail = u@x\n[author]\n\tname = A\n\temail = a@x\n[committer]\n\tname = C\n\temail = c@x\n"
		if err := os.WriteFile(cfg, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", cfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		got, err := ReadGlobalGitIdentity(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		want := GitRelayIdentity{UserName: "U", UserEmail: "u@x", AuthorName: "A", AuthorEmail: "a@x", CommitterName: "C", CommitterEmail: "c@x"}
		if got != want {
			t.Errorf("ReadGlobalGitIdentity() = %+v, se esperaba %+v", got, want)
		}
	})
}
