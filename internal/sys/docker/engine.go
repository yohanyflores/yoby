package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrUnsupportedEngine indica un Docker que yoby no soporta: en modo
// rootless, o Podman detrás de la CLI de Docker (design.md decisión 10).
var ErrUnsupportedEngine = errors.New("motor de Docker no soportado")

// Formatos que lee CheckEngine. Fuentes:
//   - rootless: el daemon agrega "name=rootless" a SecurityOptions de
//     `GET /info` (changelog de la API de moby, docs/api/version-history.md,
//     y docs.docker.com/engine/security/rootless). Podman 5 hace lo mismo en
//     su API compatible cuando corre sin root (pkg/api/handlers/compat/info.go).
//   - Podman: su `GET /version` compatible lista el componente "Podman
//     Engine" (pkg/api/handlers/compat/version.go); Docker lista "Engine",
//     "containerd", "runc" y "docker-init". `docker info` de Podman no nombra
//     el motor.
const (
	securityOptionsFormat = "{{json .SecurityOptions}}"
	componentsFormat      = "{{json .Server.Components}}"
	podmanComponent       = "Podman Engine"
)

// CheckEngine rechaza con ErrUnsupportedEngine un Docker en modo rootless o
// Podman. Supone que el daemon responde (CheckAvailable).
func CheckEngine(ctx context.Context) error {
	out, stderr, err := runDocker(ctx, "info", "--format", securityOptionsFormat)
	if err != nil {
		return dockerQueryError(ctx, "docker info", stderr, err)
	}
	rootless, err := RootlessFromSecurityOptions(out)
	if err != nil {
		return err
	}
	if rootless {
		return fmt.Errorf("%w: Docker corre en modo rootless; yoby necesita el daemon de Docker con root", ErrUnsupportedEngine)
	}
	out, stderr, err = runDocker(ctx, "version", "--format", componentsFormat)
	if err != nil {
		return dockerQueryError(ctx, "docker version", stderr, err)
	}
	podman, err := PodmanFromComponents(out)
	if err != nil {
		return err
	}
	if podman {
		return fmt.Errorf("%w: el motor es Podman; yoby necesita Docker", ErrUnsupportedEngine)
	}
	return nil
}

// podmanCLIFormat es un campo que solo tiene `podman info`: Info.Host
// (*HostInfo) con su Arch, en libpod/define/info.go; la documentación de
// podman-info lista las plantillas {{.Host.…}}. El `docker info` de Docker no
// tiene el campo Host y la plantilla falla.
const podmanCLIFormat = "{{.Host.Arch}}"

// podmanCLI dice si la CLI docker es en realidad Podman (podman-docker), que
// no necesita un daemon para responder `info`. Sin identificación positiva,
// devuelve false.
func podmanCLI(ctx context.Context) bool {
	out, _, err := runDocker(ctx, "info", "--format", podmanCLIFormat)
	return err == nil && strings.TrimSpace(out) != ""
}

func dockerQueryError(ctx context.Context, what, stderr string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", what, ctx.Err())
	}
	if d := strings.TrimSpace(stderr); d != "" {
		return fmt.Errorf("%s: %s", what, d)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// RootlessFromSecurityOptions interpreta `docker info --format
// '{{json .SecurityOptions}}'`: cada opción es "name=<n>[,clave=valor…]".
func RootlessFromSecurityOptions(out string) (bool, error) {
	var opts []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &opts); err != nil {
		return false, fmt.Errorf("docker info: opciones de seguridad ilegibles %q: %w", strings.TrimSpace(out), err)
	}
	for _, o := range opts {
		name, _, _ := strings.Cut(o, ",")
		if name == "name=rootless" {
			return true, nil
		}
	}
	return false, nil
}

// PodmanFromComponents interpreta `docker version --format
// '{{json .Server.Components}}'`. Un servidor sin componentes ("null") no es
// Podman.
func PodmanFromComponents(out string) (bool, error) {
	var comps []struct {
		Name string `json:"Name"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &comps); err != nil {
		return false, fmt.Errorf("docker version: componentes ilegibles %q: %w", strings.TrimSpace(out), err)
	}
	for _, c := range comps {
		if c.Name == podmanComponent {
			return true, nil
		}
	}
	return false, nil
}
