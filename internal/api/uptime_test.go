package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUptimeRefusesBadID(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent a request") }))
	defer srv.Close()
	c := newClient(srv)
	_, e1 := c.Monitor(context.Background(), testKey)
	_, e2 := c.SetMonitorEnabled(context.Background(), "..", true)
	for _, err := range []error{e1, e2} {
		if !errors.Is(err, ErrInvalidID) || strings.Contains(err.Error(), testKey) {
			t.Errorf("err = %v", err)
		}
	}
}

func TestSetMonitorEnabledSendsOnlyEnabled(t *testing.T) {
	var method, host, path, body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, host, path = r.Method, r.Host, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{"id":"` + testID + `","enabled":false,"tags":null,"regions":null,"headers":{"X":"secret"},"created_at":"2026-01-02T00:00:00Z"}`))
	}))
	defer srv.Close()
	m, err := newClient(srv).SetMonitorEnabled(context.Background(), testID, false)
	if err != nil || m.Enabled || method != "PATCH" || path != "/v1/monitors/"+testID || body != `{"enabled":false}` || !strings.HasPrefix(host, "uptime.") {
		t.Fatalf("monitor %+v, err %v, %s %s %s %s", m, err, method, host, path, body)
	}
	if m.Status != nil || m.StatusSince != nil || m.NextRunAt != nil || m.Tags == nil || m.Regions == nil || len(m.Tags)+len(m.Regions) != 0 {
		t.Errorf("monitor %+v", m)
	}
	if b, _ := json.Marshal(m); strings.Contains(string(b), "secret") || strings.Contains(string(b), "headers") {
		t.Errorf("json shows headers: %s", b)
	}
}

func TestUptimeCleansText(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"` + testID + `","name":"a\nb\u001b ` + testKey + `","status":"u\u0007p","keyword":"k\tw","tags":["t\u001b"],"created_at":"2026-01-02T00:00:00Z"}`))
	}))
	defer srv.Close()
	m, err := newClient(srv).Monitor(context.Background(), testID)
	if err != nil || m.Name != "ab [redacted]" || m.Status == nil || *m.Status != "up" || m.Keyword == nil || *m.Keyword != "kw" || m.Tags[0] != "t" {
		t.Errorf("monitor %+v, err %v", m, err)
	}
}

func TestUptimeStatusWindow(t *testing.T) {
	var queries []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		next := "null"
		if r.URL.Query().Get("cursor") == "" {
			next = `"c1"`
		}
		_, _ = w.Write([]byte(`{"window":"7d","requested_window":"7d","monitors":[{"id":"` + testID + `","uptime":{}}],"next_cursor":` + next + `}`))
	}))
	defer srv.Close()
	w := "7d"
	s, err := newClient(srv).UptimeStatus(context.Background(), &w, 0)
	if err != nil || len(s.Monitors) != 2 || s.Window != "7d" || strings.Join(queries, "|") != "window=7d&limit=100|window=7d&limit=100&cursor=c1" {
		t.Errorf("status %+v, err %v, queries %q", s, err, queries)
	}
	queries = nil
	if _, err := newClient(srv).UptimeStatus(context.Background(), nil, 1); err != nil || strings.Join(queries, "|") != "limit=1" {
		t.Errorf("err %v, queries %q", err, queries)
	}
}
