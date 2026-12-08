package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/griklabs/griklabs-cli/internal/api/cron"
)

// ErrInvalidID is the error for an ID that is not a UUID. It never contains the
// value, which may be a key typed by mistake.
var ErrInvalidID = errors.New("invalid ID: want a UUID")

// ValidID reports whether s is a UUID. An ID goes in a URL path, so anything
// else is refused before a request is made.
func ValidID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if r != '-' {
				return false
			}
		case (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F'):
			return false
		}
	}
	return true
}

// Job is a cron job. Headers and body are left out on purpose: they often hold
// credentials. The JSON tags are the CLI's output.
type Job struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Enabled         bool       `json:"enabled"`
	ScheduleKind    string     `json:"schedule_kind"`
	CronExpr        *string    `json:"cron_expr"`
	IntervalSeconds *int32     `json:"interval_seconds"`
	Timezone        string     `json:"timezone"`
	TargetURL       string     `json:"target_url"`
	HTTPMethod      string     `json:"http_method"`
	CallbackURL     *string    `json:"callback_url"`
	TimeoutSeconds  int32      `json:"timeout_seconds"`
	MaxRetries      int32      `json:"max_retries"`
	Tags            []string   `json:"tags"`
	FloorClamped    bool       `json:"floor_clamped"`
	LastRunAt       *time.Time `json:"last_run_at"`
	NextRunAt       *time.Time `json:"next_run_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// NewJob is what a job is created from. Exactly one of CronExpr and
// IntervalSeconds is set. A nil field, or an empty Headers, is not sent, so the
// API's default applies.
type NewJob struct {
	Name            string
	TargetURL       string
	CronExpr        *string
	IntervalSeconds *int32
	Timezone        *string
	Method          *string
	Headers         map[string]string
	Body            *string
}

// Run is one run of a job. The JSON tags are the CLI's output.
type Run struct {
	ID             string     `json:"id"`
	JobID          string     `json:"job_id"`
	Status         string     `json:"status"`
	Attempt        int32      `json:"attempt"`
	ScheduledFor   *time.Time `json:"scheduled_for"`
	StartedAt      *time.Time `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at"`
	ResponseStatus *int32     `json:"response_status"`
	ResponseMs     *int32     `json:"response_ms"`
	Error          *string    `json:"error"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Attempt is one attempt of a run.
type Attempt struct {
	AttemptNo       int32      `json:"attempt_no"`
	StartedAt       *time.Time `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	ResponseStatus  *int32     `json:"response_status"`
	ResponseMs      *int32     `json:"response_ms"`
	Error           *string    `json:"error"`
	ResponseSnippet *string    `json:"response_snippet"`
}

// RunDetail is a run with its attempts.
type RunDetail struct {
	Run
	Attempts []Attempt `json:"attempts"`
}

// cleanPtr is s cleaned; keep keeps newlines and tabs.
func (c *Client) cleanPtr(s *string, keep bool) *string {
	if s == nil {
		return nil
	}
	v := c.clean(*s)
	if keep {
		v = c.cleanText(*s)
	}
	return &v
}

func (c *Client) job(g cron.JobResponse) (Job, error) {
	if g.Id == "" || g.CreatedAt.IsZero() {
		return Job{}, c.unexpectedAt("cron")
	}
	j := Job{
		ID:              c.clean(g.Id),
		Name:            c.clean(g.Name),
		Enabled:         g.Enabled,
		ScheduleKind:    c.clean(string(g.ScheduleKind)),
		CronExpr:        c.cleanPtr(g.CronExpr, false),
		IntervalSeconds: g.IntervalSeconds,
		Timezone:        c.clean(g.Timezone),
		TargetURL:       c.clean(g.TargetUrl),
		HTTPMethod:      c.clean(string(g.HttpMethod)),
		CallbackURL:     c.cleanPtr(g.CallbackUrl, false),
		TimeoutSeconds:  g.TimeoutSeconds,
		MaxRetries:      g.MaxRetries,
		Tags:            make([]string, 0, len(g.Tags)),
		FloorClamped:    g.FloorClamped != nil && *g.FloorClamped,
		LastRunAt:       utc(g.LastRunAt),
		CreatedAt:       g.CreatedAt.UTC(),
		UpdatedAt:       g.UpdatedAt.UTC(),
	}
	for _, t := range g.Tags {
		j.Tags = append(j.Tags, c.clean(t))
	}
	if !g.NextRunAt.IsZero() {
		n := g.NextRunAt.UTC()
		j.NextRunAt = &n
	}
	return j, nil
}

func (c *Client) run(g cron.RunResponse) (Run, error) {
	if g.Id == "" || g.CreatedAt.IsZero() {
		return Run{}, c.unexpectedAt("cron")
	}
	return Run{
		ID:             c.clean(g.Id),
		JobID:          c.clean(g.JobId),
		Status:         c.clean(string(g.Status)),
		Attempt:        g.Attempt,
		ScheduledFor:   utc(g.ScheduledFor),
		StartedAt:      utc(g.StartedAt),
		FinishedAt:     utc(g.FinishedAt),
		ResponseStatus: g.ResponseStatus,
		ResponseMs:     g.ResponseMs,
		Error:          c.cleanPtr(g.Error, true),
		CreatedAt:      g.CreatedAt.UTC(),
	}, nil
}

// Jobs lists the account's jobs in the API's order. A limit of 0 means all.
func (c *Client) Jobs(ctx context.Context, limit int) ([]Job, error) {
	jobs, err := collect(limit, func(cursor *string, size int32) ([]Job, *string, error) {
		var g cron.ListJobsResponse
		build := func(server string) (*http.Request, error) {
			return cron.NewListJobsRequest(server, &cron.ListJobsParams{Limit: &size, Cursor: cursor})
		}
		if err := c.Call(ctx, "cron", build, &g); err != nil {
			return nil, nil, err
		}
		if g.Jobs == nil {
			return nil, nil, c.unexpectedAt("cron")
		}
		page := make([]Job, 0, len(g.Jobs))
		for _, r := range g.Jobs {
			j, err := c.job(r)
			if err != nil {
				return nil, nil, err
			}
			page = append(page, j)
		}
		return page, g.NextCursor, nil
	})
	if errors.Is(err, errPaging) {
		return nil, c.unexpectedAt("cron")
	}
	return jobs, err
}

// Job returns one job.
func (c *Client) Job(ctx context.Context, id string) (*Job, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	var g cron.JobResponse
	if err := c.Call(ctx, "cron", func(server string) (*http.Request, error) {
		return cron.NewGetJobRequest(server, id)
	}, &g); err != nil {
		return nil, err
	}
	j, err := c.job(g)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// CreateJob creates a job and returns it.
func (c *Client) CreateJob(ctx context.Context, n NewJob) (*Job, error) {
	body := cron.CreateJobRequest{
		Name:      n.Name,
		TargetUrl: n.TargetURL,
		CronExpr:  n.CronExpr,
		Timezone:  n.Timezone,
		Body:      n.Body,
	}
	if n.IntervalSeconds != nil {
		body.ScheduleKind = cron.CreateJobRequestScheduleKindInterval
		body.IntervalSeconds = n.IntervalSeconds
	} else {
		body.ScheduleKind = cron.CreateJobRequestScheduleKindCron
	}
	if n.Method != nil {
		m := cron.CreateJobRequestHttpMethod(*n.Method)
		body.HttpMethod = &m
	}
	if len(n.Headers) > 0 {
		body.Headers = &n.Headers
	}
	var g cron.JobResponse
	if err := c.Call(ctx, "cron", func(server string) (*http.Request, error) {
		return cron.NewCreateJobRequest(server, body)
	}, &g); err != nil {
		return nil, err
	}
	j, err := c.job(g)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// SetJobEnabled pauses or resumes a job. It sends only enabled.
func (c *Client) SetJobEnabled(ctx context.Context, id string, enabled bool) (*Job, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	var g cron.JobResponse
	if err := c.Call(ctx, "cron", func(server string) (*http.Request, error) {
		return cron.NewUpdateJobRequest(server, id, cron.UpdateJobRequest{Enabled: &enabled})
	}, &g); err != nil {
		return nil, err
	}
	j, err := c.job(g)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

// Runs lists the runs of a job in the API's order. A limit of 0 means all.
func (c *Client) Runs(ctx context.Context, jobID string, limit int) ([]Run, error) {
	if !ValidID(jobID) {
		return nil, ErrInvalidID
	}
	runs, err := collect(limit, func(cursor *string, size int32) ([]Run, *string, error) {
		var g cron.ListRunsResponse
		build := func(server string) (*http.Request, error) {
			return cron.NewListRunsForJobRequest(server, jobID, &cron.ListRunsForJobParams{Limit: &size, Cursor: cursor})
		}
		if err := c.Call(ctx, "cron", build, &g); err != nil {
			return nil, nil, err
		}
		if g.Runs == nil {
			return nil, nil, c.unexpectedAt("cron")
		}
		page := make([]Run, 0, len(g.Runs))
		for _, r := range g.Runs {
			v, err := c.run(r)
			if err != nil {
				return nil, nil, err
			}
			page = append(page, v)
		}
		return page, g.NextCursor, nil
	})
	if errors.Is(err, errPaging) {
		return nil, c.unexpectedAt("cron")
	}
	return runs, err
}

// Run returns one run with its attempts.
func (c *Client) Run(ctx context.Context, id string) (*RunDetail, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	var g cron.RunDetailResponse
	if err := c.Call(ctx, "cron", func(server string) (*http.Request, error) {
		return cron.NewGetRunRequest(server, id)
	}, &g); err != nil {
		return nil, err
	}
	if g.Attempts == nil {
		return nil, c.unexpectedAt("cron")
	}
	r, err := c.run(cron.RunResponse{
		Attempt: g.Attempt, CreatedAt: g.CreatedAt, Error: g.Error, FinishedAt: g.FinishedAt,
		Id: g.Id, JobId: g.JobId, ResponseMs: g.ResponseMs, ResponseStatus: g.ResponseStatus,
		ScheduledFor: g.ScheduledFor, StartedAt: g.StartedAt, Status: cron.RunResponseStatus(g.Status),
	})
	if err != nil {
		return nil, err
	}
	d := &RunDetail{Run: r, Attempts: make([]Attempt, 0, len(g.Attempts))}
	for _, a := range g.Attempts {
		d.Attempts = append(d.Attempts, Attempt{
			AttemptNo:       a.AttemptNo,
			StartedAt:       utc(a.StartedAt),
			FinishedAt:      utc(a.FinishedAt),
			ResponseStatus:  a.ResponseStatus,
			ResponseMs:      a.ResponseMs,
			Error:           c.cleanPtr(a.Error, true),
			ResponseSnippet: c.cleanPtr(a.ResponseSnippet, true),
		})
	}
	return d, nil
}
