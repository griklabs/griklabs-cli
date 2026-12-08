package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ctxTransport fails with the context error of the request it gets.
type ctxTransport struct{}

func (ctxTransport) RoundTrip(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() }

// builder returns a function that builds a GET request for url, then lets mod change it.
func builder(url string, mod func(*http.Request)) func(string) (*http.Request, error) {
	return func(string) (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		if mod != nil {
			mod(req)
		}
		return req, nil
	}
}

func TestCallRefusesOtherTargets(t *testing.T) {
	tests := []struct {
		name  string
		build func(string) (*http.Request, error)
	}{
		{"other host", builder("https://evil.example.net/v1/whoami", nil)},
		{"other service", builder("https://cron.example.com/v1/whoami", nil)},
		{"plain http", builder("http://id.example.com/v1/whoami", nil)},
		{"port", builder("https://id.example.com:8443/v1/whoami", nil)},
		{"userinfo", builder("https://u:p@id.example.com/v1/whoami", nil)},
		{"host override", builder("https://id.example.com/v1/whoami", func(r *http.Request) { r.Host = "evil.example.net" })},
		{"no URL", func(string) (*http.Request, error) { return &http.Request{}, nil }},
		{"no request", func(string) (*http.Request, error) { return nil, nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{HTTP: &http.Client{Transport: failTransport{t}}, Domain: "example.com", Key: testKey}
			err := c.Call(context.Background(), "id", tt.build, nil)
			if err == nil {
				t.Fatal("want error")
			}
			if strings.Contains(err.Error(), testKey) {
				t.Error("error contains the key")
			}
		})
	}
}

func TestCallBuilderErrorHidden(t *testing.T) {
	c := &Client{HTTP: &http.Client{Transport: failTransport{t}}, Domain: "example.com", Key: testKey}
	err := c.Call(context.Background(), "id", func(string) (*http.Request, error) { return nil, errors.New("boom " + testKey) }, nil)
	if err == nil || err.Error() != "invalid request" {
		t.Fatalf("err = %v", err)
	}
}

func TestCallInvalidDomainSendsNothing(t *testing.T) {
	c := &Client{HTTP: &http.Client{Transport: failTransport{t}}, Domain: "evil.test/x", Key: testKey}
	called := false
	err := c.Call(context.Background(), "id", func(string) (*http.Request, error) { called = true; return nil, nil }, nil)
	if err == nil || called {
		t.Fatalf("err = %v, builder called = %v", err, called)
	}
}

func TestCallServerArgument(t *testing.T) {
	var got string
	c := &Client{HTTP: &http.Client{Transport: failTransport{t}}, Domain: "Example.COM", Key: testKey}
	_ = c.Call(context.Background(), "cron", func(server string) (*http.Request, error) { got = server; return nil, nil }, nil)
	if got != "https://cron.example.com" {
		t.Errorf("server = %q", got)
	}
}

func TestCallHeaders(t *testing.T) {
	tests := []struct {
		name, key, preset, want string
	}{
		{"key", testKey, "", "Bearer " + testKey},
		{"builder header replaced", testKey, "Bearer other", "Bearer " + testKey},
		{"no key", "", "Bearer other", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got *http.Request
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r
				_, _ = w.Write([]byte(`{"a":1}`))
			}))
			defer srv.Close()
			c := newClient(srv)
			c.Key = tt.key
			mod := func(r *http.Request) {
				if tt.preset != "" {
					r.Header.Set("Authorization", tt.preset)
				}
			}
			var out struct{ A int }
			if err := c.Call(context.Background(), "id", builder("https://id.example.com/v1/x", mod), &out); err != nil {
				t.Fatal(err)
			}
			if out.A != 1 {
				t.Errorf("out = %+v", out)
			}
			if h := got.Header.Get("Authorization"); h != tt.want {
				t.Errorf("Authorization = %q, want %q", h, tt.want)
			}
			if got.Host != "id.example.com" || got.URL.Path != "/v1/x" || got.TLS == nil {
				t.Errorf("request = host %s path %s tls %v", got.Host, got.URL.Path, got.TLS != nil)
			}
			if got.Header.Get("User-Agent") != "griklabs-cli/test (x/y)" || got.Header.Get("Accept") != "application/json" {
				t.Errorf("headers = %v", got.Header)
			}
		})
	}
}

func TestCallContext(t *testing.T) {
	c := &Client{HTTP: &http.Client{Transport: ctxTransport{}}, Domain: "example.com", Key: testKey}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := c.Call(ctx, "id", builder("https://id.example.com/v1/x", nil), nil)
	if err == nil || !IsTemporary(err) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), testKey) {
		t.Error("error contains the key")
	}
}

func TestCallReplies(t *testing.T) {
	tests := []struct {
		name, body, want string
		status           int
	}{
		{"api error", `{"error":{"code":"nope","message":"key ` + testKey + `"}}`, "nope: key [redacted]", 400},
		{"not JSON", `<html>`, "id.example.com returned 502 Bad Gateway", 502},
		{"bad success body", `{`, "unexpected response from id.example.com", 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			var out map[string]any
			err := newClient(srv).Call(context.Background(), "id", builder("https://id.example.com/v1/x", nil), &out)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
