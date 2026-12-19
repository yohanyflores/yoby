package commands

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

// Subcomandos ocultos que ejecuta la copia de yoby en un target remoto
// (ADR-0023). No aparecen en la ayuda: solo los usa el host por SSH.
const (
	// TargetServeHiddenSubcommand atiende el protocolo por la entrada y la
	// salida estándar.
	TargetServeHiddenSubcommand = "__target-serve"
	// TargetAttachHiddenSubcommand aplica un único AttachStep, recibido en
	// JSON codificado en base64url (design.md, «attach remoto»).
	TargetAttachHiddenSubcommand = "__target-attach"
)

// ServeTarget atiende el protocolo del target con el puerto de esta máquina
// hasta que termina la entrada.
func ServeTarget(ctx context.Context, in io.Reader, out io.Writer) error {
	port, err := connectLocalTarget(defaultOpenDeps().localTarget())
	if err != nil {
		return err
	}
	fingerprint, err := executableFingerprint()
	if err != nil {
		return err
	}
	s := newTargetServer(port, filepath.Join(port.Info().Home, serverLogRel))
	return serveTargetProcess(ctx, in, out, s, fingerprint)
}

// executableFingerprint es el SHA-256 del ejecutable en curso: el saludo lo
// informa y el host lo compara con el de su copia.
func executableFingerprint() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", WrapError(CategoryGeneral, "target.binary_mismatch",
			fmt.Sprintf("no se pudo ubicar el ejecutable de yoby: %v", err), err)
	}
	fp, err := remote.FileFingerprint(path)
	if err != nil {
		return "", WrapError(CategoryGeneral, "target.binary_mismatch", err.Error(), err)
	}
	return fp, nil
}

// TargetAttach aplica en esta máquina el AttachStep codificado en encoded.
// Cualquier otro paso se rechaza.
func TargetAttach(ctx context.Context, encoded string) error {
	return targetAttach(ctx, encoded, defaultOpenDeps().hostApplier)
}

// encodeAttachStep codifica el paso como lo recibe TargetAttach.
func encodeAttachStep(step plan.AttachStep) (string, error) {
	data, err := plan.MarshalStep(step)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func targetAttach(ctx context.Context, encoded string, applier planApplier) error {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return WrapError(CategoryUsage, "target.attach_invalid", "el paso de attach no está en base64url", err)
	}
	step, err := plan.UnmarshalStep(data)
	if err != nil {
		return WrapError(CategoryUsage, "target.attach_invalid", fmt.Sprintf("el paso de attach es inválido: %v", err), err)
	}
	attach, ok := step.(plan.AttachStep)
	if !ok {
		return NewError(CategoryUsage, "target.attach_invalid",
			fmt.Sprintf("se esperaba un paso attach y llegó %s", step.Kind()))
	}
	if err := applier.Apply(ctx, plan.Plan{Steps: []plan.Step{attach}}); err != nil {
		return WrapError(CategoryGeneral, "workspace.attach_failed", formatWorkspaceApplyError(err), err)
	}
	return nil
}
