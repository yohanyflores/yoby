package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/yohanyflores/yoby/internal/config"
)

type rawCatalogMeta struct {
	Format *int `toml:"format"`
}

type rawIdentity struct {
	ID  string          `toml:"id"`
	Git *rawGitIdentity `toml:"git"`
}

type rawTarget struct {
	ID   string  `toml:"id"`
	SSH  string  `toml:"ssh"`
	Root *string `toml:"root"`
}

type rawRepository struct {
	Name string `toml:"name"`
	URL  string `toml:"url"`
}

type rawProject struct {
	ID           string          `toml:"id"`
	Identities   []string        `toml:"identities"`
	Labels       []string        `toml:"labels"`
	Icon         *string         `toml:"icon"`
	Repositories []rawRepository `toml:"repositories"`
}

type rawWorkspace struct {
	ID       string  `toml:"id"`
	Project  string  `toml:"project"`
	Target   string  `toml:"target"`
	Identity string  `toml:"identity"`
	Branch   string  `toml:"branch"`
	Icon     *string `toml:"icon"`
	// Ports es lo que el workspace declara de sus puertos (ADR-0044).
	Ports map[string]rawPort `toml:"ports"`
}

type parsedTarget struct {
	id   ID
	ssh  string
	root string
}

type parsedProject struct {
	file          string
	id            ID
	identities    []string
	repositories  []rawRepository
	labels        []string
	icon          *string
	mise          MiseLayer
	miseImport    MiseImport
	ports         map[uint16]PortSettings
	services      ServicesFragment
	tunnels       []Tunnel
	syntaxInvalid bool
}

type parsedWorkspace struct {
	file     string
	id       ID
	project  string
	target   string
	identity string
	branch   string
	icon     *string
	ports    map[uint16]PortSettings
}

// Load lee el catálogo desde dir y devuelve un Catalog válido por construcción,
// o un *ValidationError con todos los problemas encontrados.
func Load(dir string) (Catalog, error) {
	return LoadReservingAgents(dir, nil)
}

// LoadReservingAgents es Load, y además rechaza un agente del catálogo cuyo
// identificador es una clave de reserved: los agentes que trae yoby y las
// carpetas que comparten nombre con los agentes, que el catálogo no conoce
// (ADR-0015). El valor es el motivo. Sus problemas se informan junto con los
// demás.
func LoadReservingAgents(dir string, reserved map[string]string) (Catalog, error) {
	var problems []Problem

	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Catalog{}, &NotFoundError{Path: dir}
		}
		return Catalog{}, &ValidationError{
			Problems: []Problem{{
				File:    dir,
				Message: err.Error(),
			}},
		}
	}
	if !info.IsDir() {
		return Catalog{}, &ValidationError{
			Problems: []Problem{{
				File:    dir,
				Message: "la ubicación del catálogo no es un directorio",
			}},
		}
	}

	// 1. Validar yoby.toml y versión de formato.
	formatVersion, metaProblems := loadMeta(dir)
	problems = append(problems, metaProblems...)

	// 2. Validar el directorio opcional profile/ y su capa de mise.
	profile, profileProblems := loadProfile(dir)
	problems = append(problems, profileProblems...)

	// 3. Cargar identities/, targets/, projects/ y workspaces/.
	identityGit := make(map[ID]GitIdentity)
	identities, idProblems := loadFlatEntities(dir, "identities", func(relFile string, data []byte, expectedID string) (ID, []Problem) {
		var raw rawIdentity
		probs := decodeStrictTOML(relFile, data, &raw)
		id, idProbs := resolveEntityID(relFile, expectedID, raw.ID, "archivo")
		probs = append(probs, idProbs...)
		if len(probs) == 0 {
			git, gitProbs := parseIdentityGit(relFile, raw.Git)
			probs = append(probs, gitProbs...)
			identityGit[id] = git
		}
		return id, probs
	})
	problems = append(problems, idProblems...)

	parsedTargets, targetProblems := loadTargets(dir)
	problems = append(problems, targetProblems...)

	rawProjects, projProblems := loadProjects(dir)
	problems = append(problems, projProblems...)

	rawWorkspaces, wsProblems := loadWorkspaces(dir)
	problems = append(problems, wsProblems...)

	agents, agentProblems := loadAgents(dir, reserved)
	problems = append(problems, agentProblems...)

	// 4. Construir mapas de identidades y targets.
	identityMap := make(map[ID]Identity, len(identities))
	for _, id := range identities {
		identityMap[id] = Identity{id: id, git: identityGit[id]}
	}
	targetMap := make(map[ID]Target, len(parsedTargets))
	for _, pt := range parsedTargets {
		targetMap[pt.id] = Target{id: pt.id, ssh: pt.ssh, root: pt.root}
	}

	// 5. Validar referencias y repositorios de proyectos.
	projectMap := make(map[ID]Project, len(rawProjects))
	projectSyntaxInvalid := make(map[ID]bool)
	for _, rp := range rawProjects {
		if rp.syntaxInvalid {
			if rp.id.String() != "" {
				projectSyntaxInvalid[rp.id] = true
			}
			continue
		}
		allowed := make([]ID, 0, len(rp.identities))
		for _, ref := range rp.identities {
			refID, err := ParseID(ref)
			if err != nil {
				problems = append(problems, Problem{
					File:    rp.file,
					Field:   "identities",
					Message: fmt.Sprintf("referencia a identidad inexistente %q", ref),
				})
				continue
			}
			if _, ok := identityMap[refID]; !ok {
				problems = append(problems, Problem{
					File:    rp.file,
					Field:   "identities",
					Message: fmt.Sprintf("referencia a identidad inexistente %q", ref),
				})
				continue
			}
			allowed = append(allowed, refID)
		}

		repos := make([]Repository, 0, len(rp.repositories))
		seenNames := make(map[string]bool, len(rp.repositories))
		for _, rr := range rp.repositories {
			repo, err := ParseRepository(rr.Name, rr.URL)
			if err != nil {
				problems = append(problems, Problem{
					File:    rp.file,
					Field:   "repositories",
					Message: err.Error(),
				})
				continue
			}
			if seenNames[repo.Name()] {
				problems = append(problems, Problem{
					File:    rp.file,
					Field:   "repositories",
					Message: fmt.Sprintf("nombre de repositorio repetido %q", repo.Name()),
				})
				continue
			}
			seenNames[repo.Name()] = true
			repos = append(repos, repo)
		}

		labels, labelErrs := parseLabels(rp.labels)
		for _, err := range labelErrs {
			problems = append(problems, Problem{File: rp.file, Field: "labels", Message: err.Error()})
		}
		var icon Icon
		if rp.icon != nil {
			var err error
			if icon, err = ParseIcon(*rp.icon); err != nil {
				problems = append(problems, Problem{File: rp.file, Field: "icon", Message: err.Error()})
			}
		}

		if rp.id.String() != "" {
			projectMap[rp.id] = Project{id: rp.id, identities: allowed, repositories: repos, labels: labels, icon: icon, mise: rp.mise, miseImport: rp.miseImport, ports: rp.ports, services: rp.services, tunnels: rp.tunnels}
		}
	}

	// 6. Validar referencias de workspaces (project, target, identity) y permiso del proyecto.
	workspaceMap := make(map[ID]Workspace, len(rawWorkspaces))
	for _, rw := range rawWorkspaces {
		var projID, targetID, identID ID
		var proj Project
		hasProj := false
		hasIdent := false

		if rw.project == "" {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "project",
				Message: "falta la referencia al proyecto",
			})
		} else if id, err := ParseID(rw.project); err != nil {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "project",
				Message: fmt.Sprintf("referencia a proyecto inexistente %q", rw.project),
			})
		} else if p, ok := projectMap[id]; !ok {
			if !projectSyntaxInvalid[id] {
				problems = append(problems, Problem{
					File:    rw.file,
					Field:   "project",
					Message: fmt.Sprintf("referencia a proyecto inexistente %q", rw.project),
				})
			}
		} else {
			projID = id
			proj = p
			hasProj = true
		}

		if rw.target == "" {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "target",
				Message: "falta la referencia al target",
			})
		} else if id, err := ParseID(rw.target); err != nil {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "target",
				Message: fmt.Sprintf("referencia a target inexistente %q", rw.target),
			})
		} else if _, ok := targetMap[id]; !ok {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "target",
				Message: fmt.Sprintf("referencia a target inexistente %q", rw.target),
			})
		} else {
			targetID = id
		}

		if rw.identity == "" {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "identity",
				Message: "falta la referencia a la identidad",
			})
		} else if id, err := ParseID(rw.identity); err != nil {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "identity",
				Message: fmt.Sprintf("referencia a identidad inexistente %q", rw.identity),
			})
		} else if _, ok := identityMap[id]; !ok {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "identity",
				Message: fmt.Sprintf("referencia a identidad inexistente %q", rw.identity),
			})
		} else {
			identID = id
			hasIdent = true
		}

		var icon Icon
		if rw.icon != nil {
			var err error
			if icon, err = ParseIcon(*rw.icon); err != nil {
				problems = append(problems, Problem{File: rw.file, Field: "icon", Message: err.Error()})
			}
		}

		if hasProj && hasIdent && !proj.AllowsIdentity(identID) {
			problems = append(problems, Problem{
				File:    rw.file,
				Field:   "identity",
				Message: fmt.Sprintf("la identidad %q no está permitida por el proyecto %q", identID, projID),
			})
		}

		if rw.id.String() != "" && len(problems) == 0 {
			workspaceMap[rw.id] = Workspace{
				id:       rw.id,
				project:  projID,
				target:   targetID,
				identity: identID,
				branch:   rw.branch,
				icon:     icon,
				ports:    rw.ports,
			}
		}
	}

	if len(problems) > 0 {
		sortProblems(problems)
		return Catalog{}, &ValidationError{Problems: problems}
	}

	return Catalog{
		format:     formatVersion,
		profile:    profile,
		identities: identityMap,
		targets:    targetMap,
		projects:   projectMap,
		workspaces: workspaceMap,
		agents:     agents,
	}, nil
}

func loadMeta(dir string) (int, []Problem) {
	relFile := "yoby.toml"
	data, err := os.ReadFile(filepath.Join(dir, relFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, []Problem{{
				File:    relFile,
				Message: "falta el archivo yoby.toml",
			}}
		}
		return 0, []Problem{{
			File:    relFile,
			Message: err.Error(),
		}}
	}

	var meta rawCatalogMeta
	probs := decodeStrictTOML(relFile, data, &meta)
	if len(probs) > 0 {
		return 0, probs
	}

	if meta.Format == nil {
		return 0, []Problem{{
			File:    relFile,
			Field:   "format",
			Message: "falta el campo obligatorio format",
		}}
	}

	if !slices.Contains(SupportedFormats, *meta.Format) {
		supported := make([]string, len(SupportedFormats))
		for i, v := range SupportedFormats {
			supported[i] = strconv.Itoa(v)
		}
		return 0, []Problem{{
			File:    relFile,
			Field:   "format",
			Message: fmt.Sprintf("versión de formato %d no soportada (versiones soportadas: %s)", *meta.Format, strings.Join(supported, ", ")),
		}}
	}

	return *meta.Format, nil
}

func loadFlatEntities(
	root, dirName string,
	parse func(relFile string, data []byte, expectedID string) (ID, []Problem),
) ([]ID, []Problem) {
	fullDir := filepath.Join(root, dirName)
	entries, err := os.ReadDir(fullDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{File: dirName, Message: err.Error()}}
	}

	var ids []ID
	var problems []Problem

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		relPath := filepath.ToSlash(filepath.Join(dirName, name))
		if entry.IsDir() || !strings.HasSuffix(name, ".toml") {
			problems = append(problems, Problem{
				File:    relPath,
				Message: "archivo inesperado en el directorio de entidades (solo se permiten archivos .toml)",
			})
			continue
		}

		data, err := os.ReadFile(filepath.Join(fullDir, name))
		if err != nil {
			problems = append(problems, Problem{File: relPath, Message: err.Error()})
			continue
		}

		stem := strings.TrimSuffix(name, ".toml")
		id, probs := parse(relPath, data, stem)
		problems = append(problems, probs...)
		if id.String() != "" {
			ids = append(ids, id)
		}
	}

	return ids, problems
}

func loadTargets(root string) ([]parsedTarget, []Problem) {
	dirName := "targets"
	fullDir := filepath.Join(root, dirName)
	entries, err := os.ReadDir(fullDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{File: dirName, Message: err.Error()}}
	}

	var targets []parsedTarget
	var problems []Problem

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		relPath := filepath.ToSlash(filepath.Join(dirName, name))
		if entry.IsDir() || !strings.HasSuffix(name, ".toml") {
			problems = append(problems, Problem{
				File:    relPath,
				Message: "archivo inesperado en el directorio de entidades (solo se permiten archivos .toml)",
			})
			continue
		}

		data, err := os.ReadFile(filepath.Join(fullDir, name))
		if err != nil {
			problems = append(problems, Problem{File: relPath, Message: err.Error()})
			continue
		}

		var raw rawTarget
		probs := decodeStrictTOML(relPath, data, &raw)
		stem := strings.TrimSuffix(name, ".toml")
		id, idProbs := resolveEntityID(relPath, stem, raw.ID, "archivo")
		probs = append(probs, idProbs...)

		targetRoot := DefaultTargetRoot
		if raw.SSH != "" {
			if err := ValidateSSHAlias(raw.SSH); err != nil {
				probs = append(probs, Problem{
					File:    relPath,
					Field:   "ssh",
					Message: err.Error(),
				})
			}
		}
		if raw.Root != nil {
			if err := config.ValidateAbsOrHome(*raw.Root); err != nil {
				probs = append(probs, Problem{
					File:    relPath,
					Field:   "root",
					Message: err.Error(),
				})
			} else {
				targetRoot = *raw.Root
			}
		}

		problems = append(problems, probs...)
		if id.String() != "" {
			targets = append(targets, parsedTarget{
				id:   id,
				ssh:  raw.SSH,
				root: targetRoot,
			})
		}
	}

	return targets, problems
}

func loadProjects(root string) ([]parsedProject, []Problem) {
	dirName := "projects"
	fullDir := filepath.Join(root, dirName)
	entries, err := os.ReadDir(fullDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{File: dirName, Message: err.Error()}}
	}

	var projects []parsedProject
	var problems []Problem

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		relDir := filepath.ToSlash(filepath.Join(dirName, name))
		if !entry.IsDir() {
			problems = append(problems, Problem{
				File:    relDir,
				Message: "archivo inesperado en projects/ (cada proyecto debe ser un directorio)",
			})
			continue
		}

		relFile := relDir + "/project.toml"
		data, err := os.ReadFile(filepath.Join(fullDir, name, "project.toml"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				// También validar el identificador del directorio aunque falte project.toml.
				if _, idErr := ParseID(name); idErr != nil {
					problems = append(problems, Problem{File: relDir, Message: idErr.Error()})
				}
				problems = append(problems, Problem{
					File:    relFile,
					Message: "falta el archivo project.toml del proyecto",
				})
				continue
			}
			problems = append(problems, Problem{File: relFile, Message: err.Error()})
			continue
		}

		var raw rawProject
		probs := decodeStrictTOML(relFile, data, &raw)
		id, idProbs := resolveEntityID(relFile, name, raw.ID, "directorio")
		probs = append(probs, idProbs...)
		problems = append(problems, probs...)

		// Archivos de mise del proyecto (opcionales, formato libre de mise).
		miseLayer, miseProbs := loadMiseLayer(root, emptyProjectMise(relDir))
		problems = append(problems, miseProbs...)
		miseImport, importProbs := loadMiseImport(root, relDir)
		problems = append(problems, importProbs...)
		ports, portProbs := loadProjectPorts(root, relDir)
		problems = append(problems, portProbs...)
		services, serviceProbs := loadProjectServices(root, relDir)
		problems = append(problems, serviceProbs...)
		tunnels, tunnelProbs := loadProjectTunnels(root, relDir)
		problems = append(problems, tunnelProbs...)

		if len(probs) == 0 || id.String() != "" {
			projects = append(projects, parsedProject{
				file:          relFile,
				id:            id,
				identities:    raw.Identities,
				repositories:  raw.Repositories,
				labels:        raw.Labels,
				icon:          raw.Icon,
				mise:          miseLayer,
				miseImport:    miseImport,
				ports:         ports,
				services:      services,
				tunnels:       tunnels,
				syntaxInvalid: hasTOMLSyntaxError(probs),
			})
		}
	}

	return projects, problems
}

func loadWorkspaces(root string) ([]parsedWorkspace, []Problem) {
	dirName := "workspaces"
	fullDir := filepath.Join(root, dirName)
	entries, err := os.ReadDir(fullDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{File: dirName, Message: err.Error()}}
	}

	var workspaces []parsedWorkspace
	var problems []Problem

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		relPath := filepath.ToSlash(filepath.Join(dirName, name))
		if entry.IsDir() || !strings.HasSuffix(name, ".toml") {
			problems = append(problems, Problem{
				File:    relPath,
				Message: "archivo inesperado en el directorio de entidades (solo se permiten archivos .toml)",
			})
			continue
		}

		data, err := os.ReadFile(filepath.Join(fullDir, name))
		if err != nil {
			problems = append(problems, Problem{File: relPath, Message: err.Error()})
			continue
		}

		var raw rawWorkspace
		probs := decodeStrictTOML(relPath, data, &raw)
		stem := strings.TrimSuffix(name, ".toml")
		id, idProbs := resolveEntityID(relPath, stem, raw.ID, "archivo")
		probs = append(probs, idProbs...)
		problems = append(problems, probs...)

		// Si hubo error de sintaxis TOML no validamos campos vacíos ficticios sobre el struct parcial.
		if !hasTOMLSyntaxError(probs) {
			ports, portProbs := parsePorts(relPath, raw.Ports)
			problems = append(problems, portProbs...)
			workspaces = append(workspaces, parsedWorkspace{
				ports:    ports,
				file:     relPath,
				id:       id,
				project:  raw.Project,
				target:   raw.Target,
				identity: raw.Identity,
				branch:   raw.Branch,
				icon:     raw.Icon,
			})
		}
	}

	return workspaces, problems
}

// ParseWorkspaceFile lee la ficha de un workspace fuera de la carpeta del
// catálogo, por ejemplo del último commit.
func ParseWorkspaceFile(id ID, data []byte) (Workspace, error) {
	file := WorkspaceFile(id)
	var raw rawWorkspace
	if probs := decodeStrictTOML(file, data, &raw); len(probs) > 0 {
		return Workspace{}, &ValidationError{Problems: probs}
	}
	ws := Workspace{id: id, branch: raw.Branch}
	for _, ref := range []struct {
		dst   *ID
		field string
		value string
	}{{&ws.project, "project", raw.Project}, {&ws.target, "target", raw.Target}, {&ws.identity, "identity", raw.Identity}} {
		parsed, err := ParseID(ref.value)
		if err != nil {
			return Workspace{}, &ValidationError{Problems: []Problem{{File: file, Field: ref.field, Message: err.Error()}}}
		}
		*ref.dst = parsed
	}
	if raw.Icon != nil {
		icon, err := ParseIcon(*raw.Icon)
		if err != nil {
			return Workspace{}, &ValidationError{Problems: []Problem{{File: file, Field: "icon", Message: err.Error()}}}
		}
		ws.icon = icon
	}
	ports, probs := parsePorts(file, raw.Ports)
	if len(probs) > 0 {
		return Workspace{}, &ValidationError{Problems: probs}
	}
	ws.ports = ports
	return ws, nil
}

// ParseTargetFile lee la ficha de un target fuera de la carpeta del catálogo,
// por ejemplo del último commit.
func ParseTargetFile(id ID, data []byte) (Target, error) {
	file := TargetFile(id)
	var raw rawTarget
	probs := decodeStrictTOML(file, data, &raw)
	if len(probs) == 0 {
		_, idProbs := resolveEntityID(file, id.String(), raw.ID, "archivo")
		probs = append(probs, idProbs...)
		if raw.SSH != "" {
			if err := ValidateSSHAlias(raw.SSH); err != nil {
				probs = append(probs, Problem{File: file, Field: "ssh", Message: err.Error()})
			}
		}
		if raw.Root != nil {
			if err := config.ValidateAbsOrHome(*raw.Root); err != nil {
				probs = append(probs, Problem{File: file, Field: "root", Message: err.Error()})
			}
		}
	}
	if len(probs) > 0 {
		return Target{}, &ValidationError{Problems: probs}
	}
	t := Target{id: id, ssh: raw.SSH}
	if raw.Root != nil {
		t.root = *raw.Root
	}
	return t, nil
}

// TargetFile es la ruta de la ficha de un target dentro del catálogo.
func TargetFile(id ID) string { return "targets/" + id.String() + ".toml" }

// IdentityFile es la ruta de la ficha de una identidad dentro del catálogo.
func IdentityFile(id ID) string { return "identities/" + id.String() + ".toml" }

// WorkspaceFile es la ruta de la ficha de un workspace dentro del catálogo.
func WorkspaceFile(id ID) string { return "workspaces/" + id.String() + ".toml" }

func hasTOMLSyntaxError(probs []Problem) bool {
	for _, p := range probs {
		if p.Field == "" && p.Line > 0 {
			return true
		}
	}
	return false
}

func resolveEntityID(relFile, expectedName, declaredID, kindLabel string) (ID, []Problem) {
	var probs []Problem
	id, err := ParseID(expectedName)
	if err != nil {
		probs = append(probs, Problem{
			File:    relFile,
			Message: err.Error(),
		})
	}
	if declaredID != "" && declaredID != expectedName {
		probs = append(probs, Problem{
			File:    relFile,
			Field:   "id",
			Message: fmt.Sprintf("el identificador %q no coincide con el nombre del %s %q", declaredID, kindLabel, expectedName),
		})
	}
	return id, probs
}

func decodeStrictTOML(relFile string, data []byte, dst any) []Problem {
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	err := dec.Decode(dst)
	if err == nil {
		return nil
	}

	var strictErr *toml.StrictMissingError
	if errors.As(err, &strictErr) {
		probs := make([]Problem, 0, len(strictErr.Errors))
		for _, de := range strictErr.Errors {
			line, _ := de.Position()
			field := strings.Join(de.Key(), ".")
			probs = append(probs, Problem{
				File:    relFile,
				Line:    line,
				Field:   field,
				Message: fmt.Sprintf("campo desconocido %q", field),
			})
		}
		return probs
	}

	var decodeErr *toml.DecodeError
	if errors.As(err, &decodeErr) {
		line, _ := decodeErr.Position()
		return []Problem{{
			File:    relFile,
			Line:    line,
			Field:   strings.Join(decodeErr.Key(), "."),
			Message: decodeErr.Error(),
		}}
	}

	return []Problem{{
		File:    relFile,
		Message: err.Error(),
	}}
}
