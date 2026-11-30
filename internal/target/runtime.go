package target

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
)

// Versiones y checksums del runtime del target fijados por esta versión de yoby (ADR-0012).
// - Node v26.13.1 (LTS Lithium, 2026-11-10): checksums de https://nodejs.org/dist/v26.13.1/SHASUMS256.txt
// - @devcontainers/cli 0.91.0 (sin dependencies en package.json): integridad dist.integrity del registro npm.
const (
	PinnedNodeVersion = "26.13.1"
	PinnedCLIVersion  = "0.91.0"
)

// RuntimeArtifact describe un tarball descargable y verificable del runtime.
type RuntimeArtifact struct {
	Version  string
	URL      string
	Checksum string
	Filename string
}

// RuntimeSpec define las versiones, URLs y checksums del runtime del target.
type RuntimeSpec struct {
	NodeVersion string
	NodeByArch  map[string]RuntimeArtifact
	CLI         RuntimeArtifact
}

// DefaultRuntimeSpec devuelve la especificación del runtime fijada por esta versión de yoby.
func DefaultRuntimeSpec() RuntimeSpec {
	return RuntimeSpec{
		NodeVersion: PinnedNodeVersion,
		NodeByArch: map[string]RuntimeArtifact{
			"x64": {
				Version:  PinnedNodeVersion,
				URL:      "https://nodejs.org/dist/v26.13.1/node-v26.13.1-linux-x64.tar.gz",
				Checksum: "sha256:518674de2b621728a5e4486f5fb3b7d2900bb3cc4aa97969edaa463db99f9778",
				Filename: "node-v26.13.1-linux-x64.tar.gz",
			},
			"arm64": {
				Version:  PinnedNodeVersion,
				URL:      "https://nodejs.org/dist/v26.13.1/node-v26.13.1-linux-arm64.tar.gz",
				Checksum: "sha256:80a330b35415382878df18d41afbd106ea89bfb3be0087d6608e289a14c5cc7d",
				Filename: "node-v26.13.1-linux-arm64.tar.gz",
			},
		},
		CLI: RuntimeArtifact{
			Version:  PinnedCLIVersion,
			URL:      "https://registry.npmjs.org/@devcontainers/cli/-/cli-0.91.0.tgz",
			Checksum: "sha512-KrrvqwpODvEakJhoXweaAkoMG3+NZilboT4e4SQTf6dxVXLeiyLDKupnEtUMaVe1FJXHO4Yme7TTjqxskSOucg==",
			Filename: "devcontainers-cli-0.91.0.tgz",
		},
	}
}

// UnsupportedArchError indica que la arquitectura del target no está entre las soportadas.
type UnsupportedArchError struct {
	Arch      string
	Supported []string
}

func (e *UnsupportedArchError) Error() string {
	return fmt.Sprintf("arquitectura %q no soportada para el runtime del target (arquitecturas soportadas: %s)", e.Arch, strings.Join(e.Supported, ", "))
}

// NormalizeRuntimeArch traduce nombres de arquitectura de Go (amd64, arm64) o de
// uname -m (x86_64, aarch64) a la convención de Node para Linux (x64, arm64).
func NormalizeRuntimeArch(raw string) (string, error) {
	switch strings.TrimSpace(raw) {
	case "amd64", "x86_64", "x64":
		return "x64", nil
	case "arm64", "aarch64":
		return "arm64", nil
	default:
		return "", &UnsupportedArchError{
			Arch:      raw,
			Supported: []string{"x86_64 (amd64)", "aarch64 (arm64)"},
		}
	}
}

// RuntimePaths agrupa las rutas del runtime fijado dentro de <raíz>/user/runtime/.
type RuntimePaths struct {
	RuntimeDir string
	NodeDir    string
	NodeBin    string
	CLIDir     string
	CLIScript  string
}

// RuntimeState representa qué partes del runtime fijado ya existen en el target.
type RuntimeState struct {
	NodeInstalled bool
	CLIInstalled  bool
}

// Installed informa si tanto Node como el CLI de devcontainer fijados están instalados.
func (s RuntimeState) Installed() bool {
	return s.NodeInstalled && s.CLIInstalled
}

// ResolveRuntimePaths valida la arquitectura contra spec y calcula las rutas
// definitivas de Node y del CLI de devcontainer bajo <rootDir>/user/runtime/.
func ResolveRuntimePaths(rootDir, rawArch string, spec RuntimeSpec) (RuntimePaths, RuntimeArtifact, error) {
	arch, err := NormalizeRuntimeArch(rawArch)
	if err != nil {
		return RuntimePaths{}, RuntimeArtifact{}, err
	}
	nodeArt, ok := spec.NodeByArch[arch]
	if !ok {
		return RuntimePaths{}, RuntimeArtifact{}, &UnsupportedArchError{
			Arch:      rawArch,
			Supported: []string{"x86_64 (amd64)", "aarch64 (arm64)"},
		}
	}

	runtimeDir := filepath.Join(filepath.Clean(rootDir), "user", "runtime")
	nodeDir := filepath.Join(runtimeDir, fmt.Sprintf("node-v%s-linux-%s", spec.NodeVersion, arch))
	cliDir := filepath.Join(runtimeDir, fmt.Sprintf("devcontainer-cli-%s", spec.CLI.Version))

	return RuntimePaths{
		RuntimeDir: runtimeDir,
		NodeDir:    nodeDir,
		NodeBin:    filepath.Join(nodeDir, "bin", "node"),
		CLIDir:     cliDir,
		CLIScript:  filepath.Join(cliDir, "package", "devcontainer.js"),
	}, nodeArt, nil
}

// ObserveRuntime inspecciona en disco si Node y el CLI fijados ya están instalados.
func ObserveRuntime(paths RuntimePaths) RuntimeState {
	return RuntimeState{
		NodeInstalled: isRegularFile(paths.NodeBin),
		CLIInstalled:  isRegularFile(paths.CLIScript),
	}
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// PlanRuntimeInstall devuelve los pasos necesarios para instalar las piezas
// faltantes del runtime fijado en <raíz>/user/runtime/, sin tocar versiones existentes.
// Devuelve needsInstall=false y nil si el runtime fijado ya está completo.
func PlanRuntimeInstall(paths RuntimePaths, state RuntimeState, spec RuntimeSpec, nodeArtifact RuntimeArtifact, cacheDir string) ([]plan.Step, bool) {
	if state.Installed() {
		return nil, false
	}

	var steps []plan.Step
	steps = append(steps, plan.MkdirStep{Path: paths.RuntimeDir, Perm: 0o755})

	if !state.NodeInstalled {
		steps = append(steps, plan.RuntimeInstallStep{
			Name:            "node",
			URL:             nodeArtifact.URL,
			Checksum:        nodeArtifact.Checksum,
			CacheFile:       filepath.Join(cacheDir, nodeArtifact.Filename),
			DestDir:         paths.NodeDir,
			StripComponents: 1,
			VerifyCmd:       []string{paths.NodeBin, "--version"},
			ExpectedVersion: "v" + spec.NodeVersion,
		})
	}

	if !state.CLIInstalled {
		steps = append(steps, plan.RuntimeInstallStep{
			Name:            "devcontainer-cli",
			URL:             spec.CLI.URL,
			Checksum:        spec.CLI.Checksum,
			CacheFile:       filepath.Join(cacheDir, spec.CLI.Filename),
			DestDir:         paths.CLIDir,
			StripComponents: 0,
			VerifyCmd:       []string{paths.NodeBin, paths.CLIScript, "--version"},
			ExpectedVersion: spec.CLI.Version,
		})
	}

	return steps, true
}
