package commands

import (
	"context"
	"fmt"
	"io"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// startServicesOnOpen enciende los servicios del proyecto que arrancan solos,
// después de que el contenedor del workspace quedó listo y sin la exclusión
// (ADR-0049). Nada de lo que falle impide abrir: vuelve como avisos.
func startServicesOnOpen(ctx context.Context, c connectedWorkspace, proj catalog.Project, secret workspace.ServicesSecret, boot workspace.ContainerBoot, progress io.Writer) []string {
	if !proj.Services().Declared() {
		return nil
	}
	set, warnings, err := c.services(ctx, proj)
	if err == nil {
		var outcomes []serviceOutcome
		runner := &serviceRunner{connectedWorkspace: c, set: set, secret: secret, boot: boot, progress: progress}
		outcomes, err = runner.start(ctx, set.AutoStart(), false)
		for _, o := range outcomes {
			if o.Err != nil {
				warnings = append(warnings, o.Err.Message)
			}
		}
	}
	switch e, ok := AsError(err); {
	case err == nil:
	case ctx.Err() != nil:
		warnings = append(warnings, fmt.Sprintf("se interrumpió el encendido de los servicios de %s; `yoby service start %s` enciende los que faltan", c.id, c.id))
	case ok:
		// Con su código: es lo que distingue un fragmento que no vale.
		warnings = append(warnings, fmt.Sprintf("los servicios de %s no se encendieron (%s): %s", c.id, e.Code, e.Message))
	default:
		warnings = append(warnings, fmt.Sprintf("los servicios de %s no se encendieron: %v", c.id, err))
	}
	for i, w := range warnings {
		warnings[i] = secret.Hide(w)
	}
	return warnings
}

// bootOfContainer es el arranque del contenedor id entre los observados.
func bootOfContainer(containers []local.ContainerInfo, id string) workspace.ContainerBoot {
	for _, info := range containers {
		if info.ID == id {
			return bootOf(info)
		}
	}
	return workspace.ContainerBoot{ID: id}
}
