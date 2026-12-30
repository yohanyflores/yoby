package workspace

import (
	"bytes"
	"encoding/json"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// ComposeYAML pasa a YAML un archivo de compose generado por yoby, que es
// JSON, para leerlo: el mismo contenido y en el mismo orden.
func ComposeYAML(data []byte) (string, error) {
	// JSON es YAML: solo hay que quitarle las comillas y las llaves.
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return "", fmt.Errorf("leer el archivo de compose: %w", err)
	}
	var plain func(n *yaml.Node)
	plain = func(n *yaml.Node) {
		n.Style = 0
		if len(n.Content) == 0 && n.Kind != yaml.ScalarNode {
			n.Style = yaml.FlowStyle // `{}` y `[]`
		}
		for _, c := range n.Content {
			plain(c)
		}
	}
	plain(&doc)
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", fmt.Errorf("escribir el archivo de compose en YAML: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("escribir el archivo de compose en YAML: %w", err)
	}
	return b.String(), nil
}

// ComposeConfigLabel es la configuración que declara un `.yoby/compose.json`:
// la que lleva en `yoby.config` un contenedor creado con él.
func ComposeConfigLabel(data []byte) (string, error) {
	var file struct {
		Services map[string]struct {
			Labels map[string]string `json:"labels"`
		} `json:"services"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return "", fmt.Errorf("leer el archivo de compose: %w", err)
	}
	return file.Services[ComposeService].Labels[LabelConfig], nil
}
