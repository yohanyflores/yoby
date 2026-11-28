package plan

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

// StepKind identifica el tipo de paso al serializar y deserializar un plan.
type StepKind string

const (
	KindMkdir     StepKind = "mkdir"
	KindWriteFile StepKind = "write_file"
	KindGitInit   StepKind = "git_init"
	KindGitClone  StepKind = "git_clone"
	KindGitCommit StepKind = "git_commit"
)

// Step representa una operación atómica declarada por el núcleo puro.
type Step interface {
	Kind() StepKind
	Describe() string
	isStep()
}

// Plan es una secuencia ordenada de pasos como datos serializables.
type Plan struct {
	Steps []Step
}

// Add agrega uno o más pasos al final del plan.
func (p *Plan) Add(steps ...Step) {
	p.Steps = append(p.Steps, steps...)
}

// MkdirStep crea un directorio (y sus padres necesarios).
type MkdirStep struct {
	Path string      `json:"path"`
	Perm fs.FileMode `json:"perm,omitempty"`
}

func (s MkdirStep) Kind() StepKind   { return KindMkdir }
func (s MkdirStep) Describe() string { return fmt.Sprintf("mkdir %s", s.Path) }
func (s MkdirStep) isStep()          {}

// WriteFileStep escribe contenido en un archivo.
type WriteFileStep struct {
	Path    string      `json:"path"`
	Content string      `json:"content"`
	Perm    fs.FileMode `json:"perm,omitempty"`
}

func (s WriteFileStep) Kind() StepKind   { return KindWriteFile }
func (s WriteFileStep) Describe() string { return fmt.Sprintf("write_file %s", s.Path) }
func (s WriteFileStep) isStep()          {}

// GitInitStep inicializa un repositorio git en Dir.
type GitInitStep struct {
	Dir string `json:"dir"`
}

func (s GitInitStep) Kind() StepKind   { return KindGitInit }
func (s GitInitStep) Describe() string { return fmt.Sprintf("git_init %s", s.Dir) }
func (s GitInitStep) isStep()          {}

// GitCloneStep clona un repositorio git desde URL hacia Dir.
type GitCloneStep struct {
	URL string `json:"url"`
	Dir string `json:"dir"`
}

func (s GitCloneStep) Kind() StepKind   { return KindGitClone }
func (s GitCloneStep) Describe() string { return fmt.Sprintf("git_clone %s -> %s", s.URL, s.Dir) }
func (s GitCloneStep) isStep()          {}

// GitCommitStep agrega y commitea únicamente los archivos indicados en Files.
type GitCommitStep struct {
	Dir     string   `json:"dir"`
	Files   []string `json:"files"`
	Message string   `json:"message"`
}

func (s GitCommitStep) Kind() StepKind { return KindGitCommit }
func (s GitCommitStep) Describe() string {
	return fmt.Sprintf("git_commit %s (%s)", s.Dir, strings.Join(s.Files, ", "))
}
func (s GitCommitStep) isStep() {}

type stepEnvelope struct {
	Kind StepKind `json:"kind"`
	// Campos específicos según Kind:
	Path    string      `json:"path,omitempty"`
	Content string      `json:"content,omitempty"`
	Perm    fs.FileMode `json:"perm,omitempty"`
	Dir     string      `json:"dir,omitempty"`
	URL     string      `json:"url,omitempty"`
	Files   []string    `json:"files,omitempty"`
	Message string      `json:"message,omitempty"`
}

// MarshalStep serializa un paso individual a JSON conservando su discriminador kind.
func MarshalStep(step Step) ([]byte, error) {
	env, err := toEnvelope(step)
	if err != nil {
		return nil, err
	}
	return json.Marshal(env)
}

// UnmarshalStep deserializa un paso individual desde JSON a su tipo concreto.
func UnmarshalStep(data []byte) (Step, error) {
	var env stepEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, err
	}
	return fromEnvelope(env)
}

// MarshalJSON serializa el plan completo como {"steps": [...]}.
func (p Plan) MarshalJSON() ([]byte, error) {
	envelopes := make([]stepEnvelope, 0, len(p.Steps))
	for _, s := range p.Steps {
		env, err := toEnvelope(s)
		if err != nil {
			return nil, err
		}
		envelopes = append(envelopes, env)
	}
	return json.Marshal(struct {
		Steps []stepEnvelope `json:"steps"`
	}{Steps: envelopes})
}

// UnmarshalJSON reconstruye un Plan y todos sus pasos concretos desde JSON.
func (p *Plan) UnmarshalJSON(data []byte) error {
	var raw struct {
		Steps []stepEnvelope `json:"steps"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	steps := make([]Step, 0, len(raw.Steps))
	for i, env := range raw.Steps {
		s, err := fromEnvelope(env)
		if err != nil {
			return fmt.Errorf("paso %d: %w", i, err)
		}
		steps = append(steps, s)
	}
	p.Steps = steps
	return nil
}

func toEnvelope(step Step) (stepEnvelope, error) {
	switch s := step.(type) {
	case MkdirStep:
		return stepEnvelope{Kind: KindMkdir, Path: s.Path, Perm: s.Perm}, nil
	case WriteFileStep:
		return stepEnvelope{Kind: KindWriteFile, Path: s.Path, Content: s.Content, Perm: s.Perm}, nil
	case GitInitStep:
		return stepEnvelope{Kind: KindGitInit, Dir: s.Dir}, nil
	case GitCloneStep:
		return stepEnvelope{Kind: KindGitClone, URL: s.URL, Dir: s.Dir}, nil
	case GitCommitStep:
		return stepEnvelope{Kind: KindGitCommit, Dir: s.Dir, Files: s.Files, Message: s.Message}, nil
	default:
		return stepEnvelope{}, fmt.Errorf("tipo de paso no soportado: %T", step)
	}
}

func fromEnvelope(env stepEnvelope) (Step, error) {
	switch env.Kind {
	case KindMkdir:
		return MkdirStep{Path: env.Path, Perm: env.Perm}, nil
	case KindWriteFile:
		return WriteFileStep{Path: env.Path, Content: env.Content, Perm: env.Perm}, nil
	case KindGitInit:
		return GitInitStep{Dir: env.Dir}, nil
	case KindGitClone:
		return GitCloneStep{URL: env.URL, Dir: env.Dir}, nil
	case KindGitCommit:
		return GitCommitStep{Dir: env.Dir, Files: env.Files, Message: env.Message}, nil
	default:
		return nil, fmt.Errorf("tipo de paso desconocido: %q", env.Kind)
	}
}
