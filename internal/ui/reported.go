package ui

import "errors"

// reportedError marks an error whose message has already been shown to the
// user through a native dialog, so callers do not display it a second time.
type reportedError struct {
	err error
}

func (e *reportedError) Error() string { return e.err.Error() }
func (e *reportedError) Unwrap() error { return e.err }

// MarkReported marks err as already presented to the user. It returns nil when
// err is nil and leaves an already reported error unchanged.
func MarkReported(err error) error {
	if err == nil || IsReported(err) {
		return err
	}
	return &reportedError{err: err}
}

// IsReported reports whether err has already been shown to the user.
func IsReported(err error) bool {
	var target *reportedError
	return errors.As(err, &target)
}
