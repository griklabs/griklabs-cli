package main

import (
	"errors"
	"net/http"

	"github.com/griklabs/griklabs-cli/internal/api"
	"github.com/griklabs/griklabs-cli/internal/keychain"
)

// Exit codes: part of the CLI's contract.
const (
	exitOK       = 0
	exitFailure  = 1 // any other failure
	exitUsage    = 2 // bad usage
	exitSignIn   = 3 // no, invalid or unusable key
	exitAPIError = 4 // the API answered with an error, or unreadably
)

// usageError marks bad usage. It keeps the message of err.
type usageError struct{ err error }

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

// signInError marks a sign-in problem. It keeps the message of err.
type signInError struct{ err error }

func (e *signInError) Error() string { return e.err.Error() }
func (e *signInError) Unwrap() error { return e.err }

func usageErr(err error) error  { return &usageError{err} }
func signInErr(err error) error { return &signInError{err} }

// exitCode is the exit code for a failed command.
func exitCode(err error) int {
	var ue *usageError
	if errors.As(err, &ue) || errors.Is(err, api.ErrInvalidDomain) {
		return exitUsage
	}
	var se *signInError
	var ae *api.Error
	if errors.As(err, &se) || errors.Is(err, errNoKey) || errors.Is(err, keychain.ErrUnavailable) ||
		errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
		return exitSignIn
	}
	if api.IsReply(err) {
		return exitAPIError
	}
	return exitFailure
}
