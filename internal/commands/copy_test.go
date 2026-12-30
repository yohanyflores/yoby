package commands

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/clipboard"
)

func TestCopyText(t *testing.T) {
	cb := &fakeClipboard{canWrite: true}
	open := func(c sendClipboard, err error) sendDeps {
		return sendDeps{openClipboard: func() (sendClipboard, error) { return c, err }}
	}
	if !copyText(context.Background(), "uno\ndos\n", open(cb, nil)) || !slices.Equal(cb.written, []string{"uno\ndos\n"}) {
		t.Errorf("copió %q", cb.written)
	}
	for name, deps := range map[string]sendDeps{
		"sin portapapeles": open(nil, clipboard.ErrUnavailable),
		"solo lectura":     open(&fakeClipboard{}, nil),
		"falla":            open(&fakeClipboard{canWrite: true, textErr: errors.New("no")}, nil),
	} {
		if copyText(context.Background(), "x", deps) {
			t.Errorf("%s: dice que copió", name)
		}
	}
}
