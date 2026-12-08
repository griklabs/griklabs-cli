package main

import (
	"context"
	"strconv"

	"github.com/griklabs/griklabs-cli/internal/api"
)

func (a *app) limits(args []string) error {
	domain, format, handled, err := a.parseFlags("limits", args, true)
	if err != nil || handled {
		return err
	}
	c, err := a.newClient(domain)
	if err != nil {
		return err
	}
	limits, err := c.Limits(context.Background())
	if err != nil {
		return err
	}
	return a.printLimits(format, limits)
}

func (a *app) printLimits(format string, limits []api.Limit) error {
	if format == formatJSON {
		return writeJSON(a.out, struct {
			Limits []api.Limit `json:"limits"`
		}{limits})
	}
	rows := make([][]string, 0, len(limits))
	for _, l := range limits {
		cp := "unmetered"
		if l.Cap != nil {
			cp = strconv.FormatInt(*l.Cap, 10)
		}
		rows = append(rows, []string{l.Product, l.LimitKey, strconv.FormatInt(l.Used, 10), cp, l.Level})
	}
	return writeTable(a.out, []string{"PRODUCT", "LIMIT", "USED", "CAP", "LEVEL"}, rows)
}
