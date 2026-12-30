package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// Servicios de un proyecto: un fragmento de compose homologado (ADR-0049).
//
// Son tres pasos. CheckServicesFragment lee el YAML y comprueba sus claves;
// el target lo convierte con `docker compose config`; y ParseServices toma
// ese JSON y arma los servicios. RenderServices escribe con ellos el archivo
// de compose del workspace.

const (
	// LabelService y LabelServiceRoot van en los contenedores y volúmenes de
	// un servicio: su nombre y el hash de la raíz, el mismo del relevo de Git.
	LabelService     = "yoby.service"
	LabelServiceRoot = "yoby.root"
	// LabelServiceConfig es el hash de la configuración con que se creó el
	// contenedor de un servicio, sin la contraseña.
	LabelServiceConfig = "yoby.service-config"
	// LabelServicePassword es el identificador de la contraseña con que se
	// crearon. No es secreto.
	LabelServicePassword = "yoby.password"

	// ServicesPasswordVar es la única variable que admite un fragmento.
	ServicesPasswordVar = catalog.ServicesPasswordVar
)

var (
	// ErrServicesUnsupported: el fragmento pide algo que yoby no admite.
	ErrServicesUnsupported = errors.New("fragmento de servicios no admitido")
	// ErrServicesInvalid: el fragmento no es válido.
	ErrServicesInvalid = errors.New("fragmento de servicios inválido")
)

// ServicesError es lo que impide usar un fragmento: envuelve
// ErrServicesUnsupported o ErrServicesInvalid.
type ServicesError struct {
	Kind     error
	Problems []string
}

func (e *ServicesError) Error() string { return strings.Join(e.Problems, "\n") }
func (e *ServicesError) Unwrap() error { return e.Kind }

func servicesInvalid(format string, args ...any) error {
	return &ServicesError{Kind: ErrServicesInvalid, Problems: []string{fmt.Sprintf(format, args...)}}
}

// ServicesNotice es lo que yoby quita de un fragmento. Service es vacío en
// las claves del archivo.
type ServicesNotice struct {
	Service string
	Keys    []string
}

func (n ServicesNotice) String() string {
	where := "del archivo de servicios"
	if n.Service != "" {
		where = "del servicio " + n.Service
	}
	return fmt.Sprintf("yoby decide por su cuenta %s %s: lo declarado no se usa", strings.Join(n.Keys, ", "), where)
}

var (
	// droppedServiceKeys las pone yoby; las quita con un aviso.
	droppedServiceKeys = []string{"networks", "ports", "expose", "container_name", "hostname", "restart", "labels", "logging", "pull_policy"}
	// keptServiceKeys pasan tal cual.
	keptServiceKeys = []string{"image", "platform", "command", "entrypoint", "environment", "healthcheck", "user", "working_dir",
		"init", "tmpfs", "shm_size", "ulimits", "mem_limit", "cpus", "deploy", "stop_signal", "stop_grace_period"}
	// rebuiltServiceKeys las lee yoby y las vuelve a armar.
	rebuiltServiceKeys = []string{"depends_on", "volumes", "configs", "x-yoby"}
	// passwordKeys son las claves de un servicio donde vale ${YOBY_PASSWORD}.
	passwordKeys = []string{"environment", "command", "entrypoint", "healthcheck"}

	droppedFileKeys = []string{"name", "version", "networks"}

	serviceName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
)

// maxServiceName es el largo máximo de un nombre de host.
const maxServiceName = 63

// CheckedFragment es un fragmento cuyas claves ya se comprobaron.
type CheckedFragment struct {
	// Compose es lo que se le da a compose: el fragmento sin las redes, que
	// pueden nombrar una que el fragmento no trae.
	Compose []byte
	Notices []ServicesNotice
	// Empty dice que no declara ningún servicio, y Names, cuáles declara.
	Empty bool
	Names []string
	// manual son los servicios que solo se encienden a pedido. Sale del YAML:
	// el compose mínimo quita las claves x-* de su salida.
	manual map[string]bool
}

// yamlEntry es una clave de un mapa YAML, con sus alias y mezclas resueltos.
type yamlEntry struct {
	key   string
	value *yaml.Node
}

// fragmentCheck junta los problemas de un fragmento.
type fragmentCheck struct {
	problems []string
	manual   map[string]bool
	// budget acota cuántas entradas se recorren al resolver alias.
	budget int
}

func (c *fragmentCheck) bad(format string, args ...any) {
	if p := fmt.Sprintf(format, args...); !slices.Contains(c.problems, p) {
		c.problems = append(c.problems, p)
	}
}

func resolveAlias(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

func isNull(n *yaml.Node) bool {
	return n == nil || n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}

// entries devuelve las claves de un mapa. ok es false si no es un mapa.
func (c *fragmentCheck) entries(n *yaml.Node, depth int) (out []yamlEntry, ok bool) {
	n = resolveAlias(n)
	if isNull(n) {
		return nil, true
	}
	if n.Kind != yaml.MappingNode || depth > 20 {
		return nil, false
	}
	var merged []yamlEntry
	for i := 0; i+1 < len(n.Content); i += 2 {
		if c.budget--; c.budget < 0 {
			return nil, false
		}
		key, value := resolveAlias(n.Content[i]), resolveAlias(n.Content[i+1])
		if key == nil || key.Kind != yaml.ScalarNode {
			return nil, false
		}
		if key.Value != "<<" || key.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
			out = append(out, yamlEntry{key.Value, value})
			continue
		}
		sources := []*yaml.Node{value}
		if value.Kind == yaml.SequenceNode {
			sources = value.Content
		}
		for _, src := range sources {
			more, ok := c.entries(src, depth+1)
			if !ok {
				return nil, false
			}
			merged = append(merged, more...)
		}
	}
	for _, m := range merged {
		if !slices.ContainsFunc(out, func(e yamlEntry) bool { return e.key == m.key }) {
			out = append(out, m)
		}
	}
	return out, true
}

// scalars recorre los textos de n, claves y valores, sin seguir los alias: lo
// que nombran está también en su lugar.
func scalars(n *yaml.Node, visit func(string)) {
	if n == nil {
		return
	}
	if n.Kind == yaml.ScalarNode {
		visit(n.Value)
	}
	for _, child := range n.Content {
		scalars(child, visit)
	}
}

// CheckServicesFragment lee el YAML de un fragmento y comprueba sus claves,
// sin leer ningún otro archivo. wsID es el workspace que se abre, cuyo nombre
// un servicio no puede tener; vacío al editar.
func CheckServicesFragment(content []byte, wsID catalog.ID) (CheckedFragment, error) {
	dec := yaml.NewDecoder(bytes.NewReader(content))
	var doc yaml.Node
	switch err := dec.Decode(&doc); {
	case errors.Is(err, io.EOF):
		return CheckedFragment{Empty: true}, nil
	case err != nil:
		return CheckedFragment{}, servicesInvalid("no es un YAML válido: %v", err)
	}
	var second yaml.Node
	switch err := dec.Decode(&second); {
	case errors.Is(err, io.EOF):
	case err != nil:
		return CheckedFragment{}, servicesInvalid("no es un YAML válido: %v", err)
	default:
		return CheckedFragment{}, servicesInvalid("tiene más de un documento YAML: deja uno solo")
	}
	if len(doc.Content) != 1 {
		return CheckedFragment{Empty: true}, nil
	}

	c := &fragmentCheck{budget: 20000, manual: map[string]bool{}}
	file, ok := c.entries(doc.Content[0], 0)
	if !ok {
		return CheckedFragment{}, servicesInvalid("el archivo tiene que ser un mapa de compose, con services")
	}
	scalars(&doc, func(s string) {
		scanVariables(s, func(raw, name string) string {
			if raw != "${"+ServicesPasswordVar+"}" {
				c.bad("la variable %s no se admite: la única es ${%s}, escrita así; para un $ literal, escribe $$", raw, ServicesPasswordVar)
			}
			return raw
		})
	})
	out := CheckedFragment{}
	var dropped []string
	var services []yamlEntry
	for _, e := range file {
		switch {
		case slices.Contains(droppedFileKeys, e.key):
			dropped = append(dropped, e.key)
		case e.key == "services":
			if services, ok = c.entries(e.value, 0); !ok {
				return CheckedFragment{}, servicesInvalid("services tiene que ser un mapa de servicios")
			}
		case e.key == "volumes":
			c.checkVolumes(e.value)
		case e.key == "configs":
			c.checkConfigs(e.value)
		default:
			c.bad("la clave %s del archivo no se admite", e.key)
		}
	}
	if len(dropped) > 0 {
		out.Notices = append(out.Notices, ServicesNotice{Keys: dropped})
	}
	for _, s := range services {
		out.Names = append(out.Names, s.key)
		if keys := c.checkService(s.key, s.value, wsID); len(keys) > 0 {
			out.Notices = append(out.Notices, ServicesNotice{Service: s.key, Keys: keys})
		}
	}
	if len(c.problems) > 0 {
		return CheckedFragment{}, &ServicesError{Kind: ErrServicesUnsupported, Problems: c.problems}
	}
	out.Empty, out.manual = len(services) == 0, c.manual
	out.Compose = content
	if stripNetworks(doc.Content[0], services) {
		stripped, err := yaml.Marshal(&doc)
		if err != nil {
			return CheckedFragment{}, servicesInvalid("no se pudo leer el YAML: %v", err)
		}
		out.Compose = stripped
	}
	return out, nil
}

// stripNetworks quita las redes del archivo y de sus servicios. Devuelve si
// quitó algo.
func stripNetworks(file *yaml.Node, services []yamlEntry) bool {
	drop := func(n *yaml.Node) bool {
		n = resolveAlias(n)
		if n == nil || n.Kind != yaml.MappingNode {
			return false
		}
		found := false
		for i := 0; i+1 < len(n.Content); {
			if n.Content[i].Value != "networks" {
				i += 2
				continue
			}
			found = true
			n.Content = slices.Delete(n.Content, i, i+2)
		}
		return found
	}
	found := drop(file)
	for _, s := range services {
		found = drop(s.value) || found
	}
	return found
}

func (c *fragmentCheck) checkVolumes(n *yaml.Node) {
	volumes, ok := c.entries(n, 0)
	if !ok {
		c.bad("volumes tiene que ser un mapa de volúmenes")
		return
	}
	for _, v := range volumes {
		options, ok := c.entries(v.value, 0)
		if !ok {
			c.bad("el volumen %s no admite opciones", v.key)
		}
		for _, o := range options {
			c.bad("el volumen %s no admite %s: yoby le pone el nombre y lo guarda en Docker", v.key, o.key)
		}
	}
}

func (c *fragmentCheck) checkConfigs(n *yaml.Node) {
	configs, ok := c.entries(n, 0)
	if !ok {
		c.bad("configs tiene que ser un mapa")
		return
	}
	for _, cfg := range configs {
		options, ok := c.entries(cfg.value, 0)
		hasContent := false
		for _, o := range options {
			if o.key != "content" {
				c.bad("el config %s no admite %s: escribe su texto en content", cfg.key, o.key)
				continue
			}
			hasContent = true
		}
		if !ok || len(options) == 0 || !hasContent && len(c.problems) == 0 {
			c.bad("al config %s le falta content", cfg.key)
		}
	}
}

// checkService comprueba un servicio y devuelve las claves que yoby le quita.
func (c *fragmentCheck) checkService(name string, n *yaml.Node, wsID catalog.ID) (dropped []string) {
	switch {
	case !serviceName.MatchString(name) || len(name) > maxServiceName:
		c.bad("el nombre de servicio %q no se admite: usa minúsculas, números y guiones, y empieza con una letra", name)
	case name == ComposeService, name == "localhost", wsID.String() != "" && name == wsID.String():
		c.bad("el nombre de servicio %q está reservado", name)
	}
	keys, ok := c.entries(n, 0)
	if !ok {
		c.bad("%s: tiene que ser un mapa de compose", name)
		return nil
	}
	for _, e := range keys {
		switch {
		case slices.Contains(droppedServiceKeys, e.key):
			dropped = append(dropped, e.key)
		case e.key == "environment":
			c.checkEnvironment(name, e.value)
		case e.key == "volumes":
			c.checkServiceVolumes(name, e.value)
		case e.key == "deploy":
			c.checkDeploy(name, e.value)
		case e.key == "depends_on":
			c.checkDependsOn(name, e.value)
		case e.key == "x-yoby":
			c.checkStart(name, e.value)
		case slices.Contains(keptServiceKeys, e.key), slices.Contains(rebuiltServiceKeys, e.key):
		default:
			c.bad("%s: %s no se admite%s", name, e.key, unsupportedHint(e.key))
		}
	}
	return dropped
}

func unsupportedHint(key string) string {
	switch key {
	case "build":
		return "; publica la imagen y nómbrala en image"
	case "env_file":
		return "; escribe las variables en environment"
	}
	return ""
}

func (c *fragmentCheck) checkEnvironment(name string, n *yaml.Node) {
	missing := func(variable string) {
		c.bad("%s: a la variable %s le falta el valor, y yoby no la toma del target", name, variable)
	}
	if n.Kind == yaml.SequenceNode {
		for _, item := range n.Content {
			if item = resolveAlias(item); item.Kind == yaml.ScalarNode && !strings.Contains(item.Value, "=") {
				missing(item.Value)
			}
		}
		return
	}
	vars, _ := c.entries(n, 0)
	for _, v := range vars {
		if isNull(v.value) {
			missing(v.key)
		}
	}
}

func (c *fragmentCheck) checkServiceVolumes(name string, n *yaml.Node) {
	folder := func(source string) {
		c.bad("%s: la carpeta o el archivo %s no se puede montar; para un archivo de texto, usa configs con content", name, source)
	}
	if n.Kind != yaml.SequenceNode {
		return // compose lo rechaza
	}
	for _, item := range n.Content {
		item = resolveAlias(item)
		if item.Kind == yaml.ScalarNode {
			source, _, named := strings.Cut(item.Value, ":")
			switch {
			case !named:
				c.bad("%s: al volumen de %s le falta un nombre", name, item.Value)
			case isPath(source):
				folder(source)
			}
			continue
		}
		fields, _ := c.entries(item, 0)
		value := map[string]string{}
		for _, f := range fields {
			switch f.key {
			case "type", "source", "target", "read_only":
				value[f.key] = f.value.Value
			default:
				c.bad("%s: la opción %s de un volumen no se admite", name, f.key)
			}
		}
		switch {
		case value["type"] == "bind" || isPath(value["source"]):
			folder(value["source"])
		case value["type"] != "volume":
			c.bad("%s: un volumen de tipo %q no se admite", name, value["type"])
		case value["source"] == "":
			c.bad("%s: al volumen de %s le falta un nombre", name, value["target"])
		}
	}
}

// isPath dice si el origen de un volumen es una ruta y no un nombre.
func isPath(source string) bool {
	return source != "" && strings.ContainsRune("./~\\", rune(source[0])) || strings.ContainsRune(source, '/')
}

func (c *fragmentCheck) checkDeploy(name string, n *yaml.Node) {
	c.onlyKeys(name, "deploy", n, func(key string, v *yaml.Node) bool {
		if key != "resources" {
			return false
		}
		c.onlyKeys(name, "deploy.resources", v, func(key string, v *yaml.Node) bool {
			if key != "limits" {
				return false
			}
			c.onlyKeys(name, "deploy.resources.limits", v, func(key string, _ *yaml.Node) bool {
				return slices.Contains([]string{"cpus", "memory", "pids"}, key)
			})
			return true
		})
		return true
	})
}

func (c *fragmentCheck) checkDependsOn(name string, n *yaml.Node) {
	if n.Kind != yaml.MappingNode {
		return // la forma corta: solo nombres
	}
	deps, _ := c.entries(n, 0)
	for _, d := range deps {
		c.onlyKeys(name, "depends_on."+d.key, d.value, func(key string, v *yaml.Node) bool {
			if key != "condition" {
				return false
			}
			if v.Value != "service_started" && v.Value != "service_healthy" {
				c.bad("%s: la condición %s de depends_on.%s no se admite: usa service_started o service_healthy", name, v.Value, d.key)
			}
			return true
		})
	}
}

func (c *fragmentCheck) checkStart(name string, n *yaml.Node) {
	c.onlyKeys(name, "x-yoby", n, func(key string, v *yaml.Node) bool {
		if key != "start" {
			return false
		}
		if v.Value != "auto" && v.Value != "manual" {
			c.bad("%s: x-yoby.start no admite %q: usa auto o manual", name, v.Value)
		}
		c.manual[name] = v.Value == "manual"
		return true
	})
}

// onlyKeys comprueba las claves de un mapa con allowed.
func (c *fragmentCheck) onlyKeys(service, path string, n *yaml.Node, allowed func(key string, v *yaml.Node) bool) {
	keys, ok := c.entries(n, 0)
	if !ok {
		c.bad("%s: %s tiene que ser un mapa", service, path)
	}
	for _, e := range keys {
		if !allowed(e.key, e.value) {
			c.bad("%s: %s.%s no se admite", service, path, e.key)
		}
	}
}

// scanVariables recorre s como lo hace la interpolación de compose: `$$` es un
// `$` literal, y replace da el reemplazo de cada `$X` o `${…}` (raw), con su
// nombre. Un `$` suelto queda igual, y compose lo rechaza después.
func scanVariables(s string, replace func(raw, name string) string) string {
	if !strings.Contains(s, "$") {
		return s
	}
	isName := func(b byte, first bool) bool {
		return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || !first && b >= '0' && b <= '9'
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '$' || i+1 == len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		next := s[i+1]
		switch {
		case next == '$':
			b.WriteString("$$")
			i += 2
		case next == '{':
			end := i + 2
			for depth := 1; end < len(s); end++ {
				if s[end] == '{' {
					depth++
				} else if s[end] == '}' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			raw := s[i:min(end+1, len(s))]
			name := i + 2
			for name < len(s) && isName(s[name], name == i+2) {
				name++
			}
			b.WriteString(replace(raw, s[i+2:name]))
			i += len(raw)
		case isName(next, true):
			end := i + 1
			for end < len(s) && isName(s[end], end == i+1) {
				end++
			}
			b.WriteString(replace(s[i:end], s[i+1:end]))
			i = end
		default:
			b.WriteByte('$')
			i++
		}
	}
	return b.String()
}

// ServiceDependency es otro servicio que tiene que estar encendido antes.
type ServiceDependency struct {
	Name string
	// Healthy pide además que esté sano.
	Healthy bool
}

// serviceMount es un volumen con nombre de un servicio.
type serviceMount struct {
	Volume   string `json:"volume"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// serviceConfigFile es un config montado en un servicio.
type serviceConfigFile struct {
	Source string `json:"source"`
	Target string `json:"target,omitempty"`
	UID    string `json:"uid,omitempty"`
	GID    string `json:"gid,omitempty"`
	Mode   any    `json:"mode,omitempty"`
}

// Service es un servicio válido del proyecto.
type Service struct {
	name      string
	image     string
	manual    bool
	dependsOn []ServiceDependency
	ports     []uint16
	config    map[string]any
	mounts    []serviceMount
	files     []serviceConfigFile
	hash      string
}

func (s Service) Name() string  { return s.name }
func (s Service) Image() string { return s.image }

// Platform es la plataforma que pide para su imagen; vacía, la del motor.
func (s Service) Platform() string { p, _ := s.config["platform"].(string); return p }

// Manual dice que solo se enciende a pedido.
func (s Service) Manual() bool { return s.manual }

// DependsOn son los servicios que necesita antes.
func (s Service) DependsOn() []ServiceDependency { return slices.Clone(s.dependsOn) }

// Ports son los puertos TCP que nombra el fragmento.
func (s Service) Ports() []uint16 { return slices.Clone(s.ports) }

// ConfigHash identifica su configuración, sin la contraseña.
func (s Service) ConfigHash() string { return s.hash }

// Volumes son los nombres cortos de sus volúmenes.
func (s Service) Volumes() []string {
	var out []string
	for _, m := range s.mounts {
		if !slices.Contains(out, m.Volume) {
			out = append(out, m.Volume)
		}
	}
	return out
}

// Services son los servicios de un proyecto, en un orden en que cada uno
// viene después de aquellos de los que depende.
type Services struct {
	list    []Service
	configs map[string]string
}

// List devuelve los servicios, en orden de dependencias.
func (s Services) List() []Service { return slices.Clone(s.list) }

// Get busca un servicio por su nombre.
func (s Services) Get(name string) (Service, bool) {
	for _, svc := range s.list {
		if svc.name == name {
			return svc, true
		}
	}
	return Service{}, false
}

// Users son los servicios que montan el volumen de nombre corto volume.
func (s Services) Users(volume string) []string {
	var out []string
	for _, svc := range s.list {
		if slices.Contains(svc.Volumes(), volume) {
			out = append(out, svc.name)
		}
	}
	slices.Sort(out)
	return out
}

// AutoStart son los nombres de los que se encienden al abrir.
func (s Services) AutoStart() []string {
	var out []string
	for _, svc := range s.list {
		if !svc.manual {
			out = append(out, svc.name)
		}
	}
	return out
}

// StartOrder son names y todos aquellos de los que dependen, también los que
// son a pedido, en el orden en que hay que encenderlos.
func (s Services) StartOrder(names []string) []Service {
	want := map[string]bool{}
	var add func(name string)
	add = func(name string) {
		if want[name] {
			return
		}
		svc, ok := s.Get(name)
		if !ok {
			return
		}
		want[name] = true
		for _, d := range svc.dependsOn {
			add(d.Name)
		}
	}
	for _, n := range names {
		add(n)
	}
	var out []Service
	for _, svc := range s.list {
		if want[svc.name] {
			out = append(out, svc)
		}
	}
	return out
}

type rawComposeConfig struct {
	Services map[string]map[string]any `json:"services"`
	Configs  map[string]struct {
		Content *string `json:"content"`
		File    string  `json:"file"`
	} `json:"configs"`
}

// ParseServices convierte en servicios válidos el JSON que dio
// `docker compose config` de un fragmento ya comprobado.
func ParseServices(checked CheckedFragment, composeJSON []byte) (Services, error) {
	dec := json.NewDecoder(bytes.NewReader(composeJSON))
	dec.UseNumber()
	var raw rawComposeConfig
	if err := dec.Decode(&raw); err != nil {
		return Services{}, servicesInvalid("compose dio una salida ilegible: %v", err)
	}
	c := &fragmentCheck{}
	configs := map[string]string{}
	for name, cfg := range raw.Configs {
		if cfg.Content == nil || cfg.File != "" {
			c.bad("al config %s le falta content", name)
			continue
		}
		configs[name] = *cfg.Content
	}
	byName := map[string]Service{}
	for _, name := range slices.Sorted(maps.Keys(raw.Services)) {
		svc := c.parseService(name, raw.Services[name], configs)
		svc.manual = checked.manual[name]
		byName[name] = svc
	}
	if len(c.problems) > 0 {
		return Services{}, &ServicesError{Kind: ErrServicesUnsupported, Problems: c.problems}
	}
	list, err := sortServices(byName)
	if err != nil {
		return Services{}, err
	}
	return Services{list: list, configs: configs}, nil
}

func (c *fragmentCheck) parseService(name string, raw map[string]any, configs map[string]string) Service {
	svc := Service{name: name, config: map[string]any{}}
	for _, key := range keptServiceKeys {
		value, ok := raw[key]
		if !ok || value == nil {
			continue
		}
		if !slices.Contains(passwordKeys, key) && usesPassword(value) {
			c.bad("%s: ${%s} no se admite en %s", name, ServicesPasswordVar, key)
		}
		if key == "deploy" {
			// Solo los límites: el compose mínimo agrega otras claves vacías.
			deploy, _ := value.(map[string]any)
			resources, _ := deploy["resources"].(map[string]any)
			value = map[string]any{"resources": map[string]any{"limits": resources["limits"]}}
			if resources["limits"] == nil {
				continue
			}
		}
		svc.config[key] = value
	}
	svc.image, _ = raw["image"].(string)
	if svc.image == "" {
		c.bad("%s: le falta image", name)
	}
	if deps, ok := raw["depends_on"].(map[string]any); ok {
		for _, dep := range slices.Sorted(maps.Keys(deps)) {
			d, _ := deps[dep].(map[string]any)
			svc.dependsOn = append(svc.dependsOn, ServiceDependency{Name: dep, Healthy: d["condition"] == "service_healthy"})
		}
	}
	svc.ports = parseServicePorts(raw["ports"], raw["expose"])

	if volumes, ok := raw["volumes"].([]any); ok {
		for _, v := range volumes {
			m, _ := v.(map[string]any)
			source, _ := m["source"].(string)
			target, _ := m["target"].(string)
			readOnly, _ := m["read_only"].(bool)
			// Repite lo que ya se comprobó en el YAML: lo que se monta sale de
			// aquí.
			options, _ := m["volume"].(map[string]any)
			if m["type"] != "volume" || source == "" || isPath(source) || len(options) > 0 {
				c.bad("%s: el volumen de %s no se admite: usa uno con nombre y sin opciones", name, target)
				continue
			}
			if usesPassword(source) || usesPassword(target) {
				c.bad("%s: ${%s} no se admite en volumes", name, ServicesPasswordVar)
			}
			svc.mounts = append(svc.mounts, serviceMount{Volume: source, Target: target, ReadOnly: readOnly})
		}
	}
	if files, ok := raw["configs"].([]any); ok {
		for _, f := range files {
			data, _ := json.Marshal(f)
			var file serviceConfigFile
			if err := json.Unmarshal(data, &file); err != nil || file.Source == "" {
				c.bad("%s: un config no se entiende", name)
				continue
			}
			if _, ok := configs[file.Source]; !ok {
				c.bad("%s: el config %s no está declarado", name, file.Source)
			}
			if usesPassword(file.Target) || usesPassword(file.UID) || usesPassword(file.GID) {
				c.bad("%s: ${%s} no se admite en configs", name, ServicesPasswordVar)
			}
			svc.files = append(svc.files, file)
		}
	}
	svc.hash = serviceHash(svc, configs)
	return svc
}

// serviceHash identifica la configuración de un servicio, con la contraseña
// sin reemplazar. Cuándo arranca y de quién depende no cambian su contenedor.
func serviceHash(svc Service, configs map[string]string) string {
	contents := map[string]string{}
	for _, f := range svc.files {
		contents[f.Source] = configs[f.Source]
	}
	data, _ := json.Marshal(struct {
		Config  map[string]any      `json:"config"`
		Mounts  []serviceMount      `json:"mounts"`
		Files   []serviceConfigFile `json:"files"`
		Configs map[string]string   `json:"configs"`
	}{svc.config, svc.mounts, svc.files, contents})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// maxServicePorts acota los puertos que se toman de un rango.
const maxServicePorts = 50

func parseServicePorts(ports, expose any) []uint16 {
	var out []uint16
	add := func(n uint64) {
		if n > 0 && n <= 65535 && len(out) < maxServicePorts && !slices.Contains(out, uint16(n)) {
			out = append(out, uint16(n))
		}
	}
	if list, ok := ports.([]any); ok {
		for _, p := range list {
			m, _ := p.(map[string]any)
			if proto, _ := m["protocol"].(string); proto != "" && proto != "tcp" {
				continue
			}
			if n, err := strconv.ParseUint(fmt.Sprint(m["target"]), 10, 16); err == nil {
				add(n)
			}
		}
	}
	if list, ok := expose.([]any); ok {
		for _, e := range list {
			spec, proto, _ := strings.Cut(fmt.Sprint(e), "/")
			if proto != "" && proto != "tcp" {
				continue
			}
			first, last, ranged := strings.Cut(spec, "-")
			from, err := strconv.ParseUint(first, 10, 16)
			if err != nil {
				continue
			}
			to := from
			if ranged {
				if to, err = strconv.ParseUint(last, 10, 16); err != nil {
					continue
				}
			}
			for n := from; n <= to && len(out) < maxServicePorts; n++ {
				add(n)
			}
		}
	}
	slices.Sort(out)
	return out
}

// sortServices ordena por dependencias y, entre los que no dependen uno del
// otro, por nombre.
func sortServices(byName map[string]Service) ([]Service, error) {
	var out []Service
	state := map[string]int{} // 1: en curso, 2: listo
	var visit func(name string) error
	visit = func(name string) error {
		switch state[name] {
		case 1:
			return servicesInvalid("%s depende de sí mismo", name)
		case 2:
			return nil
		}
		state[name] = 1
		svc := byName[name]
		for _, d := range svc.dependsOn {
			if _, ok := byName[d.Name]; !ok {
				return servicesInvalid("%s depende de %s, que no está declarado", name, d.Name)
			}
			if err := visit(d.Name); err != nil {
				return err
			}
		}
		state[name] = 2
		out = append(out, svc)
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// mapStrings aplica fn a cada texto de un valor de JSON.
func mapStrings(v any, fn func(string) string) any {
	switch t := v.(type) {
	case string:
		return fn(t)
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = mapStrings(item, fn)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[fn(k)] = mapStrings(item, fn)
		}
		return out
	}
	return v
}

func usesPassword(v any) bool {
	found := false
	mapStrings(v, func(s string) string {
		return scanVariables(s, func(raw, _ string) string {
			found = true
			return raw
		})
	})
	return found
}

// ServicesFilePath es el archivo de compose de los servicios de un workspace.
func ServicesFilePath(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby", ServicesFile)
}

// ServicesFile es el nombre de ese archivo en .yoby/.
const ServicesFile = "services.json"

// ServiceVolumeName es el nombre en Docker del volumen de nombre corto name.
func ServiceVolumeName(project, name string) string { return project + "_" + name }

// ServicesRender agrupa lo que pone yoby al escribir los servicios.
type ServicesRender struct {
	Project string
	// RootHash es el hash de la raíz del target.
	RootHash string
	Secret   ServicesSecret
	// VolumeOwners es, por nombre de Docker, el servicio que ya dice la
	// etiqueta de cada volumen que existe. Se conserva: compose propone
	// recrear un volumen con otra configuración.
	VolumeOwners map[string]string
	// Skip son los servicios que no se escriben: los que tienen datos de otra
	// contraseña. Así compose no ve sus volúmenes, con otras etiquetas.
	Skip map[string]bool
}

// RenderServices genera `.yoby/services.json`, con la contraseña puesta: es
// secreto. Los valores siguen con los `$$` del fragmento, que compose
// interpreta al leerlo.
func RenderServices(set Services, in ServicesRender) ([]byte, error) {
	password := func(s string) string {
		return scanVariables(s, func(_, _ string) string { return in.Secret.Password })
	}
	labels := func(service string) map[string]string {
		return map[string]string{
			LabelService:         service,
			LabelServiceRoot:     in.RootHash,
			LabelServicePassword: in.Secret.ID,
		}
	}
	services, volumes, configs := map[string]any{}, map[string]any{}, map[string]any{}
	for _, svc := range set.list {
		if in.Skip[svc.name] {
			continue
		}
		out, _ := mapStrings(svc.config, password).(map[string]any)
		own := labels(svc.name)
		own[LabelServiceConfig] = svc.hash
		out["labels"] = own
		out["restart"] = "no"
		var mounts []any
		for _, m := range svc.mounts {
			mount := map[string]any{"type": "volume", "source": m.Volume, "target": m.Target}
			if m.ReadOnly {
				mount["read_only"] = true
			}
			mounts = append(mounts, mount)
			full := ServiceVolumeName(in.Project, m.Volume)
			owner := in.VolumeOwners[full]
			if owner == "" {
				owner = set.Users(m.Volume)[0]
			}
			volumes[m.Volume] = map[string]any{"name": full, "labels": labels(owner)}
		}
		if mounts != nil {
			out["volumes"] = mounts
		}
		if svc.files != nil {
			out["configs"] = svc.files
			for _, f := range svc.files {
				configs[f.Source] = map[string]any{"content": password(set.configs[f.Source])}
			}
		}
		services[svc.name] = out
	}
	file := map[string]any{"services": services}
	if len(volumes) > 0 {
		file["volumes"] = volumes
	}
	if len(configs) > 0 {
		file["configs"] = configs
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("serializar %s: %w", ServicesFile, err)
	}
	return append(data, '\n'), nil
}
