// Package fault names the kinds of errors Print Station tells apart, which errors.Is finds.
package fault

import "errors"

// The kinds of errors.
var (
	// ErrInvalid is the kind of an error about a value that breaks a rule.
	ErrInvalid = errors.New("invalid")
	// ErrNotExist is the kind of an error about something Print Station does not hold.
	ErrNotExist = errors.New("does not exist")
	// ErrExists is the kind of an error about something that is there already.
	ErrExists = errors.New("exists already")
	// ErrDenied is the kind of an error about a wrong password, code or token.
	ErrDenied = errors.New("denied")
	// ErrUnavailable is the kind of an error about something that cannot be reached right now.
	ErrUnavailable = errors.New("unavailable")
)

// Fault is an error of one kind with a text for people and a key the languages of the web page translate.
type Fault struct {
	Kind error
	Key  string
	Text string
}

// New is a fault of the given kind.
func New(kind error, key, text string) *Fault {
	return &Fault{Kind: kind, Key: key, Text: text}
}

func (f *Fault) Error() string {
	return f.Text
}

func (f *Fault) Unwrap() error {
	return f.Kind
}
