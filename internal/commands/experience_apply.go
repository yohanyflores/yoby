package commands

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// takeExperienceWorkspaceLocks toma la lista ya ordenada, sin esperar.
func takeExperienceWorkspaceLocks(deps openDeps, ids []catalog.ID) (func(), error) {
	locks := make([]*os.File, 0, len(ids))
	release := func() {
		for i := len(locks) - 1; i >= 0; i-- {
			_ = locks[i].Close()
		}
	}
	for _, id := range ids {
		file, err := acquireWorkspaceLock(deps.workspaceLockBase, workspace.ComposeProjectName(deps.ownerUID, id), os.Getuid())
		if err != nil {
			release()
			return nil, err
		}
		locks = append(locks, file)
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
		if change.output.Status != experiencePending {
			continue
		}
		if err := checkExperienceDestinationCompatibility(scope.target.RootDir, change.id, destination); err != nil {
			change.fail(err)
			continue
		}
		next := change.effective.Upgrade(destination.Identity)
		if rollback {
			next, _ = change.stored.Rollback()
		}
		if err := applyWorkspaceExperience(ctx, deps, change, next); err != nil {
			change.fail(err)
			continue
		}
		change.output.Status = experienceUpdated
		if !rollback {
			retired = append(retired, change.stored.Previous())
		}
	}
	result := experienceOutput(changes)
	cleanRetiredExperienceImages(ctx, deps, scope, retired, destination.Identity, &result)
	return result, experienceBatchError(result)
}

func experienceConflictError(changes []workspaceExperienceChange) *Error {
	var tools, dotfiles []string
	for _, change := range changes {
		conflicts := change.output.Conflicts
		if len(conflicts.Tools) != 0 {
			tools = append(tools, fmt.Sprintf("%s declara %s, que ya fija la experiencia; quítalas del perfil",
				change.id, strings.Join(conflicts.Tools, ", ")))
		}
		if len(conflicts.Dotfiles) != 0 {
			dotfiles = append(dotfiles, fmt.Sprintf("%s reemplaza %s, con defaults de la experiencia; conviértelos en ediciones del perfil",
				change.id, strings.Join(conflicts.Dotfiles, ", ")))
		}
	}
	if len(tools) > 0 {
		return NewError(CategoryGeneral, "profile.experience_tool", strings.Join(append(tools, dotfiles...), ". "))
	}
	if len(dotfiles) > 0 {
		return NewError(CategoryGeneral, "profile.dotfile_conflict", strings.Join(dotfiles, ". "))
	}
	return nil
}

func applyWorkspaceExperience(ctx context.Context, deps openDeps, change *workspaceExperienceChange, next experience.Record) error {
	// Confirmar el origen en disco antes de eliminar el contenedor que lo
	// identifica. Los tres planes son independientes ante fallos.
	if change.stored.Current().ID() == "" {
		metaDir, err := workspaceExperienceDir(change.dir)
		if err != nil {
			return invalidWorkspaceExperience(change.id, err)
		}
		if metaDir == "" {
			info, err := os.Stat(change.dir)
			if err != nil {
				return invalidWorkspaceExperience(change.id, err)
			}
			if !info.IsDir() {
				return invalidWorkspaceExperience(change.id, fmt.Errorf("%s debe ser una carpeta", change.dir))
			}
			var p plan.Plan
			p.Add(plan.MkdirStep{Path: filepath.Join(change.dir, ".yoby"), Perm: 0o755})
			if err := deps.targetApplier.Apply(ctx, p); err != nil {
				return invalidWorkspaceExperience(change.id, err)
			}
		}
		if err := writeWorkspaceExperience(ctx, deps.targetApplier, change.dir, change.effective); err != nil {
			return invalidWorkspaceExperience(change.id, err)
		}
	}
	if change.observed != nil {
		var p plan.Plan
		p.Add(plan.ContainerRemoveStep{Container: change.observed.ID})
		if err := deps.targetApplier.Apply(ctx, p); err != nil {
			stillPresent, observeErr := observeWorkspaceContainers(ctx, deps, change.project, change.dir, change.id)
			if observeErr != nil {
				return errors.Join(observeErr, err)
			}
			if len(stillPresent) > 0 {
				return WrapError(CategoryGeneral, "workspace.remove_failed", formatWorkspaceApplyError(err), err)
			}
		}
	}
	if err := writeWorkspaceExperience(ctx, deps.targetApplier, change.dir, next); err != nil {
		return invalidWorkspaceExperience(change.id, err)
	}
	return nil
}

func cleanRetiredExperienceImages(ctx context.Context, deps openDeps, scope experienceContext, retired []experience.Identity, current experience.Identity, result *ExperienceResult) {
	if !slices.ContainsFunc(retired, func(image experience.Identity) bool { return image.Digest() != "" }) {
		return
	}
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
		record, err := readWorkspaceExperience(scope.target.WorkspaceDir(id), id)
		if err != nil {
			unreadable = append(unreadable, err.Error())
			continue
		}
		records = append(records, record)
	}
	if len(unreadable) > 0 {
		result.Warnings = append(result.Warnings,
			"se omitió la limpieza de imágenes por registros ilegibles: "+strings.Join(unreadable, ". "))
		return
	}
	for _, id := range experience.RetiredImageIDs(retired, records, true, current) {
		var p plan.Plan
		p.Add(plan.ImageRemoveStep{Image: id})
		if err := deps.targetApplier.Apply(ctx, p); err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("no se pudo borrar la imagen %s: %v", id, err))
		} else {
			result.DeletedImages = append(result.DeletedImages, id)
		}
	}
}

func experienceBatchError(result ExperienceResult) error {
	var updated, failed []string
	for _, item := range result.Workspaces {
		switch item.Status {
		case experienceUpdated:
			updated = append(updated, item.Workspace)
		case experienceFailed:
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
