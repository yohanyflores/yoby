package commands

import (
	"fmt"
	"strings"

	"github.com/yohanyflores/yoby/internal/experience"
)

// Text presenta la revisión o aplicación de los cambios de experiencia.
func (r ExperienceResult) Text() string {
	var out strings.Builder
	if len(r.Workspaces) == 0 {
		out.WriteString("No hay workspaces de esta máquina\n")
	}
	for _, item := range r.Workspaces {
		switch item.Status {
		case experienceUpToDate:
			fmt.Fprintf(&out, "%s está al día\n", item.Workspace)
		case experiencePending:
			fmt.Fprintf(&out, "%s pasaría de %s a %s\n", item.Workspace, imageDescription(item.Source), imageDescription(item.Destination))
		case experienceUpdated:
			fmt.Fprintf(&out, "%s pasó de %s a %s\n", item.Workspace, imageDescription(item.Source), imageDescription(item.Destination))
		case experienceFailed:
			fmt.Fprintf(&out, "%s falló. %s\n", item.Workspace, item.Error.Message)
		}
		if item.Diff != nil {
			writeExperienceDiff(&out, *item.Diff)
		}
		if len(item.Conflicts.Tools) > 0 {
			fmt.Fprintf(&out, "  El perfil ya declara %s. Quita esas herramientas del perfil.\n", strings.Join(item.Conflicts.Tools, ", "))
		}
		if len(item.Conflicts.Dotfiles) > 0 {
			fmt.Fprintf(&out, "  El perfil reemplaza %s. Usa ediciones para conservar los defaults de la experiencia.\n", strings.Join(item.Conflicts.Dotfiles, ", "))
		}
		if len(item.Conflicts.PersistUnsupported) > 0 {
			fmt.Fprintf(&out, "  El perfil persiste %s, y esa experiencia no prepara su base.\n", strings.Join(item.Conflicts.PersistUnsupported, ", "))
		}
		if len(item.Conflicts.PersistConflicts) > 0 {
			fmt.Fprintf(&out, "  El perfil persiste %s, donde esa experiencia aplica defaults.\n", joinStrings(item.Conflicts.PersistConflicts))
		}
		if item.Status == experiencePending {
			switch {
			case item.Container == nil:
				out.WriteString("  El workspace no tiene contenedor.\n")
			case item.Container.Running:
				fmt.Fprintf(&out, "  --yes eliminará el contenedor %s en marcha y cerrará sus sesiones.\n", item.Container.ID)
			default:
				fmt.Fprintf(&out, "  --yes eliminará el contenedor detenido %s.\n", item.Container.ID)
			}
		}
	}
	for _, image := range r.DeletedImages {
		fmt.Fprintf(&out, "Imagen retirada %s\n", image)
	}
	for _, warning := range r.Warnings {
		fmt.Fprintf(&out, "Aviso. %s\n", warning)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func imageDescription(identity *experience.Identity) string {
	if identity == nil {
		return "sin experiencia"
	}
	return identity.Ref()
}

func writeExperienceDiff(out *strings.Builder, diff experience.Diff) {
	switch {
	case diff.ContractBefore == "":
		fmt.Fprintf(out, "  Contrato de origen desconocido. Contrato de destino %s.\n", diff.ContractAfter)
	case diff.ContractChanged:
		fmt.Fprintf(out, "  Contrato de %s a %s.\n", diff.ContractBefore, diff.ContractAfter)
	default:
		fmt.Fprintf(out, "  Contrato %s sin cambios.\n", diff.ContractAfter)
	}
	if !diff.SourceToolsKnown {
		out.WriteString("  Herramientas de origen desconocidas.\n")
	} else if !diff.SourceVersionsKnown {
		out.WriteString("  Versiones de origen desconocidas.\n")
	}
	if !diff.DestinationVersionsKnown {
		out.WriteString("  Versiones de destino desconocidas.\n")
	}
	for _, tool := range diff.Added {
		fmt.Fprintf(out, "  Entra %s\n", toolVersionDescription(tool))
	}
	for _, tool := range diff.Removed {
		fmt.Fprintf(out, "  Sale %s\n", toolVersionDescription(tool))
	}
	for _, change := range diff.Changed {
		fmt.Fprintf(out, "  %s cambia de %s a %s\n", change.Name, strings.Join(change.Before, ", "), strings.Join(change.After, ", "))
	}
}

func toolVersionDescription(tool experience.Tool) string {
	if len(tool.Versions) == 0 {
		return tool.Name
	}
	return tool.Name + " " + strings.Join(tool.Versions, ", ")
}
