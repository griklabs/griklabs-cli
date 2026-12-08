package main

import (
	"context"
	"errors"
	"io"

	"github.com/griklabs/griklabs-cli/internal/api"
)

const keysUsage = `Usage: griklabs keys <subcommand>

Subcommands:
  list   list the account's API keys
`

// keysGroup is the "keys" command group.
func (a *app) keysGroup(args []string) error {
	help := func([]string) error {
		_, err := io.WriteString(a.out, keysUsage)
		return err
	}
	if len(args) == 0 {
		return usageErr(errors.New(`keys needs a subcommand (run "griklabs keys -h")`))
	}
	cmds := []command{{"help", help}, {"-h", help}, {"--help", help}, {"list", a.keysList}}
	// Not echoed: it may be a key pasted by mistake.
	if !hasCommand(cmds, args[0]) {
		return usageErr(errors.New(`unknown keys subcommand (run "griklabs keys -h")`))
	}
	return dispatch(cmds, args)
}

func (a *app) keysList(args []string) error {
	domain, format, handled, err := a.parseFlags("keys list", args, true)
	if err != nil || handled {
		return err
	}
	c, err := a.newClient(domain)
	if err != nil {
		return err
	}
	keys, err := c.Keys(context.Background())
	if err != nil {
		return err
	}
	return a.printKeys(format, keys)
}

func (a *app) printKeys(format string, keys []api.Key) error {
	if format == formatJSON {
		return writeJSON(a.out, struct {
			Keys []api.Key `json:"keys"`
		}{keys})
	}
	rows := make([][]string, 0, len(keys))
	for _, k := range keys {
		status := "active"
		if k.RevokedAt != nil {
			status = "revoked"
		}
		rows = append(rows, []string{k.ID, k.Name, day(&k.CreatedAt), day(k.LastUsedAt), status})
	}
	return writeTable(a.out, []string{"ID", "NAME", "CREATED", "LAST USED", "STATUS"}, rows)
}
