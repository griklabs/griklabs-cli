package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/griklabs/griklabs-cli/internal/api/uptime"
)

// Monitor is an uptime monitor. Headers are left out on purpose: they often
// hold credentials. Status is nil when the API gave none, as it does for
// create, pause and resume. The JSON tags are the CLI's output.
type Monitor struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Enabled          bool       `json:"enabled"`
	Status           *string    `json:"status"`
	StatusSince      *time.Time `json:"status_since"`
	CheckType        string     `json:"check_type"`
	TargetURL        string     `json:"target_url"`
	Method           string     `json:"method"`
	IntervalSeconds  int32      `json:"interval_seconds"`
	TimeoutSeconds   int32      `json:"timeout_seconds"`
	ExpectedStatus   *int32     `json:"expected_status"`
	Keyword          *string    `json:"keyword"`
	Regions          []string   `json:"regions"`
	ConfirmThreshold int32      `json:"confirm_threshold"`
	Consensus        int32      `json:"consensus"`
	Tags             []string   `json:"tags"`
	LastRunAt        *time.Time `json:"last_run_at"`
	NextRunAt        *time.Time `json:"next_run_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// NewMonitor is what a monitor is created from. A nil field, or an empty
// Headers, is not sent, so the API's default applies.
type NewMonitor struct {
	Name           string
	TargetURL      string
	CheckType      *string
	IntervalSecs   *int32
	Method         *string
	Headers        map[string]string
	Keyword        *string
	ExpectedStatus *int32
}

// MonitorStatus is a monitor's state and uptime over a window. The JSON tags
// are the CLI's output.
type MonitorStatus struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Enabled     bool       `json:"enabled"`
	Status      *string    `json:"status"`
	StatusSince *time.Time `json:"status_since"`
	UptimePct   *float64   `json:"uptime_pct"`
	Checks      int64      `json:"checks"`
	UpChecks    int64      `json:"up_checks"`
}

// UptimeStatus is the dashboard. Window is the window the API used, which is
// shorter than RequestedWindow when the plan keeps less history. The window
// fields are those of the first page.
type UptimeStatus struct {
	Window           string          `json:"window"`
	RequestedWindow  string          `json:"requested_window"`
	RetentionClamped bool            `json:"retention_clamped"`
	RetentionDays    int32           `json:"retention_days"`
	From             time.Time       `json:"from"`
	To               time.Time       `json:"to"`
	Monitors         []MonitorStatus `json:"monitors"`
}

// strs is the cleaned copy of s; never nil.
func (c *Client) strs(s []string) []string {
	out := make([]string, 0, len(s))
	for _, v := range s {
		out = append(out, c.clean(v))
	}
	return out
}

// status is s cleaned, nil when empty.
func (c *Client) status(s string) *string {
	if s == "" {
		return nil
	}
	v := c.clean(s)
	return &v
}

func (c *Client) monitor(g uptime.MonitorListItem) (Monitor, error) {
	if g.Id == "" || g.CreatedAt.IsZero() {
		return Monitor{}, c.unexpectedAt("uptime")
	}
	m := Monitor{
		ID:               c.clean(g.Id),
		Name:             c.clean(g.Name),
		Enabled:          g.Enabled,
		Status:           c.status(string(g.Status)),
		StatusSince:      utc(g.StatusSince),
		CheckType:        c.clean(string(g.CheckType)),
		TargetURL:        c.clean(g.TargetUrl),
		Method:           c.clean(string(g.Method)),
		IntervalSeconds:  g.IntervalSeconds,
		TimeoutSeconds:   g.TimeoutSeconds,
		ExpectedStatus:   g.ExpectedStatus,
		Keyword:          c.cleanPtr(g.Keyword, false),
		Regions:          c.strs(g.Regions),
		ConfirmThreshold: g.ConfirmThreshold,
		Consensus:        g.Consensus,
		Tags:             c.strs(g.Tags),
		LastRunAt:        utc(g.LastRunAt),
		CreatedAt:        g.CreatedAt.UTC(),
		UpdatedAt:        g.UpdatedAt.UTC(),
	}
	if !g.NextRunAt.IsZero() {
		n := g.NextRunAt.UTC()
		m.NextRunAt = &n
	}
	return m, nil
}

// fromResponse reads a reply that has no status as a list item.
func (c *Client) fromResponse(g uptime.MonitorResponse) (Monitor, error) {
	return c.monitor(uptime.MonitorListItem{
		CheckType: uptime.MonitorListItemCheckType(g.CheckType), ConfirmThreshold: g.ConfirmThreshold,
		Consensus: g.Consensus, CreatedAt: g.CreatedAt, Enabled: g.Enabled, ExpectedStatus: g.ExpectedStatus,
		Id: g.Id, IntervalSeconds: g.IntervalSeconds, Keyword: g.Keyword, LastRunAt: g.LastRunAt,
		Method: uptime.MonitorListItemMethod(g.Method), Name: g.Name, NextRunAt: g.NextRunAt,
		Regions: g.Regions, Tags: g.Tags, TargetUrl: g.TargetUrl, TimeoutSeconds: g.TimeoutSeconds,
		UpdatedAt: g.UpdatedAt,
	})
}

// Monitors lists the account's monitors in the API's order. A limit of 0 means all.
func (c *Client) Monitors(ctx context.Context, limit int) ([]Monitor, error) {
	list, err := collect(limit, func(cursor *string, size int32) ([]Monitor, *string, error) {
		var g uptime.ListMonitorsResponse
		build := func(server string) (*http.Request, error) {
			return uptime.NewListMonitorsRequest(server, &uptime.ListMonitorsParams{Limit: &size, Cursor: cursor})
		}
		if err := c.Call(ctx, "uptime", build, &g); err != nil {
			return nil, nil, err
		}
		if g.Monitors == nil {
			return nil, nil, c.unexpectedAt("uptime")
		}
		page := make([]Monitor, 0, len(g.Monitors))
		for _, r := range g.Monitors {
			m, err := c.monitor(r)
			if err != nil {
				return nil, nil, err
			}
			page = append(page, m)
		}
		return page, g.NextCursor, nil
	})
	if errors.Is(err, errPaging) {
		return nil, c.unexpectedAt("uptime")
	}
	return list, err
}

// monitorCall runs a call that replies with one monitor.
func (c *Client) monitorCall(ctx context.Context, build func(server string) (*http.Request, error)) (*Monitor, error) {
	var g uptime.MonitorResponse
	if err := c.Call(ctx, "uptime", build, &g); err != nil {
		return nil, err
	}
	m, err := c.fromResponse(g)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// Monitor returns one monitor.
func (c *Client) Monitor(ctx context.Context, id string) (*Monitor, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	var g uptime.MonitorListItem
	if err := c.Call(ctx, "uptime", func(server string) (*http.Request, error) {
		return uptime.NewGetMonitorRequest(server, id)
	}, &g); err != nil {
		return nil, err
	}
	m, err := c.monitor(g)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// CreateMonitor creates a monitor and returns it, without a status.
func (c *Client) CreateMonitor(ctx context.Context, n NewMonitor) (*Monitor, error) {
	body := uptime.CreateMonitorRequest{
		Name:            n.Name,
		TargetUrl:       n.TargetURL,
		IntervalSeconds: n.IntervalSecs,
		Keyword:         n.Keyword,
		ExpectedStatus:  n.ExpectedStatus,
	}
	if n.CheckType != nil {
		t := uptime.CreateMonitorRequestCheckType(*n.CheckType)
		body.CheckType = &t
	}
	if n.Method != nil {
		m := uptime.CreateMonitorRequestMethod(*n.Method)
		body.Method = &m
	}
	if len(n.Headers) > 0 {
		body.Headers = &n.Headers
	}
	return c.monitorCall(ctx, func(server string) (*http.Request, error) {
		return uptime.NewCreateMonitorRequest(server, body)
	})
}

// SetMonitorEnabled pauses or resumes a monitor, without a status. It sends
// only enabled.
func (c *Client) SetMonitorEnabled(ctx context.Context, id string, enabled bool) (*Monitor, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	return c.monitorCall(ctx, func(server string) (*http.Request, error) {
		return uptime.NewUpdateMonitorRequest(server, id, uptime.UpdateMonitorRequest{Enabled: &enabled})
	})
}

// UptimeStatus returns each monitor's state and uptime, in the API's order. A
// nil window is not sent. A limit of 0 means all monitors.
func (c *Client) UptimeStatus(ctx context.Context, window *string, limit int) (*UptimeStatus, error) {
	var out *UptimeStatus
	list, err := collect(limit, func(cursor *string, size int32) ([]MonitorStatus, *string, error) {
		var g uptime.DashboardResponse
		build := func(server string) (*http.Request, error) {
			p := &uptime.GetDashboardParams{Limit: &size, Cursor: cursor}
			if window != nil {
				w := uptime.GetDashboardParamsWindow(*window)
				p.Window = &w
			}
			return uptime.NewGetDashboardRequest(server, p)
		}
		if err := c.Call(ctx, "uptime", build, &g); err != nil {
			return nil, nil, err
		}
		if g.Monitors == nil {
			return nil, nil, c.unexpectedAt("uptime")
		}
		if out == nil {
			out = &UptimeStatus{
				Window:           c.clean(string(g.Window)),
				RequestedWindow:  c.clean(string(g.RequestedWindow)),
				RetentionClamped: g.RetentionClamped,
				RetentionDays:    g.RetentionDays,
				From:             g.From.UTC(),
				To:               g.To.UTC(),
			}
		}
		page := make([]MonitorStatus, 0, len(g.Monitors))
		for _, r := range g.Monitors {
			if r.Id == "" {
				return nil, nil, c.unexpectedAt("uptime")
			}
			page = append(page, MonitorStatus{
				ID:          c.clean(r.Id),
				Name:        c.clean(r.Name),
				Enabled:     r.Enabled,
				Status:      c.status(string(r.Status)),
				StatusSince: utc(r.StatusSince),
				UptimePct:   r.Uptime.UptimePct,
				Checks:      r.Uptime.Checks,
				UpChecks:    r.Uptime.UpChecks,
			})
		}
		return page, g.NextCursor, nil
	})
	if errors.Is(err, errPaging) {
		return nil, c.unexpectedAt("uptime")
	}
	if err != nil {
		return nil, err
	}
	out.Monitors = list
	return out, nil
}
