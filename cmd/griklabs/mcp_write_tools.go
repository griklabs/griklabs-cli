package main

import (
	"context"
	"errors"
	"math"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/griklabs/griklabs-cli/internal/api"
)

type createMonitorIn struct {
	Name            string `json:"name" jsonschema:"name of the monitor"`
	URL             string `json:"url" jsonschema:"URL to check"`
	Type            string `json:"type,omitempty" jsonschema:"kind of check, such as http or tcp"`
	IntervalSeconds int    `json:"interval_seconds,omitempty" jsonschema:"seconds between checks"`
	Method          string `json:"method,omitempty" jsonschema:"HTTP method"`
	Keyword         string `json:"keyword,omitempty" jsonschema:"text the response must contain"`
	ExpectedStatus  int    `json:"expected_status,omitempty" jsonschema:"status code the response must have"`
}

type createJobIn struct {
	Name            string `json:"name" jsonschema:"name of the job"`
	URL             string `json:"url" jsonschema:"URL to call"`
	Cron            string `json:"cron,omitempty" jsonschema:"cron expression; give this or interval_seconds"`
	IntervalSeconds int    `json:"interval_seconds,omitempty" jsonschema:"seconds between runs; give this or cron"`
	Timezone        string `json:"timezone,omitempty" jsonschema:"time zone of the cron expression, such as UTC"`
	Method          string `json:"method,omitempty" jsonschema:"HTTP method"`
}

type monitorIn struct {
	MonitorID string `json:"monitor_id" jsonschema:"ID of the monitor (a UUID)"`
}

type jobIn struct {
	JobID string `json:"job_id" jsonschema:"ID of the job (a UUID)"`
}

// jobResult is a job summary with the API's floor_clamped.
type jobResult struct {
	jobSummary
	FloorClamped bool `json:"floor_clamped"`
}

func summarizeJobResult(j api.Job) jobResult {
	return jobResult{summarizeJob(j), j.FloorClamped}
}

// Hints of the write tools. DestructiveHint is always set: a client reads a
// missing one as true.
func writeHints(destructive, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: idempotent}
}

const (
	createNote = " One call sends one request. After an error that does not come from the API, " +
		"list before trying again: the item may exist. The URL in the result is shortened " +
		"(no user info, query or fragment); that is not a mistake, so do not create another."
	pauseNote = " Pausing is undone with the matching resume tool."
)

// addWriteTools adds the six tools that change the account.
func (a *app) addWriteTools(s *mcp.Server, d string) {
	addTool(a, s, d, "uptime_create_monitor", "Create an uptime monitor."+createNote,
		writeHints(false, false), checkMonitor,
		func(ctx context.Context, c *api.Client, in createMonitorIn) (any, error) {
			n := api.NewMonitor{Name: in.Name, TargetURL: in.URL}
			if in.Type != "" {
				n.CheckType = &in.Type
			}
			if in.IntervalSeconds != 0 {
				v := int32(in.IntervalSeconds)
				n.IntervalSecs = &v
			}
			if in.Method != "" {
				n.Method = &in.Method
			}
			if in.Keyword != "" {
				n.Keyword = &in.Keyword
			}
			if in.ExpectedStatus != 0 {
				v := int32(in.ExpectedStatus)
				n.ExpectedStatus = &v
			}
			m, err := c.CreateMonitor(ctx, n)
			if err != nil {
				return nil, err
			}
			return summarizeMonitor(*m, "active"), nil
		})

	addTool(a, s, d, "uptime_pause_monitor", "Pause an uptime monitor: its checks and alerts stop."+pauseNote,
		writeHints(true, true), checkMonitorID,
		func(ctx context.Context, c *api.Client, in monitorIn) (any, error) {
			return setMonitor(ctx, c, in.MonitorID, false)
		})

	addTool(a, s, d, "uptime_resume_monitor", "Resume a paused uptime monitor: its checks and alerts start again.",
		writeHints(false, true), checkMonitorID,
		func(ctx context.Context, c *api.Client, in monitorIn) (any, error) {
			return setMonitor(ctx, c, in.MonitorID, true)
		})

	addTool(a, s, d, "cron_create_job", "Create a cron job. Give exactly one of cron and interval_seconds."+createNote,
		writeHints(false, false), checkJob,
		func(ctx context.Context, c *api.Client, in createJobIn) (any, error) {
			n := api.NewJob{Name: in.Name, TargetURL: in.URL}
			if in.Cron != "" {
				n.CronExpr = &in.Cron
			}
			if in.IntervalSeconds != 0 {
				v := int32(in.IntervalSeconds)
				n.IntervalSeconds = &v
			}
			if in.Timezone != "" {
				n.Timezone = &in.Timezone
			}
			if in.Method != "" {
				n.Method = &in.Method
			}
			j, err := c.CreateJob(ctx, n)
			if err != nil {
				return nil, err
			}
			return summarizeJobResult(*j), nil
		})

	addTool(a, s, d, "cron_pause_job", "Pause a cron job: its runs stop."+pauseNote,
		writeHints(true, true), checkJobID,
		func(ctx context.Context, c *api.Client, in jobIn) (any, error) {
			return setJob(ctx, c, in.JobID, false)
		})

	addTool(a, s, d, "cron_resume_job", "Resume a paused cron job: its runs start again.",
		writeHints(false, true), checkJobID,
		func(ctx context.Context, c *api.Client, in jobIn) (any, error) {
			return setJob(ctx, c, in.JobID, true)
		})
}

func setMonitor(ctx context.Context, c *api.Client, id string, enabled bool) (any, error) {
	m, err := c.SetMonitorEnabled(ctx, id, enabled)
	if err != nil {
		return nil, err
	}
	return summarizeMonitor(*m, "active"), nil
}

func setJob(ctx context.Context, c *api.Client, id string, enabled bool) (any, error) {
	j, err := c.SetJobEnabled(ctx, id, enabled)
	if err != nil {
		return nil, err
	}
	return summarizeJobResult(*j), nil
}

func checkMonitorID(in monitorIn) error { return checkUUID(in.MonitorID) }

func checkJobID(in jobIn) error { return checkUUID(in.JobID) }

func checkUUID(id string) error {
	if !api.ValidID(id) {
		return api.ErrInvalidID
	}
	return nil
}

// checkNameURL refuses a blank name or URL.
func checkNameURL(name, url string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("name is required")
	case strings.TrimSpace(url) == "":
		return errors.New("url is required")
	}
	return nil
}

// checkCount refuses a negative n, or one that does not fit an int32. 0 means
// not given.
func checkCount(field string, n int) error {
	if n < 0 || n > math.MaxInt32 {
		return errors.New("invalid " + field + ": want a whole number up to 2147483647")
	}
	return nil
}

func checkMonitor(in createMonitorIn) error {
	if err := checkNameURL(in.Name, in.URL); err != nil {
		return err
	}
	if err := checkCount("interval_seconds", in.IntervalSeconds); err != nil {
		return err
	}
	return checkCount("expected_status", in.ExpectedStatus)
}

func checkJob(in createJobIn) error {
	if err := checkNameURL(in.Name, in.URL); err != nil {
		return err
	}
	if (in.Cron != "") == (in.IntervalSeconds != 0) {
		return errors.New("give exactly one of cron and interval_seconds")
	}
	return checkCount("interval_seconds", in.IntervalSeconds)
}
