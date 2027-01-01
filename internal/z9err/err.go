// Package z9err defines platform-neutral diagnostic error codes for z9,
// isolating userland utilities and wire schemas from POSIX errno values.
package z9err

import "errors"

// Code represents a closed wire diagnostic symbol (diag.code).
type Code string

const (
	CodePermDenied        Code = "perm-denied"
	CodeNotFound          Code = "not-found"
	CodeInvalidArg        Code = "invalid-arg"
	CodeInvalidInput      Code = "invalid-input"
	CodeSyntaxErr         Code = "syntax-err"
	CodeBoundaryViolation Code = "boundary-violation"
	CodeLoopDetected      Code = "loop-detected"
	CodeIOErr             Code = "io-err"
)

// Error pairs a canonical z9 error code with a human-readable detail string.
type Error struct {
	Code  Code
	Msg   string
	Cause error
}

func New(code Code, msg string) *Error {
	return &Error{Code: code, Msg: msg}
}

func Wrap(code Code, msg string, cause error) *Error {
	return &Error{Code: code, Msg: msg, Cause: cause}
}

func (e *Error) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// CodeOf extracts a canonical Code from err, defaulting to CodeIOErr.
func CodeOf(err error) Code {
	var ze *Error
	if errors.As(err, &ze) && ze.Code != "" {
		return ze.Code
	}
	return CodeIOErr
}
