package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
)

func (a *app) whoami(args []string) error {
	fs := flag.NewFlagSet("whoami", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	domain := a.domainFlag(fs)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if _, err := fmt.Fprintln(a.out, "Usage: griklabs whoami [--domain host]"); err != nil {
				return err
			}
			// Fixed text: the flag default would echo GRIKLABS_DOMAIN.
			if _, err := io.WriteString(a.out, "  --domain string\n    \tservice domain (default: GRIKLABS_DOMAIN, or griklabs.com)\n"); err != nil {
				return err
			}
			return nil
		}
		// flag's own message would echo the argument.
		return errors.New(`invalid option (run "griklabs whoami -h")`)
	}
	if fs.NArg() > 0 {
		return errors.New("whoami takes no arguments")
	}
	c, err := a.newClient(*domain)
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
