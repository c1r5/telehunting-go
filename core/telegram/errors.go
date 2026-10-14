package telegram

import "errors"

var (
	ErrNotMember     = errors.New("ausente")
	ErrUnauthorized  = errors.New("sessão não autorizada")
	ErrResolveFailed = errors.New("resolução falhou")
	ErrJoinFailed    = errors.New("join falhou")
)

// failure casa com kind em errors.Is e mantém o texto do erro de origem nas linhas de log.
type failure struct {
	kind error
	err  error
}

func (f *failure) Error() string { return f.err.Error() }

func (f *failure) Unwrap() []error { return []error{f.kind, f.err} }

func fail(kind, err error) error {
	if err == nil {
		return nil
	}
	return &failure{kind: kind, err: err}
}
