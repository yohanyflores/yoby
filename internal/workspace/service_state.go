package workspace

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Estados de un servicio.
const (
	ServiceStopped  = "stopped"
	ServiceStarting = "starting"
	ServiceRunning  = "running"
	ServiceFailed   = "failed"
)

// ServiceContainer es lo que el núcleo necesita saber del contenedor de un
// servicio.
type ServiceContainer struct {
	ID        string
	Service   string
	Image     string
	Running   bool
	Health    string
	ExitCode  int
	StartedAt string
	Labels    map[string]string
	// Volumes son los nombres en Docker de los volúmenes que monta.
	Volumes []string
}

// stopCodes son los códigos de un programa que terminó bien o porque se lo
// pidió una señal de apagado: el servicio está apagado, no con fallas.
var stopCodes = []int{0, 128 + 2, 128 + 9, 128 + 15}

// State es el estado del servicio de c, que es nil si no tiene contenedor.
// code es su código, si terminó con una falla.
func (c *ServiceContainer) State() (state string, code *int) {
	switch {
	case c == nil:
		return ServiceStopped, nil
	case c.Running && c.Health == "starting":
		return ServiceStarting, nil
	case c.Running && c.Health == "unhealthy":
		return ServiceFailed, nil
	case c.Running:
		return ServiceRunning, nil
	case slices.Contains(stopCodes, c.ExitCode):
		return ServiceStopped, nil
	}
	n := c.ExitCode
	return ServiceFailed, &n
}

// ServiceVolume es un volumen de un servicio en Docker.
type ServiceVolume struct {
	Name   string
	Labels map[string]string
}

// ServicesState es lo observado de los servicios de un workspace.
type ServicesState struct {
	RootHash   string
	Containers []ServiceContainer
	Volumes    []ServiceVolume
}

// Container busca el contenedor del servicio name.
func (s ServicesState) Container(name string) *ServiceContainer {
	for i := range s.Containers {
		if s.Containers[i].Service == name {
			return &s.Containers[i]
		}
	}
	return nil
}

// Foreign describe los contenedores y volúmenes que no creó esta raíz.
func (s ServicesState) Foreign() []string {
	var out []string
	for _, c := range s.Containers {
		if c.Labels[LabelServiceRoot] != s.RootHash {
			out = append(out, fmt.Sprintf("el contenedor %.12s del servicio %s", c.ID, c.Service))
		}
	}
	for _, v := range s.Volumes {
		if v.Labels[LabelServiceRoot] != s.RootHash {
			out = append(out, "el volumen "+v.Name)
		}
	}
	return out
}

// VolumeOwners es ServicesRender.VolumeOwners.
func (s ServicesState) VolumeOwners() map[string]string {
	out := map[string]string{}
	for _, v := range s.Volumes {
		if owner := v.Labels[LabelService]; owner != "" {
			out[v.Name] = owner
		}
	}
	return out
}

// Leftovers son los servicios con un contenedor o con datos que no están en
// declared, en orden.
func (s ServicesState) Leftovers(declared []string) []string {
	var out []string
	add := func(name string) {
		if name != "" && !slices.Contains(declared, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, c := range s.Containers {
		add(c.Service)
	}
	for _, v := range s.Volumes {
		add(v.Labels[LabelService])
	}
	slices.Sort(out)
	return out
}

// WithData son los servicios que tienen algún volumen, con nombre o de los que
// declara su imagen, en orden.
func (s ServicesState) WithData() []string {
	var out []string
	add := func(name string) {
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, c := range s.Containers {
		if len(c.Volumes) > 0 {
			add(c.Service)
		}
	}
	for _, v := range s.Volumes {
		add(v.Labels[LabelService])
	}
	slices.Sort(out)
	return out
}

// StaleData son los servicios de set con datos, o con un contenedor, creados
// con una contraseña que no es la de secret: encenderlos los dejaría con una
// base que no acepta a nadie.
func (s ServicesState) StaleData(set Services, project string, secret ServicesSecret) map[string]bool {
	stale := map[string]bool{}
	other := func(labels map[string]string) bool { return labels[LabelServicePassword] != secret.ID }
	for _, svc := range set.list {
		if c := s.Container(svc.name); c != nil && other(c.Labels) {
			stale[svc.name] = true
		}
		for _, short := range svc.Volumes() {
			full := ServiceVolumeName(project, short)
			if i := slices.IndexFunc(s.Volumes, func(v ServiceVolume) bool { return v.Name == full }); i >= 0 && other(s.Volumes[i].Labels) {
				stale[svc.name] = true
			}
		}
	}
	return stale
}

// Outdated dice si el contenedor c se creó con otra configuración de svc.
func (s Service) Outdated(c *ServiceContainer) bool {
	return c != nil && c.Labels[LabelServiceConfig] != s.hash
}

// PlanServiceUp escribe `.yoby/services.json` y levanta un servicio. El
// contenido lleva la contraseña: el plan solo se aplica, no se muestra.
func PlanServiceUp(rootDir, workspaceDir string, wsID catalog.ID, project string, content []byte, service string, recreate bool) plan.Plan {
	p := PlanServicesFile(rootDir, wsID, content)
	file := ServicesFilePath(workspaceDir)
	p.Add(plan.ComposeServiceUpStep{
		Project: project, File: file, EnvFile: ComposeEnvPath(workspaceDir),
		ProjectDir: strings.TrimSuffix(file, "/"+ServicesFile), Service: service, Recreate: recreate,
	})
	return p
}

// ServiceReset es lo que borra vaciar un servicio.
type ServiceReset struct {
	Service string
	// Container es su contenedor, o "" si no tiene, y Running, si corría.
	Container string
	Running   bool
	// Volumes son los nombres en Docker de los volúmenes que existen.
	Volumes []string
	// SharedWith son los otros servicios que usan alguno de sus volúmenes:
	// con alguno, no se borra nada. Shared es el volumen.
	SharedWith []string
	Shared     string
}

// PlanReset decide qué se borra al vaciar name. found es false si no hay un
// servicio con ese nombre, ni declarado ni de antes.
func (s ServicesState) PlanReset(set Services, project, name string) (_ ServiceReset, found bool) {
	r := ServiceReset{Service: name}
	svc, declared := set.Get(name)
	mine := map[string]bool{}
	for _, short := range svc.Volumes() {
		mine[ServiceVolumeName(project, short)] = true
	}
	if c := s.Container(name); c != nil {
		found, r.Container, r.Running = true, c.ID, c.Running
		for _, v := range c.Volumes {
			mine[v] = true
		}
	}
	users := func(volume string) []string {
		var out []string
		for _, other := range set.list {
			for _, short := range other.Volumes() {
				if other.name != name && ServiceVolumeName(project, short) == volume {
					out = append(out, other.name)
				}
			}
		}
		for _, c := range s.Containers {
			if c.Service != name && slices.Contains(c.Volumes, volume) && !slices.Contains(out, c.Service) {
				out = append(out, c.Service)
			}
		}
		slices.Sort(out)
		return out
	}
	for _, v := range s.Volumes {
		others := users(v.Name)
		switch {
		case mine[v.Name] && len(others) > 0:
			r.Shared, r.SharedWith, found = v.Name, others, true
		case mine[v.Name], v.Labels[LabelService] == name && len(others) == 0:
			// De este servicio, también si el fragmento ya no lo nombra.
			r.Volumes, found = append(r.Volumes, v.Name), true
		}
	}
	return r, found || declared
}

// Plan borra el contenedor, con sus volúmenes anónimos, y los volúmenes.
func (r ServiceReset) Plan(rootHash string) plan.Plan {
	var p plan.Plan
	if r.Container != "" {
		p.Add(plan.ContainerRemoveStep{Container: r.Container, Volumes: true})
	}
	for _, v := range r.Volumes {
		p.Add(plan.VolumeRemoveStep{Volume: v, Labels: map[string]string{LabelServiceRoot: rootHash}})
	}
	return p
}

// PlanStopServices detiene los servicios names que están en marcha; con names
// nil, todos. Van al revés de order, el orden en que se encienden, para que
// cada uno se apague antes que aquellos de los que depende.
func (s ServicesState) PlanStopServices(names, order []string) (p plan.Plan, stopped []string) {
	containers := slices.Clone(s.Containers)
	slices.SortStableFunc(containers, func(a, b ServiceContainer) int {
		return cmp.Compare(slices.Index(order, b.Service), slices.Index(order, a.Service))
	})
	for _, c := range containers {
		if c.Running && (names == nil || slices.Contains(names, c.Service)) {
			p.Add(plan.ContainerStopStep{Container: c.ID})
			stopped = append(stopped, c.Service)
		}
	}
	slices.Sort(stopped)
	return p, stopped
}

// PlanDeleteServices borra todos los contenedores y volúmenes de los
// servicios: primero los contenedores, que retienen los volúmenes.
func (s ServicesState) PlanDeleteServices() plan.Plan {
	var p plan.Plan
	for _, c := range s.Containers {
		p.Add(plan.ContainerRemoveStep{Container: c.ID, Volumes: true})
	}
	for _, v := range s.Volumes {
		p.Add(plan.VolumeRemoveStep{Volume: v.Name, Labels: map[string]string{LabelServiceRoot: s.RootHash}})
	}
	return p
}
