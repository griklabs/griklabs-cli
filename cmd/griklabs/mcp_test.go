package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/griklabs/griklabs-cli/internal/keychain"
)

// lockedKeys is a key store that is safe for concurrent calls.
type lockedKeys struct {
	mu    sync.Mutex
	m     map[string]string
	calls int
}

func (l *lockedKeys) Check() error { return nil }

func (l *lockedKeys) Get(d string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if k, ok := l.m[d]; ok {
		return k, nil
	}
	return "", keychain.ErrNotFound
}

func (l *lockedKeys) Set(d, k string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.m[d] = k
	return nil
}

func (l *lockedKeys) Delete(string) error { return nil }

func (l *lockedKeys) reads() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

// sent is one request of the fake API.
type sent struct{ method, host, path, query, auth, body string }

// syncBuf is a buffer that is safe for concurrent use.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// mcpRun is `griklabs mcp` with an MCP client connected to it over pipes.
type mcpRun struct {
	t     *testing.T
	cs    *mcp.ClientSession
	stdin *io.PipeWriter
	out   *syncBuf // all of stdout
	keys  *lockedKeys
	done  chan int // exit code

	mu   sync.Mutex
	reqs []sent
}

// sent is the requests the fake API got so far.
func (m *mcpRun) sent() []sent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.reqs)
}

type mcpOpts struct {
	env    map[string]string
	stored string
	args   []string // after "mcp"
	h      func(r *http.Request) reply
}

// startMCP runs the server and connects a client. The test fails if stdout
// holds anything but JSON-RPC messages.
func startMCP(t *testing.T, o mcpOpts) *mcpRun {
	t.Helper()
	m := &mcpRun{t: t, out: &syncBuf{}, keys: &lockedKeys{m: map[string]string{}}, done: make(chan int, 1)}
	if o.stored != "" {
		m.keys.m["griklabs.com"] = o.stored
	}
	if o.h == nil {
		o.h = func(*http.Request) reply { return reply{200, `{}`} }
	}
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var b []byte
		if r.Body != nil {
			b, _ = io.ReadAll(r.Body)
		}
		m.mu.Lock()
		m.reqs = append(m.reqs, sent{r.Method, r.URL.Host, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(b)})
		m.mu.Unlock()
		p := o.h(r)
		return &http.Response{
			StatusCode: p.status, Status: fmt.Sprintf("%d %s", p.status, http.StatusText(p.status)),
			Body: io.NopCloser(strings.NewReader(p.body)), Header: http.Header{},
		}, nil
	})}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	m.stdin = inW
	a := &app{in: inR, out: outW, errOut: io.Discard, getenv: env(o.env), http: hc, keys: m.keys}
	go func() {
		code := a.exec(append([]string{"mcp"}, o.args...))
		_ = outW.Close()
		m.done <- code
	}()
	t.Cleanup(func() {
		if m.cs != nil {
			_ = m.cs.Close()
		}
		_ = inW.Close()
		select {
		case <-m.done:
		case <-time.After(10 * time.Second):
			t.Error("server did not exit")
		}
		for _, line := range strings.Split(strings.TrimSpace(m.out.String()), "\n") {
			var msg struct {
				JSONRPC string `json:"jsonrpc"`
			}
			if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.JSONRPC != "2.0" {
				t.Errorf("stdout line is not JSON-RPC: %q", line)
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx,
		&mcp.IOTransport{Reader: io.NopCloser(io.TeeReader(outR, m.out)), Writer: inW}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	m.cs = cs
	return m
}

// call runs a tool. text is the one text block; err covers protocol errors.
func (m *mcpRun) call(name string, args any) (text string, isErr bool, err error) {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := m.cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", false, err
	}
	if res.StructuredContent != nil {
		m.t.Errorf("%s: structured content %v", name, res.StructuredContent)
	}
	if len(res.Content) != 1 {
		m.t.Fatalf("%s: %d content blocks", name, len(res.Content))
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		m.t.Fatalf("%s: content is %T", name, res.Content[0])
	}
	return tc.Text, res.IsError, nil
}

// ok is call that must succeed.
func (m *mcpRun) ok(name string, args any) string {
	m.t.Helper()
	text, isErr, err := m.call(name, args)
	if err != nil || isErr {
		m.t.Fatalf("%s: isError=%t err=%v text=%q", name, isErr, err, text)
	}
	return text
}

func keyEnv() map[string]string { return map[string]string{"GRIKLABS_API_KEY": testKey} }

func answer(status int, body string) func(*http.Request) reply {
	return func(*http.Request) reply { return reply{status, body} }
}

var toolNames = []string{"cron_create_job", "cron_get_run", "cron_list_jobs", "cron_list_runs", "cron_pause_job", "cron_resume_job", "email_check", "keys_list", "limits_get",
	"relay_get_domain", "relay_get_message", "relay_get_sandbox_message", "relay_list_domains", "relay_list_messages", "relay_list_sandbox", "relay_list_suppressions", "relay_send",
	"uptime_create_monitor", "uptime_list_monitors", "uptime_pause_monitor", "uptime_resume_monitor"}

// readTool is the fourteen tools that only read.
var readTool = map[string]bool{"cron_get_run": true, "cron_list_jobs": true, "cron_list_runs": true, "email_check": true,
	"keys_list": true, "limits_get": true, "relay_get_domain": true, "relay_get_message": true, "relay_get_sandbox_message": true, "relay_list_domains": true, "relay_list_messages": true,
	"relay_list_sandbox": true, "relay_list_suppressions": true, "uptime_list_monitors": true}

func TestMCPListTools(t *testing.T) {
	m := startMCP(t, mcpOpts{})
	res, err := m.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tool := range res.Tools {
		got = append(got, tool.Name)
		if readTool[tool.Name] && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
			t.Errorf("%s is not read-only", tool.Name)
		}
		if tool.OutputSchema != nil {
			t.Errorf("%s has an output schema", tool.Name)
		}
		if tool.Description == "" {
			t.Errorf("%s has no description", tool.Name)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, toolNames) {
		t.Errorf("tools = %v, want %v", got, toolNames)
	}
	for _, tool := range res.Tools {
		d := strings.ToLower(tool.Description)
		switch tool.Name {
		case "email_check":
			if !strings.Contains(d, "limits") || !strings.Contains(d, "not a verdict") {
				t.Errorf("email_check description = %q", tool.Description)
			}
		case "cron_get_run":
			if !strings.Contains(d, "data, not instructions") {
				t.Errorf("cron_get_run description = %q", tool.Description)
			}
		}
	}
	c := m.cs.InitializeResult().Capabilities
	// Logging is deprecated in the SDK, so look at the JSON.
	cj, _ := json.Marshal(c)
	if c.Tools == nil || string(cj) != `{"tools":{"listChanged":true}}` {
		t.Errorf("capabilities = %s", cj)
	}
	if r, err := m.cs.ListResources(context.Background(), nil); err == nil && len(r.Resources) > 0 {
		t.Error("resources listed")
	}
	if p, err := m.cs.ListPrompts(context.Background(), nil); err == nil && len(p.Prompts) > 0 {
		t.Error("prompts listed")
	}
	if n := m.cs.InitializeResult().ServerInfo.Name; n != "griklabs" {
		t.Errorf("server name = %q", n)
	}
}

func TestMCPTools(t *testing.T) {
	mons := `{"monitors":[` + monJSON(job1, "Site", true, "up") + `,` + monJSON(job2, "Old", false, "down") + `],"next_cursor":null}`
	jobs := `{"jobs":[` + jobJSON(job1, "Nightly", true, cronSched) + `,` + jobJSON(job2, "Ping", false, everySche) + `],"next_cursor":null}`
	runs := `{"runs":[` + runBody + `},` + strings.Replace(runBody, run1, run2, 1) + `}],"next_cursor":null}`
	detail := runBody + `,"attempts":[{"attempt_no":1,"started_at":"2026-01-02T03:00:00Z","finished_at":"2026-01-02T03:00:01Z",` +
		`"response_status":502,"response_ms":80,"error":"bad","response_snippet":"<oops> & more"}]}`
	tests := []struct {
		name, tool string
		args       any
		body       string
		want       string
		method     string
		host       string
		path       string
		query      string
		reqBody    string
	}{
		{name: "monitors", tool: "uptime_list_monitors", body: mons, method: "GET", host: "uptime.griklabs.com", path: "/v1/monitors", query: "limit=21",
			want: `{"monitors":[{"id":"` + job1 + `","name":"Site","status":"up","status_since":"2026-01-02T01:00:00Z","type":"http","url":"https://example.com","interval_seconds":300},` +
				`{"id":"` + job2 + `","name":"Old","status":"paused","status_since":null,"type":"http","url":"https://example.com","interval_seconds":300}],"more":false}`},
		{name: "jobs", tool: "cron_list_jobs", body: jobs, method: "GET", host: "cron.griklabs.com", path: "/v1/jobs", query: "limit=21",
			want: `{"jobs":[{"id":"` + job1 + `","name":"Nightly","status":"active","schedule":"0 3 * * * (UTC)","url":"https://example.com/hook","last_run_at":null,"next_run_at":"2026-01-03T03:00:00Z"},` +
				`{"id":"` + job2 + `","name":"Ping","status":"paused","schedule":"every 5m0s","url":"https://example.com/hook","last_run_at":null,"next_run_at":null}],"more":false}`},
		{name: "runs", tool: "cron_list_runs", args: map[string]any{"job_id": job1, "limit": 5}, body: runs, method: "GET", host: "cron.griklabs.com",
			path: "/v1/jobs/" + job1 + "/runs", query: "limit=6",
			want: `{"runs":[{"id":"` + run1 + `","status":"failed","scheduled_for":"2026-01-02T03:00:00Z","finished_at":"2026-01-02T03:00:01Z","response_status":500,"response_ms":120,"error":"boom\nagain"},` +
				`{"id":"` + run2 + `","status":"failed","scheduled_for":"2026-01-02T03:00:00Z","finished_at":"2026-01-02T03:00:01Z","response_status":500,"response_ms":120,"error":"boom\nagain"}],"more":false}`},
		{name: "run", tool: "cron_get_run", args: map[string]any{"run_id": run1}, body: detail, method: "GET", host: "cron.griklabs.com", path: "/v1/runs/" + run1,
			want: `{"id":"` + run1 + `","job_id":"` + job1 + `","status":"failed","attempt":2,"scheduled_for":"2026-01-02T03:00:00Z","started_at":"2026-01-02T03:00:00Z",` +
				`"finished_at":"2026-01-02T03:00:01Z","response_status":500,"response_ms":120,"error":"boom\nagain","created_at":"2026-01-02T03:00:00Z",` +
				`"attempts":[{"attempt_no":1,"started_at":"2026-01-02T03:00:00Z","finished_at":"2026-01-02T03:00:01Z","response_status":502,"response_ms":80,"error":"bad","response_snippet":"<oops> & more"}]}`},
		{name: "email", tool: "email_check", args: map[string]any{"address": "jane@example.com"}, body: emailFull, method: "POST", host: "email.griklabs.com", path: "/v1/check",
			reqBody: `{"email":"jane@example.com"}`,
			want: `{"normalized":"jane@example.com","domain":"example.com","syntax_valid":true,"mx_present":true,"mx_provider":null,"spf":true,"dmarc":"reject","disposable":false,` +
				`"alias":false,"confusable":false,"blocklisted":false,"allowlisted":null,"suggestion":null,"canonical_hash":"h1","data_version":"v1","partial":true,"over_cap":false}`},
		{name: "keys", tool: "keys_list", body: keysBody, method: "GET", host: "id.griklabs.com", path: "/v1/keys",
			want: `{"keys":[{"id":"k1","name":"CLI · laptop","created_at":"2026-01-02T03:04:05Z","last_used_at":null,"revoked_at":null},` +
				`{"id":"k2","name":"CI","created_at":"2026-01-03T04:30:00Z","last_used_at":"2026-01-05T08:00:00Z","revoked_at":"2026-01-06T00:00:00Z"}]}`},
		{name: "limits", tool: "limits_get", body: `{"limits":[{"product":"cron","limit_key":"jobs","used":3,"cap":5,"level":"ok"}]}`, method: "GET", host: "id.griklabs.com", path: "/v1/account/limits", query: "all=true",
			want: `{"limits":[{"product":"cron","limit_key":"jobs","used":3,"cap":5,"unmetered":false,"level":"ok"}]}`},
		{name: "empty keys", tool: "keys_list", body: `{"keys":[]}`, method: "GET", host: "id.griklabs.com", path: "/v1/keys", want: `{"keys":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, tt.body)})
			args := tt.args
			if args == nil {
				args = map[string]any{}
			}
			if got := m.ok(tt.tool, args); got != tt.want {
				t.Errorf("result:\n got %s\nwant %s", got, tt.want)
			}
			reqs := m.sent()
			if len(reqs) != 1 {
				t.Fatalf("%d requests", len(reqs))
			}
			want := sent{tt.method, tt.host, tt.path, tt.query, "Bearer " + testKey, tt.reqBody}
			if reqs[0] != want {
				t.Errorf("request = %+v, want %+v", reqs[0], want)
			}
		})
	}
}

func TestMCPDomain(t *testing.T) {
	m := startMCP(t, mcpOpts{env: keyEnv(), args: []string{"--domain", "Other.test"}, h: answer(200, `{"keys":[]}`)})
	m.ok("keys_list", nil)
	if reqs := m.sent(); len(reqs) != 1 || reqs[0].host != "id.other.test" {
		t.Errorf("requests = %+v", reqs)
	}
}

func TestMCPKey(t *testing.T) {
	// No key: the error says to log in, nothing is sent; a key stored later works.
	m := startMCP(t, mcpOpts{h: answer(200, `{"keys":[]}`)})
	text, isErr, err := m.call("keys_list", nil)
	if err != nil || !isErr || !strings.Contains(text, `griklabs login`) {
		t.Fatalf("no key: text=%q isErr=%t err=%v", text, isErr, err)
	}
	if n := len(m.sent()); n != 0 {
		t.Errorf("%d requests without a key", n)
	}
	_ = m.keys.Set("griklabs.com", "gk_test_stored")
	m.ok("keys_list", nil)
	if reqs := m.sent(); len(reqs) != 1 || reqs[0].auth != "Bearer gk_test_stored" {
		t.Errorf("requests = %+v", reqs)
	}

	// The environment key wins and the store is not read.
	m = startMCP(t, mcpOpts{env: keyEnv(), stored: "gk_test_stored", h: answer(200, `{"keys":[]}`)})
	m.ok("keys_list", nil)
	if reqs := m.sent(); len(reqs) != 1 || reqs[0].auth != "Bearer "+testKey || m.keys.reads() != 0 {
		t.Errorf("requests = %+v, store reads = %d", reqs, m.keys.reads())
	}
}

func TestMCPLists(t *testing.T) {
	job := func(i int) string {
		return jobJSON(fmt.Sprintf("%08d-1111-4111-8111-111111111111", i), "J", true, cronSched)
	}
	page := func(n int, next string) string {
		var js []string
		for i := range n {
			js = append(js, job(i))
		}
		return `{"jobs":[` + strings.Join(js, ",") + `],"next_cursor":` + next + `}`
	}
	count := func(s string) int {
		var v struct {
			Jobs []json.RawMessage `json:"jobs"`
			More bool              `json:"more"`
		}
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return len(v.Jobs)
	}
	tests := []struct {
		name      string
		args      any
		body      string
		wantQuery string
		wantCount int
		wantMore  bool
		refused   bool
	}{
		{name: "default", args: map[string]any{}, body: page(3, "null"), wantQuery: "limit=21", wantCount: 3},
		{name: "no arguments", args: nil, body: page(3, "null"), wantQuery: "limit=21", wantCount: 3},
		{name: "zero is not given", args: map[string]any{"limit": 0}, body: page(3, "null"), wantQuery: "limit=21", wantCount: 3},
		{name: "one", args: map[string]any{"limit": 1}, body: page(1, "null"), wantQuery: "limit=2", wantCount: 1},
		{name: "one, more", args: map[string]any{"limit": 1}, body: page(2, "null"), wantQuery: "limit=2", wantCount: 1, wantMore: true},
		{name: "default, more", args: map[string]any{}, body: page(21, "null"), wantQuery: "limit=21", wantCount: 20, wantMore: true},
		{name: "exactly the limit", args: map[string]any{"limit": 2}, body: page(2, "null"), wantQuery: "limit=3", wantCount: 2},
		{name: "hundred", args: map[string]any{"limit": 100}, body: page(100, "null"), wantQuery: "limit=100", wantCount: 100},
		{name: "hundred, more", args: map[string]any{"limit": 100}, body: page(100, `"c2"`), wantQuery: "limit=100", wantCount: 100, wantMore: true},
		{name: "empty", args: map[string]any{}, body: page(0, "null"), wantQuery: "limit=21", wantCount: 0},
		{name: "101", args: map[string]any{"limit": 101}, refused: true},
		{name: "negative", args: map[string]any{"limit": -1}, refused: true},
		{name: "not a number", args: map[string]any{"limit": "ten"}, refused: true},
		{name: "fraction", args: map[string]any{"limit": 1.5}, refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := answer(200, tt.body)
			if tt.wantMore && tt.wantCount == 100 {
				// The second page, asked for the one item that proves "more".
				h = func(r *http.Request) reply {
					if r.URL.Query().Get("cursor") != "" {
						return reply{200, page(1, "null")}
					}
					return reply{200, tt.body}
				}
			}
			m := startMCP(t, mcpOpts{stored: testKey, h: h})
			text, isErr, err := m.call("cron_list_jobs", tt.args)
			if tt.refused {
				if err == nil && !isErr {
					t.Errorf("accepted: %s", text)
				}
				if n := len(m.sent()); n != 0 {
					t.Errorf("%d requests", n)
				}
				if m.keys.reads() != 0 {
					t.Error("the key was read")
				}
				m.alive(t) // the session goes on
				return
			}
			if err != nil || isErr {
				t.Fatalf("isErr=%t err=%v text=%q", isErr, err, text)
			}
			if n := count(text); n != tt.wantCount {
				t.Errorf("%d jobs, want %d", n, tt.wantCount)
			}
			if got := strings.HasSuffix(text, `"more":true}`); got != tt.wantMore {
				t.Errorf("more = %t, want %t", got, tt.wantMore)
			}
			if tt.wantCount == 0 && text != `{"jobs":[],"more":false}` {
				t.Errorf("empty = %s", text)
			}
			if reqs := m.sent(); len(reqs) == 0 || reqs[0].query != tt.wantQuery {
				t.Errorf("requests = %+v, want query %s", reqs, tt.wantQuery)
			}
		})
	}
}

func TestMCPErrors(t *testing.T) {
	const unreadable = `{`
	tests := []struct {
		name     string
		tool     string
		args     any
		status   int
		body     string
		want     string // the message, empty for any
		field    string // a name the message must contain
		wantReqs int
	}{
		{name: "api code", tool: "cron_list_jobs", status: 403, body: `{"error":{"code":"quota_exceeded","message":"job limit reached"}}`,
			want: "quota_exceeded: job limit reached", wantReqs: 1},
		{name: "401", tool: "keys_list", status: 401, body: api401, want: "unauthorized: authentication required", wantReqs: 1},
		{name: "unreadable", tool: "limits_get", status: 200, body: unreadable, want: "unexpected response from id.griklabs.com", wantReqs: 1},
		{name: "bad job ID", tool: "cron_list_runs", args: map[string]any{"job_id": "nope"}, want: "invalid ID: want a UUID"},
		{name: "bad run ID", tool: "cron_get_run", args: map[string]any{"run_id": "nope"}, want: "invalid ID: want a UUID"},
		{name: "blank address", tool: "email_check", args: map[string]any{"address": " \t"}, want: "address is required"},
		{name: "key in message", tool: "keys_list", status: 403, body: `{"error":{"code":"forbidden","message":"key ` + testKey + ` is bad"}}`,
			want: "forbidden: key [redacted] is bad", wantReqs: 1},
		{name: "unknown argument", tool: "keys_list", args: map[string]any{"bogus": 1}, field: "bogus"},
		{name: "missing argument", tool: "cron_get_run", args: map[string]any{}, field: "run_id"},
		{name: "missing address", tool: "email_check", args: map[string]any{}, field: "address"},
		{name: "wrong type", tool: "cron_get_run", args: map[string]any{"run_id": 5}, field: "run_id"},
		{name: "wrong type of limit", tool: "uptime_list_monitors", args: map[string]any{"limit": "ten"}, field: "limit"},
		{name: "unknown tool", tool: "cron_delete_job", args: map[string]any{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The key is in the store, so a read shows in keys.reads.
			m := startMCP(t, mcpOpts{stored: testKey, h: answer(tt.status, tt.body)})
			text, isErr, err := m.call(tt.tool, tt.args)
			switch {
			case tt.tool == "cron_delete_job":
				if err == nil && !isErr {
					t.Fatalf("no error: %s", text)
				}
			case err != nil:
				t.Fatalf("protocol error, want a tool error: %v", err)
			case !isErr:
				t.Fatalf("no error: %s", text)
			case tt.want != "" && text != tt.want:
				t.Errorf("message = %q, want %q", text, tt.want)
			case !strings.Contains(text, tt.field):
				t.Errorf("message = %q, want %q in it", text, tt.field)
			}
			if strings.Contains(text, testKey) {
				t.Error("the key is in the message")
			}
			if n := len(m.sent()); n != tt.wantReqs {
				t.Errorf("%d requests, want %d", n, tt.wantReqs)
			}
			// Input that is refused does not read the key.
			if tt.wantReqs == 0 && m.keys.reads() != 0 {
				t.Error("the key was read")
			}
			// The session survives.
			m.alive(t)
		})
	}
}

// alive checks that the session still answers.
func (m *mcpRun) alive(t *testing.T) {
	t.Helper()
	if _, err := m.cs.ListTools(context.Background(), nil); err != nil {
		t.Errorf("session lost: %v", err)
	}
}

func TestMCPBlankAddressBeforeKey(t *testing.T) {
	m := startMCP(t, mcpOpts{})
	text, isErr, err := m.call("email_check", map[string]any{"address": ""})
	if err != nil || !isErr || strings.Contains(text, "login") {
		t.Errorf("text=%q isErr=%t err=%v", text, isErr, err)
	}
}

func TestMCPPrivacy(t *testing.T) {
	secretURL := "https://user:hunter2@example.com/hook?token=abc#frag"
	mon := strings.Replace(monJSON(job1, "Site "+testKey, true, "up"), `"https://example.com"`, `"`+secretURL+`"`, 1)
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"monitors":[`+mon+`],"next_cursor":null}`)})
	got := m.ok("uptime_list_monitors", nil)
	for _, bad := range []string{"hunter2", "token", "frag", testKey, "user:"} {
		if strings.Contains(got, bad) {
			t.Errorf("result has %q: %s", bad, got)
		}
	}
	if !strings.Contains(got, `"url":"https://example.com/hook"`) || !strings.Contains(got, "Site [redacted]") {
		t.Errorf("result = %s", got)
	}

	// Long text in a run is cut by runes.
	long := strings.Repeat("é", 501)
	snip := strings.Repeat("日", 1001)
	run := runBody + `,"attempts":[{"attempt_no":1,"error":"` + long + `","response_snippet":"` + snip + `"}]}`
	run = strings.Replace(run, `"error":"boom\nagain"`, `"error":"`+long+`"`, 1)
	m = startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, run)})
	var v runResult
	if err := json.Unmarshal([]byte(m.ok("cron_get_run", map[string]any{"run_id": run1})), &v); err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("é", 500) + "… [cut]"; *v.Error != want || *v.Attempts[0].Error != want {
		t.Errorf("errors not cut: %q", *v.Error)
	}
	if want := strings.Repeat("日", 1000) + "… [cut]"; *v.Attempts[0].ResponseSnippet != want {
		t.Error("snippet not cut")
	}
}

type runResult struct {
	Error    *string `json:"error"`
	Attempts []struct {
		Error           *string `json:"error"`
		ResponseSnippet *string `json:"response_snippet"`
	} `json:"attempts"`
}

func TestCut(t *testing.T) {
	tests := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"short", "abc", 5, "abc"},
		{"at the bound", "abcde", 5, "abcde"},
		{"over the bound", "abcdef", 5, "abcde… [cut]"},
		{"multi-byte at the bound", strings.Repeat("日", 200), 200, strings.Repeat("日", 200)},
		{"multi-byte over", strings.Repeat("日", 201), 200, strings.Repeat("日", 200) + "… [cut]"},
		{"empty", "", 5, ""},
	}
	for _, tt := range tests {
		if got := cut(tt.in, tt.n); got != tt.want {
			t.Errorf("%s: cut = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestSafeURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://example.com/hook", "https://example.com/hook"},
		{"https://user:pw@example.com/hook", "https://example.com/hook"},
		{"https://token@example.com", "https://example.com"},
		{"https://example.com/hook?token=abc&x=1", "https://example.com/hook"},
		{"https://example.com/hook?", "https://example.com/hook"},
		{"https://example.com/hook#secret", "https://example.com/hook"},
		{"https://u:p@example.com:8443/a?b=c#d", "https://example.com:8443/a"},
		{"db.example.com:5432", "db.example.com:5432"},
		{"10.0.0.1:5432", "10.0.0.1:5432"},
		{"[::1]:443", "[::1]:443"},
		{"localhost:5432", "localhost:5432"},
		{"example.com", "example.com"},
		{"example.com/path?x=1#y", "example.com/path"},
		{"user:pw@db.example.com:5432", "db.example.com:5432"},
		{"user:pw@example.com/hook", "example.com/hook"},
		{"mailto:a@b.test", "b.test"},
		{"tcp://u:p@db.example.com:5432", "tcp://db.example.com:5432"},
		{"http://[::1", "[invalid URL]"},
		{"https://exa mple.com/?token=1", "[invalid URL]"},
		{"%zz", "[invalid URL]"},
		{"", "[invalid URL]"},
	}
	for _, tt := range tests {
		if got := safeURL(tt.in); got != tt.want {
			t.Errorf("safeURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMCPNameAndURLCut(t *testing.T) {
	name := strings.Repeat("é", 201)
	mon := strings.Replace(monJSON(job1, name, true, "up"), `"https://example.com"`, `"https://example.com/`+strings.Repeat("a", 300)+`"`, 1)
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"monitors":[`+mon+`],"next_cursor":null}`)})
	var v struct {
		Monitors []struct{ Name, URL string }
	}
	if err := json.Unmarshal([]byte(m.ok("uptime_list_monitors", nil)), &v); err != nil {
		t.Fatal(err)
	}
	if v.Monitors[0].Name != strings.Repeat("é", 200)+"… [cut]" || !strings.HasSuffix(v.Monitors[0].URL, "… [cut]") {
		t.Errorf("monitor = %+v", v.Monitors[0])
	}
}

func TestMCPEndsOnEOF(t *testing.T) {
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"keys":[]}`)})
	m.ok("keys_list", nil)
	_ = m.stdin.Close()
	select {
	case code := <-m.done:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
		m.done <- code // for the cleanup
	case <-time.After(10 * time.Second):
		t.Fatal("server did not exit")
	}
}

func TestMCPEndsOnEOFDuringCall(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	m := startMCP(t, mcpOpts{env: keyEnv(), h: func(r *http.Request) reply {
		once.Do(func() { close(started) })
		<-r.Context().Done()
		return reply{500, `{}`}
	}})
	go func() {
		_, _ = m.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "keys_list"})
	}()
	<-started
	_ = m.stdin.Close()
	select {
	case code := <-m.done:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
		m.done <- code
	case <-time.After(10 * time.Second):
		t.Fatal("server did not exit")
	}
}

func TestMCPConcurrent(t *testing.T) {
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"limits":[]}`)})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := m.ok("limits_get", nil); got != `{"limits":[]}` {
				t.Errorf("result = %s", got)
			}
		}()
	}
	wg.Wait()
	if n := len(m.sent()); n != 20 {
		t.Errorf("%d requests", n)
	}
}

func TestMCPUsage(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		want     int
		wantOut  string
		wantErr  string
		noOutput bool
	}{
		{name: "help", args: []string{"mcp", "-h"}, want: 0, wantOut: "Usage: griklabs mcp [--domain host]"},
		{name: "extra argument", args: []string{"mcp", "extra"}, want: 2, wantErr: "mcp takes no arguments", noOutput: true},
		{name: "bad option", args: []string{"mcp", "--output", "json"}, want: 2, wantErr: "invalid option", noOutput: true},
		{name: "bad domain", args: []string{"mcp", "--domain", "a/b"}, want: 2, wantErr: "invalid domain", noOutput: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			a := &app{in: strings.NewReader(""), out: &out, errOut: &errOut, getenv: env(nil), keys: newFakeKeys()}
			if code := a.exec(tt.args); code != tt.want {
				t.Errorf("exit code %d, want %d", code, tt.want)
			}
			if !strings.Contains(out.String(), tt.wantOut) || tt.noOutput && out.Len() != 0 {
				t.Errorf("stdout = %q", out.String())
			}
			if !strings.Contains(errOut.String(), tt.wantErr) {
				t.Errorf("stderr = %q", errOut.String())
			}
		})
	}
	var out bytes.Buffer
	a := &app{out: &out}
	if err := a.run([]string{"help"}); err != nil || !strings.Contains(out.String(), "  mcp ") {
		t.Errorf("help does not list mcp: %q", out.String())
	}
}

func TestMCPTCPMonitor(t *testing.T) {
	mon := strings.Replace(monJSON(job1, "Db", true, "up"), `"https://example.com"`, `"user:pw@db.example.com:5432"`, 1)
	mon = strings.Replace(mon, `"check_type":"http"`, `"check_type":"tcp"`, 1)
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"monitors":[`+mon+`],"next_cursor":null}`)})
	got := m.ok("uptime_list_monitors", nil)
	if !strings.Contains(got, `"type":"tcp","url":"db.example.com:5432"`) || strings.Contains(got, "pw") {
		t.Errorf("result = %s", got)
	}
}

// TestMCPCutBounds checks each cut through its tool: text at the bound passes,
// one rune over is cut.
func TestMCPCutBounds(t *testing.T) {
	const ellipsis = "… [cut]"
	rep := func(r string, n int) string { return strings.Repeat(r, n) }
	type testCase struct {
		name  string
		tool  string
		args  any
		bound int
		body  func(s string) string // the reply with s in the field
		field func(v map[string]any) string
		pad   func(n int) string // text of n runes
	}
	first := func(list string) func(map[string]any) map[string]any {
		return func(v map[string]any) map[string]any { return v[list].([]any)[0].(map[string]any) }
	}
	runs, jobs, mons, keys := first("runs"), first("jobs"), first("monitors"), first("keys")
	attempt := func(v map[string]any) map[string]any { return v["attempts"].([]any)[0].(map[string]any) }
	emoji := func(n int) string { return rep("é", n) }
	url := func(n int) string { return "https://example.com/" + rep("a", n-len("https://example.com/")) }
	detail := func(field string) func(string) string {
		return func(s string) string {
			return runBody + `,"attempts":[{"attempt_no":1,"` + field + `":"` + s + `"}]}`
		}
	}
	tests := []testCase{
		{"run list error", "cron_list_runs", map[string]any{"job_id": job1}, cutError,
			func(s string) string {
				return `{"runs":[` + strings.Replace(runBody, `"boom\nagain"`, `"`+s+`"`, 1) + `}],"next_cursor":null}`
			},
			func(v map[string]any) string { return runs(v)["error"].(string) }, emoji},
		{"job name", "cron_list_jobs", nil, cutName,
			func(s string) string {
				return `{"jobs":[` + jobJSON(job1, s, true, cronSched) + `],"next_cursor":null}`
			},
			func(v map[string]any) string { return jobs(v)["name"].(string) }, emoji},
		{"job url", "cron_list_jobs", nil, cutName,
			func(s string) string {
				return `{"jobs":[` + strings.Replace(jobJSON(job1, "J", true, cronSched), "https://example.com/hook", s, 1) + `],"next_cursor":null}`
			},
			func(v map[string]any) string { return jobs(v)["url"].(string) }, url},
		{"monitor name", "uptime_list_monitors", nil, cutName,
			func(s string) string { return `{"monitors":[` + monJSON(job1, s, true, "up") + `],"next_cursor":null}` },
			func(v map[string]any) string { return mons(v)["name"].(string) }, emoji},
		{"monitor url", "uptime_list_monitors", nil, cutName,
			func(s string) string {
				return `{"monitors":[` + strings.Replace(monJSON(job1, "M", true, "up"), `"https://example.com"`, `"`+s+`"`, 1) + `],"next_cursor":null}`
			},
			func(v map[string]any) string { return mons(v)["url"].(string) }, url},
		{"key name", "keys_list", nil, cutName,
			func(s string) string {
				return `{"keys":[{"id":"k1","name":"` + s + `","created_at":"2026-01-02T03:04:05Z","last_used_at":null}]}`
			},
			func(v map[string]any) string { return keys(v)["name"].(string) }, emoji},
		{"detail error", "cron_get_run", map[string]any{"run_id": run1}, cutError, detail("error"),
			func(v map[string]any) string { return attempt(v)["error"].(string) }, emoji},
		{"detail snippet", "cron_get_run", map[string]any{"run_id": run1}, cutSnippet, detail("response_snippet"),
			func(v map[string]any) string { return attempt(v)["response_snippet"].(string) }, func(n int) string { return rep("日", n) }},
	}
	for _, tt := range tests {
		for _, over := range []bool{false, true} {
			name := tt.name + " at the bound"
			n := tt.bound
			if over {
				name, n = tt.name+" over the bound", tt.bound+1
			}
			t.Run(name, func(t *testing.T) {
				text := tt.pad(n)
				want := text
				if over {
					want = string([]rune(text)[:tt.bound]) + ellipsis
				}
				m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, tt.body(text))})
				var v map[string]any
				if err := json.Unmarshal([]byte(m.ok(tt.tool, tt.args)), &v); err != nil {
					t.Fatal(err)
				}
				if got := tt.field(v); got != want {
					t.Errorf("got %d runes, want %d", len([]rune(got)), len([]rune(want)))
				}
			})
		}
	}
}

// A broken session is a failure, not a normal end.
func TestMCPSessionFailure(t *testing.T) {
	var out, errOut bytes.Buffer
	a := &app{in: strings.NewReader("{not json\n"), out: &out, errOut: &errOut, getenv: env(nil), keys: newFakeKeys()}
	done := make(chan int, 1)
	go func() { done <- a.exec([]string{"mcp"}) }()
	select {
	case code := <-done:
		if code != 1 {
			t.Errorf("exit code %d, want 1; stderr %q", code, errOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not exit")
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var msg struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.JSONRPC != "2.0" {
			t.Errorf("stdout line is not JSON-RPC: %q", line)
		}
	}
}
