package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/griklabs/griklabs-cli/internal/api"
	"github.com/griklabs/griklabs-cli/internal/keychain"
)

const slowDown = 5 * time.Second

var errInterrupted = errors.New("login interrupted")

// login signs in with the OAuth device flow and stores the new key.
func (a *app) login(args []string) error {
	domain, handled, err := a.parseDomainFlag("login", args)
	if err != nil || handled {
		return err
	}
	d, err := api.ParseDomain(domain)
	if err != nil {
		return err
	}
	// The variable wins over the stored key, so a new key would go unused.
	if a.envKey() != "" {
		return signInErr(errors.New("GRIKLABS_API_KEY is set, so nothing was logged in: unset it and try again"))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal the default handler is back: a second one quits.
	context.AfterFunc(ctx, stop)
	return a.deviceLogin(ctx, d)
}

// warn prints a warning with every key removed.
func (a *app) warn(what string, err error, keys ...string) {
	if a.errOut == nil {
		return
	}
	msg := err.Error()
	for _, k := range keys {
		if k != "" {
			msg = strings.ReplaceAll(msg, k, "[redacted]")
		}
	}
	_, _ = fmt.Fprintf(a.errOut, "griklabs: warning: %s: %s\n", what, msg)
}

// deviceLogin runs the flow for the parsed domain d. ctx is the interrupt.
func (a *app) deviceLogin(ctx context.Context, d string) error {
	// The server issues the key once, so make sure it can be kept.
	if err := a.keys.Check(); err != nil {
		return err
	}
	old, hadEntry, oldUsable, err := a.oldKey(d)
	if err != nil {
		return err
	}

	c := a.client(d, "")
	var host string
	if a.hostname != nil {
		if h, err := a.hostname(); err == nil {
			host = strings.TrimSpace(h)
		}
	}
	auth, err := c.DeviceAuthorize(ctx, host)
	if err != nil {
		if ctx.Err() != nil {
			return errInterrupted
		}
		return err
	}
	deadline := auth.Issued.Add(auth.ExpiresIn)

	if _, err := fmt.Fprintf(a.out, "Open %s and enter the code %s\nWaiting for approval...\n", auth.VerificationURI, auth.UserCode); err != nil {
		return err
	}
	if a.openURL != nil {
		target := auth.VerificationURIComplete
		if target == "" {
			target = auth.VerificationURI
		}
		_ = a.openURL(target)
	}

	key, err := a.poll(ctx, c, auth, deadline, d)
	newC := a.client(d, key)
	// From here on an interrupt must not stop the work.
	bg := context.WithoutCancel(ctx)
	if err != nil {
		return loginDenied(err)
	}
	if ctx.Err() != nil {
		if newC.RevokeSelf(bg) != nil {
			return errors.New("login interrupted, and the new key could not be revoked: revoke it in your account")
		}
		return errInterrupted
	}

	if err := a.keys.Set(d, key); err != nil {
		revokeErr := newC.RevokeSelf(bg)
		if hadEntry && oldUsable {
			_ = a.keys.Set(d, old)
		} else {
			_ = a.keys.Delete(d)
		}
		if revokeErr != nil {
			return errors.New("the new key could not be stored or revoked: revoke it in your account")
		}
		return errors.New("the new key could not be stored and was revoked: check the system keychain")
	}

	if hadEntry && oldUsable && old != key {
		// A 401 in the API's format means the old key is already dead.
		if err := a.client(d, old).RevokeSelf(bg); err != nil {
			var ae *api.Error
			if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
				a.warn("the previous key was not revoked", err, old, key)
			}
		}
	}

	if _, err := fmt.Fprintf(a.out, "Logged in to %s.\n", d); err != nil {
		return err
	}
	text, err := accountText(bg, newC)
	if err != nil {
		a.warn("cannot show the account", err, old, key)
		return nil
	}
	_, err = fmt.Fprint(a.out, text)
	return err
}

// oldKey reads what is stored for d before the login. Not found is fine; an
// unusable value will be overwritten and is not revoked.
func (a *app) oldKey(d string) (key string, hadEntry, usable bool, err error) {
	key, err = a.keys.Get(d)
	if errors.Is(err, keychain.ErrNotFound) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	return key, true, key != "" && visibleASCII(key), nil
}

// poll waits for the approval and returns the new key. It returns a key (with a
// nil error) even when ctx was cancelled meanwhile: the caller must not lose it.
func (a *app) poll(ctx context.Context, c *api.Client, auth *api.DeviceAuth, deadline time.Time, d string) (string, error) {
	interval := auth.Interval
	for {
		now := time.Now()
		if !now.Before(deadline) {
			return "", api.DeviceExpired()
		}
		// Never sleep past the deadline; the check above then ends the login.
		t := time.NewTimer(min(interval, deadline.Sub(now)))
		select {
		case <-ctx.Done():
			t.Stop()
		case <-t.C:
		}
		// The timer and the interrupt can be ready together.
		if ctx.Err() != nil {
			return "", errInterrupted
		}
		if !time.Now().Before(deadline) {
			return "", api.DeviceExpired()
		}

		key, err := c.DeviceToken(context.WithoutCancel(ctx), auth.DeviceCode)
		if err == nil {
			if !strings.HasPrefix(key, "gk_") || !visibleASCII(key) {
				if ctx.Err() != nil {
					return "", errInterrupted
				}
				return "", api.Unexpected("id." + d)
			}
			return key, nil
		}
		if ctx.Err() != nil {
			return "", errInterrupted
		}
		var ae *api.Error
		switch {
		case errors.As(err, &ae) && ae.Code == "authorization_pending":
		case errors.As(err, &ae) && ae.Code == "slow_down", api.IsTemporary(err):
			interval += slowDown
		default:
			return "", err
		}
	}
}

// loginDenied marks a denied or expired login as a sign-in problem. Other
// errors pass through.
func loginDenied(err error) error {
	var ae *api.Error
	if errors.As(err, &ae) && (ae.Code == "access_denied" || ae.Code == "expired_token") {
		return signInErr(err)
	}
	return err
}
