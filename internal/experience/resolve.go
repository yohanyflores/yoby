package experience

import "fmt"

// Channel es el canal de la imagen de experiencia que elige local.toml
// (ADR-0016). Su valor cero es el canal por defecto: la imagen publicada que
// trae fijada esta versión de yoby.
type Channel string

const (
	ChannelDefault Channel = ""
	ChannelMain    Channel = "main"
	ChannelLocal   Channel = "local"
)

// PullPolicy dice cuándo descarga yoby la imagen antes de usarla.
type PullPolicy string

const (
	// PullIfMissing descarga la imagen solo si no está en el Docker del target:
	// una imagen fijada por digest no cambia.
	PullIfMissing PullPolicy = "if-missing"
	// PullAlways la descarga en cada uso; `docker pull` solo transfiere algo si
	// cambió el manifiesto.
	PullAlways PullPolicy = "always"
	// PullNever nunca la descarga: la construye experience/build.sh.
	PullNever PullPolicy = "never"
)

// Image es la imagen de experiencia que usan los comandos, según el canal.
type Image struct {
	// Ref es la referencia de la imagen.
	Ref string
	// Pull es la política de descarga.
	Pull PullPolicy
	// Channel es el canal que pidió local.toml.
	Channel Channel
	// Local indica que es la imagen de experience/build.sh: la del canal local,
	// o la del canal por defecto mientras no hay una versión publicada.
	Local bool
}

// Resolve devuelve la imagen y su política de descarga para un canal. published
// es la imagen que trae fijada esta versión de yoby (PublishedImage).
func Resolve(ch Channel, published string) (Image, error) {
	switch ch {
	case ChannelDefault:
		if published == "" {
			return Image{Ref: LocalImageRef, Pull: PullNever, Channel: ch, Local: true}, nil
		}
		return Image{Ref: published, Pull: PullIfMissing, Channel: ch}, nil
	case ChannelMain:
		return Image{Ref: MainImageRef, Pull: PullAlways, Channel: ch}, nil
	case ChannelLocal:
		return Image{Ref: LocalImageRef, Pull: PullNever, Channel: ch, Local: true}, nil
	default:
		return Image{}, fmt.Errorf("canal de la experiencia desconocido %q", ch)
	}
}
