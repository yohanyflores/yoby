package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// servicesWorld son los servicios del Docker falso: sus volúmenes, las imágenes
// que hay y cómo se porta cada uno al encenderse.
type servicesWorld struct {
	compose fakeCompose
	volumes []local.VolumeInfo
	// images son las imágenes que hay; ports, los puertos que declaran.
	images map[string][]uint16
	// health es la salud con que arranca un servicio (sin entrada, no tiene
	// healthcheck), y exit, el código con que termina enseguida.
	health map[string]string
	exit   map[string]int
	// upErr es lo que dice compose al levantar un servicio.
	upErr map[string]error
	logs  map[string]string
	// onPull corre al descargar una imagen, sin la exclusión.
	onPull func(image string)
	pulled []string
	ups    []plan.ComposeServiceUpStep
	// files son los services.json con que se levantó cada servicio.
	files []string
	boots int
}

func (w *servicesWorld) nextID(prefix string) (id, startedAt string) {
	w.boots++
	return fmt.Sprintf("%s-%d", prefix, w.boots), fmt.Sprintf("2026-12-30T00:00:%02dZ", w.boots)
}

// applyServiceStep hace lo que hace Docker con un paso; lo llama Apply, con el
// candado de d.
func (w *servicesWorld) applyServiceStep(d *dockerWorld, step plan.Step) error {
	switch s := step.(type) {
	case plan.ComposeUpStep:
		if w.images == nil {
			return nil
		}
		if s.Recreate {
			d.containers = slices.DeleteFunc(d.containers, func(c local.ContainerInfo) bool {
				return c.Labels[workspace.LabelComposeService] == workspace.ComposeService
			})
		}
		id, at := w.nextID("cid")
		for i := range d.containers {
			if c := &d.containers[i]; c.Labels[workspace.LabelComposeService] == workspace.ComposeService {
				if !c.Running {
					c.Running, c.StartedAt = true, at
				}
				c.Health = workspace.HealthHealthy
				return nil
			}
		}
		d.containers = append(d.containers, local.ContainerInfo{
			ID: id, ImageID: testExperienceID, Running: true, Health: workspace.HealthHealthy, StartedAt: at,
			Labels: map[string]string{workspace.LabelComposeProject: s.Project, workspace.LabelComposeService: workspace.ComposeService},
			Mounts: workspaceMounts(filepath.Dir(s.ProjectDir)),
		})
	case plan.ImagePullStep:
		if w.images == nil {
			return nil
		}
		w.pulled = append(w.pulled, s.Image)
		if w.onPull != nil {
			w.onPull(s.Image)
		}
		w.images[s.Image] = nil
	case plan.ComposeServiceUpStep:
		return w.up(d, s)
	case plan.VolumeRemoveStep:
		i := slices.IndexFunc(w.volumes, func(v local.VolumeInfo) bool { return v.Name == s.Volume })
		if i < 0 {
			return nil
		}
		for k, v := range s.Labels {
			if w.volumes[i].Labels[k] != v {
				return fmt.Errorf("el volumen %s es de otra raíz", s.Volume)
			}
		}
		w.volumes = slices.Delete(w.volumes, i, i+1)
	}
	return nil
}

func workspaceMounts(wsDir string) []local.ContainerMount {
	return []local.ContainerMount{
		{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir},
	}
}

func (w *servicesWorld) up(d *dockerWorld, s plan.ComposeServiceUpStep) error {
	w.ups = append(w.ups, s)
	data, err := os.ReadFile(s.File)
	if err != nil {
		return err
	}
	w.files = append(w.files, string(data))
	if err := w.upErr[s.Service]; err != nil {
		return err
	}
	var file struct {
		Services map[string]struct {
			Image   string            `json:"image"`
			Labels  map[string]string `json:"labels"`
			Volumes []struct {
				Source string `json:"source"`
			} `json:"volumes"`
		} `json:"services"`
		Volumes map[string]struct {
			Name   string            `json:"name"`
			Labels map[string]string `json:"labels"`
		} `json:"volumes"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	svc, ok := file.Services[s.Service]
	if !ok {
		return composeRejects("no such service: " + s.Service)
	}
	if _, ok := w.images[svc.Image]; !ok {
		return composeRejects("No such image: " + svc.Image)
	}
	id, at := w.nextID(s.Service)
	labels := map[string]string{workspace.LabelComposeProject: s.Project, workspace.LabelComposeService: s.Service}
	for k, v := range svc.Labels {
		labels[k] = v
	}
	c := local.ContainerInfo{ID: id, ImageRef: svc.Image, Running: true, Health: w.health[s.Service], StartedAt: at, Labels: labels}
	if code, ok := w.exit[s.Service]; ok {
		c.Running, c.ExitCode = false, code
	}
	for _, m := range svc.Volumes {
		v := file.Volumes[m.Source]
		c.Mounts = append(c.Mounts, local.ContainerMount{Type: "volume", Name: v.Name})
		if !slices.ContainsFunc(w.volumes, func(have local.VolumeInfo) bool { return have.Name == v.Name }) {
			vl := map[string]string{workspace.LabelComposeProject: s.Project}
			for k, val := range v.Labels {
				vl[k] = val
			}
			w.volumes = append(w.volumes, local.VolumeInfo{Name: v.Name, Labels: vl})
		}
	}
	i := slices.IndexFunc(d.containers, func(have local.ContainerInfo) bool {
		return have.Labels[workspace.LabelComposeProject] == s.Project && have.Labels[workspace.LabelComposeService] == s.Service
	})
	switch {
	case i < 0:
		d.containers = append(d.containers, c)
	case s.Recreate:
		d.containers[i] = c
	default:
		d.containers[i].Running, d.containers[i].StartedAt = c.Running, at
	}
	return nil
}

// useServices conecta los servicios del Docker falso y declara services.yaml
// en el proyecto api. Las imágenes de images ya están descargadas.
func (f *lifecycleFixture) useServices(t *testing.T, fragment string, images ...string) {
	t.Helper()
	f.docker.images = map[string][]uint16{}
	for _, i := range images {
		f.docker.images[i] = nil
	}
	f.docker.health, f.docker.exit = map[string]string{}, map[string]int{}
	f.docker.upErr, f.docker.logs = map[string]error{}, map[string]string{}
	f.setDocker(func(d *openDeps) {
		details, inspect := d.dockerImageDetails, d.dockerInspectImage
		d.dockerImageDetails = func(ctx context.Context, ref string) (local.ImageInfo, error) {
			f.docker.mu.Lock()
			ports, ok := f.docker.images[ref]
			f.docker.mu.Unlock()
			if ok {
				return local.ImageInfo{Ports: ports}, nil
			}
			return details(ctx, ref)
		}
		d.dockerInspectImage = func(ctx context.Context, ref string) (string, error) {
			if !strings.Contains(fragment, ref) {
				return inspect(ctx, ref)
			}
			f.docker.mu.Lock()
			defer f.docker.mu.Unlock()
			if _, ok := f.docker.images[ref]; ok {
				return "sha256:" + ref, nil
			}
			return "", fmt.Errorf("%w: %s", local.ErrDockerImageMissing, ref)
		}
		d.services = serviceDocker{
			composeConfig: f.docker.compose.ComposeConfig,
			composeCheck:  f.docker.compose.ComposeCheck,
			volumes: func(_ context.Context, project string) ([]local.VolumeInfo, error) {
				f.docker.mu.Lock()
				defer f.docker.mu.Unlock()
				var out []local.VolumeInfo
				for _, v := range f.docker.volumes {
					if v.Labels[workspace.LabelComposeProject] == project || strings.HasPrefix(v.Name, project+"_") {
						out = append(out, v)
					}
				}
				return out, nil
			},
			logs: func(_ context.Context, id string, _ int) (string, error) {
				f.docker.mu.Lock()
				defer f.docker.mu.Unlock()
				for _, c := range f.docker.containers {
					if c.ID == id {
						return f.docker.logs[c.Labels[workspace.LabelComposeService]], nil
					}
				}
				return "", errors.New("no existe")
			},
			followLogs: func(ctx context.Context, id string, _ int, w io.Writer) error {
				_, err := io.WriteString(w, "línea de "+strings.Split(id, "-")[0]+"\n")
				return err
			},
		}
	})
	f.declareServices(t, fragment)
}

func (f *lifecycleFixture) declareServices(t *testing.T, fragment string) {
	t.Helper()
	writeFixture(t, filepath.Join(f.fx.catalogDir, "projects", "api", "services.yaml"), fragment, 0o644)
}

// service es el contenedor de un servicio en el Docker falso, o nil.
func (f *lifecycleFixture) service(name string) *local.ContainerInfo {
	f.docker.mu.Lock()
	defer f.docker.mu.Unlock()
	for _, c := range f.docker.containers {
		if c.Labels[workspace.LabelComposeService] == name {
			return &c
		}
	}
	return nil
}

func (f *lifecycleFixture) serviceRunning(name string) bool {
	c := f.service(name)
	return c != nil && c.Running
}

func (f *lifecycleFixture) serviceDeps() serviceDeps {
	return serviceDeps{lifecycleDeps: f.deps, forwards: func(string) []local.ForwardRecord { return nil }}
}

func (f *lifecycleFixture) serviceStart(names ...string) (ServiceRunResult, error) {
	return serviceStartAt(context.Background(), f.fx.catalogDir, f.fx.localFile, ServiceRunOptions{Workspace: f.ws, Services: names}, false, f.serviceDeps())
}

func (f *lifecycleFixture) serviceRestart(names ...string) (ServiceRunResult, error) {
	return serviceStartAt(context.Background(), f.fx.catalogDir, f.fx.localFile, ServiceRunOptions{Workspace: f.ws, Services: names}, true, f.serviceDeps())
}

func (f *lifecycleFixture) serviceStop(names ...string) (ServiceRunResult, error) {
	return serviceStopAt(context.Background(), f.fx.catalogDir, f.fx.localFile, ServiceRunOptions{Workspace: f.ws, Services: names}, f.serviceDeps())
}

func (f *lifecycleFixture) serviceList(t *testing.T) map[string]ServiceInfo {
	t.Helper()
	res, err := serviceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, f.ws, f.serviceDeps())
	if err != nil {
		t.Fatalf("service list: %v", err)
	}
	out := map[string]ServiceInfo{}
	for _, s := range res.Services {
		out[s.Name] = s
	}
	return out
}

func (f *lifecycleFixture) serviceReset(name string, yes bool) (ServiceResetResult, error) {
	return serviceResetAt(context.Background(), f.fx.catalogDir, f.fx.localFile, ServiceResetOptions{Workspace: f.ws, Service: name, Yes: yes}, f.serviceDeps())
}

// secret es la contraseña guardada en el target.
func (f *lifecycleFixture) secret(t *testing.T) workspace.ServicesSecret {
	t.Helper()
	data, err := os.ReadFile(workspace.ServicesSecretPath(f.wsDir))
	if err != nil {
		t.Fatal(err)
	}
	s, err := workspace.ParseServicesSecret(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// quickServices acorta las esperas de los servicios.
func quickServices(t *testing.T) {
	t.Helper()
	wait, poll, settle, health := serviceLockWait, servicePoll, serviceSettle, serviceHealthWait
	serviceLockWait, servicePoll, serviceSettle, serviceHealthWait = 2*time.Second, time.Millisecond, 5*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { serviceLockWait, servicePoll, serviceSettle, serviceHealthWait = wait, poll, settle, health })
}

// runningServices es un workspace en marcha con sus servicios declarados.
func runningServices(t *testing.T, f *lifecycleFixture, fragment string, images ...string) {
	t.Helper()
	quickServices(t)
	f.docker.add(f.ws, f.wsDir, true)
	f.docker.containers[len(f.docker.containers)-1].StartedAt = "2026-12-30T00:00:00Z"
	f.docker.containers[len(f.docker.containers)-1].Health = workspace.HealthHealthy
	root := filepath.Dir(filepath.Dir(f.wsDir))
	for _, sub := range workspace.WorkspaceSubdirs {
		if err := os.MkdirAll(filepath.Join(f.wsDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	f.useServices(t, fragment, images...)
}
