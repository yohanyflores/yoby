package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// Nombres de las comprobaciones de `yoby target check`, en su orden.
const (
	TargetCheckConnection = "conexión"
	TargetCheckDocker     = "docker"
	TargetCheckCompose    = "compose"
	TargetCheckGit        = "git"
)

// Estados de una comprobación de `yoby target check`.
const (
	TargetCheckOK      = "ok"
	TargetCheckFailed  = "failed"
	TargetCheckSkipped = "skipped"
)

// TargetCheckOptions son los parámetros de `yoby target check <id>`.
type TargetCheckOptions struct {
	ID string
}

// TargetCheckItem es una comprobación: pasó, falló (con el código y el
// mensaje de su error) o no se comprobó.
type TargetCheckItem struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// TargetCheckResult es el resultado de `yoby target check`. Si alguna
// comprobación falla, el error lo lleva también en sus detalles.
type TargetCheckResult struct {
	ID     string            `json:"id"`
	Checks []TargetCheckItem `json:"checks"`
}

func (r TargetCheckResult) Text() string {
	return fmt.Sprintf("El target %s tiene lo que yoby necesita:\n%s", r.ID, r.summary())
}

// summary es una línea por comprobación; el mensaje de una que falló sigue,
// sangrado, en las líneas siguientes.
func (r TargetCheckResult) summary() string {
	var b strings.Builder
	for i, c := range r.Checks {
		if i > 0 {
			b.WriteString("\n")
		}
		switch c.Status {
		case TargetCheckOK:
			fmt.Fprintf(&b, "  %-9s pasó", c.Name)
		case TargetCheckFailed:
			fmt.Fprintf(&b, "  %-9s falló: %s", c.Name, strings.ReplaceAll(c.Message, "\n", "\n    "))
		default:
			fmt.Fprintf(&b, "  %-9s sin comprobar", c.Name)
		}
	}
	return b.String()
}

// Failed dice si alguna comprobación falló.
func (r TargetCheckResult) Failed() bool {
	for _, c := range r.Checks {
		if c.Status == TargetCheckFailed {
			return true
		}
	}
	return false
}

// TargetCheck comprueba, en orden, la conexión con el target, su Docker, el
// plugin de compose y git, sin modificar nada salvo la copia del binario en
// un target remoto. Si algo falla, devuelve también el error, con las
// comprobaciones en sus detalles y el resumen en el mensaje.
func TargetCheck(ctx context.Context, opts TargetCheckOptions) (TargetCheckResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TargetCheckResult, error) {
		return targetCheckAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func targetCheckAt(ctx context.Context, catalogDir, localFile string, opts TargetCheckOptions, deps lifecycleDeps) (TargetCheckResult, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return TargetCheckResult{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return TargetCheckResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if opts.ID == "" {
		return TargetCheckResult{}, NewError(CategoryGeneral, "target.not_found", "indica el target que se prueba")
	}
	id, resolved, err := resolveTargetFlag(cat, localCfg, opts.ID)
	if err != nil {
		return TargetCheckResult{}, err
	}

	res := TargetCheckResult{ID: id.String(), Checks: []TargetCheckItem{
		{Name: TargetCheckConnection, Status: TargetCheckSkipped},
		{Name: TargetCheckDocker, Status: TargetCheckSkipped},
		{Name: TargetCheckCompose, Status: TargetCheckSkipped},
		{Name: TargetCheckGit, Status: TargetCheckSkipped},
	}}
	fail := func(i int, err error) {
		e, ok := AsError(err)
		if !ok {
			e = WrapError(CategoryGeneral, "target.check_failed", err.Error(), err)
		}
		res.Checks[i] = TargetCheckItem{Name: res.Checks[i].Name, Status: TargetCheckFailed, Code: e.Code, Message: e.Message}
	}
	pass := func(i int) { res.Checks[i].Status = TargetCheckOK }
	// cut atribuye un corte de la conexión a `conexión` y deja sin comprobar
	// la comprobación en curso y las que faltan.
	cut := func(i int, err error) bool {
		transport := findTransport(err)
		if transport == nil {
			return false
		}
		fail(0, transport)
		for j := i; j < len(res.Checks); j++ {
			res.Checks[j] = TargetCheckItem{Name: res.Checks[j].Name, Status: TargetCheckSkipped}
		}
		return true
	}

	port, _, err := deps.connect(withConnectTimeout(ctx, listConnectTimeout), resolved, deps.open.localTarget())
	if err != nil {
		fail(0, err)
		return res, targetCheckError(res)
	}
	defer port.Close()
	pass(0)

	dockerOK := false
	if err := port.DockerCheck(ctx); err != nil {
		if cut(1, err) {
			return res, targetCheckError(res)
		}
		fail(1, mapContainerLookupError(err))
	} else {
		pass(1)
		dockerOK = true
	}
	if dockerOK {
		if err := port.DockerCheckCompose(ctx); err != nil {
			if cut(2, err) {
				return res, targetCheckError(res)
			}
			fail(2, mapComposeError(err))
		} else {
			pass(2)
		}
	}
	if err := port.GitCheck(ctx); err != nil {
		if cut(3, err) {
			return res, targetCheckError(res)
		}
		fail(3, WrapError(CategoryGeneral, "git.unavailable", err.Error(), err))
	} else {
		pass(3)
	}
	if res.Failed() {
		return res, targetCheckError(res)
	}
	return res, nil
}

// mapComposeError clasifica un fallo del plugin de compose como `yoby open`.
func mapComposeError(err error) error {
	switch {
	case errors.Is(err, local.ErrDockerUnavailable):
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	case errors.Is(err, local.ErrDockerComposeUnavailable):
		return WrapError(CategoryGeneral, "docker.compose_unavailable", err.Error(), err)
	}
	return WrapError(CategoryGeneral, "docker.error", err.Error(), err)
}

// targetCheckError es el error de una prueba que falló: el código de la
// primera comprobación que falló (un corte ya está en `conexión`), las
// comprobaciones en los detalles y su resumen en el mensaje.
func targetCheckError(res TargetCheckResult) error {
	for _, c := range res.Checks {
		if c.Status == TargetCheckFailed {
			return NewError(CategoryGeneral, c.Code, fmt.Sprintf("El target %s no tiene todo lo que yoby necesita:\n%s", res.ID, res.summary())).
				WithDetails(res)
		}
	}
	return nil
}
