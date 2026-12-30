package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Encender los servicios de un workspace (ADR-0049): lo que comparten `open`,
// `lane open` y `yoby service`.

// serviceLogLines son las líneas de la salida de un servicio que cita un error.
const serviceLogLines = 10

// Plazos del encendido. Son variables para los tests.
var (
	// serviceLockWait es cuánto se espera a que otro comando suelte el
	// workspace al volver a tomarlo a mitad de un encendido.
	serviceLockWait = 30 * time.Second
	servicePoll     = 500 * time.Millisecond
	// serviceSettle es cuánto tiene que seguir corriendo un servicio sin
	// healthcheck para darlo por encendido.
	serviceSettle = 2 * time.Second
	// serviceHealthWait es el tope de la espera de un healthcheck. Docker
	// suele decidir antes, con los intentos que declara el servicio.
	serviceHealthWait = 15 * time.Minute
)

// serviceSecretStandIn ocupa el lugar de la contraseña al validar.
var serviceSecretStandIn = workspace.ServicesSecret{ID: "0000000000000000", Password: catalog.ServicesPasswordStandIn}

// serviceComposer es lo que hace falta para homologar un fragmento: el puerto
// del target o, al editar, el Docker del host.
type serviceComposer interface {
	ComposeConfig(ctx context.Context, fragment []byte) ([]byte, error)
	ComposeCheck(ctx context.Context, project string, file []byte) error
}

// homologateServices convierte un fragmento en servicios válidos. notices son
// los avisos de lo que se quitó, también cuando compose falla. wsID es vacío
// al editar.
func homologateServices(ctx context.Context, composer serviceComposer, content []byte, wsID catalog.ID) (_ workspace.Services, notices []string, err error) {
	none := workspace.Services{}
	checked, err := workspace.CheckServicesFragment(content, wsID)
	if err != nil {
		return none, notices, servicesFragmentError(err)
	}
	for _, n := range checked.Notices {
		notices = append(notices, n.String())
	}
	if checked.Empty {
		return none, notices, nil
	}
	canonical, err := composer.ComposeConfig(ctx, checked.Compose)
	if err != nil {
		return none, notices, servicesFragmentError(err)
	}
	set, err := workspace.ParseServices(checked, canonical)
	if err != nil {
		return none, notices, servicesFragmentError(err)
	}
	// El archivo que resulta, con otra contraseña: compose lo cita si no le
	// sirve.
	file, err := workspace.RenderServices(set, workspace.ServicesRender{Project: "yoby-check", RootHash: "0", Secret: serviceSecretStandIn})
	if err != nil {
		return none, notices, servicesFragmentError(err)
	}
	if err := composer.ComposeCheck(ctx, "yoby-check", file); err != nil {
		return none, notices, servicesFragmentError(err)
	}
	return set, notices, nil
}

func servicesFragmentError(err error) error {
	var cmdErr *local.CommandError
	switch {
	case findTransport(err) != nil:
		return findTransport(err)
	case errors.Is(err, workspace.ErrServicesUnsupported):
		return WrapError(CategoryGeneral, "services.unsupported", interaction.DisplayLines(err.Error()), err)
	case errors.As(err, &cmdErr):
		return WrapError(CategoryGeneral, "services.invalid", "compose no acepta "+catalog.ProjectServicesFile+": "+interaction.DisplayLines(cmdErr.Tail(serviceLogLines)), err)
	case errors.Is(err, workspace.ErrServicesInvalid):
		return WrapError(CategoryGeneral, "services.invalid", catalog.ProjectServicesFile+": "+interaction.DisplayLines(err.Error()), err)
	case errors.Is(err, local.ErrDockerComposeUnavailable):
		return WrapError(CategoryGeneral, "docker.compose_unavailable", err.Error(), err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	return mapContainerLookupError(err)
}

// homologated guarda los fragmentos ya homologados de este proceso: el control
// consulta los servicios cada pocos segundos, y compose tarda.
var homologated sync.Map // homologatedKey → homologatedValue

type homologatedKey struct{ project, workspace, content string }

type homologatedValue struct {
	set     workspace.Services
	notices []string
}

// services homologa los servicios del proyecto en el target de c.
func (c connectedWorkspace) services(ctx context.Context, proj catalog.Project) (workspace.Services, []string, error) {
	fragment := proj.Services()
	if !fragment.Declared() {
		return workspace.Services{}, nil, nil
	}
	key := homologatedKey{c.project, c.id.String(), string(fragment.Content())}
	if v, ok := homologated.Load(key); ok {
		v := v.(homologatedValue)
		// Quien los recibe les agrega los suyos.
		return v.set, slices.Clone(v.notices), nil
	}
	set, notices, err := homologateServices(ctx, c.port, fragment.Content(), c.id)
	if err == nil {
		homologated.Store(key, homologatedValue{set, slices.Clone(notices)})
	}
	return set, notices, err
}

// servicesState observa los servicios del workspace; los de otra raíz son un
// error.
func (c connectedWorkspace) servicesState(ctx context.Context) (workspace.ServicesState, error) {
	return observeServicesState(ctx, c.port, c.root, c.project, c.id)
}

func observeServicesState(ctx context.Context, port targetPort, rootDir, project string, id catalog.ID) (workspace.ServicesState, error) {
	obs, err := port.ObserveServices(ctx, rootDir, project)
	if err != nil {
		if t := findTransport(err); t != nil {
			return workspace.ServicesState{}, t
		}
		return workspace.ServicesState{}, mapContainerLookupError(err)
	}
	st := workspace.ServicesState{RootHash: obs.RootHash}
	for _, info := range obs.Containers {
		st.Containers = append(st.Containers, toServiceContainer(info))
	}
	for _, v := range obs.Volumes {
		st.Volumes = append(st.Volumes, workspace.ServiceVolume{Name: v.Name, Labels: v.Labels})
	}
	if foreign := st.Foreign(); len(foreign) > 0 {
		return workspace.ServicesState{}, NewError(CategoryGeneral, "workspace.foreign_container", fmt.Sprintf(
			"%s: %s, de otra raíz de yoby con un workspace del mismo nombre; no se tocó nada", id, strings.Join(foreign, ", ")))
	}
	return st, nil
}

func toServiceContainer(info local.ContainerInfo) workspace.ServiceContainer {
	c := workspace.ServiceContainer{ID: info.ID, Service: info.Labels[workspace.LabelComposeService], Image: info.ImageRef, Running: info.Running,
		Health: info.Health, ExitCode: info.ExitCode, StartedAt: info.StartedAt, Labels: info.Labels}
	for _, m := range info.Mounts {
		if m.Type == "volume" && m.Name != "" {
			c.Volumes = append(c.Volumes, m.Name)
		}
	}
	return c
}

// readServicesSecret lee la contraseña de los servicios; una vacía si el
// workspace todavía no tiene.
func (c connectedWorkspace) readServicesSecret() (workspace.ServicesSecret, error) {
	return readServicesSecret(c.port, c.dir, c.id)
}

func readServicesSecret(port targetPort, wsDir string, id catalog.ID) (workspace.ServicesSecret, error) {
	data, err := port.ReadMetaFile(wsDir, workspace.ServicesSecretFile)
	if err != nil {
		if t := findTransport(err); t != nil {
			return workspace.ServicesSecret{}, t
		}
		return workspace.ServicesSecret{}, WrapError(CategoryGeneral, "workspace.invalid", fmt.Sprintf(
			"no se pudo leer la contraseña de los servicios de %s: %v", id, err), err)
	}
	if data == nil {
		return workspace.ServicesSecret{}, nil
	}
	secret, err := workspace.ParseServicesSecret(data)
	if err != nil {
		return workspace.ServicesSecret{}, NewError(CategoryGeneral, "workspace.invalid", fmt.Sprintf(
			"%s %v", workspace.ServicesSecretPath(wsDir), err))
	}
	return secret, nil
}

// publishServicesSecret deja lista la contraseña y su capa de mise si el
// proyecto declara servicios, y quita la capa si no. La llama quien tiene la
// exclusión del workspace.
func publishServicesSecret(ctx context.Context, port targetPort, rootDir, wsDir string, id catalog.ID, declared bool) (workspace.ServicesSecret, error) {
	secret, err := readServicesSecret(port, wsDir, id)
	if err != nil {
		return workspace.ServicesSecret{}, err
	}
	var p plan.Plan
	switch {
	case declared && secret.Zero():
		secret = workspace.NewServicesSecret()
		p = workspace.PlanServicesSecret(rootDir, id, secret, true)
	case declared:
		p = workspace.PlanServicesSecret(rootDir, id, secret, false)
	default:
		// También sin el archivo de la contraseña: la capa pudo quedar.
		p = workspace.PlanServicesLayerRemove(rootDir, id)
	}
	if err := port.Apply(ctx, p); err != nil {
		return workspace.ServicesSecret{}, hidePassword(mapTargetApplyError(err), secret)
	}
	return secret, nil
}

// hidePassword oculta la contraseña de los servicios en un error.
func hidePassword(err error, secret workspace.ServicesSecret) error {
	if err == nil || secret.Hide(err.Error()) == err.Error() {
		return err
	}
	if e, ok := AsError(err); ok {
		out := *e
		out.Message = secret.Hide(e.Message)
		if e.Cause != nil {
			out.Cause = &hiddenError{text: secret.Hide(e.Cause.Error()), err: e.Cause}
		}
		return &out
	}
	return &hiddenError{text: secret.Hide(err.Error()), err: err}
}

// hiddenError es un error con la contraseña oculta en su texto.
type hiddenError struct {
	text string
	err  error
}

func (e *hiddenError) Error() string { return e.text }

func (e *hiddenError) Is(target error) bool { return errors.Is(e.err, target) }

// serviceRunner enciende servicios de un workspace en marcha. Toma la exclusión
// del workspace por partes: nunca mientras descarga o espera.
type serviceRunner struct {
	connectedWorkspace
	set    workspace.Services
	secret workspace.ServicesSecret
	// boot es el arranque del contenedor del workspace en que empezó: si
	// cambia, no enciende nada más.
	boot     workspace.ContainerBoot
	progress io.Writer
}

func bootOf(info local.ContainerInfo) workspace.ContainerBoot {
	return workspace.ContainerBoot{ID: info.ID, StartedAt: info.StartedAt}
}

// serviceOutcome es cómo terminó el encendido de un servicio.
type serviceOutcome struct {
	Name string
	// Already dice que ya estaba encendido.
	Already bool
	Err     *Error
}

// errBootChanged: el workspace se apagó, se borró o se recreó mientras tanto.
var errBootChanged = errors.New("el workspace se apagó, se borró o se recreó mientras tanto")

func (r *serviceRunner) say(format string, args ...any) {
	if r.progress != nil {
		_, _ = fmt.Fprintf(r.progress, format+"\n", args...)
	}
}

func startFailed(format string, args ...any) *Error {
	return NewError(CategoryGeneral, "service.start_failed", fmt.Sprintf(format, args...))
}

// start enciende names y lo que necesitan, en orden, y espera a que queden
// listos. recreate vuelve a crear los de names. Un servicio que falla no
// impide los demás: queda en su resultado. Solo es un error lo que impide
// seguir: la cancelación o un corte de la conexión.
func (r *serviceRunner) start(ctx context.Context, names []string, recreate bool) ([]serviceOutcome, error) {
	order := r.set.StartOrder(names)
	outcomes := make([]serviceOutcome, 0, len(order))
	failed := map[string]bool{}
	waited := map[string]*Error{}
	fail := func(name string, err *Error) {
		failed[name] = true
		for i := range outcomes {
			if outcomes[i].Name == name {
				outcomes[i].Err = err
				return
			}
		}
		outcomes = append(outcomes, serviceOutcome{Name: name, Err: err})
	}
	// wait espera una sola vez a cada servicio.
	wait := func(name string) (*Error, error) {
		if err, ok := waited[name]; ok {
			return err, nil
		}
		serr, err := r.await(ctx, name)
		if err != nil {
			return nil, err
		}
		waited[name] = serr
		if serr != nil {
			fail(name, serr)
		}
		return serr, nil
	}
	changed := false
	for _, svc := range order {
		if changed {
			fail(svc.Name(), r.bootChangedError(svc.Name()))
			continue
		}
		blocked := ""
		for _, d := range svc.DependsOn() {
			if !failed[d.Name] && d.Healthy {
				serr, err := wait(d.Name)
				if err != nil {
					return outcomes, err
				}
				changed = changed || serr != nil && errors.Is(serr, errBootChanged)
			}
			if failed[d.Name] {
				blocked = d.Name
				break
			}
		}
		switch {
		case changed:
			fail(svc.Name(), r.bootChangedError(svc.Name()))
			continue
		case blocked != "":
			fail(svc.Name(), startFailed("%s no se encendió: necesita %s, que no quedó listo", svc.Name(), blocked))
			continue
		}
		already, err := r.up(ctx, svc, recreate && slices.Contains(names, svc.Name()))
		var serr *Error
		switch {
		case err == nil:
			outcomes = append(outcomes, serviceOutcome{Name: svc.Name(), Already: already})
		case findTransport(err) != nil:
			return outcomes, findTransport(err)
		case ctx.Err() != nil:
			return outcomes, ctx.Err()
		case errors.As(err, &serr):
			changed = errors.Is(err, errBootChanged)
			fail(svc.Name(), serr)
		default:
			fail(svc.Name(), startFailed("%s no se encendió: %v", svc.Name(), err))
		}
	}
	for _, svc := range order {
		if failed[svc.Name()] {
			continue
		}
		if _, err := wait(svc.Name()); err != nil {
			return outcomes, err
		}
	}
	return outcomes, nil
}

func (r *serviceRunner) bootChangedError(name string) *Error {
	return WrapError(CategoryGeneral, "workspace.not_running", fmt.Sprintf("%s no se encendió: %v", name, errBootChanged), errBootChanged)
}

// lock toma la exclusión del workspace, esperando a que otro comando la suelte.
func (r *serviceRunner) lock(ctx context.Context) (func(), error) {
	return lockWorkspaceWaiting(ctx, r.port, r.project)
}

func lockWorkspaceWaiting(ctx context.Context, port targetPort, project string) (func(), error) {
	deadline := time.Now().Add(serviceLockWait)
	for {
		release, err := port.LockWorkspace(project)
		if err == nil {
			return release, nil
		}
		if e, ok := AsError(err); !ok || e.Code != "workspace.busy" || time.Now().After(deadline) {
			return nil, err
		}
		if err := sleepContext(ctx, 200*time.Millisecond); err != nil {
			return nil, err
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// up levanta un servicio, sin esperarlo. Descarga su imagen si falta, sin la
// exclusión, y después vuelve a comprobarlo todo.
func (r *serviceRunner) up(ctx context.Context, svc workspace.Service, recreate bool) (already bool, err error) {
	for pulled := false; ; pulled = true {
		already, missing, err := r.upLocked(ctx, svc, recreate)
		if err != nil || !missing {
			return already, err
		}
		if pulled {
			return false, startFailed("%s no se encendió: la imagen %s no quedó en el target", svc.Name(), svc.Image())
		}
		r.say("Descargando la imagen de %s (%s)…", svc.Name(), svc.Image())
		var p plan.Plan
		p.Add(plan.ImagePullStep{Image: svc.Image(), Platform: svc.Platform()})
		if err := r.port.Apply(ctx, p); err != nil {
			if ctx.Err() != nil || findTransport(err) != nil {
				return false, err
			}
			return false, startFailed("no se pudo descargar la imagen de %s (%s): %s", svc.Name(), svc.Image(), commandDiagnostic(err))
		}
	}
}

func (r *serviceRunner) upLocked(ctx context.Context, svc workspace.Service, recreate bool) (already, missing bool, err error) {
	release, err := r.lock(ctx)
	if err != nil {
		return false, false, err
	}
	defer release()
	if err := r.checkBoot(ctx, svc.Name()); err != nil {
		return false, false, err
	}
	state, err := r.servicesState(ctx)
	if err != nil {
		return false, false, err
	}
	current := state.Container(svc.Name())
	running := current != nil && current.Running
	stale := state.StaleData(r.set, r.project, r.secret)
	if stale[svc.Name()] && running {
		// Ni sirve a los que dependen de él ni se cita su salida: puede
		// tener la contraseña anterior, que ya no se puede ocultar.
		return false, false, startFailed(
			"%s sigue corriendo con una contraseña que %s ya no tiene: nadie puede entrar con la actual. Sus datos siguen ahí; `yoby service reset %s %s` los borra y empieza de cero",
			svc.Name(), r.id, r.id, svc.Name())
	}
	if running && !recreate {
		return true, false, nil
	}
	if stale[svc.Name()] {
		return false, false, startFailed(
			"%s no se encendió: sus datos se crearon con una contraseña que %s ya no tiene. Siguen ahí; `yoby service reset %s %s` los borra y empieza de cero",
			svc.Name(), r.id, r.id, svc.Name())
	}
	for _, d := range svc.DependsOn() {
		c := state.Container(d.Name)
		if c == nil || !c.Running {
			return false, false, startFailed("%s no se encendió: necesita %s, que ya no está encendido", svc.Name(), d.Name)
		}
		// Estaba sano antes de descargar la imagen: pudo dejar de estarlo.
		if d.Healthy && c.Health != "" && c.Health != workspace.HealthHealthy {
			return false, false, startFailed("%s no se encendió: necesita %s, que ya no está sano", svc.Name(), d.Name)
		}
	}
	if _, err := r.port.DockerInspectImageID(ctx, svc.Image()); errors.Is(err, local.ErrDockerImageMissing) {
		return false, true, nil
	} else if err != nil {
		return false, false, err
	}
	content, err := workspace.RenderServices(r.set, workspace.ServicesRender{Project: r.project, RootHash: state.RootHash,
		Secret: r.secret, VolumeOwners: state.VolumeOwners(), Skip: stale})
	if err != nil {
		return false, false, err
	}
	r.say("Encendiendo %s…", svc.Name())
	p := workspace.PlanServiceUp(r.root, r.dir, r.id, r.project, content, svc.Name(), recreate)
	if err := r.port.Apply(ctx, p); err != nil {
		if ctx.Err() != nil || findTransport(err) != nil {
			return false, false, err
		}
		if errors.Is(err, local.ErrDockerUnavailable) {
			return false, false, hidePassword(mapTargetApplyError(err), r.secret)
		}
		return false, false, startFailed("%s no se encendió: %s", svc.Name(), r.secret.Hide(commandDiagnostic(err)))
	}
	return false, false, nil
}

// commandDiagnostic es lo que dijo el comando que falló al aplicar un plan.
func commandDiagnostic(err error) string {
	var cmdErr *local.CommandError
	if errors.As(err, &cmdErr) {
		if tail := cmdErr.Tail(serviceLogLines); tail != "" {
			return interaction.DisplayLines(tail)
		}
	}
	return interaction.DisplayLines(formatWorkspaceApplyError(err))
}

// checkBoot comprueba que el contenedor del workspace siga en el mismo
// arranque.
func (r *serviceRunner) checkBoot(ctx context.Context, service string) error {
	containers, err := r.containers(ctx)
	if err != nil {
		return err
	}
	for _, c := range containers {
		if c.Running && bootOf(c) == r.boot {
			return nil
		}
	}
	return r.bootChangedError(service)
}

// await espera a que un servicio encendido quede listo: sano, si tiene
// healthcheck, o corriendo un momento, si no.
func (r *serviceRunner) await(ctx context.Context, name string) (*Error, error) {
	start := time.Now()
	said := false
	for {
		infos, err := r.port.DockerFindContainers(ctx, map[string]string{
			workspace.LabelComposeProject: r.project, workspace.LabelComposeService: name})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if t := findTransport(err); t != nil {
				return nil, t
			}
			return startFailed("%s: %v", name, err), nil
		}
		var c *workspace.ServiceContainer
		for _, info := range infos {
			if sc := toServiceContainer(info); sc.Service == name {
				c = &sc
			}
		}
		elapsed := time.Since(start)
		var reason string
		switch {
		case c == nil || !c.Running:
			// Si se apagó el workspace, no es una falla del servicio.
			if err := r.checkBoot(ctx, name); err != nil {
				var changed *Error
				if errors.As(err, &changed) && errors.Is(err, errBootChanged) {
					return changed, nil
				}
				return nil, err
			}
			if c == nil {
				return startFailed("%s no quedó encendido: su contenedor ya no está", name), nil
			}
			reason = fmt.Sprintf("terminó con código %d", c.ExitCode)
		case c.Health == workspace.HealthHealthy:
			return nil, nil
		case c.Health == "unhealthy":
			reason = "su healthcheck falla"
		case c.Health == "" && elapsed >= serviceSettle:
			return nil, nil
		case c.Health != "" && elapsed >= serviceHealthWait:
			reason = fmt.Sprintf("no llegó a estar sano en %s", serviceHealthWait)
		}
		if reason != "" {
			msg := fmt.Sprintf("%s no quedó listo: %s", name, reason)
			if tail := r.lastLines(ctx, c.ID); tail != "" {
				msg += "\n" + tail
			}
			return startFailed("%s", msg), nil
		}
		if c.Health != "" && !said && elapsed >= serviceSettle {
			said = true
			r.say("Esperando a que %s esté sano…", name)
		}
		if err := sleepContext(ctx, servicePoll); err != nil {
			return nil, err
		}
	}
}

// lastLines son las últimas líneas de un contenedor, con la contraseña oculta.
func (r *serviceRunner) lastLines(ctx context.Context, id string) string {
	out, err := r.port.ContainerLogs(ctx, id, serviceLogLines)
	if err != nil {
		return ""
	}
	return interaction.DisplayLines(strings.TrimRight(r.secret.Hide(out), "\n"))
}
