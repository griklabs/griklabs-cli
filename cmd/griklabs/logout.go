package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/griklabs/griklabs-cli/internal/api"
)

// logout revokes the stored key, then deletes it.
func (a *app) logout(args []string) error {
	domain, handled, err := a.parseDomainFlag("logout", args)
	if err != nil || handled {
		return err
	}
	d, err := api.ParseDomain(domain)
	if err != nil {
		return err
	}
	if a.envKey() != "" {
		return signInErr(errors.New("GRIKLABS_API_KEY is set, so nothing was logged out: unset it and try again"))
	}
	c, err := a.newClient(d)
	if errors.Is(err, errNoKey) {
		_, err = fmt.Fprintf(a.out, "Not logged in to %s.\n", d)
		return err
	}
	if err != nil {
		return err
	}
	// A 401 in the API's format means the key is already dead.
	if err := c.RevokeSelf(context.Background()); err != nil {
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
			return err
		}
	}
	if err := a.keys.Delete(d); err != nil {
		return errors.New(`the key is revoked but still in the system keychain: run "griklabs logout" again`)
	}
	_, err = fmt.Fprintf(a.out, "Logged out of %s.\n", d)
	return err
}
