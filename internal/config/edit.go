package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FormatSetThisTarget inserta `this_target = "<targetID>"` al principio de local.toml
// conservando sin cambios el resto del archivo (comentarios, tablas y orden).
// Re-parsea el resultado antes de devolverlo.
func FormatSetThisTarget(existing []byte, targetID string) ([]byte, error) {
	if targetID == "" {
		return nil, fmt.Errorf("this_target no puede estar vacío")
	}
	if len(existing) > 0 {
		cfg, err := ParseLocal("local.toml", existing)
		if err != nil {
			return nil, err
		}
		if cfg.ThisTarget != "" {
			if cfg.ThisTarget == targetID {
				return bytes.Clone(existing), nil
			}
			return nil, fmt.Errorf("local.toml ya declara esta máquina como %q", cfg.ThisTarget)
		}
	}

	line := fmt.Sprintf("this_target = %s\n", strconv.Quote(targetID))
	var out []byte
	switch {
	case len(existing) == 0:
		out = []byte(line)
	case existing[0] == '\n':
		out = append([]byte(line), existing...)
	default:
		out = append([]byte(line+"\n"), existing...)
	}

	if _, err := ParseLocal("local.toml", out); err != nil {
		return nil, fmt.Errorf("el resultado de editar local.toml no es válido: %w", err)
	}
	return out, nil
}

// FormatAddIdentityKeys agrega una tabla `[identities.<identityID>]` con `keys` al final
// de local.toml conservando sin cambios el resto del archivo (comentarios y orden),
// insertando salto de línea si el archivo no termina en uno.
// Re-parsea el resultado antes de devolverlo.
func FormatAddIdentityKeys(existing []byte, identityID string, keys []string) ([]byte, error) {
	if identityID == "" {
		return nil, fmt.Errorf("el identificador de identidad no puede estar vacío")
	}
	for _, k := range keys {
		if !IsAbsOrHome(k) {
			return nil, fmt.Errorf("la ruta %q debe ser absoluta o empezar con ~/", k)
		}
	}

	if len(existing) > 0 {
		cfg, err := ParseLocal("local.toml", existing)
		if err != nil {
			return nil, err
		}
		if _, exists := cfg.Identities[identityID]; exists {
			return nil, fmt.Errorf("local.toml ya declara configuración para la identidad %q", identityID)
		}
	}

	quotedKeys := make([]string, len(keys))
	for i, k := range keys {
		quotedKeys[i] = strconv.Quote(k)
	}
	section := fmt.Sprintf("[identities.%s]\nkeys = [%s]\n", formatTOMLKey(identityID), strings.Join(quotedKeys, ", "))

	var buf bytes.Buffer
	if len(existing) > 0 {
		buf.Write(existing)
		switch {
		case !bytes.HasSuffix(existing, []byte("\n")):
			buf.WriteString("\n\n")
		case !bytes.HasSuffix(existing, []byte("\n\n")):
			buf.WriteString("\n")
		}
	}
	buf.WriteString(section)
	out := buf.Bytes()

	if _, err := ParseLocal("local.toml", out); err != nil {
		return nil, fmt.Errorf("el resultado de editar local.toml no es válido: %w", err)
	}
	return out, nil
}

// WriteLocalAtomic valida data con ParseLocal y lo escribe de forma atómica en path
// (archivo temporal en el mismo directorio y rename), creando el directorio padre si falta.
func WriteLocalAtomic(path string, data []byte) error {
	if _, err := ParseLocal(path, data); err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("no se pudo crear el directorio de %s: %w", path, err)
	}

	perm := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, ".local.toml.*.tmp")
	if err != nil {
		return fmt.Errorf("no se pudo crear archivo temporal para %s: %w", path, err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("no se pudieron ajustar permisos de %s: %w", path, err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("no se pudo escribir %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("no se pudo sincronizar %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("no se pudo cerrar archivo temporal de %s: %w", path, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("no se pudo reemplazar %s: %w", path, err)
	}
	cleanupTmp = false
	return nil
}

// SetThisTarget lee local.toml (si existe), inserta this_target y escribe el resultado atómicamente.
func SetThisTarget(path, targetID string) error {
	existing, err := readOptionalLocal(path)
	if err != nil {
		return err
	}
	updated, err := FormatSetThisTarget(existing, targetID)
	if err != nil {
		return err
	}
	return WriteLocalAtomic(path, updated)
}

// AddIdentityKeys lee local.toml (si existe), agrega [identities.<id>] y escribe atómicamente.
func AddIdentityKeys(path, identityID string, keys []string) error {
	existing, err := readOptionalLocal(path)
	if err != nil {
		return err
	}
	updated, err := FormatAddIdentityKeys(existing, identityID, keys)
	if err != nil {
		return err
	}
	return WriteLocalAtomic(path, updated)
}

func readOptionalLocal(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, &LocalConfigError{
			File:    path,
			Message: err.Error(),
			Err:     err,
		}
	}
	return data, nil
}

func formatTOMLKey(k string) string {
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return strconv.Quote(k)
		}
	}
	return k
}
