package commands

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxSSHIncludeDepth acota los Include anidados, como OpenSSH.
const maxSSHIncludeDepth = 16

// SSHHosts devuelve, ordenados y sin repetir, los nombres de los `Host` de
// ~/.ssh/config y de los archivos que incluye, sin los patrones con `*`, `?`
// o `!`. Es para sugerir alias: si no puede leer algo, lo salta, y sin
// ~/.ssh/config devuelve una lista vacía, nunca un error. El home es el
// mismo que usa la configuración SSH generada (ADR-0011).
func SSHHosts() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return []string{}
	}
	return sshHostsAt(home)
}

func sshHostsAt(home string) []string {
	sshDir := filepath.Join(home, ".ssh")
	seen := map[string]bool{}
	var hosts []string
	visited := map[string]bool{}
	var read func(path string, depth int)
	read = func(path string, depth int) {
		if depth > maxSSHIncludeDepth || visited[path] {
			return
		}
		visited[path] = true
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			keyword, args := sshConfigLine(sc.Text())
			switch strings.ToLower(keyword) {
			case "host":
				for _, name := range args {
					if name == "" || strings.ContainsAny(name, "*?!") || seen[name] {
						continue
					}
					seen[name] = true
					hosts = append(hosts, name)
				}
			case "include":
				for _, pattern := range args {
					for _, inc := range sshIncludeFiles(pattern, home, sshDir) {
						read(inc, depth+1)
					}
				}
			}
		}
	}
	read(filepath.Join(sshDir, "config"), 0)
	slices.Sort(hosts)
	if hosts == nil {
		return []string{}
	}
	return hosts
}

// sshConfigLine separa una línea de ssh_config en su palabra clave y sus
// argumentos, con o sin `=` y quitando las comillas dobles.
func sshConfigLine(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil
	}
	end := strings.IndexAny(line, " \t=")
	if end < 0 {
		return line, nil
	}
	keyword := line[:end]
	rest := strings.TrimLeft(line[end:], " \t")
	if r, ok := strings.CutPrefix(rest, "="); ok {
		rest = r
	}
	var args []string
	var cur strings.Builder
	quoted, has := false, false
	for _, r := range rest {
		switch {
		case r == '"':
			quoted, has = !quoted, true
		case (r == ' ' || r == '\t') && !quoted:
			if has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		case r == '#' && !quoted && !has:
			return keyword, args
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		args = append(args, cur.String())
	}
	return keyword, args
}

// sshIncludeFiles resuelve un argumento de Include: `~` es el home, una ruta
// relativa es relativa a ~/.ssh, y admite comodines de archivo.
func sshIncludeFiles(pattern, home, sshDir string) []string {
	switch {
	case pattern == "~":
		pattern = home
	case strings.HasPrefix(pattern, "~/"):
		pattern = filepath.Join(home, pattern[2:])
	case !filepath.IsAbs(pattern):
		pattern = filepath.Join(sshDir, pattern)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	slices.Sort(matches)
	return matches
}
