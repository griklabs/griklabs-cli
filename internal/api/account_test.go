package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func accountServer(t *testing.T, status int, body string) (*Client, *http.Request) {
	t.Helper()
	var got http.Request
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = *r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return newClient(srv), &got
}

func TestKeys(t *testing.T) {
	const body = `{"keys":[
{"id":"k1","name":"a","created_at":"2026-01-02T03:04:05Z"},
{"id":"k2","name":"b","created_at":"2026-01-02T23:30:00-05:00","last_used_at":"2026-01-05T10:00:00+02:00","revoked_at":"2026-01-06T00:00:00Z"}]}`
	c, req := accountServer(t, 200, body)
	keys, err := c.Keys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "GET" || req.URL.Path != "/v1/keys" || req.URL.RawQuery != "" || req.Host != "id.example.com" || req.Header.Get("Authorization") != "Bearer "+testKey {
		t.Errorf("request = %s %s host %s", req.Method, req.URL, req.Host)
	}
	at := func(s string) *time.Time {
		v, _ := time.Parse(time.RFC3339, s)
		return &v
	}
	want := []Key{
		{ID: "k1", Name: "a", CreatedAt: *at("2026-01-02T03:04:05Z")},
		{ID: "k2", Name: "b", CreatedAt: *at("2026-01-03T04:30:00Z"), LastUsedAt: at("2026-01-05T08:00:00Z"), RevokedAt: at("2026-01-06T00:00:00Z")},
	}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %+v, want %+v", keys, want)
	}
	for _, k := range keys {
		if k.CreatedAt.Location() != time.UTC {
			t.Errorf("%s: created_at is not UTC", k.ID)
		}
	}
}

func TestKeysUnexpected(t *testing.T) {
	for _, body := range []string{`{}`, `{"keys":null}`, `[]`, `{`, `{"keys":[{"name":"x","created_at":"2026-01-02T03:04:05Z"}]}`, `{"keys":[{"id":"k1"}]}`} {
		c, _ := accountServer(t, 200, body)
		_, err := c.Keys(context.Background())
		if err == nil || err.Error() != "unexpected response from id.example.com" || !IsReply(err) || IsTemporary(err) {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}

func TestLimits(t *testing.T) {
	const body = `{"limits":[
{"product":"cron","limit_key":"jobs","used":3,"cap":5,"level":"ok"},
{"product":"x","limit_key":"a","used":1,"cap":999999,"level":"warning"},
{"product":"x","limit_key":"b","used":1,"cap":1000000,"level":"ok"},
{"product":"x","limit_key":"c","used":1,"cap":5000000000,"level":"reached"}]}`
	c, req := accountServer(t, 200, body)
	limits, err := c.Limits(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "GET" || req.URL.Path != "/v1/account/limits" || req.URL.RawQuery != "all=true" || req.Host != "id.example.com" || req.Header.Get("Authorization") != "Bearer "+testKey {
		t.Errorf("request = %s %s host %s", req.Method, req.URL, req.Host)
	}
	five, big := int64(5), int64(999999)
	want := []Limit{
		{Product: "cron", LimitKey: "jobs", Used: 3, Cap: &five, Level: "ok"},
		{Product: "x", LimitKey: "a", Used: 1, Cap: &big, Level: "warning"},
		{Product: "x", LimitKey: "b", Used: 1, Unmetered: true, Level: "ok"},
		{Product: "x", LimitKey: "c", Used: 1, Unmetered: true, Level: "reached"},
	}
	if !reflect.DeepEqual(limits, want) {
		t.Errorf("limits = %+v, want %+v", limits, want)
	}
}

func TestLimitsUnexpected(t *testing.T) {
	for _, body := range []string{`{}`, `{"limits":null}`, `[]`, `{`} {
		c, _ := accountServer(t, 200, body)
		if _, err := c.Limits(context.Background()); err == nil || err.Error() != "unexpected response from id.example.com" {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}

func TestAccountTextCleaned(t *testing.T) {
	c, _ := accountServer(t, 200, `{"keys":[{"id":"k\u001b1","name":"n `+testKey+`","created_at":"2026-01-02T03:04:05Z"}]}`)
	keys, err := c.Keys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if keys[0].ID != "k1" || keys[0].Name != "n [redacted]" {
		t.Errorf("key = %+v", keys[0])
	}
	c, _ = accountServer(t, 200, `{"limits":[{"product":"p\u0007","limit_key":"`+testKey+`","level":"o\u001bk"}]}`)
	limits, err := c.Limits(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l := limits[0]; l.Product != "p" || l.LimitKey != "[redacted]" || l.Level != "ok" {
		t.Errorf("limit = %+v", l)
	}
}

func TestAccountInvalidDomain(t *testing.T) {
	c := &Client{HTTP: &http.Client{Transport: failTransport{t}}, Domain: "evil.test/x", Key: testKey}
	if _, err := c.Keys(context.Background()); !errors.Is(err, ErrInvalidDomain) {
		t.Errorf("Keys: %v", err)
	}
	if _, err := c.Limits(context.Background()); !errors.Is(err, ErrInvalidDomain) {
		t.Errorf("Limits: %v", err)
	}
}

func TestReplyClassification(t *testing.T) {
	var ae *Error
	tests := []struct {
		name          string
		status        int
		body          string
		transport     error
		wantReply     bool
		wantTemporary bool
		wantAPIError  bool
	}{
		{name: "transport failure", transport: errors.New("boom"), wantTemporary: true},
		{name: "timeout", transport: context.DeadlineExceeded, wantTemporary: true},
		{name: "API 400", status: 400, body: `{"error":{"code":"x","message":"y"}}`, wantReply: true, wantAPIError: true},
		{name: "API 401", status: 401, body: `{"error":{"code":"unauthorized"}}`, wantReply: true, wantAPIError: true},
		{name: "API 429", status: 429, body: `{"error":{"code":"x"}}`, wantReply: true, wantTemporary: true, wantAPIError: true},
		{name: "API 503", status: 503, body: `{"error":{"code":"x"}}`, wantReply: true, wantTemporary: true, wantAPIError: true},
		{name: "foreign 401", status: 401, body: "<html>", wantReply: true},
		{name: "foreign 404", status: 404, body: "<html>", wantReply: true},
		{name: "foreign 429", status: 429, body: "<html>", wantReply: true, wantTemporary: true},
		{name: "foreign 502", status: 502, body: "<html>", wantReply: true, wantTemporary: true},
		{name: "unreadable 200", status: 200, body: "{", wantReply: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{Domain: "example.com", Key: testKey, HTTP: &http.Client{Transport: roundTripFn(func(*http.Request) (*http.Response, error) {
				if tt.transport != nil {
					return nil, tt.transport
				}
				return &http.Response{StatusCode: tt.status, Status: fmt.Sprintf("%d %s", tt.status, http.StatusText(tt.status)),
					Body: io.NopCloser(strings.NewReader(tt.body)), Header: http.Header{}}, nil
			})}}
			// A 2xx body is decoded; RevokeSelf ignores it.
			_, err := c.Whoami(context.Background())
			if err == nil {
				t.Fatal("want an error")
			}
			if IsReply(err) != tt.wantReply || IsTemporary(err) != tt.wantTemporary || errors.As(err, &ae) != tt.wantAPIError {
				t.Errorf("IsReply %v, IsTemporary %v, *Error %v; err = %v", IsReply(err), IsTemporary(err), errors.As(err, &ae), err)
			}
			wrapped := fmt.Errorf("w: %w", err)
			if IsReply(wrapped) != tt.wantReply || IsTemporary(wrapped) != tt.wantTemporary {
				t.Error("answers change when wrapped")
			}
			if strings.Contains(err.Error(), testKey) {
				t.Error("error contains the key")
			}
		})
	}
	if IsReply(nil) || IsReply(errors.New("x")) {
		t.Error("IsReply is true for a non-reply")
	}
}

type roundTripFn func(*http.Request) (*http.Response, error)

func (f roundTripFn) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
