package tui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/commands"
)

// inboxFake es lo falso de la vista previa y las acciones del inbox.
type inboxFake struct {
	// previews es la vista previa de cada archivo; sin una, un .png es una
	// imagen y lo demás, un texto con su nombre.
	previews map[string]commands.InboxPreviewResult
	// clip es lo que hay en el portapapeles, y clipErr, su fallo.
	clip    commands.HostClipboardResult
	clipErr error
	// noClipboard dice que el host no tiene portapapeles; remote, que las
	// rutas locales se traen.
	noClipboard, remote bool
	// kept es la ruta de lo que no se abre, y failErr, el fallo de cada
	// acción: «copy», «send», «receive» o «clean». Con failNoMark, con la terminal
	// cedida no falla.
	kept string
	// buttons es la notificación con botones de lo que no se abre: espera a
	// que se cierre, o la cancelación.
	buttons    chan struct{}
	failErr    map[string]error
	failNoMark bool
	// same son los contenidos que ya estaban: el archivo que se sube y el que
	// ya está en el inbox.
	same map[string]string
	// links son los enlaces de este host: su ruta y el archivo al que apuntan.
	links map[string]string
	// calls anota cada acción, con « ceded» si corrió con la terminal.
	calls []string
	sent  []commands.SendOptions
}

func (f *fake) inboxf() *inboxFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inboxfLocked()
}

func (f *fake) inboxfLocked() *inboxFake {
	if f.ibx == nil {
		f.ibx = &inboxFake{previews: map[string]commands.InboxPreviewResult{}, failErr: map[string]error{}, same: map[string]string{}}
	}
	return f.ibx
}

// inboxCall anota una acción, la retiene si hay una compuerta y la falla si
// se pidió.
func (f *fake) inboxCall(ctx context.Context, key, call string) error {
	ceded := !commands.PromptsDisabled(ctx)
	if ceded {
		call += " ceded"
	}
	ib := f.inboxf()
	f.note(&ib.calls, call)
	if err := f.wait(ctx, key); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if ceded && ib.failNoMark {
		return nil
	}
	return ib.failErr[key]
}

func (f *fake) inboxCommands(c *Commands) {
	c.InboxPreview = func(ctx context.Context, ws string, file commands.InboxFile) (commands.InboxPreviewResult, error) {
		if err := f.read(ctx, "preview:"+file.Name); err != nil {
			return commands.InboxPreviewResult{}, err
		}
		ib := f.inboxf()
		f.mu.Lock()
		defer f.mu.Unlock()
		if !slices.ContainsFunc(f.inbox[ws], file.SameFile) {
			return commands.InboxPreviewResult{}, commands.NewError(commands.CategoryGeneral, "inbox.changed", "el archivo cambió")
		}
		if res, ok := ib.previews[file.Name]; ok {
			return res, nil
		}
		if strings.HasSuffix(file.Name, ".png") {
			return commands.InboxPreviewResult{Kind: commands.PreviewImage, Type: "imagen PNG", Size: file.Size,
				Image: image.NewRGBA(image.Rect(0, 0, 40, 20)), Width: 40, Height: 20}, nil
		}
		return commands.InboxPreviewResult{Kind: commands.PreviewText, Size: file.Size, Lines: []string{"contenido de " + file.Name}}, nil
	}
	c.InboxCopyPath = func(ctx context.Context, opts commands.InboxCopyOptions) (commands.InboxCopyResult, error) {
		kind := "interna"
		if opts.Host {
			kind = "local"
		}
		if err := f.inboxCall(ctx, "copy", "ruta "+kind+" "+opts.Workspace+" "+opts.File.Name); err != nil {
			return commands.InboxCopyResult{}, err
		}
		ib := f.inboxf()
		res := commands.InboxCopyResult{Path: "/workspace/inbox/" + opts.File.Name, Copied: !ib.noClipboard}
		if opts.Host {
			res.Path, res.Received = "/home/u/Descargas/"+opts.File.Name, ib.remote
		}
		return res, nil
	}
	c.HostClipboard = func(context.Context) (commands.HostClipboardResult, error) {
		ib := f.inboxf()
		return ib.clip, ib.clipErr
	}
	c.HostFile = func(_ context.Context, p string) (commands.ClipboardFile, error) {
		ib := f.inboxf()
		f.mu.Lock()
		defer f.mu.Unlock()
		if real := ib.links[p]; real != "" {
			return commands.ClipboardFile{Listed: p, Real: real}, nil
		}
		return commands.ClipboardFile{Listed: p, Real: p}, nil
	}
	c.Receive = func(ctx context.Context, opts commands.ReceiveOptions) (commands.ReceiveResult, error) {
		if !opts.Downloads || !opts.Open || opts.Notify {
			return commands.ReceiveResult{}, errors.New("el inbox abre con Downloads y Open, sin notificar")
		}
		if err := f.inboxCall(ctx, "receive", "abrir "+opts.Workspace+" "+opts.Path); err != nil {
			return commands.ReceiveResult{}, err
		}
		f.mu.Lock()
		same := opts.Inbox != nil && slices.ContainsFunc(f.inbox[opts.Workspace], opts.Inbox.SameFile)
		f.mu.Unlock()
		if !same {
			return commands.ReceiveResult{}, commands.NewError(commands.CategoryGeneral, "inbox.changed", "el archivo cambió")
		}
		ib := f.inboxf()
		res := commands.ReceiveResult{Workspace: opts.Workspace, Source: opts.Path, Path: "/home/u/Descargas/" + path.Base(opts.Path), Open: "image"}
		if ib.kept != "" {
			// La notificación con botones espera al usuario.
			opts.Kept(ib.kept)
			res.Open = "none"
			if ib.buttons != nil {
				select {
				case <-ib.buttons:
				case <-ctx.Done():
				}
			}
			return res, ctx.Err()
		}
		return res, nil
	}
	c.Send = func(ctx context.Context, opts commands.SendOptions) (commands.SendResult, error) {
		if !opts.NoDeliver || opts.Notify || opts.ActiveWindow {
			return commands.SendResult{}, errors.New("el inbox sube sin entregar las rutas")
		}
		ib := f.inboxf()
		f.mu.Lock()
		ib.sent = append(ib.sent, opts)
		f.mu.Unlock()
		var names []string
		switch {
		case opts.ImageOnly:
			names = []string{"clipboard-20261229-100000.png"}
		case opts.Confirmed != nil:
			for _, c := range opts.Confirmed {
				names = append(names, path.Base(c.Real))
			}
		default:
			for _, n := range opts.Files {
				names = append(names, path.Base(n))
			}
		}
		if err := f.inboxCall(ctx, "send", fmt.Sprintf("subir %s %s", opts.Workspace, strings.Join(names, " "))); err != nil {
			return commands.SendResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		res := commands.SendResult{Workspace: opts.Workspace}
		for _, n := range names {
			old, reused := ib.same[n]
			if reused {
				n = old
			} else {
				f.inbox[opts.Workspace] = append([]commands.InboxFile{{Name: n, Size: 7, ModTime: now}}, f.inbox[opts.Workspace]...)
			}
			p := "/workspace/inbox/" + n
			res.Files = append(res.Files, commands.SentFile{Source: n, Path: p, Size: 7, Reused: reused})
			res.Paths = append(res.Paths, p)
		}
		return res, nil
	}
}
