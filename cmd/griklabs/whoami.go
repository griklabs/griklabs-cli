package main

import (
	"context"
	"fmt"

	"github.com/griklabs/griklabs-cli/internal/api"
)

func (a *app) whoami(args []string) error {
	domain, handled, err := a.parseDomainFlag("whoami", args)
	if err != nil || handled {
		return err
	}
	c, err := a.newClient(domain)
	if err != nil {
		return err
	}
	text, err := accountText(context.Background(), c)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(a.out, text)
	return err
}

// accountText asks who the client's key belongs to and formats the answer.
func accountText(ctx context.Context, c *api.Client) (string, error) {
	w, err := c.Whoami(ctx)
	if err != nil {
		return "", err
	}
	account := w.Account.ID
	if w.Account.DisplayName != "" {
		account = fmt.Sprintf("%s (%s)", w.Account.DisplayName, w.Account.ID)
	}
	return fmt.Sprintf("Account:  %s\nPlan:     %s\nKey:      %s\n", account, w.PlanCode, w.Key.Name), nil
}
