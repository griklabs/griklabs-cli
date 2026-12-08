package main

import (
	"context"
	"fmt"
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
	w, err := c.Whoami(context.Background())
	if err != nil {
		return err
	}
	account := w.Account.ID
	if w.Account.DisplayName != "" {
		account = fmt.Sprintf("%s (%s)", w.Account.DisplayName, w.Account.ID)
	}
	_, err = fmt.Fprintf(a.out, "Account:  %s\nPlan:     %s\nKey:      %s\n", account, w.PlanCode, w.Key.Name)
	return err
}
