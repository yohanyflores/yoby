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
		case ExperienceUpToDate:
			fmt.Fprintf(&out, "%s está al día\n", item.Workspace)
		case ExperiencePending:
			fmt.Fprintf(&out, "%s pasaría de %s a %s\n", item.Workspace, imageDescription(item.Source), imageDescription(item.Destination))
		case ExperienceUpdated:
			fmt.Fprintf(&out, "%s pasó de %s a %s\n", item.Workspace, imageDescription(item.Source), imageDescription(item.Destination))
		case ExperienceFailed:
			fmt.Fprintf(&out, "%s falló. %s\n", item.Workspace, item.Error.Message)
		}
		for _, line := range item.DiffLines() {
			fmt.Fprintf(&out, "  %s\n", line)
		}
		for _, line := range item.ConflictLines() {
			fmt.Fprintf(&out, "  %s\n", line)
		}
		if item.Status == ExperiencePending {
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

// SourceText es la experiencia de origen, como la nombra el CLI.
func (r ExperienceWorkspaceResult) SourceText() string { return imageDescription(r.Source) }

// DestinationText es la experiencia de destino, como la nombra el CLI.
func (r ExperienceWorkspaceResult) DestinationText() string { return imageDescription(r.Destination) }

// DiffLines son las diferencias entre origen y destino, una por línea; nil
// sin diferencias calculadas.
func (r ExperienceWorkspaceResult) DiffLines() []string {
	if r.Diff == nil {
		return nil
	}
	diff := *r.Diff
	var out []string
	switch {
	case diff.ContractBefore == "":
		out = append(out, fmt.Sprintf("Contrato de origen desconocido. Contrato de destino %s.", diff.ContractAfter))
	case diff.ContractChanged:
		out = append(out, fmt.Sprintf("Contrato de %s a %s.", diff.ContractBefore, diff.ContractAfter))
	default:
		out = append(out, fmt.Sprintf("Contrato %s sin cambios.", diff.ContractAfter))
	}
	if !diff.SourceToolsKnown {
		out = append(out, "Herramientas de origen desconocidas.")
	} else if !diff.SourceVersionsKnown {
		out = append(out, "Versiones de origen desconocidas.")
	}
	if !diff.DestinationVersionsKnown {
		out = append(out, "Versiones de destino desconocidas.")
	}
	for _, tool := range diff.Added {
		out = append(out, "Entra "+toolVersionDescription(tool))
	}
	for _, tool := range diff.Removed {
		out = append(out, "Sale "+toolVersionDescription(tool))
	}
	for _, change := range diff.Changed {
		out = append(out, fmt.Sprintf("%s cambia de %s a %s", change.Name, strings.Join(change.Before, ", "), strings.Join(change.After, ", ")))
	}
	return out
}

// HasConflicts dice si el destino choca con el perfil: con --yes, el lote no
// se aplica.
func (r ExperienceWorkspaceResult) HasConflicts() bool {
	c := r.Conflicts
	return len(c.Tools)+len(c.Dotfiles)+len(c.PersistUnsupported)+len(c.PersistConflicts) > 0
}

// ConflictLines son los choques con el perfil, uno por línea, con qué hacer.
func (r ExperienceWorkspaceResult) ConflictLines() []string {
	c := r.Conflicts
	var out []string
	if len(c.Tools) > 0 {
		out = append(out, fmt.Sprintf("El perfil ya declara %s. Quita esas herramientas del perfil.", strings.Join(c.Tools, ", ")))
	}
	if len(c.Dotfiles) > 0 {
		out = append(out, fmt.Sprintf("El perfil reemplaza %s. Usa ediciones para conservar los defaults de la experiencia.", strings.Join(c.Dotfiles, ", ")))
	}
	if len(c.PersistUnsupported) > 0 {
		out = append(out, fmt.Sprintf("El perfil persiste %s, y esa experiencia no prepara su base.", strings.Join(c.PersistUnsupported, ", ")))
	}
	if len(c.PersistConflicts) > 0 {
		out = append(out, fmt.Sprintf("El perfil persiste %s, donde esa experiencia aplica defaults.", joinStrings(c.PersistConflicts)))
	}
	return out
}

// NewExperienceImage es la identidad de una imagen local con ese ID
// (sha256:<64 hex>), para armar resultados sin internal/experience; nil si el
// ID no es válido.
func NewExperienceImage(id string) *experience.Identity {
	identity, err := experience.ParseIdentity(id, "")
	if err != nil {
		return nil
	}
	return &identity
}

// NewExperienceDiff es una diferencia con contratos y herramientas que entran
// y salen, con todo conocido, para armar resultados sin internal/experience.
func NewExperienceDiff(contractBefore, contractAfter string, added, removed []string) *experience.Diff {
	diff := experience.Diff{
		ContractBefore: contractBefore, ContractAfter: contractAfter,
		ContractChanged:  contractBefore != "" && contractAfter != "" && contractBefore != contractAfter,
		SourceToolsKnown: true, SourceVersionsKnown: true, DestinationVersionsKnown: true,
	}
	for _, name := range added {
		diff.Added = append(diff.Added, experience.Tool{Name: name})
	}
	for _, name := range removed {
		diff.Removed = append(diff.Removed, experience.Tool{Name: name})
	}
	return &diff
}

func toolVersionDescription(tool experience.Tool) string {
	if len(tool.Versions) == 0 {
		return tool.Name
	}
	return tool.Name + " " + strings.Join(tool.Versions, ", ")
}
