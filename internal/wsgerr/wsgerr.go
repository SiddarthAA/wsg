// Package wsgerr defines wsg's stable exit codes and the error type that
// carries them. The codes are a documented API — scripts depend on them, so
// treat any change here as a breaking change.
package wsgerr

import "fmt"

const (
	OK           = 0 // success
	General      = 1 // general error
	Misuse       = 2 // bad flags or arguments
	Blocked      = 3 // dirty tree or unpushed commits
	Diverged     = 4 // upstream rewritten
	NotWorkspace = 5 // not a wsg workspace
)

// Error pairs a message with the exit code wsg should terminate with.
type Error struct {
	Code int
	Msg  string
	Hint string // optional follow-up line, printed indented and dimmed
	Err  error  // underlying cause, surfaced only in verbose contexts
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

func mk(code int, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Errorf is the catch-all constructor: exit code 1.
func Errorf(format string, args ...any) *Error { return mk(General, format, args...) }

// Misusef reports bad flags or arguments: exit code 2.
func Misusef(format string, args ...any) *Error { return mk(Misuse, format, args...) }

// Blockedf reports a refusal to proceed over uncommitted or unpushed work: exit code 3.
func Blockedf(format string, args ...any) *Error { return mk(Blocked, format, args...) }

// Divergedf reports a rewritten upstream: exit code 4.
func Divergedf(format string, args ...any) *Error { return mk(Diverged, format, args...) }

// NotWorkspacef reports that no .wsg/ directory was found above the cwd: exit code 5.
func NotWorkspacef(format string, args ...any) *Error {
	return mk(NotWorkspace, format, args...)
}

// WithHint returns a copy of e carrying an indented follow-up line, used to
// suggest the command the user probably meant to run.
func (e *Error) WithHint(format string, args ...any) *Error {
	c := *e
	c.Hint = fmt.Sprintf(format, args...)
	return &c
}

// Wrap attaches an underlying cause without changing the exit code.
func (e *Error) Wrap(err error) *Error {
	c := *e
	c.Err = err
	return &c
}

// Code extracts the exit code from err: OK for nil, the carried code for an
// *Error, and General for anything else.
func Code(err error) int {
	if err == nil {
		return OK
	}
	var e *Error
	if As(err, &e) {
		return e.Code
	}
	return General
}
