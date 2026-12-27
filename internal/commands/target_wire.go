package commands

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Errores que cruzan la conexión con un target remoto (design.md decisión 4):
// viajan con su clase y se reconstruyen en el host, para que la capa de
// comandos los clasifique igual con errors.Is y errors.As que en la máquina
// actual.

// wireSentinels son los errores centinela que la capa de comandos clasifica.
// El nombre es el que viaja; no se renombra sin subir la versión del
// protocolo.
var wireSentinels = []struct {
	name string
	err  error
}{
	{"fs.not_exist", fs.ErrNotExist},
	{"fs.exist", fs.ErrExist},
	{"fs.permission", fs.ErrPermission},
	{"context.canceled", context.Canceled},
	{"context.deadline", context.DeadlineExceeded},
	{"docker.unavailable", local.ErrDockerUnavailable},
	{"docker.unsupported_engine", local.ErrDockerUnsupportedEngine},
	{"docker.image_missing", local.ErrDockerImageMissing},
	{"docker.compose_unavailable", local.ErrDockerComposeUnavailable},
	{"docker.pull_failed", local.ErrDockerPullFailed},
	{"docker.temporary_container_cleanup", local.ErrDockerTemporaryContainerCleanup},
	{"docker.no_exec", errNoDockerExec},
	{"git.incompatible", local.ErrGitIncompatible},
	{"git.revision_not_found", local.ErrGitRevisionNotFound},
	{"git.relay", local.ErrGitRelay},
	{"git.unavailable", local.ErrGitUnavailable},
	{"git.identity_missing", local.ErrMissingGitIdentity},
	{"identity.passphrase_required", local.ErrPassphraseRequired},
	{"plan.dir_exists", local.ErrDirExists},
	{"workspace.insecure_root", workspace.ErrInsecureRoot},
	{"workspace.dir_exists", workspace.ErrWorkspaceDirExists},
	{"workspace.link", workspace.ErrWorkspaceLink},
	{"workspace.relative_origin", workspace.ErrRelativeLocalOrigin},
	{"workspace.file_origin", workspace.ErrInvalidFileOrigin},
	{"workspace.origin_in_workspaces", errOriginInWorkspaces},
	{"checkout.symlink", workspace.ErrCheckoutSymlink},
	{"checkout.not_regular", workspace.ErrCheckoutNotRegular},
	{"checkout.not_dir", workspace.ErrCheckoutNotDir},
	{"checkout.too_large", workspace.ErrCheckoutTooLarge},
	{"experience.management_dir", errExperienceManagementDir},
}

// maxWireDepth acota la profundidad de una cadena de errores en el cable.
const maxWireDepth = 32

// wireError es un error serializado: un nodo de la cadena con su mensaje,
// su forma y, si es un centinela o lo contiene, sus clases.
type wireError struct {
	Kind    string   `json:"kind"`
	Message string   `json:"message,omitempty"`
	Classes []string `json:"classes,omitempty"`

	Cause *wireError   `json:"cause,omitempty"`
	Errs  []*wireError `json:"errs,omitempty"`

	// StepError.
	Index int             `json:"index,omitempty"`
	Step  json.RawMessage `json:"step,omitempty"`
	// RollbackError y CleanupError.
	Failures []wireFailure `json:"failures,omitempty"`
	// CommandError.
	Op       string `json:"op,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
	Output   string `json:"output,omitempty"`
	// *Error de los comandos.
	Code     string          `json:"code,omitempty"`
	Category ErrorCategory   `json:"category,omitempty"`
	Details  json.RawMessage `json:"details,omitempty"`
}

type wireFailure struct {
	Path string     `json:"path,omitempty"`
	Err  *wireError `json:"err,omitempty"`
}

const (
	wireSentinel = "sentinel"
	wireLeaf     = "leaf"
	wireWrap     = "wrap"
	wireJoin     = "join"
	wireStep     = "step"
	wireRollback = "rollback"
	wireCleanup  = "cleanup"
	wireCommand  = "command"
	wireCmdError = "error"
)

// encodeWireError convierte err en su forma serializable.
func encodeWireError(err error) *wireError {
	return encodeWireErrorDepth(err, 0)
}

func encodeWireErrorDepth(err error, depth int) *wireError {
	if err == nil {
		return nil
	}
	if depth >= maxWireDepth {
		return &wireError{Kind: wireLeaf, Message: err.Error(), Classes: wireClasses(err)}
	}
	for _, s := range wireSentinels {
		if err == s.err { //nolint:errorlint // identidad exacta del centinela
			return &wireError{Kind: wireSentinel, Classes: []string{s.name}}
		}
	}
	next := func(e error) *wireError { return encodeWireErrorDepth(e, depth+1) }
	failures := func(fs []local.RollbackFailure) []wireFailure {
		out := make([]wireFailure, 0, len(fs))
		for _, f := range fs {
			out = append(out, wireFailure{Path: f.Path, Err: next(f.Err)})
		}
		return out
	}
	switch e := err.(type) {
	case *local.StepError:
		w := &wireError{Kind: wireStep, Index: e.Index, Cause: next(e.Err)}
		if e.Step != nil {
			if raw, merr := plan.MarshalStep(e.Step); merr == nil {
				w.Step = raw
			}
		}
		return w
	case *local.RollbackError:
		return &wireError{Kind: wireRollback, Cause: next(e.Cause), Failures: failures(e.Failures)}
	case *local.CleanupError:
		return &wireError{Kind: wireCleanup, Failures: failures(e.Failures)}
	case *local.CommandError:
		return &wireError{Kind: wireCommand, Op: e.Op, ExitCode: e.ExitCode, Output: e.Output, Cause: next(e.Err)}
	case *Error:
		w := &wireError{Kind: wireCmdError, Code: e.Code, Message: e.Message, Category: e.Category, Cause: next(e.Cause)}
		if e.Details != nil {
			if raw, merr := json.Marshal(e.Details); merr == nil {
				w.Details = raw
			}
		}
		return w
	}
	switch u := err.(type) {
	case interface{ Unwrap() []error }:
		w := &wireError{Kind: wireJoin, Message: err.Error()}
		for _, inner := range u.Unwrap() {
			w.Errs = append(w.Errs, next(inner))
		}
		return w
	case interface{ Unwrap() error }:
		if inner := u.Unwrap(); inner != nil {
			return &wireError{Kind: wireWrap, Message: err.Error(), Cause: next(inner), Classes: ownClasses(err, inner)}
		}
	}
	return &wireError{Kind: wireLeaf, Message: err.Error(), Classes: wireClasses(err)}
}

// wireClasses devuelve las clases que err satisface con errors.Is (por
// ejemplo, un syscall.Errno que es fs.ErrNotExist).
func wireClasses(err error) []string {
	var out []string
	for _, s := range wireSentinels {
		if errors.Is(err, s.err) {
			out = append(out, s.name)
		}
	}
	return out
}

// ownClasses devuelve las clases que err satisface por su propio método Is,
// y no por lo que envuelve.
func ownClasses(err, inner error) []string {
	if _, ok := err.(interface{ Is(error) bool }); !ok {
		return nil
	}
	var out []string
	for _, s := range wireSentinels {
		if errors.Is(err, s.err) && !errors.Is(inner, s.err) {
			out = append(out, s.name)
		}
	}
	return out
}

// decodeWireError reconstruye el error en el host.
func decodeWireError(w *wireError) error {
	if w == nil {
		return nil
	}
	failures := func(in []wireFailure) []local.RollbackFailure {
		out := make([]local.RollbackFailure, 0, len(in))
		for _, f := range in {
			out = append(out, local.RollbackFailure{Path: f.Path, Err: decodeWireError(f.Err)})
		}
		return out
	}
	switch w.Kind {
	case wireSentinel:
		if len(w.Classes) == 1 {
			if s := sentinelByName(w.Classes[0]); s != nil {
				return s
			}
		}
		return &classedError{msg: "error del target de clase desconocida", classes: classErrors(w.Classes)}
	case wireStep:
		e := &local.StepError{Index: w.Index, Err: decodeWireError(w.Cause)}
		if len(w.Step) > 0 {
			if step, err := plan.UnmarshalStep(w.Step); err == nil {
				e.Step = step
			}
		}
		return e
	case wireRollback:
		return &local.RollbackError{Cause: decodeWireError(w.Cause), Failures: failures(w.Failures)}
	case wireCleanup:
		return &local.CleanupError{Failures: failures(w.Failures)}
	case wireCommand:
		return &local.CommandError{Op: w.Op, ExitCode: w.ExitCode, Output: w.Output, Err: decodeWireError(w.Cause)}
	case wireCmdError:
		e := &Error{Code: w.Code, Message: w.Message, Category: w.Category, Cause: decodeWireError(w.Cause)}
		if len(w.Details) > 0 {
			e.Details = w.Details
		}
		return e
	case wireJoin:
		errs := make([]error, 0, len(w.Errs))
		for _, inner := range w.Errs {
			errs = append(errs, decodeWireError(inner))
		}
		return &joinedError{msg: w.Message, errs: errs}
	case wireWrap:
		return &wrappedError{msg: w.Message, cause: decodeWireError(w.Cause), classes: classErrors(w.Classes)}
	default:
		return &classedError{msg: w.Message, classes: classErrors(w.Classes)}
	}
}

func sentinelByName(name string) error {
	for _, s := range wireSentinels {
		if s.name == name {
			return s.err
		}
	}
	return nil
}

func classErrors(names []string) []error {
	var out []error
	for _, n := range names {
		if s := sentinelByName(n); s != nil {
			out = append(out, s)
		}
	}
	return out
}

// classedError es un error del target sin forma propia: conserva el mensaje
// y las clases.
type classedError struct {
	msg     string
	classes []error
}

func (e *classedError) Error() string { return e.msg }

func (e *classedError) Is(target error) bool {
	for _, c := range e.classes {
		if c == target { //nolint:errorlint // comparación con el centinela
			return true
		}
	}
	return false
}

// wrappedError es un error del target que envolvía otro (fmt.Errorf con %w).
type wrappedError struct {
	msg     string
	cause   error
	classes []error
}

func (e *wrappedError) Error() string { return e.msg }
func (e *wrappedError) Unwrap() error { return e.cause }

func (e *wrappedError) Is(target error) bool {
	for _, c := range e.classes {
		if c == target { //nolint:errorlint // comparación con el centinela
			return true
		}
	}
	return false
}

// joinedError es un error del target que envolvía varios (errors.Join).
type joinedError struct {
	msg  string
	errs []error
}

func (e *joinedError) Error() string   { return e.msg }
func (e *joinedError) Unwrap() []error { return e.errs }
