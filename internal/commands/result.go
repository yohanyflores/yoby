package commands

import "errors"

// Result es el contrato común de todos los resultados de comandos.
// Los valores concretos son structs serializables con encoding/json que además
// saben presentarse en texto legible para personas.
type Result interface {
	Text() string
}

// ErrorCategory clasifica un error de comando para que el CLI lo traduzca
// al código de salida definido por la especificación.
type ErrorCategory string

const (
	// CategoryGeneral corresponde a errores generales (código de salida 1).
	CategoryGeneral ErrorCategory = "general"
	// CategoryUsage corresponde a errores de uso del CLI (código de salida 2).
	CategoryUsage ErrorCategory = "usage"
	// CategoryCatalogInvalid corresponde a errores de validación del catálogo (código de salida 3).
	CategoryCatalogInvalid ErrorCategory = "catalog_invalid"
)

// Error es un error tipado devuelto por la capa de comandos.
// Su campo Code es un identificador estable (por ejemplo, "catalog.invalid")
// y Message es la descripción legible para personas.
type Error struct {
	Code     string        `json:"code"`
	Message  string        `json:"message"`
	Details  any           `json:"details,omitempty"`
	Category ErrorCategory `json:"-"`
	Cause    error         `json:"-"`
}

// ErrorEnvelope envuelve un Error bajo el campo "error" para la salida --json.
type ErrorEnvelope struct {
	Error *Error `json:"error"`
}

// NewError construye un Error tipado sin causa subyacente.
func NewError(category ErrorCategory, code, message string) *Error {
	if category == "" {
		category = CategoryGeneral
	}
	return &Error{
		Code:     code,
		Message:  message,
		Category: category,
	}
}

// WrapError construye un Error tipado conservando el error subyacente.
func WrapError(category ErrorCategory, code, message string, cause error) *Error {
	e := NewError(category, code, message)
	e.Cause = cause
	return e
}

// WithDetails adjunta detalles estructurados opcionales al error (por ejemplo,
// la lista de problemas de validación del catálogo).
func (e *Error) WithDetails(details any) *Error {
	e.Details = details
	return e
}

// Error implementa la interfaz error devolviendo el mensaje legible.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Unwrap permite inspeccionar el error subyacente con errors.Is / errors.As.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// AsError extrae un *Error de la cadena de errores si existe.
func AsError(err error) (*Error, bool) {
	var cmdErr *Error
	if errors.As(err, &cmdErr) {
		return cmdErr, true
	}
	return nil, false
}

// CategoryOf devuelve la categoría de err. Si err es nil devuelve "".
// Si err no envuelve un *Error, devuelve CategoryGeneral.
func CategoryOf(err error) ErrorCategory {
	if err == nil {
		return ""
	}
	if cmdErr, ok := AsError(err); ok && cmdErr.Category != "" {
		return cmdErr.Category
	}
	return CategoryGeneral
}

// IsCategory indica si err pertenece a la categoría indicada.
func IsCategory(err error, category ErrorCategory) bool {
	return err != nil && CategoryOf(err) == category
}
