package commands

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// takeExperienceWorkspaceLocks toma la lista ya ordenada, sin esperar.
func takeExperienceWorkspaceLocks(deps openDeps, ids []catalog.ID) (func(), error) {
	port := deps.port()
	locks := make([]func(), 0, len(ids))
	release := func() {
		for i := len(locks) - 1; i >= 0; i-- {
			locks[i]()
		}
	}
	for _, id := range ids {
		unlock, err := port.LockWorkspace(workspace.ComposeProjectName(port.Info().UID, id))
		if err != nil {
			release()
			return nil, err
		}
		locks = append(locks, unlock)
	}
	return release, nil
}

func applyExperienceChanges(ctx context.Context, deps openDeps, scope experienceContext, changes []workspaceExperienceChange, destination experienceImage, rollback bool) (ExperienceResult, error) {
	if err := experienceConflictError(changes); err != nil {
		result := experienceOutput(changes)
		return result, err.WithDetails(result)
	}
	var retired []experience.Identity
	for i := range changes {
		change := &changes[i]
		if change.output.Status != ExperiencePending {
			continue
		}
		if err := checkExperienceDestinationCompatibility(deps.port(), scope.target.RootDir, change.id, destination); err != nil {
			change.fail(err)
			if cut := findTransport(err); cut != nil {
				return stopExperienceOnCut(changes, cut)
			}
			continue
		}
		next := change.effective.Upgrade(destination.Identity)
		if rollback {
			next, _ = change.stored.Rollback()
		}
		if err := applyWorkspaceExperience(ctx, deps, change, next); err != nil {
			change.fail(err)
			if cut := findTransport(err); cut != nil {
				return stopExperienceOnCut(changes, cut)
			}
			continue
		}
		change.output.Status = ExperienceUpdated
		if !rollback {
			retired = append(retired, change.stored.Previous())
		}
	}
	result := experienceOutput(changes)
	if cut := cleanRetiredExperienceImages(ctx, deps, scope, retired, destination.Identity, &result); cut != nil {
		// El resultado parcial dice qué workspaces quedaron actualizados y
		// qué imágenes ya se retiraron.
		return result, WrapError(cut.Category, cut.Code, cut.Message, cut).WithDetails(result)
	}
	return result, experienceBatchError(result)
}

// stopExperienceOnCut detiene el lote cuando se corta la conexión con el
// target: el comando falla con target.ssh_failed (spec targets) y el resultado
// parcial dice qué workspaces quedaron actualizados. No se retiran imágenes:
// otro `experience upgrade` completa el lote.
func stopExperienceOnCut(changes []workspaceExperienceChange, cut *Error) (ExperienceResult, error) {
	result := experienceOutput(changes)
	return result, WrapError(cut.Category, cut.Code, cut.Message, cut).WithDetails(result)
}

// experienceConflictError junta los choques con el perfil de todo el lote. El
// código es el del primer tipo presente (herramientas, dotfiles, carpetas sin
// soporte, carpetas con defaults) y el mensaje los nombra todos.
func experienceConflictError(changes []workspaceExperienceChange) *Error {
	codes := []string{"profile.experience_tool", "profile.dotfile_conflict", "profile.persist_unsupported", "profile.persist_conflict"}
	found := make([]bool, len(codes))
	var messages []string
	for _, change := range changes {
		c := change.output.Conflicts
		if len(c.Tools) != 0 {
			found[0] = true
			messages = append(messages, fmt.Sprintf("%s declara %s, que ya fija la experiencia; quítalas del perfil",
				change.id, strings.Join(c.Tools, ", ")))
		}
		if len(c.Dotfiles) != 0 {
			found[1] = true
			messages = append(messages, fmt.Sprintf("%s reemplaza %s, con defaults de la experiencia; conviértelos en ediciones del perfil",
				change.id, strings.Join(c.Dotfiles, ", ")))
		}
		if len(c.PersistUnsupported) != 0 {
			found[2] = true
			messages = append(messages, fmt.Sprintf("%s declara como persistente %s, y la experiencia de destino no prepara su base",
				change.id, strings.Join(c.PersistUnsupported, ", ")))
		}
		if len(c.PersistConflicts) != 0 {
			found[3] = true
			messages = append(messages, fmt.Sprintf("%s declara como persistente %s, donde la experiencia de destino aplica defaults",
				change.id, joinStrings(c.PersistConflicts)))
		}
	}
	for i, ok := range found {
		if ok {
			return NewError(CategoryGeneral, codes[i], strings.Join(messages, ". "))
		}
	}
	return nil
}

func applyWorkspaceExperience(ctx context.Context, deps openDeps, change *workspaceExperienceChange, next experience.Record) error {
	// Confirmar el origen en disco antes de eliminar el contenedor que lo
	// identifica. Los tres planes son independientes ante fallos.
	port := deps.port()
	if change.stored.Current().ID() == "" {
		metaDir, err := port.ExperienceDir(change.dir)
		if err != nil {
			return invalidWorkspaceExperience(change.id, err)
		}
		if metaDir == "" {
			info, err := port.Stat(change.dir)
			if err != nil {
				return invalidWorkspaceExperience(change.id, err)
			}
			if !info.IsDir {
				return invalidWorkspaceExperience(change.id, fmt.Errorf("%s debe ser una carpeta", change.dir))
			}
			var p plan.Plan
			p.Add(plan.MkdirStep{Path: filepath.Join(change.dir, ".yoby"), Perm: 0o755})
			if err := port.Apply(ctx, p); err != nil {
				return invalidWorkspaceExperience(change.id, err)
			}
		}
		if err := writeWorkspaceExperience(ctx, port, change.dir, change.effective); err != nil {
			return invalidWorkspaceExperience(change.id, err)
		}
	}
	if change.observed != nil {
		if err := settleTunnels(ctx, port, change.root, change.dir, change.id, []local.ContainerInfo{*change.observed}); err != nil {
			return err
		}
		var p plan.Plan
		p.Add(plan.ContainerRemoveStep{Container: change.observed.ID})
		if err := port.Apply(ctx, p); err != nil {
			stillPresent, observeErr := observeWorkspaceContainers(ctx, deps, change.project, change.dir, change.id)
			if observeErr != nil {
				return errors.Join(observeErr, err)
			}
			if len(stillPresent) > 0 {
				return WrapError(CategoryGeneral, "workspace.remove_failed", formatWorkspaceApplyError(err), err)
			}
		}
	}
	if err := writeWorkspaceExperience(ctx, port, change.dir, next); err != nil {
		return invalidWorkspaceExperience(change.id, err)
	}
	return nil
}

// cleanRetiredExperienceImages retira las imágenes que ya no usa ningún
// workspace del target. Un fallo es un aviso, salvo el corte de SSH, que
// devuelve para que el comando falle con él.
func cleanRetiredExperienceImages(ctx context.Context, deps openDeps, scope experienceContext, retired []experience.Identity, current experience.Identity, result *ExperienceResult) *Error {
	if !slices.ContainsFunc(retired, func(image experience.Identity) bool { return image.Digest() != "" }) {
		return nil
	}
	port := deps.port()
	workspaces := scope.catalog.Workspaces()
	ids := slices.SortedFunc(maps.Keys(workspaces), func(a, b catalog.ID) int {
		return strings.Compare(a.String(), b.String())
	})
	var records []experience.Record
	var unreadable []string
	for _, id := range ids {
		if workspaces[id].Target() != scope.target.Target.ID() {
			continue
		}
		record, err := readStoredExperience(port, scope.target.WorkspaceDir(id), id)
		if cut := findTransport(err); cut != nil {
			return cut
		}
		if err != nil {
			unreadable = append(unreadable, err.Error())
			continue
		}
		records = append(records, record)
	}
	if len(unreadable) > 0 {
		result.Warnings = append(result.Warnings,
			"se omitió la limpieza de imágenes por registros ilegibles: "+strings.Join(unreadable, ". "))
		return nil
	}
	for _, id := range experience.RetiredImageIDs(retired, records, true, current) {
		var p plan.Plan
		p.Add(plan.ImageRemoveStep{Image: id})
		if err := port.Apply(ctx, p); err != nil {
			if cut := findTransport(err); cut != nil {
				return cut
			}
			result.Warnings = append(result.Warnings, fmt.Sprintf("no se pudo borrar la imagen %s: %v", id, err))
		} else {
			result.DeletedImages = append(result.DeletedImages, id)
		}
	}
	return nil
}

func experienceBatchError(result ExperienceResult) error {
	var updated, failed []string
	for _, item := range result.Workspaces {
		switch item.Status {
		case ExperienceUpdated:
			updated = append(updated, item.Workspace)
		case ExperienceFailed:
			failed = append(failed, fmt.Sprintf("%s (%s)", item.Workspace, item.Error.Message))
		}
	}
	if len(failed) == 0 {
		return nil
	}
	updatedText := strings.Join(updated, ", ")
	if updatedText == "" {
		updatedText = "ninguno"
	}
	return NewError(CategoryGeneral, "experience.upgrade_failed", fmt.Sprintf(
		"Workspaces actualizados [%s]. Workspaces fallidos [%s]", updatedText, strings.Join(failed, ", "))).WithDetails(result)
}
