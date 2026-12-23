package local

import "context"

// promptsKey es la clave de contexto de WithoutPrompts.
type promptsKey struct{}

// WithoutPrompts marca ctx para que nada de lo que se lance con él pregunte
// en la terminal (ADR-0038): `ssh-add` y `git` corren sin ella, y quien arma
// los argumentos de `ssh` agrega BatchMode=yes. Una llave con passphrase es
// entonces ErrPassphraseRequired.
func WithoutPrompts(ctx context.Context) context.Context {
	return context.WithValue(ctx, promptsKey{}, true)
}

// PromptsDisabled dice si ctx lleva la marca de WithoutPrompts.
func PromptsDisabled(ctx context.Context) bool {
	disabled, _ := ctx.Value(promptsKey{}).(bool)
	return disabled
}
