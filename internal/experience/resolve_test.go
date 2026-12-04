package experience

import "testing"

func TestResolve(t *testing.T) {
	const pinned = "ghcr.io/yohanyflores/yoby-experience@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := []struct {
		name      string
		ch        Channel
		published string
		want      Image
	}{
		{"por defecto sin imagen publicada se comporta como local", ChannelDefault, "",
			Image{Ref: LocalImageRef, Pull: PullNever, Channel: ChannelDefault, Local: true}},
		{"por defecto con imagen publicada la descarga si falta", ChannelDefault, pinned,
			Image{Ref: pinned, Pull: PullIfMissing, Channel: ChannelDefault}},
		{"main se descarga en cada uso", ChannelMain, pinned,
			Image{Ref: MainImageRef, Pull: PullAlways, Channel: ChannelMain}},
		{"local nunca se descarga", ChannelLocal, pinned,
			Image{Ref: LocalImageRef, Pull: PullNever, Channel: ChannelLocal, Local: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Resolve(c.ch, c.published)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("Resolve(%q) = %+v, se esperaba %+v", c.ch, got, c.want)
			}
		})
	}
	if _, err := Resolve("beta", pinned); err == nil {
		t.Fatal("Resolve debe rechazar un canal desconocido")
	}
}
