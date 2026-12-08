package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/griklabs/griklabs-cli/internal/api"
)

const uptimeUsage = `Usage: griklabs uptime <subcommand>

Subcommands:
  monitors   list, show, create, pause and resume monitors
  status     show each monitor's state and uptime
`

const uptimeMonitorsUsage = `Usage: griklabs uptime monitors <subcommand>

Subcommands:
  list     list the monitors
  get      show one monitor
  create   create a monitor
  pause    pause a monitor
  resume   resume a monitor
`

const monitorCreateHelp = `  --name string
    	name of the monitor (required)
  --url string
    	URL to check (required)
  --type string
    	kind of check
  --every duration
    	interval in whole seconds, such as 5m
  --method string
    	HTTP method
  --header string
    	header to send, as 'Name: value'; may be repeated
  --keyword string
    	text the response must contain
  --expected-status code
    	status code the response must have
`

const statusHelp = `  --window string
    	period to report, such as 24h
` + limitHelp

// uptimeGroup is the "uptime" command group.
func (a *app) uptimeGroup(args []string) error {
	return a.group("uptime", uptimeUsage, []command{{"monitors", a.monitorsGroup}, {"status", a.uptimeStatus}}, args)
}

func (a *app) monitorsGroup(args []string) error {
	return a.group("uptime monitors", uptimeMonitorsUsage, []command{
		{"list", a.monitorsList}, {"get", a.monitorsGet}, {"create", a.monitorsCreate},
		{"pause", a.monitorsPause}, {"resume", a.monitorsResume},
	}, args)
}

func (a *app) monitorsList(args []string) error {
	var limit string
	p, err := a.parseCmd(cmdSpec{name: "uptime monitors list", output: true, usage: " [--limit n]", options: limitHelp,
		flags: func(fs *flag.FlagSet) { fs.StringVar(&limit, "limit", "", "") }}, args)
	if err != nil || p.handled {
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
	list, err := c.Monitors(context.Background(), n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, struct {
			Monitors []api.Monitor `json:"monitors"`
		}{list})
	}
	rows := make([][]string, 0, len(list))
	for _, m := range list {
		rows = append(rows, []string{m.ID, m.Name, m.CheckType, m.TargetURL, interval(m), state(m.Enabled, m.Status, "unknown")})
	}
	return writeTable(a.out, []string{"ID", "NAME", "TYPE", "URL", "INTERVAL", "STATUS"}, rows)
}

// monitorCommand runs a command that takes a monitor ID and prints one monitor.
func (a *app) monitorCommand(name string, args []string, do func(context.Context, *api.Client, string) (*api.Monitor, error)) error {
	p, err := a.parseCmd(cmdSpec{name: name, output: true, arg: "monitor-id"}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "monitor"); err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	m, err := do(context.Background(), c, p.arg)
	if err != nil {
		return err
	}
	return a.printMonitor(p.format, m)
}

func (a *app) monitorsGet(args []string) error {
	return a.monitorCommand("uptime monitors get", args, func(ctx context.Context, c *api.Client, id string) (*api.Monitor, error) {
		return c.Monitor(ctx, id)
	})
}

func (a *app) monitorsPause(args []string) error {
	return a.monitorCommand("uptime monitors pause", args, func(ctx context.Context, c *api.Client, id string) (*api.Monitor, error) {
		return c.SetMonitorEnabled(ctx, id, false)
	})
}

func (a *app) monitorsResume(args []string) error {
	return a.monitorCommand("uptime monitors resume", args, func(ctx context.Context, c *api.Client, id string) (*api.Monitor, error) {
		return c.SetMonitorEnabled(ctx, id, true)
	})
}

func (a *app) monitorsCreate(args []string) error {
	var name, url, typ, every, method, keyword, expected string
	var headers stringList
	p, err := a.parseCmd(cmdSpec{
		name: "uptime monitors create", output: true, options: monitorCreateHelp,
		usage: " --name <name> --url <url> [--type <type>] [--every <duration>]\n" +
			"  [--method <method>] [--header 'Name: value']... [--keyword <text>] [--expected-status <code>]",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "")
			fs.StringVar(&url, "url", "", "")
			fs.StringVar(&typ, "type", "", "")
			fs.StringVar(&every, "every", "", "")
			fs.StringVar(&method, "method", "", "")
			fs.StringVar(&keyword, "keyword", "", "")
			fs.StringVar(&expected, "expected-status", "", "")
			fs.Var(&headers, "header", "")
		},
	}, args)
	if err != nil || p.handled {
		return err
	}
	n, err := newMonitor(p, name, url, typ, every, method, keyword, expected, headers)
	if err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	m, err := c.CreateMonitor(context.Background(), n)
	if err != nil {
		return err
	}
	return a.printMonitor(p.format, m)
}

// newMonitor checks the options of uptime monitors create. Options not given
// stay unset, so they are not sent.
func newMonitor(p *parsed, name, url, typ, every, method, keyword, expected string, headers []string) (api.NewMonitor, error) {
	if name == "" {
		return api.NewMonitor{}, usageErr(errors.New("--name is required"))
	}
	if url == "" {
		return api.NewMonitor{}, usageErr(errors.New("--url is required"))
	}
	n := api.NewMonitor{Name: name, TargetURL: url}
	if p.given["every"] {
		secs, err := parseEvery(every)
		if err != nil {
			return api.NewMonitor{}, err
		}
		n.IntervalSecs = &secs
	}
	if p.given["expected-status"] {
		v, err := strconv.ParseInt(expected, 10, 32)
		if err != nil {
			return api.NewMonitor{}, usageErr(errors.New("invalid --expected-status: want a whole number"))
		}
		code := int32(v)
		n.ExpectedStatus = &code
	}
	if p.given["type"] {
		n.CheckType = &typ
	}
	if p.given["method"] {
		n.Method = &method
	}
	if p.given["keyword"] {
		n.Keyword = &keyword
	}
	h, err := parseHeaders(headers)
	if err != nil {
		return api.NewMonitor{}, err
	}
	n.Headers = h
	return n, nil
}

func (a *app) uptimeStatus(args []string) error {
	var window, limit string
	p, err := a.parseCmd(cmdSpec{name: "uptime status", output: true, usage: " [--window <window>] [--limit n]", options: statusHelp,
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&window, "window", "", "")
			fs.StringVar(&limit, "limit", "", "")
		}}, args)
	if err != nil || p.handled {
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
	var w *string
	if p.given["window"] {
		w = &window
	}
	s, err := c.UptimeStatus(context.Background(), w, n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, s)
	}
	if s.RetentionClamped && a.errOut != nil {
		_, _ = fmt.Fprintf(a.errOut, "note: your plan keeps %d days of history, so the window is %s, not %s\n", s.RetentionDays, s.Window, s.RequestedWindow)
	}
	rows := make([][]string, 0, len(s.Monitors))
	for _, m := range s.Monitors {
		since := "-"
		if m.Enabled {
			since = stamp(m.StatusSince)
		}
		rows = append(rows, []string{m.ID, m.Name, state(m.Enabled, m.Status, "unknown"), since, percent(m.UptimePct)})
	}
	return writeTable(a.out, []string{"ID", "NAME", "STATUS", "SINCE", "UPTIME (" + s.Window + ")"}, rows)
}

// state is paused for a paused monitor, else its status, else none.
func state(enabled bool, status *string, none string) string {
	switch {
	case !enabled:
		return "paused"
	case status != nil:
		return *status
	}
	return none
}

// percent is p with two decimals, "-" when nil. Anything under 100 never
// shows as 100.00%.
func percent(p *float64) string {
	if p == nil {
		return "-"
	}
	s := strconv.FormatFloat(*p, 'f', 2, 64)
	if *p < 100 && s == "100.00" {
		s = "99.99"
	}
	return s + "%"
}

// interval is the check interval of m as a duration.
func interval(m api.Monitor) string {
	return (time.Duration(m.IntervalSeconds) * time.Second).String()
}

func joined(s []string) string {
	if len(s) == 0 {
		return "-"
	}
	return strings.Join(s, ", ")
}

func (a *app) printMonitor(format string, m *api.Monitor) error {
	if format == formatJSON {
		return writeJSON(a.out, m)
	}
	since, next := "-", "-"
	if m.Enabled {
		since, next = stamp(m.StatusSince), stamp(m.NextRunAt)
	}
	return writeFields(a.out, "", [][2]string{
		{"ID", m.ID},
		{"Name", m.Name},
		{"Status", state(m.Enabled, m.Status, "active")},
		{"Since", since},
		{"Type", m.CheckType},
		{"Method", m.Method},
		{"URL", m.TargetURL},
		{"Interval", interval(*m)},
		{"Timeout", fmt.Sprintf("%ds", m.TimeoutSeconds)},
		{"Expected", num(m.ExpectedStatus)},
		{"Keyword", dash(m.Keyword)},
		{"Regions", joined(m.Regions)},
		{"Confirm", strconv.Itoa(int(m.ConfirmThreshold))},
		{"Consensus", strconv.Itoa(int(m.Consensus))},
		{"Tags", joined(m.Tags)},
		{"Last check", stamp(m.LastRunAt)},
		{"Next check", next},
		{"Created", stamp(&m.CreatedAt)},
		{"Updated", stamp(&m.UpdatedAt)},
	})
}
