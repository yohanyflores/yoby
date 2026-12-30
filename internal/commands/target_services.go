package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Lo que el puerto del target ofrece para los servicios y los túneles de un
// workspace (ADR-0049, ADR-0050), en local y en remoto.

// TargetLogsHiddenSubcommand sigue la salida de un contenedor en el target.
const TargetLogsHiddenSubcommand = "__target-logs"

// servicesObservation es lo que hay en Docker de los servicios de un workspace.
type servicesObservation struct {
	// RootHash es la identidad de la raíz, la de la etiqueta yoby.root.
	RootHash   string                `json:"root_hash"`
	Containers []local.ContainerInfo `json:"containers"`
	Volumes    []local.VolumeInfo    `json:"volumes"`
}

// serviceDocker son las funciones de Docker de los servicios.
type serviceDocker struct {
	composeConfig func(ctx context.Context, fragment []byte) ([]byte, error)
	composeCheck  func(ctx context.Context, project string, file []byte) error
	volumes       func(ctx context.Context, project string) ([]local.VolumeInfo, error)
	logs          func(ctx context.Context, container string, tail int) (string, error)
	followLogs    func(ctx context.Context, container string, tail int, w io.Writer) error
}

func defaultServiceDocker() serviceDocker {
	return serviceDocker{
		composeConfig: local.DockerComposeConfig,
		composeCheck:  local.DockerComposeCheck,
		volumes:       local.DockerProjectVolumes,
		logs:          local.DockerLogs,
		followLogs:    local.DockerFollowLogs,
	}
}

func (t localTarget) ObserveServices(ctx context.Context, rootDir, project string) (servicesObservation, error) {
	obs := servicesObservation{RootHash: local.RootHash(rootDir)}
	if t.services.volumes == nil {
		return obs, nil
	}
	containers, err := t.dockerFind(ctx, map[string]string{workspace.LabelComposeProject: project})
	if err != nil {
		return servicesObservation{}, err
	}
	for _, c := range containers {
		if c.Labels[workspace.LabelComposeProject] == project && c.Labels[workspace.LabelComposeService] != workspace.ComposeService {
			obs.Containers = append(obs.Containers, c)
		}
	}
	if obs.Volumes, err = t.services.volumes(ctx, project); err != nil {
		return servicesObservation{}, err
	}
	return obs, nil
}

func (t localTarget) ComposeConfig(ctx context.Context, fragment []byte) ([]byte, error) {
	if t.services.composeConfig == nil {
		return nil, errNoDockerExec
	}
	return t.services.composeConfig(ctx, fragment)
}

func (t localTarget) ComposeCheck(ctx context.Context, project string, file []byte) error {
	if t.services.composeCheck == nil {
		return nil
	}
	return t.services.composeCheck(ctx, project, file)
}

func (t localTarget) ContainerLogs(ctx context.Context, container string, tail int) (string, error) {
	if t.services.logs == nil {
		return "", errNoDockerExec
	}
	return t.services.logs(ctx, container, tail)
}

func (t localTarget) FollowLogs(ctx context.Context, container string, tail int, w io.Writer) error {
	if t.services.followLogs == nil {
		return errNoDockerExec
	}
	return t.services.followLogs(ctx, container, tail, w)
}

// metaFiles son los archivos de .yoby/ que se pueden leer por el puerto.
var metaFiles = []string{workspace.ServicesSecretFile, workspace.TunnelsFile, workspace.ComposeFile}

func (t localTarget) ReadMetaFile(workspaceDir, name string) ([]byte, error) {
	if !slices.Contains(metaFiles, name) {
		return nil, fmt.Errorf("el archivo %q de .yoby/ no se puede leer", name)
	}
	return t.readMeta(workspaceDir, name)
}

func (t *remoteTarget) ObserveServices(ctx context.Context, rootDir, project string) (servicesObservation, error) {
	var obs servicesObservation
	err := t.call(ctx, opObserveServices, targetArgs{Root: rootDir, Project: project}, &obs)
	return obs, err
}

func (t *remoteTarget) ComposeConfig(ctx context.Context, fragment []byte) ([]byte, error) {
	var out []byte
	err := t.call(ctx, opComposeConfig, targetArgs{Data: fragment}, &out)
	return out, err
}

func (t *remoteTarget) ComposeCheck(ctx context.Context, project string, file []byte) error {
	return t.call(ctx, opComposeCheck, targetArgs{Project: project, Data: file}, nil)
}

func (t *remoteTarget) ContainerLogs(ctx context.Context, container string, tail int) (string, error) {
	var out string
	err := t.call(ctx, opContainerLogs, targetArgs{Container: container, N: tail}, &out)
	return out, err
}

func (t *remoteTarget) ReadMetaFile(workspaceDir, name string) ([]byte, error) {
	var out []byte
	err := t.call(context.Background(), opReadMetaFile, targetArgs{Dir: workspaceDir, Name: name}, &out)
	return out, err
}

// logsRequest pide seguir la salida de un contenedor.
type logsRequest struct {
	Container string `json:"container"`
	Tail      int    `json:"tail"`
}

// TargetLogs atiende `__target-logs` en esta máquina: escribe la marca, lee
// el pedido, y responde con la salida en trozos y un mensaje final. Termina
// también cuando el host cierra la entrada: así no queda un `docker logs`
// detrás de una conexión cortada.
func TargetLogs(ctx context.Context, in io.Reader, out io.Writer) error {
	return serveTargetLogs(ctx, defaultServiceDocker().followLogs, in, out)
}

func serveTargetLogs(ctx context.Context, follow func(context.Context, string, int, io.Writer) error, in io.Reader, out io.Writer) error {
	if _, err := io.WriteString(out, remote.Marker); err != nil {
		return err
	}
	br := bufio.NewReader(in)
	var req logsRequest
	cw := remote.NewChunkWriter(out)
	err := readRequest(br, &req)
	if err == nil {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			_, _ = io.Copy(io.Discard, br)
			cancel()
		}()
		err = follow(ctx, req.Container, req.Tail, cw)
	}
	if cerr := cw.Close(); cerr != nil {
		return cerr
	}
	return writeReply(out, nil, err)
}

// FollowLogs sigue la salida por un `ssh` propio desde `__target-logs`. La
// entrada queda abierta hasta el final: cerrarla es pedirle que termine.
func (t *remoteTarget) FollowLogs(ctx context.Context, container string, tail int, w io.Writer) error {
	tr, err := remote.StartTransfer(ctx, t.transferRunner(), t.alias, t.copyPath, TargetLogsHiddenSubcommand, local.PromptsDisabled(ctx))
	if err != nil {
		return t.sshFailed(err)
	}
	stop := context.AfterFunc(ctx, tr.Kill)
	defer stop()
	writeErr := make(chan error, 1)
	go func() { writeErr <- remote.WriteFrame(tr.Stdin(), logsRequest{Container: container, Tail: tail}) }()

	transportErr, opErr, localErr := func() (error, error, error) {
		br, err := tr.Output()
		if err != nil {
			return err, nil, nil
		}
		counter := &countWriter{w: w}
		if _, err := io.Copy(counter, remote.NewChunkReader(br)); err != nil {
			if counter.err != nil {
				return nil, nil, counter.err
			}
			return err, nil, nil
		}
		transportErr, opErr := readReply(br, nil)
		return transportErr, opErr, nil
	}()
	if transportErr != nil || localErr != nil {
		tr.Kill()
	}
	code, waitErr := tr.Finish()
	werr := <-writeErr
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case localErr != nil:
		// Quien la leía se fue: no es un corte.
		return localErr
	case werr != nil && transportErr == nil && opErr == nil:
		transportErr = werr
	}
	return t.transferOutcome(ctx, tr, code, waitErr, transportErr, opErr, nil)
}

// isBrokenLogs dice si err es que quien leía la salida ya no está o que se
// pidió terminar: para `logs --follow`, un final normal.
func isBrokenLogs(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, io.ErrClosedPipe)
}
