package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// TerminalName identifica la terminal gráfica del host declarada en local.toml.
// Su valor cero ("") indica que el campo fue omitido.
type TerminalName string

const (
	TerminalKitty   TerminalName = "kitty"
	TerminalGhostty TerminalName = "ghostty"
)

// ParseTerminal convierte un valor textual del campo terminal de local.toml
// en un TerminalName válido.
func ParseTerminal(raw string) (TerminalName, error) {
	switch TerminalName(raw) {
	case TerminalKitty:
		return TerminalKitty, nil
	case TerminalGhostty:
		return TerminalGhostty, nil
	default:
		return "", fmt.Errorf("valor inválido %q para terminal (valores aceptados: \"kitty\", \"ghostty\")", raw)
	}
}

// ExperienceChannel es el canal de la imagen de experiencia que elige
// local.toml en esta máquina (ADR-0016). Su valor cero ("") indica que el campo
// fue omitido: yoby usa la imagen que trae fijada.
type ExperienceChannel string

const (
	ExperienceMain  ExperienceChannel = "main"
	ExperienceLocal ExperienceChannel = "local"
)

// ParseExperienceChannel convierte un valor textual del campo experience de
// local.toml en un ExperienceChannel válido.
func ParseExperienceChannel(raw string) (ExperienceChannel, error) {
	switch ExperienceChannel(raw) {
	case ExperienceMain:
		return ExperienceMain, nil
	case ExperienceLocal:
		return ExperienceLocal, nil
	default:
		return "", fmt.Errorf("valor inválido %q para experience (valores aceptados: \"main\", \"local\")", raw)
	}
}

// LocalIdentity representa la configuración local de una identidad en local.toml.
type LocalIdentity struct {
	Keys []string
}

// LocalConfig representa la configuración propia de la máquina (~/.config/yoby/local.toml).
type LocalConfig struct {
	Path       string
	Exists     bool
	ThisTarget string
	Terminal   TerminalName
	Experience ExperienceChannel
	Identities map[string]LocalIdentity
	// Interaction es la tabla [interaction] (ADR-0031).
	Interaction Interaction
}

type rawLocalConfig struct {
	ThisTarget  *string                     `toml:"this_target"`
	Terminal    *string                     `toml:"terminal"`
	Experience  *string                     `toml:"experience"`
	Identities  map[string]rawLocalIdentity `toml:"identities"`
	Interaction *rawInteraction             `toml:"interaction"`
}

type rawLocalIdentity struct {
	Keys []string `toml:"keys"`
}

// LocalConfigError describe un problema al leer, parsear o validar local.toml,
// incluyendo el archivo y, cuando aplica, la línea y el campo del error.
type LocalConfigError struct {
	File    string
	Line    int
	Column  int
	Field   string
	Message string
	Err     error
}

func (e *LocalConfigError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.File, e.Message)
}

func (e *LocalConfigError) Unwrap() error {
	return e.Err
}

// LoadLocal carga el archivo local.toml de la ruta indicada.
// Si el archivo no existe, devuelve una configuración vacía por defecto sin error.
// Si existe y contiene TOML inválido, campos desconocidos o rutas inválidas,
// devuelve un *LocalConfigError con archivo y, cuando aplica, línea y campo.
func LoadLocal(path string) (LocalConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return LocalConfig{
				Path:       path,
				Exists:     false,
				Identities: map[string]LocalIdentity{},
			}, nil
		}
		return LocalConfig{}, &LocalConfigError{
			File:    path,
			Message: err.Error(),
			Err:     err,
		}
	}

	return ParseLocal(path, data)
}

// ParseLocal decodifica y valida el contenido de local.toml con esquema estricto.
func ParseLocal(path string, data []byte) (LocalConfig, error) {
	var raw rawLocalConfig
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&raw); err != nil {
		var strictErr *toml.StrictMissingError
		if errors.As(err, &strictErr) && len(strictErr.Errors) > 0 {
			firstLine, firstCol := strictErr.Errors[0].Position()
			firstField := strings.Join(strictErr.Errors[0].Key(), ".")
			if len(strictErr.Errors) == 1 {
				return LocalConfig{}, &LocalConfigError{
					File:    path,
					Line:    firstLine,
					Column:  firstCol,
					Field:   firstField,
					Message: fmt.Sprintf("campo desconocido %q", firstField),
					Err:     err,
				}
			}
			fields := make([]string, 0, len(strictErr.Errors))
			for _, de := range strictErr.Errors {
				fields = append(fields, fmt.Sprintf("%q", strings.Join(de.Key(), ".")))
			}
			return LocalConfig{}, &LocalConfigError{
				File:    path,
				Line:    firstLine,
				Column:  firstCol,
				Field:   firstField,
				Message: fmt.Sprintf("campos desconocidos: %s", strings.Join(fields, ", ")),
				Err:     err,
			}
		}

		var decodeErr *toml.DecodeError
		if errors.As(err, &decodeErr) {
			line, col := decodeErr.Position()
			return LocalConfig{}, &LocalConfigError{
				File:    path,
				Line:    line,
				Column:  col,
				Message: decodeErr.Error(),
				Err:     err,
			}
		}
		return LocalConfig{}, &LocalConfigError{
			File:    path,
			Message: err.Error(),
			Err:     err,
		}
	}

	var terminalName TerminalName
	if raw.Terminal != nil {
		parsed, err := ParseTerminal(*raw.Terminal)
		if err != nil {
			return LocalConfig{}, &LocalConfigError{
				File:    path,
				Field:   "terminal",
				Message: fmt.Sprintf("campo terminal: %s", err.Error()),
			}
		}
		terminalName = parsed
	}

	var experienceChannel ExperienceChannel
	if raw.Experience != nil {
		parsed, err := ParseExperienceChannel(*raw.Experience)
		if err != nil {
			return LocalConfig{}, &LocalConfigError{
				File:    path,
				Field:   "experience",
				Message: fmt.Sprintf("campo experience: %s", err.Error()),
			}
		}
		experienceChannel = parsed
	}

	var thisTarget string
	if raw.ThisTarget != nil {
		if *raw.ThisTarget == "" {
			return LocalConfig{}, &LocalConfigError{
				File:    path,
				Field:   "this_target",
				Message: "campo this_target: no puede estar vacío; para no declarar esta máquina, quita la línea",
			}
		}
		thisTarget = *raw.ThisTarget
	}

	identities := make(map[string]LocalIdentity, len(raw.Identities))
	for _, id := range slices.Sorted(maps.Keys(raw.Identities)) {
		rawID := raw.Identities[id]
		field := fmt.Sprintf("identities.%s.keys", id)
		for _, key := range rawID.Keys {
			if err := ValidateAbsOrHome(key); err != nil {
				return LocalConfig{}, &LocalConfigError{
					File:    path,
					Field:   field,
					Message: fmt.Sprintf("campo %s: %s", field, err.Error()),
				}
			}
		}
		identities[id] = LocalIdentity{
			Keys: slices.Clone(rawID.Keys),
		}
	}

	interaction, err := parseInteraction(path, raw.Interaction)
	if err != nil {
		return LocalConfig{}, err
	}

	return LocalConfig{
		Path:        path,
		Exists:      true,
		ThisTarget:  thisTarget,
		Terminal:    terminalName,
		Experience:  experienceChannel,
		Identities:  identities,
		Interaction: interaction,
	}, nil
}
