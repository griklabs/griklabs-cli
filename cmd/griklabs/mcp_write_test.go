package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const (
	monPath = "/v1/monitors"
	jobPath = "/v1/jobs"
)

// writeMon is a monitor reply without a status, as the API gives for writes.
func writeMon(id, name string, enabled bool) string { return monJSON(id, name, enabled, "") }

func TestMCPWriteHints(t *testing.T) {
	m := startMCP(t, mcpOpts{})
	res, err := m.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"uptime_create_monitor": `{"destructiveHint":false,"idempotentHint":false,"readOnlyHint":false}`,
		"uptime_pause_monitor":  `{"destructiveHint":true,"idempotentHint":true,"readOnlyHint":false}`,
		"uptime_resume_monitor": `{"destructiveHint":false,"idempotentHint":true,"readOnlyHint":false}`,
		"cron_create_job":       `{"destructiveHint":false,"idempotentHint":false,"readOnlyHint":false}`,
		"cron_pause_job":        `{"destructiveHint":true,"idempotentHint":true,"readOnlyHint":false}`,
		"cron_resume_job":       `{"destructiveHint":false,"idempotentHint":true,"readOnlyHint":false}`,
	}
	seen := 0
	for _, tool := range res.Tools {
		w, ok := want[tool.Name]
		if !ok {
			continue
		}
		seen++
		got, err := json.Marshal(tool.Annotations)
		if err != nil {
			t.Fatal(err)
		}
		var g, e map[string]any
		_ = json.Unmarshal(got, &g)
		_ = json.Unmarshal([]byte(w), &e)
		if len(g) != len(e) {
			t.Errorf("%s hints = %s, want %s", tool.Name, got, w)
		}
		for k, v := range e {
			if g[k] != v {
				t.Errorf("%s hints = %s, want %s", tool.Name, got, w)
			}
		}
		d := strings.ToLower(tool.Description)
		switch tool.Name {
		case "uptime_create_monitor", "cron_create_job":
			if !strings.Contains(d, "list before trying again") || !strings.Contains(d, "shortened") {
				t.Errorf("%s description = %q", tool.Name, tool.Description)
			}
		case "uptime_pause_monitor":
			if !strings.Contains(d, "checks and alerts") {
				t.Errorf("%s description = %q", tool.Name, tool.Description)
			}
		case "cron_pause_job":
			if !strings.Contains(d, "runs") {
				t.Errorf("%s description = %q", tool.Name, tool.Description)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("found %d of the %d write tools", seen, len(want))
	}
}

func TestMCPWriteTools(t *testing.T) {
	url := "https://example.com"
	hook := "https://example.com/hook"
	monSum := func(id, name, status string) string {
		return `{"id":"` + id + `","name":"` + name + `","status":"` + status + `","status_since":null,"type":"http","url":"` + url + `","interval_seconds":300}`
	}
	jobSum := func(id, name, status, sched, next string, clamped bool) string {
		c := "false"
		if clamped {
			c = "true"
		}
		return `{"id":"` + id + `","name":"` + name + `","status":"` + status + `","schedule":"` + sched + `","url":"` + hook + `","last_run_at":null,"next_run_at":` + next +
			`,"floor_clamped":` + c + `}`
	}
	const next = `"2026-01-03T03:00:00Z"`
	tests := []struct {
		name, tool string
		args       any
		body       string
		want       string
		method     string
		host       string
		path       string
		reqBody    string
	}{
		{name: "create monitor, required only", tool: "uptime_create_monitor", args: map[string]any{"name": "Site", "url": url},
			body: writeMon(job1, "Site", true), want: monSum(job1, "Site", "active"),
			method: "POST", host: "uptime.griklabs.com", path: monPath, reqBody: `{"name":"Site","target_url":"` + url + `"}`},
		{name: "create monitor, all", tool: "uptime_create_monitor",
			args: map[string]any{"name": "Site", "url": url, "type": "http", "interval_seconds": 60, "method": "HEAD", "keyword": "ok", "expected_status": 204},
			body: writeMon(job1, "Site", true), want: monSum(job1, "Site", "active"),
			method: "POST", host: "uptime.griklabs.com", path: monPath,
			reqBody: `{"check_type":"http","expected_status":204,"interval_seconds":60,"keyword":"ok","method":"HEAD","name":"Site","target_url":"` + url + `"}`},
		{name: "create monitor, empty and 0 not sent", tool: "uptime_create_monitor",
			args: map[string]any{"name": "Site", "url": url, "type": "", "interval_seconds": 0, "method": "", "keyword": "", "expected_status": 0},
			body: writeMon(job1, "Site", true), want: monSum(job1, "Site", "active"),
			method: "POST", host: "uptime.griklabs.com", path: monPath, reqBody: `{"name":"Site","target_url":"` + url + `"}`},
		{name: "pause monitor", tool: "uptime_pause_monitor", args: map[string]any{"monitor_id": job1},
			body: writeMon(job1, "Site", false), want: monSum(job1, "Site", "paused"),
			method: "PATCH", host: "uptime.griklabs.com", path: monPath + "/" + job1, reqBody: `{"enabled":false}`},
		{name: "resume monitor", tool: "uptime_resume_monitor", args: map[string]any{"monitor_id": job1},
			body: writeMon(job1, "Site", true), want: monSum(job1, "Site", "active"),
			method: "PATCH", host: "uptime.griklabs.com", path: monPath + "/" + job1, reqBody: `{"enabled":true}`},
		{name: "create job by cron", tool: "cron_create_job", args: map[string]any{"name": "Nightly", "url": hook, "cron": "0 3 * * *"},
			body: jobJSON(job1, "Nightly", true, cronSched), want: jobSum(job1, "Nightly", "active", "0 3 * * * (UTC)", next, false),
			method: "POST", host: "cron.griklabs.com", path: jobPath,
			reqBody: `{"cron_expr":"0 3 * * *","name":"Nightly","schedule_kind":"cron","target_url":"` + hook + `"}`},
		{name: "create job by interval, all", tool: "cron_create_job",
			args:   map[string]any{"name": "Ping", "url": hook, "interval_seconds": 300, "timezone": "Europe/Paris", "method": "GET"},
			body:   strings.Replace(jobJSON(job2, "Ping", true, everySche), `"timeout_seconds"`, `"floor_clamped":true,"timeout_seconds"`, 1),
			want:   jobSum(job2, "Ping", "active", "every 5m0s", next, true),
			method: "POST", host: "cron.griklabs.com", path: jobPath,
			reqBody: `{"http_method":"GET","interval_seconds":300,"name":"Ping","schedule_kind":"interval","target_url":"` + hook + `","timezone":"Europe/Paris"}`},
		{name: "create job, empty and 0 not sent", tool: "cron_create_job",
			args: map[string]any{"name": "Nightly", "url": hook, "cron": "0 3 * * *", "interval_seconds": 0, "timezone": "", "method": ""},
			body: jobJSON(job1, "Nightly", true, cronSched), want: jobSum(job1, "Nightly", "active", "0 3 * * * (UTC)", next, false),
			method: "POST", host: "cron.griklabs.com", path: jobPath,
			reqBody: `{"cron_expr":"0 3 * * *","name":"Nightly","schedule_kind":"cron","target_url":"` + hook + `"}`},
		{name: "pause job", tool: "cron_pause_job", args: map[string]any{"job_id": job1},
			body: jobJSON(job1, "Nightly", false, cronSched), want: jobSum(job1, "Nightly", "paused", "0 3 * * * (UTC)", "null", false),
			method: "PATCH", host: "cron.griklabs.com", path: jobPath + "/" + job1, reqBody: `{"enabled":false}`},
		{name: "resume job", tool: "cron_resume_job", args: map[string]any{"job_id": job1},
			body: jobJSON(job1, "Nightly", true, cronSched), want: jobSum(job1, "Nightly", "active", "0 3 * * * (UTC)", next, false),
			method: "PATCH", host: "cron.griklabs.com", path: jobPath + "/" + job1, reqBody: `{"enabled":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, tt.body)})
			if got := m.ok(tt.tool, tt.args); got != tt.want {
				t.Errorf("result:\n got %s\nwant %s", got, tt.want)
			}
			reqs := m.sent()
			if len(reqs) != 1 {
				t.Fatalf("%d requests", len(reqs))
			}
			want := sent{tt.method, tt.host, tt.path, "", "Bearer " + testKey, tt.reqBody}
			if reqs[0] != want {
				t.Errorf("request = %+v, want %+v", reqs[0], want)
			}
		})
	}
}

func TestMCPWriteRefused(t *testing.T) {
	const (
		over   = 1 << 31 // does not fit an int32
		cronEx = "0 3 * * *"
		url    = "https://example.com"
	)
	mon := func(a map[string]any) map[string]any {
		a["name"], a["url"] = "Site", url
		return a
	}
	tests := []struct {
		name, tool string
		args       any
		field      string // a name the message must contain
	}{
		{"blank monitor name", "uptime_create_monitor", map[string]any{"name": " ", "url": url}, "name"},
		{"blank monitor url", "uptime_create_monitor", map[string]any{"name": "Site", "url": "\t"}, "url"},
		{"negative monitor interval", "uptime_create_monitor", mon(map[string]any{"interval_seconds": -1}), "interval_seconds"},
		{"monitor interval over int32", "uptime_create_monitor", mon(map[string]any{"interval_seconds": over}), "interval_seconds"},
		{"negative status", "uptime_create_monitor", mon(map[string]any{"expected_status": -200}), "expected_status"},
		{"status over int32", "uptime_create_monitor", mon(map[string]any{"expected_status": over}), "expected_status"},
		{"monitor headers", "uptime_create_monitor", mon(map[string]any{"headers": map[string]any{"A": "b"}}), "headers"},
		{"monitor unknown", "uptime_create_monitor", mon(map[string]any{"bogus": 1}), "bogus"},
		{"monitor missing name", "uptime_create_monitor", map[string]any{"url": url}, "name"},
		{"monitor missing url", "uptime_create_monitor", map[string]any{"name": "Site"}, "url"},
		{"monitor name type", "uptime_create_monitor", map[string]any{"name": 5, "url": url}, "name"},
		{"monitor interval type", "uptime_create_monitor", mon(map[string]any{"interval_seconds": "60"}), "interval_seconds"},
		{"monitor interval fraction", "uptime_create_monitor", mon(map[string]any{"interval_seconds": 1.5}), "interval_seconds"},
		{"bad pause ID", "uptime_pause_monitor", map[string]any{"monitor_id": "nope"}, "invalid ID"},
		{"bad resume ID", "uptime_resume_monitor", map[string]any{"monitor_id": job1 + "x"}, "invalid ID"},
		{"pause missing ID", "uptime_pause_monitor", map[string]any{}, "monitor_id"},
		{"pause ID type", "uptime_pause_monitor", map[string]any{"monitor_id": 1}, "monitor_id"},
		{"pause unknown", "uptime_pause_monitor", map[string]any{"monitor_id": job1, "bogus": 1}, "bogus"},
		{"blank job name", "cron_create_job", map[string]any{"name": "", "url": url, "cron": cronEx}, "name"},
		{"blank job url", "cron_create_job", map[string]any{"name": "J", "url": " ", "cron": cronEx}, "url"},
		{"neither cron nor interval", "cron_create_job", map[string]any{"name": "J", "url": url}, "exactly one"},
		{"empty cron and 0", "cron_create_job", map[string]any{"name": "J", "url": url, "cron": "", "interval_seconds": 0}, "exactly one"},
		{"both cron and interval", "cron_create_job", map[string]any{"name": "J", "url": url, "cron": cronEx, "interval_seconds": 60}, "exactly one"},
		{"negative job interval", "cron_create_job", map[string]any{"name": "J", "url": url, "interval_seconds": -5}, "interval_seconds"},
		{"job interval over int32", "cron_create_job", map[string]any{"name": "J", "url": url, "interval_seconds": over}, "interval_seconds"},
		{"job headers", "cron_create_job", map[string]any{"name": "J", "url": url, "cron": cronEx, "headers": map[string]any{"A": "b"}}, "headers"},
		{"job body", "cron_create_job", map[string]any{"name": "J", "url": url, "cron": cronEx, "body": "x"}, "body"},
		{"job cron type", "cron_create_job", map[string]any{"name": "J", "url": url, "cron": 5}, "cron"},
		{"bad job pause ID", "cron_pause_job", map[string]any{"job_id": "nope"}, "invalid ID"},
		{"bad job resume ID", "cron_resume_job", map[string]any{"job_id": ""}, "invalid ID"},
		{"job pause missing ID", "cron_pause_job", map[string]any{}, "job_id"},
		{"job resume unknown", "cron_resume_job", map[string]any{"job_id": job1, "bogus": true}, "bogus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The key is in the store, so a read shows in keys.reads.
			m := startMCP(t, mcpOpts{stored: testKey, h: answer(200, `{}`)})
			text, isErr, err := m.call(tt.tool, tt.args)
			switch {
			case err != nil:
				t.Fatalf("protocol error, want a tool error: %v", err)
			case !isErr:
				t.Fatalf("no error: %s", text)
			case !strings.Contains(text, tt.field):
				t.Errorf("message = %q, want %q in it", text, tt.field)
			}
			if n := len(m.sent()); n != 0 {
				t.Errorf("%d requests", n)
			}
			if m.keys.reads() != 0 {
				t.Error("the key was read")
			}
			m.alive(t)
		})
	}
}

func TestMCPWriteErrors(t *testing.T) {
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"uptime_create_monitor", map[string]any{"name": "Site", "url": "https://example.com"}},
		{"uptime_pause_monitor", map[string]any{"monitor_id": job1}},
		{"uptime_resume_monitor", map[string]any{"monitor_id": job1}},
		{"cron_create_job", map[string]any{"name": "J", "url": "https://example.com", "cron": "0 3 * * *"}},
		{"cron_pause_job", map[string]any{"job_id": job1}},
		{"cron_resume_job", map[string]any{"job_id": job1}},
	}
	tests := []struct {
		name   string
		status int
		body   string
		want   string // the message, empty for none
		reqs   int
		noKey  bool
	}{
		{name: "api code", status: 403, body: `{"error":{"code":"quota_exceeded","message":"limit reached"}}`, want: "quota_exceeded: limit reached", reqs: 1},
		{name: "401", status: 401, body: api401, want: "unauthorized: authentication required", reqs: 1},
		{name: "unreadable", status: 200, body: `{`, want: "unexpected response from", reqs: 1},
		{name: "no key", noKey: true, want: "griklabs login"},
		{name: "key in message", status: 403, body: `{"error":{"code":"forbidden","message":"key ` + testKey + ` is bad"}}`, want: "forbidden: key [redacted] is bad", reqs: 1},
	}
	for _, tt := range tests {
		for _, c := range calls {
			t.Run(tt.name+" "+c.tool, func(t *testing.T) {
				o := mcpOpts{env: keyEnv(), h: answer(tt.status, tt.body)}
				if tt.noKey {
					o.env = nil
				}
				m := startMCP(t, o)
				text, isErr, err := m.call(c.tool, c.args)
				if err != nil || !isErr {
					t.Fatalf("text=%q isErr=%t err=%v", text, isErr, err)
				}
				if !strings.Contains(text, tt.want) || strings.Contains(text, testKey) {
					t.Errorf("message = %q, want %q", text, tt.want)
				}
				if n := len(m.sent()); n != tt.reqs {
					t.Errorf("%d requests, want %d", n, tt.reqs)
				}
				m.alive(t)
			})
		}
	}
}

func TestMCPWritePrivacy(t *testing.T) {
	secretURL := "https://user:hunter2@example.com/hook?token=abc#frag"
	long := strings.Repeat("é", 201)
	tests := []struct {
		name, tool string
		args       map[string]any
		body       string
	}{
		{"monitor", "uptime_create_monitor", map[string]any{"name": "Site", "url": secretURL},
			strings.Replace(writeMon(job1, long, true), `"https://example.com"`, `"`+secretURL+`"`, 1)},
		{"job", "cron_create_job", map[string]any{"name": "J", "url": secretURL, "cron": "0 3 * * *"},
			strings.Replace(jobJSON(job1, long, true, cronSched), `"https://example.com/hook"`, `"`+secretURL+`"`, 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, tt.body)})
			got := m.ok(tt.tool, tt.args)
			// The reply holds headers and a body; none shows.
			for _, bad := range []string{"hunter2", "token", "frag", "user:", "Authorization", "secret-body"} {
				if strings.Contains(got, bad) {
					t.Errorf("result has %q: %s", bad, got)
				}
			}
			if !strings.Contains(got, `"url":"https://example.com/hook"`) && !strings.Contains(got, `"url":"https://example.com"`) {
				t.Errorf("result = %s", got)
			}
			if want := strings.Repeat("é", 200) + "… [cut]"; !strings.Contains(got, want) {
				t.Errorf("name not cut: %s", got)
			}
			// The URL is sent whole.
			reqs := m.sent()
			if len(reqs) != 1 || !strings.Contains(reqs[0].body, secretURL) {
				t.Errorf("requests = %+v", reqs)
			}
		})
	}

	// A key echoed in the name is redacted.
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, writeMon(job1, "Site "+testKey, true))})
	if got := m.ok("uptime_create_monitor", map[string]any{"name": "Site", "url": "https://example.com"}); strings.Contains(got, testKey) || !strings.Contains(got, "Site [redacted]") {
		t.Errorf("result = %s", got)
	}
}
