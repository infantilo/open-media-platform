package mcr

import "fmt"

// OpError ist ein Bedienhinweis: kein Programmfehler, sondern etwas, das die Person wissen und selbst beheben kann. Antwort 409 mit
// Schlüssel (die Oberfläche übersetzt ihn) und deutschem Klartext als Rückfall.
type OpError struct {
	Code string
	Msg  string
	Data map[string]any
}

func (e *OpError) Error() string { return e.Msg }

func opErr(code, format string, args ...any) *OpError {
	return &OpError{Code: code, Msg: fmt.Sprintf(format, args...)}
}
