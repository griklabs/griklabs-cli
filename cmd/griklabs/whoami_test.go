package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testKey = "gk_test_fake"

const okBody = `{"account":{"id":"a1","display_name":"Ada"},"plan_code":"free","key":{"id":"k1","name":"CLI · laptop"}}`

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stub records the requests and answers each with status and body.
func stub(status int, body string, reqs *[]*http.Request) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		*reqs = append(*reqs, r)
		return &http.Response{
			StatusCode: status,
			Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     http.Header{},
		}, nil
	})}
}

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestWhoami(t *testing.T) {
	withKey := map[string]string{"GRIKLABS_API_KEY": testKey}
	tests := []struct {
		name     string
		args     []string
		env      map[string]string
		status   int
		body     string
		want     string // exact stdout, when set
		wantErr  string // exact error, when set
		wantHost string // host of the request; empty means none is sent
	}{
		{name: "named", env: withKey, body: okBody, wantHost: "id.griklabs.com",
			want: "Account:  Ada (a1)\nPlan:     free\nKey:      CLI · laptop\n"},
		{name: "null name", env: withKey, body: `{"account":{"id":"a1","display_name":null},"plan_code":"free","key":{"name":"k"}}`, wantHost: "id.griklabs.com",
			want: "Account:  a1\nPlan:     free\nKey:      k\n"},
		{name: "empty name", env: withKey, body: `{"account":{"id":"a1","display_name":""},"plan_code":"free","key":{"name":"k"}}`, wantHost: "id.griklabs.com",
			want: "Account:  a1\nPlan:     free\nKey:      k\n"},
		{name: "escapes", env: withKey, body: `{"account":{"id":"a1","display_name":"\u001b[2JAda"},"plan_code":"free","key":{"name":"k"}}`, wantHost: "id.griklabs.com",
			want: "Account:  [2JAda (a1)\nPlan:     free\nKey:      k\n"},
		{name: "flag over env", args: []string{"--domain", "Flag.Test"}, env: map[string]string{"GRIKLABS_API_KEY": testKey, "GRIKLABS_DOMAIN": "env.test"}, body: okBody, wantHost: "id.flag.test"},
		{name: "env over default", env: map[string]string{"GRIKLABS_API_KEY": testKey, "GRIKLABS_DOMAIN": "env.test"}, body: okBody, wantHost: "id.env.test"},
		{name: "empty env", env: map[string]string{"GRIKLABS_API_KEY": testKey, "GRIKLABS_DOMAIN": ""}, body: okBody, wantHost: "id.griklabs.com"},
		{name: "bad flag domain", args: []string{"--domain", "https://x.test"}, env: withKey, wantErr: "invalid domain: want a bare host name such as griklabs.com"},
		{name: "bad env domain", env: map[string]string{"GRIKLABS_API_KEY": testKey, "GRIKLABS_DOMAIN": "x.test:8443"}, wantErr: "invalid domain: want a bare host name such as griklabs.com"},
		{name: "no key", wantErr: "no API key: run \"griklabs login\" or set GRIKLABS_API_KEY"},
		{name: "blank key", env: map[string]string{"GRIKLABS_API_KEY": " \t\n"}, wantErr: "no API key: run \"griklabs login\" or set GRIKLABS_API_KEY"},
		{name: "padded key", env: map[string]string{"GRIKLABS_API_KEY": "  " + testKey + "\n"}, body: okBody, wantHost: "id.griklabs.com"},
		{name: "invalid key", env: map[string]string{"GRIKLABS_API_KEY": "gk_test\x1b_fake"}, wantErr: "invalid API key: GRIKLABS_API_KEY has characters outside visible ASCII"},
		{name: "inner space key", env: map[string]string{"GRIKLABS_API_KEY": "gk_test fake"}, wantErr: "invalid API key: GRIKLABS_API_KEY has characters outside visible ASCII"},
		{name: "unauthorized", env: withKey, status: 401, body: `{"error":{"code":"unauthorized","message":"authentication required"}}`, wantHost: "id.griklabs.com", wantErr: "unauthorized: authentication required"},
		{name: "rate limited", env: withKey, status: 429, body: `{"error":{"code":"rate_limited","message":"slow down"}}`, wantHost: "id.griklabs.com", wantErr: "rate_limited: slow down"},
		{name: "echoed key", env: withKey, status: 400, body: `{"error":{"code":"bad","message":"got ` + testKey + `"}}`, wantHost: "id.griklabs.com", wantErr: "bad: got [redacted]"},
		{name: "bad gateway", env: withKey, status: 502, body: `oops`, wantHost: "id.griklabs.com", wantErr: "id.griklabs.com returned 502 Bad Gateway"},
		{name: "bad JSON", env: withKey, body: `{`, wantHost: "id.griklabs.com", wantErr: "unexpected response from id.griklabs.com"},
		{name: "no account id", env: withKey, body: `{"account":{}}`, wantHost: "id.griklabs.com", wantErr: "unexpected response from id.griklabs.com"},
		{name: "unknown flag", args: []string{"--nope"}, env: withKey, wantErr: `invalid option (run "griklabs whoami -h")`},
		{name: "extra argument", args: []string{testKey}, env: withKey, wantErr: "whoami takes no arguments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.status == 0 {
				tt.status = 200
			}
			var reqs []*http.Request
			var out bytes.Buffer
			a := &app{out: &out, getenv: env(tt.env), http: stub(tt.status, tt.body, &reqs), keys: newFakeKeys()}
			err := a.run(append([]string{"whoami"}, tt.args...))

			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if tt.want != "" && out.String() != tt.want {
				t.Errorf("output = %q, want %q", out.String(), tt.want)
			}
			if tt.wantHost == "" && len(reqs) != 0 {
				t.Errorf("sent %d requests, want none", len(reqs))
			}
			if tt.wantHost != "" {
				if len(reqs) != 1 {
					t.Fatalf("sent %d requests, want 1", len(reqs))
				}
				r := reqs[0]
				if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != tt.wantHost || r.URL.Path != "/v1/whoami" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer "+testKey {
					t.Errorf("Authorization = %q", got)
				}
				if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "griklabs-cli/") || !strings.Contains(ua, " (") {
					t.Errorf("User-Agent = %q", ua)
				}
			}
			if err != nil && strings.Contains(err.Error(), testKey) {
				t.Error("error contains the key")
			}
			if strings.Contains(out.String(), testKey) {
				t.Error("output contains the key")
			}
		})
	}
}

func TestUserAgentDevel(t *testing.T) {
	var reqs []*http.Request
	a := &app{out: io.Discard, getenv: env(map[string]string{"GRIKLABS_API_KEY": testKey}), http: stub(200, okBody, &reqs), keys: newFakeKeys()}
	if err := a.run([]string{"whoami"}); err != nil {
		t.Fatal(err)
	}
	want := "griklabs-cli/" + strings.Trim(version(), "()") + " ("
	if ua := reqs[0].Header.Get("User-Agent"); !strings.HasPrefix(ua, want) {
		t.Errorf("User-Agent = %q, want prefix %q", ua, want)
	}
}

func TestWhoamiHelp(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		var out bytes.Buffer
		a := &app{out: &out, getenv: env(map[string]string{"GRIKLABS_DOMAIN": "secret.test"}), keys: newFakeKeys()}
		if err := a.run([]string{"whoami", flag}); err != nil {
			t.Fatalf("%s: %v", flag, err)
		}
		if !strings.Contains(out.String(), "Usage: griklabs whoami") || !strings.Contains(out.String(), "--domain") {
			t.Errorf("%s: output = %q", flag, out.String())
		}
		if strings.Contains(out.String(), "secret.test") {
			t.Errorf("%s: help echoes GRIKLABS_DOMAIN", flag)
		}
	}
}

func TestHelpListsLogout(t *testing.T) {
	if !strings.Contains(usage, "  logout    ") {
		t.Error("usage does not list logout")
	}
}

func TestHelpListsWhoami(t *testing.T) {
	if !strings.Contains(usage, "whoami") {
		t.Error("usage does not list whoami")
	}
}
