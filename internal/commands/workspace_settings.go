package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// SettingInherit vuelve a heredar el valor general.
const SettingInherit = "inherit"

// OpenInChoices son los lugares de `yoby view`, con el valor que acepta
// --open-in, en el orden en que se ofrecen.
var OpenInChoices = []string{string(config.OpenFloating), string(config.OpenRight), string(config.OpenDown), string(config.OpenTab)}

// WorkspaceSettingsOptions agrupa los parámetros de
// `yoby workspace settings <ws> [--open-in <lugar>] [--downloads <carpeta>]`.
// Un campo vacío no cambia; SettingInherit quita el del workspace.
type WorkspaceSettingsOptions struct {
	Workspace string
	OpenIn    string
	Downloads string
}

// SettingValue es un valor efectivo con su origen: default, local o
// workspace.
type SettingValue struct {
	Value  string `json:"value"`
	Origin string `json:"origin"`
}

// WorkspaceSettingsResult es la configuración de rutas efectiva de un
// workspace (ADR-0031).
type WorkspaceSettingsResult struct {
	Workspace string       `json:"workspace"`
	OpenIn    SettingValue `json:"open_in"`
	Downloads SettingValue `json:"downloads"`
	// Changed dice si se escribió local.toml.
	Changed bool `json:"changed"`
}

func (r WorkspaceSettingsResult) Text() string {
	text := fmt.Sprintf("Workspace %s\n  Lugar de view: %s (%s)\n  Descargas: %s (%s)",
		r.Workspace, r.OpenIn.Value, r.OpenIn.Origin, interaction.DisplayPath(r.Downloads.Value), r.Downloads.Origin)
	if r.Changed {
		text += "\nGuardado en local.toml."
	}
	return text
}

// WorkspaceSettings muestra y cambia el lugar de `view` y la carpeta de
// descargas de un workspace en local.toml. No se conecta al target.
func WorkspaceSettings(ctx context.Context, opts WorkspaceSettingsOptions) (WorkspaceSettingsResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return WorkspaceSettingsResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return workspaceSettingsAt(ctx, paths.CatalogDir, paths.LocalFile, opts, os.UserHomeDir, local.NewExecutor())
}

func workspaceSettingsAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceSettingsOptions,
	userHome func() (string, error), applier planApplier) (WorkspaceSettingsResult, error) {
	// Los valores, convertidos antes de leer nada.
	var changes []config.SettingChange
	switch opts.OpenIn {
	case "":
	case SettingInherit:
		changes = append(changes, config.SetOpenIn(""))
	default:
		v, err := config.ParseOpenIn(opts.OpenIn)
		if err != nil {
			return WorkspaceSettingsResult{}, NewError(CategoryUsage, "usage.invalid_flag", "--open-in: "+err.Error())
		}
		changes = append(changes, config.SetOpenIn(v))
	}
	if opts.Downloads != "" {
		dir := opts.Downloads
		if dir == SettingInherit {
			dir = ""
		}
		c, err := config.ParseDownloadsChange(dir)
		if err != nil {
			return WorkspaceSettingsResult{}, NewError(CategoryUsage, "usage.invalid_flag", "--downloads: "+err.Error())
		}
		changes = append(changes, c)
	}

	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return WorkspaceSettingsResult{}, err
	}
	wsID, err := catalog.ParseID(opts.Workspace)
	if err == nil {
		if _, ok := cat.Workspaces()[wsID]; !ok {
			err = errors.New("no existe")
		}
	}
	if err != nil {
		return WorkspaceSettingsResult{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", opts.Workspace))
	}
	ws := wsID.String()

	// Leer, editar y escribir local.toml bajo un candado del host: otra
	// edición al mismo tiempo perdería la primera.
	release, err := acquireLocalConfigLock(ws, os.Getuid())
	if err != nil {
		return WorkspaceSettingsResult{}, err
	}
	defer release()

	prev, err := readOptionalFile(localFile)
	if err != nil {
		return WorkspaceSettingsResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	next := prev
	for _, change := range changes {
		if next, err = config.FormatSetWorkspaceSetting(next, ws, change); err != nil {
			return WorkspaceSettingsResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
		}
	}

	// El resultado, antes de escribir: un error después de guardar diría
	// que falló algo que sí cambió.
	cfg, err := config.ParseLocal(localFile, next)
	if err != nil {
		return WorkspaceSettingsResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	home, err := userHome()
	if err != nil {
		return WorkspaceSettingsResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	openIn, openOrigin := cfg.Interaction.OpenInFor(ws)
	downloads, dlOrigin, err := cfg.Interaction.DownloadsFor(ws, home, func() (string, error) { return config.DefaultDownloadsRoot(home) })
	if err != nil {
		return WorkspaceSettingsResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}

	changed := string(next) != string(prev)
	if changed {
		var p plan.Plan
		p.Add(
			plan.MkdirStep{Path: filepath.Dir(localFile)},
			plan.WriteFileStep{Path: localFile, Content: string(next), Perm: 0o600, Atomic: true},
		)
		if err := applier.Apply(ctx, p); err != nil {
			return WorkspaceSettingsResult{}, WrapError(CategoryGeneral, "config.write_failed",
				fmt.Sprintf("no se pudo escribir %s: %v", localFile, err), err)
		}
	}
	return WorkspaceSettingsResult{
		Workspace: ws,
		OpenIn:    SettingValue{Value: string(openIn), Origin: string(openOrigin)},
		Downloads: SettingValue{Value: downloads, Origin: string(dlOrigin)},
		Changed:   changed,
	}, nil
}
