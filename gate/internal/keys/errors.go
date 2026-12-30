package keys

import "fmt"

// Kind says why something asked for was refused, for whoever words the
// refusal: gate-user's exit code, the admin's door's status.
type Kind int

const (
	Invalid Kind = iota + 1 // a field is not what it may be
	Missing                 // no such account or key
	Taken                   // what there is stands in the way
)

// Error is a refusal a person can read; any other error is a failure.
type Error struct {
	Kind Kind
	msg  string
}

func (e *Error) Error() string { return e.msg }

// Errorf makes a refusal.
func Errorf(k Kind, format string, args ...any) error {
	return &Error{Kind: k, msg: fmt.Sprintf(format, args...)}
}
