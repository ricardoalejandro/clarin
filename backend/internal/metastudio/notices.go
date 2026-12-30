package metastudio

import "context"

// The API worker supplies a per-operation check. Revalidate immediately
// before a mutation, after any remote discovery or processing delay.
type WriteGuard func(context.Context) bool

func (check WriteGuard) allowed(ctx context.Context) bool {
	return ctx.Err() == nil && (check == nil || check(ctx))
}

var errWriteRevoked = notice("Cambió la conexión o el permiso para publicar. Se detuvo la operación antes de enviar el siguiente cambio.")

// Only explicit, locally written messages may cross the HTTP boundary or
// be recorded in operation history. Never wrap a provider or network error.
type operatorNotice string

func (n operatorNotice) Error() string { return string(n) }
func notice(s string) error            { return operatorNotice(s) }
func Feedback(err error) string {
	if msg, ok := err.(operatorNotice); ok {
		return msg.Error()
	}
	return ErrUnavailable.Error()
}
