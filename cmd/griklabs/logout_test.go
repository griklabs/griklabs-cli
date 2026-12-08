package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/griklabs/griklabs-cli/internal/keychain"
)

const (
	apiDead = `{"error":{"code":"unauthorized","message":"authentication required"}}`
	revoked = "Logged out of griklabs.com.\n"
)

func TestLogout(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		status   int
		body     string
		want     string // exact stdout
		wantErr  string // exact error, when set
		wantGone bool   // the griklabs.com key is deleted
	}{
		{name: "200", status: 200, body: `{"ok":true}`, want: revoked, wantGone: true},
		{name: "204", status: 204, want: revoked, wantGone: true},
		{name: "domain flag", args: []string{"--domain", "Other.Test"}, status: 204, want: "Logged out of other.test.\n"},
		{name: "401 api error", status: 401, body: apiDead, want: revoked, wantGone: true},
		{name: "401 foreign", status: 401, body: `<html>`, wantErr: "id.griklabs.com returned 401 Unauthorized"},
		{name: "403", status: 403, body: `{"error":{"code":"forbidden","message":"no"}}`, wantErr: "forbidden: no"},
		{name: "429", status: 429, body: `{"error":{"code":"rate_limited","message":"slow down"}}`, wantErr: "rate_limited: slow down"},
		{name: "500", status: 500, body: `oops`, wantErr: "id.griklabs.com returned 500 Internal Server Error"},
		{name: "redirect", status: 302, wantErr: "id.griklabs.com returned 302 Found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ks := newFakeKeys()
			ks.m["griklabs.com"] = testKey
			ks.m["other.test"] = "gk_test_other"
			var reqs []*http.Request
			var out bytes.Buffer
			a := &app{out: &out, getenv: env(nil), http: stub(tt.status, tt.body, &reqs), keys: ks}
			err := a.run(append([]string{"logout"}, tt.args...))

			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if out.String() != tt.want {
				t.Errorf("output = %q, want %q", out.String(), tt.want)
			}
			if len(reqs) != 1 {
				t.Fatalf("sent %d requests, want 1", len(reqs))
			}
			host := "id.griklabs.com"
			dom := "griklabs.com"
			if len(tt.args) > 0 {
				host, dom = "id.other.test", "other.test"
			}
			r := reqs[0]
			if r.Method != "POST" || r.URL.Scheme != "https" || r.URL.Host != host || r.URL.Path != "/v1/keys/self/revoke" {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			wantKey := testKey
			if dom == "other.test" {
				wantKey = "gk_test_other"
			}
			if got := r.Header.Get("Authorization"); got != "Bearer "+wantKey {
				t.Errorf("Authorization = %q", got)
			}
			deleted := tt.wantGone || tt.want != "" // success paths delete
			if _, ok := ks.m[dom]; ok == deleted {
				t.Errorf("key for %s present = %v, want %v", dom, ok, !deleted)
			}
			other := "other.test"
			if dom == other {
				other = "griklabs.com"
			}
			if _, ok := ks.m[other]; !ok {
				t.Errorf("key for %s was deleted", other)
			}
			assertNoKey(t, out.String(), err)
		})
	}
}

func assertNoKey(t *testing.T, out string, err error) {
	t.Helper()
	for _, k := range []string{testKey, "gk_test_other"} {
		if strings.Contains(out, k) || err != nil && strings.Contains(err.Error(), k) {
			t.Errorf("output or error contains %q", k)
		}
	}
}

func TestLogoutTransportFailure(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"timeout", context.DeadlineExceeded, "request to id.griklabs.com timed out"},
		{"connection", errors.New("connection refused " + testKey), "cannot reach id.griklabs.com: connection refused [redacted]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ks := newFakeKeys()
			ks.m["griklabs.com"] = testKey
			hc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, tt.err })}
			a := &app{out: &bytes.Buffer{}, getenv: env(nil), http: hc, keys: ks}
			err := a.run([]string{"logout"})
			if err == nil || err.Error() != tt.want {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if ks.m["griklabs.com"] != testKey {
				t.Error("key was deleted")
			}
			for _, c := range ks.calls {
				if strings.HasPrefix(c, "delete") {
					t.Error("Delete was called")
				}
			}
			assertNoKey(t, "", err)
		})
	}
}

func TestLogoutEnvKey(t *testing.T) {
	const want = "GRIKLABS_API_KEY is set, so nothing was logged out: unset it and try again"
	for _, k := range []string{testKey, "  " + testKey + "\n", "gk_bad\x1b_key"} {
		ks := newFakeKeys()
		ks.m["griklabs.com"] = "gk_test_other"
		var reqs []*http.Request
		var out bytes.Buffer
		a := &app{out: &out, getenv: env(map[string]string{"GRIKLABS_API_KEY": k}), http: stub(200, "", &reqs), keys: ks}
		err := a.run([]string{"logout"})
		if err == nil || err.Error() != want {
			t.Fatalf("err = %v, want %q", err, want)
		}
		if len(reqs) != 0 || len(ks.calls) != 0 || out.Len() != 0 {
			t.Errorf("requests %d, store calls %v, output %q; want none", len(reqs), ks.calls, out.String())
		}
		assertNoKey(t, out.String(), err)
	}
}

func TestLogoutBlankEnvKey(t *testing.T) {
	ks := newFakeKeys()
	ks.m["griklabs.com"] = testKey
	var reqs []*http.Request
	var out bytes.Buffer
	a := &app{out: &out, getenv: env(map[string]string{"GRIKLABS_API_KEY": " \t"}), http: stub(204, "", &reqs), keys: ks}
	if err := a.run([]string{"logout"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != revoked || len(reqs) != 1 || len(ks.m) != 0 {
		t.Errorf("output %q, requests %d, keys %v", out.String(), len(reqs), ks.m)
	}
}

func TestLogoutNothingStored(t *testing.T) {
	ks := newFakeKeys()
	var reqs []*http.Request
	var out bytes.Buffer
	a := &app{out: &out, getenv: env(nil), http: stub(200, "", &reqs), keys: ks}
	if err := a.run([]string{"logout", "--domain", "Griklabs.COM"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Not logged in to griklabs.com.\n" || len(reqs) != 0 {
		t.Errorf("output %q, requests %d", out.String(), len(reqs))
	}
}

func TestLogoutKeychainErrors(t *testing.T) {
	ks := newFakeKeys()
	ks.getErr = keychain.ErrUnavailable
	var reqs []*http.Request
	a := &app{out: &bytes.Buffer{}, getenv: env(nil), http: stub(200, "", &reqs), keys: ks}
	err := a.run([]string{"logout"})
	if err == nil || err.Error() != "cannot use the system keychain: set GRIKLABS_API_KEY instead" || len(reqs) != 0 {
		t.Errorf("err = %v, requests %d", err, len(reqs))
	}

	ks = newFakeKeys()
	ks.m["griklabs.com"] = "gk_bad\x1b"
	a = &app{out: &bytes.Buffer{}, getenv: env(nil), http: stub(200, "", &reqs), keys: ks}
	err = a.run([]string{"logout"})
	if err == nil || err.Error() != "invalid stored API key" || len(reqs) != 0 {
		t.Errorf("err = %v, requests %d", err, len(reqs))
	}
}

func TestLogoutDeleteFailure(t *testing.T) {
	ks := newFakeKeys()
	ks.m["griklabs.com"] = testKey
	ks.delErr = keychain.ErrUnavailable
	var reqs []*http.Request
	var out bytes.Buffer
	a := &app{out: &out, getenv: env(nil), http: stub(204, "", &reqs), keys: ks}
	err := a.run([]string{"logout"})
	want := `the key is revoked but still in the system keychain: run "griklabs logout" again`
	if err == nil || err.Error() != want || out.Len() != 0 {
		t.Fatalf("err = %v, output %q", err, out.String())
	}
	assertNoKey(t, out.String(), err)

	// The retry gets a 401 for the revoked key and deletes it.
	ks.delErr = nil
	a.http = stub(401, apiDead, &reqs)
	if err := a.run([]string{"logout"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != revoked || len(ks.m) != 0 {
		t.Errorf("output %q, keys %v", out.String(), ks.m)
	}
}

func TestLogoutOrder(t *testing.T) {
	ks := newFakeKeys()
	ks.m["griklabs.com"] = testKey
	var replied bool
	ks.onDel = func() {
		if !replied {
			t.Error("Delete ran before the revocation reply")
		}
	}
	hc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		defer func() { replied = true }()
		return &http.Response{StatusCode: 204, Status: "204 No Content", Body: http.NoBody, Header: http.Header{}}, nil
	})}
	a := &app{out: &bytes.Buffer{}, getenv: env(nil), http: hc, keys: ks}
	if err := a.run([]string{"logout"}); err != nil {
		t.Fatal(err)
	}
	if !replied {
		t.Error("no request sent")
	}
}

func TestLogoutArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"unknown flag", []string{"--nope"}, `invalid option (run "griklabs logout -h")`},
		{"extra argument", []string{testKey}, "logout takes no arguments"},
		{"bad domain", []string{"--domain", "https://x.test"}, "invalid domain: want a bare host name such as griklabs.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ks := newFakeKeys()
			ks.m["griklabs.com"] = testKey
			var reqs []*http.Request
			var out bytes.Buffer
			a := &app{out: &out, getenv: env(nil), http: stub(200, "", &reqs), keys: ks}
			err := a.run(append([]string{"logout"}, tt.args...))
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if len(reqs) != 0 || len(ks.calls) != 0 || out.Len() != 0 {
				t.Errorf("requests %d, store calls %v, output %q", len(reqs), ks.calls, out.String())
			}
			assertNoKey(t, out.String(), err)
		})
	}
}

func TestLogoutHelp(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		var out bytes.Buffer
		a := &app{out: &out, getenv: env(map[string]string{"GRIKLABS_DOMAIN": "secret.test"}), keys: newFakeKeys()}
		if err := a.run([]string{"logout", flag}); err != nil {
			t.Fatalf("%s: %v", flag, err)
		}
		if !strings.Contains(out.String(), "Usage: griklabs logout") || !strings.Contains(out.String(), "--domain") {
			t.Errorf("%s: output = %q", flag, out.String())
		}
		if strings.Contains(out.String(), "secret.test") {
			t.Errorf("%s: help echoes GRIKLABS_DOMAIN", flag)
		}
	}
}
