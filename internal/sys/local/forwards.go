package local

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Estados de un reenvío vivo (ADR-0044).
const (
	ForwardReady    = "ready"
	ForwardRetrying = "retrying"
)

// ForwardRecord es el registro de un puerto que un `yoby forward` reenvía
// mientras vive (ADR-0044).
type ForwardRecord struct {
	Port  uint16 `json:"port"`
	Local uint16 `json:"local"`
	PID   int    `json:"pid"`
	// Start es cuándo arrancó el proceso (campo 22 de /proc/<pid>/stat): un
	// PID reusado por otro proceso tiene otro.
	Start uint64 `json:"start"`
	State string `json:"state"`
	// Service es el servicio al que lleva Port; vacío, el contenedor del
	// workspace (ADR-0049).
	Service string `json:"service,omitempty"`
}

// ForwardsDir es la carpeta de los registros de reenvíos vivos, en
// runtimeDir; vacía sin runtimeDir.
func ForwardsDir(runtimeDir string) string {
	if runtimeDir == "" || !filepath.IsAbs(runtimeDir) {
		return ""
	}
	return filepath.Join(runtimeDir, "yoby", "forwards")
}

// procStart es cuándo arrancó pid, en tics desde el arranque del sistema;
// cero si no se sabe.
func procStart(pid int) uint64 {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// El nombre va entre paréntesis y puede tenerlos: los campos siguen al
	// último. Después de él, el estado es el campo 3 y el arranque el 22.
	i := bytes.LastIndexByte(data, ')')
	if i < 0 {
		return 0
	}
	fields := strings.Fields(string(data[i+1:]))
	if len(fields) < 20 {
		return 0
	}
	n, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// isForwardProcess dice si el proceso de r sigue siendo el `yoby forward`
// que dejó el registro: el mismo arranque (un PID reusado tiene otro) y un
// argumento `forward` en su línea de comandos.
var isForwardProcess = func(r ForwardRecord) bool {
	if r.Start == 0 || procStart(r.PID) != r.Start {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", r.PID))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(bytes.Split(data, []byte{0}), func(arg []byte) bool { return string(arg) == "forward" })
}

// validWS dice si ws sirve como nombre de carpeta del registro: un solo
// componente, sin separadores. Los comandos ya lo dan como ID del catálogo.
func validWS(ws string) bool {
	return ws != "" && ws != "." && ws != ".." && !strings.ContainsAny(ws, "/\\\x00") && !strings.HasPrefix(ws, ".")
}

// recordName es el nombre del registro: el puerto, y antes el servicio, si
// es de uno. Un nombre de servicio no tiene `_`.
func recordName(service string, port uint16) string {
	name := strconv.Itoa(int(port)) + ".json"
	if service != "" {
		name = service + "_" + name
	}
	return name
}

func recordPath(dir, ws, service string, port uint16) string {
	return filepath.Join(dir, ws, recordName(service, port))
}

// validService dice si service sirve en el nombre de un registro.
func validService(service string) bool {
	return service == "" || validWS(service) && !strings.Contains(service, "_")
}

// WriteForwardRecord deja el registro r del workspace ws en dir, solo para
// el usuario. Sin dir no hace nada.
func WriteForwardRecord(dir, ws string, r ForwardRecord) error {
	if dir == "" {
		return nil
	}
	if !validWS(ws) || !validService(r.Service) {
		return fmt.Errorf("workspace %q o servicio %q inválido para el registro", ws, r.Service)
	}
	if r.Start == 0 {
		r.Start = procStart(r.PID)
	}
	wsDir := filepath.Join(dir, ws)
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(wsDir, ".record-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), recordPath(dir, ws, r.Service, r.Port)); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

// RemoveForwardRecord borra el registro de port, de service o del workspace
// ws, si es de pid: otro forward pudo tomar el puerto después.
func RemoveForwardRecord(dir, ws, service string, port uint16, pid int) {
	if dir == "" || !validWS(ws) || !validService(service) {
		return
	}
	if r, ok := readRecord(recordPath(dir, ws, service, port)); ok && r.PID == pid {
		_ = os.Remove(recordPath(dir, ws, service, port))
	}
}

func readRecord(path string) (ForwardRecord, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ForwardRecord{}, false
	}
	var r ForwardRecord
	if json.Unmarshal(data, &r) != nil || r.Port == 0 || r.PID <= 0 {
		return ForwardRecord{}, false
	}
	return r, true
}

// ListForwardRecords devuelve los reenvíos vivos de los puertos del
// contenedor de ws, por puerto. Borra los registros rotos y los de un proceso
// que ya no existe o que no es un `yoby forward`.
func ListForwardRecords(dir, ws string) map[uint16]ForwardRecord {
	out := map[uint16]ForwardRecord{}
	for _, r := range liveRecords(dir, ws) {
		if r.Service == "" {
			out[r.Port] = r
		}
	}
	return out
}

// ListServiceForwards devuelve los reenvíos vivos de los servicios de ws, por
// servicio y puerto (ADR-0049).
func ListServiceForwards(dir, ws string) []ForwardRecord {
	out := slices.DeleteFunc(liveRecords(dir, ws), func(r ForwardRecord) bool { return r.Service == "" })
	slices.SortFunc(out, func(a, b ForwardRecord) int {
		return cmp.Or(strings.Compare(a.Service, b.Service), cmp.Compare(a.Port, b.Port))
	})
	return out
}

func liveRecords(dir, ws string) []ForwardRecord {
	var out []ForwardRecord
	if dir == "" || !validWS(ws) {
		return out
	}
	entries, err := os.ReadDir(filepath.Join(dir, ws))
	if err != nil {
		return out
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, ws, name)
		r, ok := readRecord(path)
		if !ok || name != recordName(r.Service, r.Port) || !isForwardProcess(r) {
			_ = os.Remove(path)
			continue
		}
		out = append(out, r)
	}
	return out
}

// ErrNotForwarding dice que el PID ya no es un `yoby forward`.
var ErrNotForwarding = errors.New("el proceso ya no reenvía")

// StopForward le pide al proceso de r, si sigue siendo el `yoby forward`
// que lo registró, que termine (SIGTERM): termina limpio, deteniendo sus
// puentes.
func StopForward(r ForwardRecord) error {
	if !isForwardProcess(r) {
		return ErrNotForwarding
	}
	return syscall.Kill(r.PID, syscall.SIGTERM)
}
