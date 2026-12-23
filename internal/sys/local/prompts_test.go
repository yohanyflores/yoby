package local

import (
	"context"
	"testing"
)

// Con la marca, ssh-add y git corren sin terminal aunque la haya; sin ella,
// nada cambia (ADR-0038).
func TestWithoutPromptsHidesTheTerminal(t *testing.T) {
	ctx := context.Background()
	for _, tty := range []bool{true, false} {
		e := &Executor{hasTerminal: func() bool { return tty }}
		if got := e.newState(ctx).hasTTY; got != tty {
			t.Errorf("sin la marca, con terminal %v: hasTTY = %v", tty, got)
		}
		if got := e.newState(WithoutPrompts(ctx)).hasTTY; got {
			t.Errorf("con la marca, con terminal %v: hasTTY = %v", tty, got)
		}
	}
	if PromptsDisabled(ctx) || !PromptsDisabled(WithoutPrompts(ctx)) {
		t.Error("PromptsDisabled no refleja la marca")
	}
	// La marca pasa a los contextos derivados.
	derived, cancel := context.WithCancel(WithoutPrompts(ctx))
	defer cancel()
	if !PromptsDisabled(derived) {
		t.Error("un contexto derivado perdió la marca")
	}
}
