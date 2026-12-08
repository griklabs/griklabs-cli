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

const cronUsage = `Usage: griklabs cron <subcommand>

Subcommands:
  jobs   list, show, create, pause and resume cron jobs
  runs   list the runs of a job and show one run
`

const cronJobsUsage = `Usage: griklabs cron jobs <subcommand>

Subcommands:
  list     list the jobs
  get      show one job
  create   create a job
  pause    pause a job
  resume   resume a job
`

const cronRunsUsage = `Usage: griklabs cron runs <subcommand>

Subcommands:
  list   list the runs of a job
  get    show one run with its attempts
`

const limitHelp = "  --limit n\n    \tstop after n items (default: all)\n"

const createHelp = `  --name string
    	name of the job (required)
  --url string
    	URL the job calls (required)
  --cron string
    	cron expression; give this or --every
  --every duration
    	interval in whole seconds, such as 5m; give this or --cron
  --timezone string
    	time zone of a cron expression
  --method string
    	HTTP method
  --header string
    	header to send, as 'Name: value'; may be repeated
  --body string
    	request body
`

// cronGroup is the "cron" command group.
func (a *app) cronGroup(args []string) error {
	return a.group("cron", cronUsage, []command{{"jobs", a.cronJobsGroup}, {"runs", a.cronRunsGroup}}, args)
}

func (a *app) cronJobsGroup(args []string) error {
	return a.group("cron jobs", cronJobsUsage, []command{
		{"list", a.cronJobsList}, {"get", a.cronJobsGet}, {"create", a.cronJobsCreate},
		{"pause", a.cronJobsPause}, {"resume", a.cronJobsResume},
	}, args)
}

// parseLimit reads --limit: 0 when not given, else a positive number.
func parseLimit(p *parsed, s string) (int, error) {
	if !p.given["limit"] {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, usageErr(errors.New("invalid --limit: want a positive number"))
	}
	return n, nil
}

// checkID refuses an ID that is not a UUID, without echoing it.
func checkID(p *parsed, what string) error {
	if !api.ValidID(p.arg) {
		return usageErr(fmt.Errorf("invalid %s ID: want a UUID", what))
	}
	return nil
}

func (a *app) cronJobsList(args []string) error {
	var limit string
	p, err := a.parseCmd(cmdSpec{name: "cron jobs list", output: true, usage: " [--limit n]", options: limitHelp,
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
	jobs, err := c.Jobs(context.Background(), n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, struct {
			Jobs []api.Job `json:"jobs"`
		}{jobs})
	}
	rows := make([][]string, 0, len(jobs))
	for _, j := range jobs {
		rows = append(rows, []string{j.ID, j.Name, schedule(j), jobStatus(j), nextRun(j)})
	}
	return writeTable(a.out, []string{"ID", "NAME", "SCHEDULE", "STATUS", "NEXT RUN"}, rows)
}

// jobCommand runs a command that takes a job ID and prints one job.
func (a *app) jobCommand(name string, args []string, do func(context.Context, *api.Client, string) (*api.Job, error)) error {
	p, err := a.parseCmd(cmdSpec{name: name, output: true, arg: "job-id"}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "job"); err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	j, err := do(context.Background(), c, p.arg)
	if err != nil {
		return err
	}
	return a.printJob(p.format, j)
}

func (a *app) cronJobsGet(args []string) error {
	return a.jobCommand("cron jobs get", args, func(ctx context.Context, c *api.Client, id string) (*api.Job, error) {
		return c.Job(ctx, id)
	})
}

func (a *app) cronJobsPause(args []string) error {
	return a.jobCommand("cron jobs pause", args, func(ctx context.Context, c *api.Client, id string) (*api.Job, error) {
		return c.SetJobEnabled(ctx, id, false)
	})
}

func (a *app) cronJobsResume(args []string) error {
	return a.jobCommand("cron jobs resume", args, func(ctx context.Context, c *api.Client, id string) (*api.Job, error) {
		return c.SetJobEnabled(ctx, id, true)
	})
}

// stringList is a repeatable option. It only collects: the values are checked
// after parsing, so an error never echoes one.
type stringList []string

func (s *stringList) String() string     { return "" }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func (a *app) cronJobsCreate(args []string) error {
	var name, url, expr, every, tz, method, body string
	var headers stringList
	p, err := a.parseCmd(cmdSpec{
		name: "cron jobs create", output: true, options: createHelp,
		usage: " --name <name> --url <url> (--cron <expr> | --every <duration>)\n" +
			"  [--timezone <tz>] [--method <method>] [--header 'Name: value']... [--body <text>]",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "")
			fs.StringVar(&url, "url", "", "")
			fs.StringVar(&expr, "cron", "", "")
			fs.StringVar(&every, "every", "", "")
			fs.StringVar(&tz, "timezone", "", "")
			fs.StringVar(&method, "method", "", "")
			fs.StringVar(&body, "body", "", "")
			fs.Var(&headers, "header", "")
		},
	}, args)
	if err != nil || p.handled {
		return err
	}
	n, err := newJob(p, name, url, expr, every, tz, method, body, headers)
	if err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	j, err := c.CreateJob(context.Background(), n)
	if err != nil {
		return err
	}
	return a.printJob(p.format, j)
}

// newJob checks the options of cron jobs create. Options not given stay unset,
// so they are not sent.
func newJob(p *parsed, name, url, expr, every, tz, method, body string, headers []string) (api.NewJob, error) {
	if name == "" {
		return api.NewJob{}, usageErr(errors.New("--name is required"))
	}
	if url == "" {
		return api.NewJob{}, usageErr(errors.New("--url is required"))
	}
	if p.given["cron"] == p.given["every"] {
		return api.NewJob{}, usageErr(errors.New("give exactly one of --cron and --every"))
	}
	n := api.NewJob{Name: name, TargetURL: url}
	if p.given["cron"] {
		n.CronExpr = &expr
	} else {
		secs, err := parseEvery(every)
		if err != nil {
			return api.NewJob{}, err
		}
		n.IntervalSeconds = &secs
	}
	if p.given["timezone"] {
		n.Timezone = &tz
	}
	if p.given["method"] {
		n.Method = &method
	}
	if p.given["body"] {
		n.Body = &body
	}
	h, err := parseHeaders(headers)
	if err != nil {
		return api.NewJob{}, err
	}
	n.Headers = h
	return n, nil
}

// parseEvery reads --every as whole seconds.
func parseEvery(s string) (int32, error) {
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 || d%time.Second != 0 || d/time.Second > 1<<31-1 {
		return 0, usageErr(errors.New("invalid --every: want a duration in whole seconds, such as 5m"))
	}
	return int32(d / time.Second), nil
}

// parseHeaders reads the --header values; nil when there are none.
func parseHeaders(values []string) (map[string]string, error) {
	var m map[string]string
	for _, h := range values {
		k, v, ok := parseHeader(h)
		if !ok {
			return nil, usageErr(errors.New("invalid --header: want 'Name: value'"))
		}
		if m == nil {
			m = map[string]string{}
		}
		m[k] = v
	}
	return m, nil
}

// parseHeader splits 'Name: value'. The name must be a token and the value
// free of control characters.
func parseHeader(s string) (name, value string, ok bool) {
	name, value, found := strings.Cut(s, ":")
	if !found || name == "" {
		return "", "", false
	}
	for _, r := range name {
		if r <= ' ' || r >= 0x7f || strings.ContainsRune(`()<>@,;:\"/[]?={}`, r) {
			return "", "", false
		}
	}
	value = strings.TrimLeft(value, " \t")
	for _, r := range value {
		if r < ' ' && r != '\t' || r == 0x7f {
			return "", "", false
		}
	}
	return name, value, true
}

// schedule is the schedule of j as one table cell.
func schedule(j api.Job) string {
	switch {
	case j.ScheduleKind == "interval" && j.IntervalSeconds != nil:
		return "every " + (time.Duration(*j.IntervalSeconds) * time.Second).String()
	case j.CronExpr != nil:
		return *j.CronExpr + " (" + j.Timezone + ")"
	}
	return "-"
}

func jobStatus(j api.Job) string {
	if j.Enabled {
		return "active"
	}
	return "paused"
}

// nextRun is the next run of j; a paused job has none.
func nextRun(j api.Job) string {
	if !j.Enabled {
		return "-"
	}
	return stamp(j.NextRunAt)
}

// dash is s, or "-" when nil.
func dash(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}

func (a *app) printJob(format string, j *api.Job) error {
	if format == formatJSON {
		return writeJSON(a.out, j)
	}
	tags := "-"
	if len(j.Tags) > 0 {
		tags = strings.Join(j.Tags, ", ")
	}
	fields := [][2]string{
		{"ID", j.ID},
		{"Name", j.Name},
		{"Status", jobStatus(*j)},
		{"Schedule", schedule(*j)},
		{"Method", j.HTTPMethod},
		{"URL", j.TargetURL},
		{"Callback", dash(j.CallbackURL)},
		{"Timeout", fmt.Sprintf("%ds", j.TimeoutSeconds)},
		{"Retries", strconv.Itoa(int(j.MaxRetries))},
		{"Tags", tags},
	}
	if j.FloorClamped {
		fields = append(fields, [2]string{"Clamped", "yes"})
	}
	fields = append(fields,
		[2]string{"Last run", stamp(j.LastRunAt)},
		[2]string{"Next run", nextRun(*j)},
		[2]string{"Created", stamp(&j.CreatedAt)},
		[2]string{"Updated", stamp(&j.UpdatedAt)},
	)
	return writeFields(a.out, "", fields)
}
