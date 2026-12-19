package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// errPort devuelve en Apply el error que se le pide.
type errPort struct {
	localTarget
	next *error
}

func (p errPort) Apply(context.Context, plan.Plan) error { return *p.next }

// errorShapes son las formas en que un centinela llega a los comandos.
func errorShapes(sentinel error) map[string]error {
	step := plan.MkdirStep{Path: "/r/workspaces/ws", Perm: 0o700}
	wrapped := fmt.Errorf("al preparar %s: %w", "/r", sentinel)
	stepErr := &local.StepError{Index: workspace.LayersApplyStep, Step: step, Err: wrapped}
	return map[string]error{
		"centinela": sentinel,
		"envuelto":  wrapped,
		"paso":      stepErr,
		"reversión": &local.RollbackError{Cause: stepErr, Failures: []local.RollbackFailure{
			{Path: "/r/x", Err: errors.New("no se pudo borrar")}, {Err: sentinel}}},
		"comando": &local.CommandError{Op: "docker pull", ExitCode: 1, Output: "l1\nl2\nerror final\n", Err: wrapped},
		"unidos":  errors.Join(errors.New("primero"), wrapped),
		"comandos": WrapError(CategoryGeneral, "workspace.lock_failed", "no se pudo tomar el lock",
			fmt.Errorf("flock: %w", sentinel)),
	}
}

// commandsView es lo que la capa de comandos hace con un error del puerto:
// los códigos y mensajes de cada mapeo, en texto y en JSON.
func commandsView(t *testing.T, err error) map[string]string {
	t.Helper()
	ws, _ := catalog.ParseID("ws")
	img := experience.Image{Ref: "ghcr.io/yoby/exp:1"}
	out := map[string]string{"texto": err.Error()}
	mapped := map[string]error{
		"open":        mapTargetApplyError(err),
		"imagen":      mapImageError(err, img),
		"descarga":    mapPullError(err, img),
		"capas":       mapLayersError(err, ws, catalog.Project{}),
		"contenedor":  mapContainerLookupError(err),
		"experiencia": mapWorkspaceImageError(ws, img.Ref, err, ""), // lote de experience
	}
	for name, m := range mapped {
		cmdErr, ok := AsError(m)
		if !ok {
			t.Fatalf("%s: no es un *Error: %v", name, m)
		}
		data, jerr := json.Marshal(ErrorEnvelope{Error: cmdErr})
		if jerr != nil {
			t.Fatal(jerr)
		}
		out[name+".texto"] = m.Error()
		out[name+".json"] = string(data)
	}
	out["agentes"] = agentDiagnostic(err) // lote de agent install
	out["paso"] = describeFailedStep(err, "preparar el workspace")
	out["apply"] = formatWorkspaceApplyError(err)
	if cmdErr, ok := AsError(err); ok {
		data, _ := json.Marshal(ErrorEnvelope{Error: cmdErr})
		out["propio.json"] = string(data)
		out["propio.categoría"] = string(cmdErr.Category)
	}
	for _, s := range wireSentinels {
		out["is."+s.name] = fmt.Sprint(errors.Is(err, s.err))
	}
	var (
		stepErr  *local.StepError
		rbErr    *local.RollbackError
		cleanErr *local.CleanupError
		cmdErr   *local.CommandError
	)
	out["as.paso"] = fmt.Sprint(errors.As(err, &stepErr))
	out["as.reversión"] = fmt.Sprint(errors.As(err, &rbErr))
	out["as.limpieza"] = fmt.Sprint(errors.As(err, &cleanErr))
	out["as.comando"] = fmt.Sprint(errors.As(err, &cmdErr))
	return out
}

// Cada centinela que mapean los comandos da el mismo código y el mismo
// mensaje con el puerto local y con el remoto, en texto, en JSON y en los
// lotes de experiencia y de agentes.
func TestTargetErrorsSameInBothPorts(t *testing.T) {
	var next error
	ep := errPort{next: &next}
	rt := connectRemote(t, ep).port
	for _, s := range wireSentinels {
		for shape, err := range errorShapes(s.err) {
			t.Run(s.name+"/"+shape, func(t *testing.T) {
				next = err
				localErr := ep.Apply(context.Background(), plan.Plan{})
				remoteErr := rt.Apply(context.Background(), plan.Plan{})
				if remoteErr == nil {
					t.Fatal("el puerto remoto no devolvió el error")
				}
				want, got := commandsView(t, localErr), commandsView(t, remoteErr)
				for k, w := range want {
					if got[k] != w {
						t.Errorf("%s:\n local  = %s\n remoto = %s", k, w, got[k])
					}
				}
			})
		}
	}
}

// Los errores del sistema que no son centinelas (un syscall.Errno dentro de
// un *fs.PathError) conservan su clase, y un CleanupError sigue siendo un
// aviso.
func TestTargetErrorsSystemAndCleanup(t *testing.T) {
	var next error
	ep := errPort{next: &next}
	rt := connectRemote(t, ep).port

	_, statErr := os.Stat(filepath.Join(t.TempDir(), "falta"))
	next = &local.StepError{Index: 0, Step: plan.RemoveStep{Path: "/x"}, Err: statErr}
	got := rt.Apply(context.Background(), plan.Plan{})
	if !errors.Is(got, os.ErrNotExist) || got.Error() != next.Error() {
		t.Fatalf("Errno: %v (no existe: %v), esperaba %v", got, errors.Is(got, os.ErrNotExist), next)
	}

	next = &local.CleanupError{Failures: []local.RollbackFailure{{Path: "/tmp/ssh", Err: errors.New("ocupado")}}}
	got = rt.Apply(context.Background(), plan.Plan{})
	var cleanErr *local.CleanupError
	if !errors.As(got, &cleanErr) || got.Error() != next.Error() {
		t.Fatalf("CleanupError: %v", got)
	}

	// Un *Error de los comandos (el candado ocupado) conserva código,
	// categoría y mensaje.
	next = NewError(CategoryGeneral, "workspace.busy", `el workspace "yoby-ws" está ocupado por otra ejecución`)
	got = rt.Apply(context.Background(), plan.Plan{})
	if !isCode(got, "workspace.busy") || got.Error() != next.Error() || CategoryOf(got) != CategoryGeneral {
		t.Fatalf("*Error: %v", got)
	}
}

// Una cadena más profunda que el tope del cable llega con su mensaje y sus
// clases.
func TestTargetErrorsDeepChain(t *testing.T) {
	err := error(local.ErrDockerUnavailable)
	for i := 0; i < maxWireDepth+10; i++ {
		err = fmt.Errorf("nivel %d: %w", i, err)
	}
	got := decodeWireError(encodeWireError(err))
	if got.Error() != err.Error() || !errors.Is(got, local.ErrDockerUnavailable) {
		t.Fatalf("cadena profunda: %v", got)
	}
}

// Los fallos del arranque llegan con su código.
func TestMapBootstrapError(t *testing.T) {
	for kind, code := range map[error]string{
		remote.ErrSSHFailed:       "target.ssh_failed",
		remote.ErrArchUnsupported: "target.arch_unsupported",
		remote.ErrRootConflict:    "target.root_conflict",
		remote.ErrBinaryMismatch:  "target.binary_mismatch",
	} {
		err := mapBootstrapError(&remote.Error{Kind: kind, Message: "detalle", Diagnostic: "ssh: algo"})
		if !isCode(err, code) || !strings.Contains(err.Error(), "detalle") || !strings.Contains(err.Error(), "ssh: algo") {
			t.Errorf("%v: %v", kind, err)
		}
	}
	if err := mapBootstrapError(errors.New("ssh no está instalado")); !isCode(err, "target.ssh_failed") {
		t.Errorf("error sin clase: %v", err)
	}
}
