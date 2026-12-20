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
	release         func()
}

// Close suelta la exclusión y cierra la conexión con el target.
func (s *transferSession) Close() {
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
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return catalog.Catalog{}, catalog.ID{}, target.Resolved{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return catalog.Catalog{}, catalog.ID{}, target.Resolved{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if err := catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return catalog.Catalog{}, catalog.ID{}, target.Resolved{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	wsID, err := catalog.ParseID(name)
	if err != nil {
		return catalog.Catalog{}, catalog.ID{}, target.Resolved{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", name))
	}
	ws, ok := cat.Workspaces()[wsID]
	if !ok {
		return catalog.Catalog{}, catalog.ID{}, target.Resolved{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", name))
	}
	resolved := target.Classify(cat.Targets()[ws.Target()], localCfg)
	if resolved.Kind == target.KindUnreachable {
		return catalog.Catalog{}, catalog.ID{}, target.Resolved{}, NewError(CategoryGeneral, "target.unreachable", resolved.Reason)
	}
	return cat, wsID, resolved, nil
}

// openTransferSession se conecta con el target, toma la exclusión del
// workspace (workspace.busy si otro comando la tiene) y elige el contenedor
// listo como `attach`: uno de otra raíz con las mismas etiquetas, o ninguno
// listo, falla sin efectos. Con checkInbox, además comprueba que el montaje
// de /workspace/inbox venga de inbox/ del workspace.
func openTransferSession(ctx context.Context, deps openDeps, cat catalog.Catalog, wsID catalog.ID, resolved target.Resolved, checkInbox bool) (_ *transferSession, err error) {
	port, resolved, err := connectAnyTarget(ctx, resolved, deps.localTarget())
	if err != nil {
		return nil, err
	}
	s := &transferSession{port: port, wsID: wsID, rootDir: resolved.RootDir, wsDir: resolved.WorkspaceDir(wsID),
		ownZellijConfig: cat.Profile().DeploysZellijConfig()}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	deps.target = port

	if err := port.DockerCheck(ctx); err != nil {
		return nil, mapContainerLookupError(err)
	}
	project := workspace.ComposeProjectName(port.Info().UID, wsID)
	release, err := port.LockWorkspace(project)
	if err != nil {
		return nil, err
	}
	s.release = release

	containers, err := observeWorkspaceContainers(ctx, deps, project, s.wsDir, wsID)
	if err != nil {
		return nil, err
	}
	ready, ok := workspace.ReadyContainer(toWorkspaceContainers(containers), project)
	if !ok {
		return nil, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no está en marcha y listo; ejecuta `yoby open %s` primero", wsID, wsID))
	}
	for _, c := range containers {
		if c.ID == ready.ID {
			s.container = c
		}
	}
	if checkInbox {
		if err := checkInboxMount(port, s.container, filepath.Join(s.wsDir, "inbox")); err != nil {
			return nil, err
		}
	}
	return s, nil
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
