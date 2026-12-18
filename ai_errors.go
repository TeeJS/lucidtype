// ai_errors.go: AI errors that the user fixes in Settings.
//
// Project rule (T.J., 2026-12-10): a message that names a setting comes with
// a button that opens it. Some Cleanup/Rewrite failures are fixed in
// Settings: the AI isn't set up, its program isn't installed, or it took
// longer than the time limit. transformText (cleanup.go) attaches the
// Settings tab to those errors, and whoever shows the error adds the way
// there:
//   - the review window: a button next to the error (ui_review.go);
//   - hands-free dictation (no window): a notice, then Settings opens on that
//     tab once the paste is done (pill.go, tellFailure in failures.go).
package main

import (
	"context"
	"errors"
)

// settingsLinkedError is an error with the Settings tab that fixes it and the
// words for the button that opens it. The message itself is unchanged.
type settingsLinkedError struct {
	err    error
	tab    string // "Cleanup" or "Rewrite"
	button string // e.g. "Change the request timeout"
}

func (e *settingsLinkedError) Error() string { return e.err.Error() }
func (e *settingsLinkedError) Unwrap() error { return e.err }

// errCLIMissing marks "this AI's program isn't installed (or can't be
// started)". findCLI wraps its errors with it so transformText can tell this
// case apart without reading the message.
var errCLIMissing = errors.New("program not found")

// cliMissing wraps a findCLI message with errCLIMissing, keeping the message
// as it is.
type cliMissingError struct{ msg string }

func (e *cliMissingError) Error() string { return e.msg }
func (e *cliMissingError) Is(target error) bool {
	return target == errCLIMissing
}

func cliMissing(msg string) error { return &cliMissingError{msg: msg} }

// linkAIErrorToSettings attaches tab to err when err is one the user fixes in
// Settings. timedOut says the request's own time limit ran out (checked by
// the caller on its context, so it holds for every AI, whatever its message
// says). Other errors (the AI answered with an error, the network is down)
// are returned unchanged: no setting fixes them.
func linkAIErrorToSettings(err error, timedOut bool, tab string) error {
	if err == nil {
		return nil
	}
	switch {
	case timedOut:
		return &settingsLinkedError{err: err, tab: tab, button: "Change the request timeout"}
	case errors.Is(err, errCLIMissing):
		return &settingsLinkedError{err: err, tab: tab, button: "Show how to install it"}
	}
	return err
}

// timedOut reports whether ctx ended because its time limit ran out.
func timedOut(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.DeadlineExceeded)
}

// settingsLink returns the Settings tab and button words attached to err, if
// any.
func settingsLink(err error) (tab, button string, ok bool) {
	var e *settingsLinkedError
	if errors.As(err, &e) {
		return e.tab, e.button, true
	}
	return "", "", false
}
