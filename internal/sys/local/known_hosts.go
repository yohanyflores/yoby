package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// KnownHostMatch son las líneas de known_hosts que corresponden a un servidor
// (Pattern: `host` o `[host]:puerto`), sin las que ssh-keygen agrega como
// comentario.
type KnownHostMatch struct {
	Pattern string   `json:"pattern"`
	Lines   []string `json:"lines,omitempty"`
}

// KnownHosts busca cada servidor de patterns en ~/.ssh/known_hosts y
// ~/.ssh/known_hosts2 de home con `ssh-keygen -F`, que entiende las entradas
// cifradas, los comodines y las negaciones. Devuelve un resultado por
// servidor, también para los que no tienen ninguna línea.
func KnownHosts(ctx context.Context, home string, patterns []string) ([]KnownHostMatch, error) {
	var files []string
	for _, name := range []string{"known_hosts", "known_hosts2"} {
		file := filepath.Join(home, ".ssh", name)
		if _, err := os.Stat(file); err == nil {
			files = append(files, file)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	out := make([]KnownHostMatch, 0, len(patterns))
	for _, p := range patterns {
		m := KnownHostMatch{Pattern: p}
		for _, file := range files {
			lines, err := findKnownHost(ctx, file, p)
			if err != nil {
				return nil, err
			}
			m.Lines = append(m.Lines, lines...)
		}
		out = append(out, m)
	}
	return out, nil
}

func findKnownHost(ctx context.Context, file, pattern string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "ssh-keygen", "-F", pattern, "-f", file)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// Sale con 1 si no lo encuentra y también si alguna línea del archivo
		// es inválida, aunque haya encontrado otras.
		var exitErr *exec.ExitError
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			return nil, fmt.Errorf("ssh-keygen -F %s -f %s: %w: %s", pattern, file, err, strings.TrimSpace(stderr.String()))
		}
	}
	var lines []string
	for _, line := range strings.Split(stdout.String(), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return lines, nil
}
