package files

import "errors"

// Kind classifies a domain failure that is safe to report to the client.
type Kind int

const (
	Invalid Kind = iota + 1
	NotFound
	Conflict
	Forbidden
	Gone
	TooLarge
	QuotaExceeded
	Busy
)

type Error struct {
	Kind    Kind
	Message string
}

func (e *Error) Error() string { return e.Message }

func Errorf(kind Kind, message string) error {
	return &Error{Kind: kind, Message: message}
}

// Is reports whether err is a domain failure of the given kind.
func Is(err error, kind Kind) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Kind == kind
}

var errNodeNotFound = Errorf(NotFound, "file or folder not found")
