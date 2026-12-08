package main

import (
	"context"
	"errors"
	"strings"

	"github.com/griklabs/griklabs-cli/internal/api"
)

const emailUsage = `Usage: griklabs email <subcommand>

Subcommands:
  check   check an email address
`

// emailGroup is the "email" command group.
func (a *app) emailGroup(args []string) error {
	return a.group("email", emailUsage, []command{{"check", a.emailCheck}}, args)
}

func (a *app) emailCheck(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "email check", output: true, arg: "address"}, args)
	if err != nil || p.handled {
		return err
	}
	// Not echoed: the address is private.
	if strings.TrimSpace(p.arg) == "" {
		return usageErr(errors.New(`email check needs an address (run "griklabs email check -h")`))
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	r, err := c.CheckEmail(context.Background(), p.arg)
	if err != nil {
		return err
	}
	return a.printEmailCheck(p.format, r)
}

// yesNo is "yes" or "no", "unknown" when b is nil.
func yesNo(b *bool) string {
	switch {
	case b == nil:
		return "unknown"
	case *b:
		return "yes"
	}
	return "no"
}

func (a *app) printEmailCheck(format string, r *api.EmailCheck) error {
	if format == formatJSON {
		return writeJSON(a.out, r)
	}
	return writeFields(a.out, "", [][2]string{
		{"Address", dash(r.Normalized)},
		{"Domain", dash(r.Domain)},
		{"Valid syntax", yesNo(&r.SyntaxValid)},
		{"MX", yesNo(r.MXPresent)},
		{"MX provider", dash(r.MXProvider)},
		{"SPF", yesNo(r.SPF)},
		{"DMARC", dash(r.DMARC)},
		{"Disposable", yesNo(r.Disposable)},
		{"Alias", yesNo(r.Alias)},
		{"Confusable", yesNo(r.Confusable)},
		{"Blocklisted", yesNo(r.Blocklisted)},
		{"Allowlisted", yesNo(r.Allowlisted)},
		{"Suggestion", dash(r.Suggestion)},
		{"Partial", yesNo(&r.Partial)},
		{"Over cap", yesNo(&r.OverCap)},
	})
}
