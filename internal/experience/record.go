package experience

import (
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const publishedRepository = "ghcr.io/yohanyflores/yoby-experience"

var imageIDPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type identityJSON struct {
	ID     string `json:"id"`
	Digest string `json:"digest,omitempty"`
}

// Identity identifica una imagen de Docker y, si se publicó, cómo recuperarla.
// El valor cero representa una imagen ausente.
type Identity struct {
	data identityJSON
}

// ParseIdentity convierte los datos de Docker o del registro en una identidad.
// El digest, si existe, es una referencia canónica del repositorio publicado.
func ParseIdentity(id, digest string) (Identity, error) {
	if !imageIDPattern.MatchString(id) {
		return Identity{}, fmt.Errorf("identificador de imagen inválido: %q", id)
	}
	if digest != "" {
		hash, ok := strings.CutPrefix(digest, publishedRepository+"@")
		if !ok || !imageIDPattern.MatchString(hash) {
			return Identity{}, fmt.Errorf("digest de experiencia publicado inválido: %q", digest)
		}
	}
	return Identity{data: identityJSON{ID: id, Digest: digest}}, nil
}

// ResolveIdentity elige un digest del único repositorio del que yoby descarga.
// Para el canal local usa el ID incluso si Docker informa digests de la imagen.
func ResolveIdentity(id string, image Image, repoDigests []string) (Identity, error) {
	if image.Local {
		return ParseIdentity(id, "")
	}
	if ref, hash, ok := strings.Cut(image.Ref, "@"); ok {
		repository, _, _ := strings.Cut(ref, ":")
		if repository == publishedRepository {
			return ParseIdentity(id, repository+"@"+hash)
		}
	}
	var chosen string
	for _, ref := range slices.Sorted(slices.Values(repoDigests)) {
		if hash, ok := strings.CutPrefix(ref, publishedRepository+"@"); ok && imageIDPattern.MatchString(hash) {
			chosen = ref
			break
		}
	}
	return ParseIdentity(id, chosen)
}

func (i Identity) ID() string     { return i.data.ID }
func (i Identity) Digest() string { return i.data.Digest }

// Ref devuelve la referencia inmutable que se pasa a Docker.
func (i Identity) Ref() string {
	if i.data.Digest != "" {
		return i.data.Digest
	}
	return i.data.ID
}

func (i Identity) MarshalJSON() ([]byte, error) {
	return json.Marshal(i.data)
}

// Record es la experiencia actual de un workspace y su anterior, si existe.
// El valor cero representa la ausencia de registro.
type Record struct {
	current  Identity
	previous Identity
}

type recordJSON struct {
	Current  identityJSON  `json:"current"`
	Previous *identityJSON `json:"previous,omitempty"`
}

// ParseRecord lee el contenido íntegro de experience.json.
func ParseRecord(data []byte) (Record, error) {
	var raw recordJSON
	if err := json.Unmarshal(data, &raw, json.RejectUnknownMembers(true)); err != nil {
		return Record{}, fmt.Errorf("registro de experiencia inválido: %w", err)
	}
	current, err := ParseIdentity(raw.Current.ID, raw.Current.Digest)
	if err != nil {
		return Record{}, fmt.Errorf("experiencia actual: %w", err)
	}
	result := Record{current: current}
	if raw.Previous != nil {
		result.previous, err = ParseIdentity(raw.Previous.ID, raw.Previous.Digest)
		if err != nil {
			return Record{}, fmt.Errorf("experiencia anterior: %w", err)
		}
	}
	return result, nil
}

func (r Record) MarshalJSON() ([]byte, error) {
	raw := recordJSON{Current: r.current.data}
	if r.previous.ID() != "" {
		raw.Previous = &r.previous.data
	}
	return json.Marshal(raw)
}

func (r Record) Current() Identity  { return r.current }
func (r Record) Previous() Identity { return r.previous }

// Upgrade conserva como anterior la experiencia que el workspace usaba.
// En un registro ausente, deja solo la experiencia inicial.
func (r Record) Upgrade(next Identity) Record {
	return Record{current: next, previous: r.current}
}

// Rollback intercambia las experiencias. Si no hay anterior, conserva el
// registro y devuelve false.
func (r Record) Rollback() (Record, bool) {
	if r.previous.ID() == "" {
		return r, false
	}
	return Record{current: r.previous, previous: r.current}, true
}

// EffectiveRecord devuelve el registro guardado o, si falta, adopta en memoria
// la imagen del contenedor propio. Sin ambas fuentes, devuelve el valor cero.
func EffectiveRecord(stored Record, container Identity) Record {
	if stored.current.ID() != "" {
		return stored
	}
	return Record{current: container}
}
