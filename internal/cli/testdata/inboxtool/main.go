// Comando inboxtool: para las pruebas de integración, corre lo que la TUI hace
// con el inbox y el CLI no expone (ADR-0048), como lo hace ella: sin preguntas.
// Con otros argumentos es yoby, porque también es la copia que corre en el
// servidor.
package main

import (
	"context"
	"encoding/json"
	"os"

	"github.com/yohanyflores/yoby/internal/cli"
	"github.com/yohanyflores/yoby/internal/commands"
)

func main() {
	if len(os.Args) < 4 || os.Args[1] != "inbox-tui" {
		os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, "dev"))
	}
	ctx := commands.WithoutPrompts(context.Background())
	res, err := run(ctx, os.Args[2], os.Args[3], os.Args[4:])
	if err != nil {
		code := "unknown"
		if e, ok := commands.AsError(err); ok {
			code = e.Code
		}
		res = map[string]string{"code": code, "message": err.Error()}
	}
	_ = json.NewEncoder(os.Stdout).Encode(res)
	if err != nil {
		os.Exit(1)
	}
}

func run(ctx context.Context, what, ws string, args []string) (any, error) {
	if what == "send" {
		return commands.Send(ctx, commands.SendOptions{Workspace: ws, Files: args, NoDeliver: true})
	}
	list, err := commands.InboxList(ctx, commands.InboxOptions{Workspace: ws})
	if err != nil {
		return nil, err
	}
	for _, f := range list.Files {
		if f.Name != args[0] {
			continue
		}
		switch what {
		case "preview":
			res, err := commands.InboxPreview(ctx, ws, f)
			return map[string]any{"kind": res.Kind, "type": res.Type, "width": res.Width, "height": res.Height,
				"drawn": res.Image != nil, "lines": res.Lines, "reason": res.Reason}, err
		case "host-path":
			return commands.InboxCopyPath(ctx, commands.InboxCopyOptions{Workspace: ws, File: f, Host: true})
		}
	}
	return nil, commands.NewError(commands.CategoryGeneral, "inboxtool.missing", "el inbox no tiene "+args[0])
}
