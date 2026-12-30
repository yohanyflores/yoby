package commands

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// transferSession es lo que `send` y `receive` necesitan del workspace,
// observado bajo su exclusión: el puerto del target, la raíz y el
// contenedor listo (ADR-0028).
type transferSession struct {
	port      targetPort
	wsID      catalog.ID
	rootDir   string
	wsDir     string
	container local.ContainerInfo
	// ownZellijConfig dice si el perfil despliega su configuración de zellij.
	ownZellijConfig bool
	// services dice si el proyecto declara servicios, y entonces el entorno del
	// contenedor tiene su contraseña.
	services bool
	release  func()
	closed   bool
}

// Release suelta la exclusión sin cerrar la conexión (`forward`, que sigue
// observando). Se puede llamar más de una vez.
func (s *transferSession) Release() {
	if s.release != nil {
		s.release()
		s.release = nil
	}
}

// killer es un puerto cuya conexión se puede matar sin esperar (el remoto:
// el proceso de ssh del protocolo).
type killer interface{ Kill() }

// killPort mata la conexión de port, si se puede; un puerto local no tiene
// conexión que matar. Se puede llamar desde otra goroutine mientras una
// llamada espera: esa llamada vuelve con un corte.
func killPort(port targetPort) {
	if k, ok := port.(killer); ok {
		k.Kill()
	}
}

// kill mata la conexión sin tocar el resto del estado (`forward`, cuando una
// vuelta no contesta dentro del plazo).
func (s *transferSession) kill() { killPort(s.port) }

// Discard cierra una conexión que puede no estar contestando: la mata antes de
// cerrarla, para no esperar el drenaje. El servidor, al cortarse la conexión,
// suelta sus candados; la exclusión local, si la hay, se suelta igual.
func (s *transferSession) Discard() {
	s.kill()
	s.Close()
}

// Close suelta la exclusión y cierra la conexión con el target. Se puede
// llamar más de una vez.
func (s *transferSession) Close() {
	if s.closed {
		return
	}
	s.closed = true
	if s.release != nil {
		s.release()
		s.release = nil
	}
	_ = s.port.Close()
}

// workspaceFromEnv elige el workspace de `send` y `receive`: el de
// --workspace o, si no se indica, el de YOBY_WORKSPACE. Sin ninguno,
// workspace.not_specified.
func workspaceFromEnv(flag string, getenv func(string) string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	if ws := getenv("YOBY_WORKSPACE"); ws != "" {
		return ws, nil
	}
	return "", NewError(CategoryGeneral, "workspace.not_specified",
		"indica el workspace con --workspace <ws>, o ejecuta el comando desde la ventana del workspace (YOBY_WORKSPACE)")
}

// resolveTransferTarget lee el catálogo y local.toml, y resuelve el workspace y su
// target, sin conectarse.
func resolveTransferTarget(catalogDir, localFile, name string) (catalog.Catalog, catalog.ID, target.Resolved, error) {
	cat, wsID, resolved, _, err := resolveTransferTargetLocal(catalogDir, localFile, name)
	return cat, wsID, resolved, err
}

// resolveTransferTargetLocal es resolveTransferTarget, y además devuelve
// local.toml ya convertido, para no volver a leerlo.
func resolveTransferTargetLocal(catalogDir, localFile, name string) (catalog.Catalog, catalog.ID, target.Resolved, config.LocalConfig, error) {
	fail := func(err error) (catalog.Catalog, catalog.ID, target.Resolved, config.LocalConfig, error) {
		return catalog.Catalog{}, catalog.ID{}, target.Resolved{}, config.LocalConfig{}, err
	}
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return fail(err)
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return fail(WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err))
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return fail(WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err))
	}
	wsID, err := catalog.ParseID(name)
	if err != nil {
		return fail(NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", name)))
	}
	ws, ok := cat.Workspaces()[wsID]
	if !ok {
		return fail(NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", name)))
	}
	resolved := target.Classify(cat.Targets()[ws.Target()], localCfg)
	if resolved.Kind == target.KindUnreachable {
		return fail(NewError(CategoryGeneral, "target.unreachable", resolved.Reason))
	}
	return cat, wsID, resolved, localCfg, nil
}

// openTransferSession se conecta con el target, toma la exclusión del
// workspace (workspace.busy si otro comando la tiene) y elige el contenedor
// listo como `attach`: uno de otra raíz con las mismas etiquetas, o ninguno
// listo, falla sin efectos. Con checkInbox, además comprueba que el montaje
// de /workspace/inbox venga de inbox/ del workspace.
func openTransferSession(ctx context.Context, deps openDeps, cat catalog.Catalog, wsID catalog.ID, resolved target.Resolved, checkInbox bool) (*transferSession, error) {
	s, err := connectTransferSession(ctx, deps, cat, wsID, resolved)
	if err != nil {
		return nil, err
	}
	if err := s.prepare(ctx, deps, checkInbox); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// connectTransferSession solo se conecta con el target: ctx es la vida de la
// conexión. Falta prepare para poder usar la sesión.
func connectTransferSession(ctx context.Context, deps openDeps, cat catalog.Catalog, wsID catalog.ID, resolved target.Resolved) (*transferSession, error) {
	port, resolved, err := connectAnyTarget(ctx, resolved, deps.localTarget())
	if err != nil {
		return nil, err
	}
	return &transferSession{port: port, wsID: wsID, rootDir: resolved.RootDir, wsDir: resolved.WorkspaceDir(wsID),
		ownZellijConfig: cat.Profile().DeploysZellijConfig(),
		services:        cat.Projects()[cat.Workspaces()[wsID].Project()].Services().Declared()}, nil
}

// prepare toma la exclusión del workspace y elige el contenedor listo. Si
// falla, quien llama cierra la sesión, que puede tener ya la exclusión.
func (s *transferSession) prepare(ctx context.Context, deps openDeps, checkInbox bool) error {
	return s.prepareWith(ctx, deps, checkInbox, true)
}

// prepareWith es prepare; sin lock no toma la exclusión (un comando que solo
// lee, como `task list`).
func (s *transferSession) prepareWith(ctx context.Context, deps openDeps, checkInbox, lock bool) error {
	port, wsID := s.port, s.wsID
	deps.target = port

	if err := port.DockerCheck(ctx); err != nil {
		return mapContainerLookupError(err)
	}
	project := workspace.ComposeProjectName(port.Info().UID, wsID)
	if lock {
		release, err := port.LockWorkspace(project)
		if err != nil {
			return err
		}
		s.release = release
	}

	containers, err := observeWorkspaceContainers(ctx, deps, project, s.wsDir, wsID)
	if err != nil {
		return err
	}
	ready, ok := workspace.ReadyContainer(toWorkspaceContainers(containers), project)
	if !ok {
		return NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no está en marcha y listo; ejecuta `yoby open %s` primero", wsID, wsID))
	}
	for _, c := range containers {
		if c.ID == ready.ID {
			s.container = c
		}
	}
	if checkInbox {
		if err := checkInboxMount(port, s.container, filepath.Join(s.wsDir, "inbox")); err != nil {
			return err
		}
	}
	return nil
}

// checkInboxMount comprueba que /workspace/inbox del contenedor sea un bind
// de la carpeta inbox/ del workspace.
func checkInboxMount(port targetPort, c local.ContainerInfo, want string) error {
	for _, m := range c.Mounts {
		if m.Destination != interaction.ContainerInbox {
			continue
		}
		if m.Type == "bind" {
			ok, err := port.MountMatches(m.Source, want)
			if err != nil {
				return err
			}
			if ok {
				return nil
			}
		}
		return NewError(CategoryGeneral, "workspace.inbox_mismatch",
			fmt.Sprintf("el contenedor %s monta %s desde %s y no desde %s; ejecuta `yoby open --recreate`", c.ID, interaction.ContainerInbox, m.Source, want))
	}
	return NewError(CategoryGeneral, "workspace.inbox_mismatch",
		fmt.Sprintf("el contenedor %s no monta %s; ejecuta `yoby open --recreate`", c.ID, interaction.ContainerInbox))
}
