package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Installation es lo observado de un agente o del runtime de Node en el
// target: las versiones que hay en su carpeta y cuál está activa.
type Installation struct {
	// Releases son los números de las carpetas de versiones, en orden.
	Releases []int
	// Current es el número de la versión activa, o 0 si no está instalado.
	Current int
	// Version es la versión activa, o vacía si no está instalado.
	Version string
}

// Installed dice si hay una versión activa.
func (i Installation) Installed() bool { return i.Current > 0 }

// Next devuelve el número de la siguiente versión: uno más que la mayor.
func (i Installation) Next() int {
	if len(i.Releases) == 0 {
		return 1
	}
	return slices.Max(i.Releases) + 1
}

// ObserveAgent lee la carpeta de un agente sin modificar nada: sus versiones,
// el enlace current y el .yoby-version de la activa. Un current roto o que no
// apunta a una versión cuenta como no instalado.
func ObserveAgent(l Layout, id string) (Installation, error) {
	releases, err := numberedDirs(l.ReleasesDir(id))
	if err != nil {
		return Installation{}, err
	}
	inst := Installation{Releases: releases}
	target, err := os.Readlink(l.Current(id))
	if errors.Is(err, os.ErrNotExist) {
		return inst, nil
	}
	if err != nil {
		return Installation{}, err
	}
	n, ok := releaseNumber(strings.TrimPrefix(target, "releases/"))
	if !ok || !strings.HasPrefix(target, "releases/") || !slices.Contains(releases, n) {
		return inst, nil
	}
	data, err := os.ReadFile(filepath.Join(l.ReleaseDir(id, n), VersionFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return inst, nil
		}
		return Installation{}, err
	}
	inst.Current = n
	inst.Version = strings.TrimSpace(string(data))
	if inst.Version == "" {
		inst.Version = UnknownVersion
	}
	return inst, nil
}

// ObserveNode lee la carpeta del runtime de Node: sus instalaciones y la
// activa, según el enlace current (<n>/installs/node/<versión>).
func ObserveNode(l Layout) (Installation, error) {
	releases, err := numberedDirs(l.NodeDir())
	if err != nil {
		return Installation{}, err
	}
	inst := Installation{Releases: releases}
	target, err := os.Readlink(l.NodeCurrent())
	if errors.Is(err, os.ErrNotExist) {
		return inst, nil
	}
	if err != nil {
		return Installation{}, err
	}
	parts := strings.Split(target, "/")
	if len(parts) != 4 || parts[1] != "installs" || parts[2] != NodeID || !IsNodeVersion(parts[3]) {
		return inst, nil
	}
	n, ok := releaseNumber(parts[0])
	if !ok || !slices.Contains(releases, n) {
		return inst, nil
	}
	if info, err := os.Stat(filepath.Join(l.NodeRelease(n), "installs", NodeID, parts[3])); err != nil || !info.IsDir() {
		return inst, nil
	}
	inst.Current = n
	inst.Version = parts[3]
	return inst, nil
}

// ReadVersionOutput lee la salida de `--version` que dejó AgentVersionStep en
// una versión nueva y devuelve la versión (ParseVersion).
func ReadVersionOutput(l Layout, id string, n int) (string, error) {
	data, err := os.ReadFile(filepath.Join(l.ReleaseDir(id, n), versionOutputFile))
	if err != nil {
		return "", err
	}
	return ParseVersion(string(data)), nil
}

// ReadNodeVersion devuelve la versión que instaló mise en una instalación de
// Node nueva: la única carpeta con forma de versión en installs/node/.
func ReadNodeVersion(l Layout, n int) (string, error) {
	entries, err := os.ReadDir(filepath.Join(l.NodeRelease(n), "installs", NodeID))
	if err != nil {
		return "", err
	}
	var found []string
	for _, e := range entries {
		if e.IsDir() && IsNodeVersion(e.Name()) {
			found = append(found, e.Name())
		}
	}
	if len(found) != 1 {
		return "", errors.New("mise no dejó exactamente una versión de Node en " + filepath.Join(l.NodeRelease(n), "installs", NodeID))
	}
	return found[0], nil
}

// numberedDirs devuelve, en orden, los números de las carpetas de dir cuyo
// nombre es un entero positivo. Una carpeta que no existe no tiene ninguna.
func numberedDirs(dir string) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []int
	for _, e := range entries {
		if n, ok := releaseNumber(e.Name()); ok && e.IsDir() {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

func releaseNumber(name string) (int, bool) {
	n, err := strconv.Atoi(name)
	if err != nil || n <= 0 || strconv.Itoa(n) != name {
		return 0, false
	}
	return n, true
}
