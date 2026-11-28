package commands

// VersionResult contiene la versión del binario yoby.
type VersionResult struct {
	Version string `json:"version"`
}

// Text devuelve la versión en formato legible para personas.
func (r VersionResult) Text() string {
	return "yoby " + r.Version
}

// Version devuelve la versión del binario, usando "dev" por defecto si está vacía.
func Version(version string) VersionResult {
	if version == "" {
		version = "dev"
	}
	return VersionResult{Version: version}
}
