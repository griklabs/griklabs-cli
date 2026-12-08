package main

import (
	"context"
	"flag"
	"strconv"

	"github.com/griklabs/griklabs-cli/internal/api"
)

func (a *app) cronRunsGroup(args []string) error {
	return a.group("cron runs", cronRunsUsage, []command{{"list", a.cronRunsList}, {"get", a.cronRunsGet}}, args)
}

func (a *app) cronRunsList(args []string) error {
	var limit string
	p, err := a.parseCmd(cmdSpec{name: "cron runs list", output: true, arg: "job-id", usage: " <job-id> [--limit n]", options: limitHelp,
		flags: func(fs *flag.FlagSet) { fs.StringVar(&limit, "limit", "", "") }}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "job"); err != nil {
		return err
	}
	n, err := parseLimit(p, limit)
	if err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	runs, err := c.Runs(context.Background(), p.arg, n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, struct {
			Runs []api.Run `json:"runs"`
		}{runs})
	}
	rows := make([][]string, 0, len(runs))
	for _, r := range runs {
		rows = append(rows, []string{r.ID, r.Status, stamp(r.ScheduledFor), stamp(r.FinishedAt), num(r.ResponseStatus), num(r.ResponseMs)})
	}
	return writeTable(a.out, []string{"ID", "STATUS", "SCHEDULED", "FINISHED", "HTTP", "MS"}, rows)
}

func (a *app) cronRunsGet(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "cron runs get", output: true, arg: "run-id"}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "run"); err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	r, err := c.Run(context.Background(), p.arg)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, r)
	}
	return a.printRun(r)
}

// num is n, or "-" when nil.
func num(n *int32) string {
	if n == nil {
		return "-"
	}
	return strconv.Itoa(int(*n))
}

// text is s on one line, "-" when nil or blank.
func text(s *string) string {
	if s == nil {
		return "-"
	}
	return oneLine(*s)
}

// ms is a duration in milliseconds, or "-" when nil.
func ms(n *int32) string {
	if n == nil {
		return "-"
	}
	return strconv.Itoa(int(*n)) + " ms"
}

func (a *app) printRun(r *api.RunDetail) error {
	err := writeFields(a.out, "", [][2]string{
		{"ID", r.ID},
		{"Job", r.JobID},
		{"Status", r.Status},
		{"Attempt", strconv.Itoa(int(r.Attempt))},
		{"Scheduled", stamp(r.ScheduledFor)},
		{"Started", stamp(r.StartedAt)},
		{"Finished", stamp(r.FinishedAt)},
		{"HTTP", num(r.ResponseStatus)},
		{"Time", ms(r.ResponseMs)},
		{"Error", text(r.Error)},
		{"Created", stamp(&r.CreatedAt)},
	})
	if err != nil {
		return err
	}
	for _, t := range r.Attempts {
		if _, err := a.out.Write([]byte("\nAttempt " + strconv.Itoa(int(t.AttemptNo)) + ":\n")); err != nil {
			return err
		}
		err := writeFields(a.out, "  ", [][2]string{
			{"Started", stamp(t.StartedAt)},
			{"Finished", stamp(t.FinishedAt)},
			{"HTTP", num(t.ResponseStatus)},
			{"Time", ms(t.ResponseMs)},
			{"Error", text(t.Error)},
			{"Response", text(t.ResponseSnippet)},
		})
		if err != nil {
			return err
		}
	}
	return nil
}
