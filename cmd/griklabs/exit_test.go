package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/griklabs/griklabs-cli/internal/api"
	"github.com/griklabs/griklabs-cli/internal/keychain"
)

const (
	apiBad  = `{"error":{"code":"forbidden","message":"no"}}`
	api401  = `{"error":{"code":"unauthorized","message":"authentication required"}}`
	withKey = "GRIKLABS_API_KEY"
)

func TestExitCodes(t *testing.T) {
	withEnv := map[string]string{withKey: testKey}
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		store   map[string]string
		getErr  error
		status  int
		body    string
		wantErr string // stderr without the prefix; empty means none
		want    int
	}{
		{name: "help", args: []string{"help"}, want: exitOK},
		{name: "no arguments", want: exitOK},
		{name: "version", args: []string{"version"}, want: exitOK},
		{name: "keys list", args: []string{"keys", "list"}, env: withEnv, status: 200, body: `{"keys":[]}`, want: exitOK},
		{name: "limits", args: []string{"limits"}, env: withEnv, status: 200, body: `{"limits":[]}`, want: exitOK},
		{name: "logout nothing stored", args: []string{"logout"}, want: exitOK},

		{name: "unknown command", args: []string{"nope"}, wantErr: `unknown command "nope" (run "griklabs help")`, want: exitUsage},
		{name: "bad option", args: []string{"whoami", "--nope"}, wantErr: `invalid option (run "griklabs whoami -h")`, want: exitUsage},
		{name: "extra argument", args: []string{"whoami", "x"}, wantErr: "whoami takes no arguments", want: exitUsage},
		{name: "invalid domain flag", args: []string{"whoami", "--domain", "a/b"}, env: withEnv, wantErr: api.ErrInvalidDomain.Error(), want: exitUsage},
		{name: "invalid domain variable", args: []string{"limits"}, env: map[string]string{withKey: testKey, "GRIKLABS_DOMAIN": "a/b"}, wantErr: api.ErrInvalidDomain.Error(), want: exitUsage},
		{name: "invalid domain, logout", args: []string{"logout", "--domain", "a/b"}, wantErr: api.ErrInvalidDomain.Error(), want: exitUsage},
		{name: "invalid domain, login", args: []string{"login", "--domain", "a/b"}, wantErr: api.ErrInvalidDomain.Error(), want: exitUsage},
		{name: "bad --output", args: []string{"limits", "--output", "xml"}, wantErr: "invalid --output: want table or json", want: exitUsage},
		{name: "keys alone", args: []string{"keys"}, wantErr: `keys needs a subcommand (run "griklabs keys -h")`, want: exitUsage},

		{name: "no key", args: []string{"whoami"}, wantErr: errNoKey.Error(), want: exitSignIn},
		{name: "invalid env key", args: []string{"whoami"}, env: map[string]string{withKey: "gk_bad\x1b"}, wantErr: "invalid API key: GRIKLABS_API_KEY has characters outside visible ASCII", want: exitSignIn},
		{name: "invalid stored key", args: []string{"whoami"}, store: map[string]string{"griklabs.com": ""}, wantErr: "invalid stored API key", want: exitSignIn},
		{name: "keychain unavailable", args: []string{"limits"}, getErr: keychain.ErrUnavailable, wantErr: keychain.ErrUnavailable.Error(), want: exitSignIn},
		{name: "API 401", args: []string{"keys", "list"}, env: withEnv, status: 401, body: api401, wantErr: "unauthorized: authentication required", want: exitSignIn},
		{name: "login refused", args: []string{"login"}, env: withEnv, wantErr: "GRIKLABS_API_KEY is set, so nothing was logged in: unset it and try again", want: exitSignIn},
		{name: "logout refused", args: []string{"logout"}, env: withEnv, wantErr: "GRIKLABS_API_KEY is set, so nothing was logged out: unset it and try again", want: exitSignIn},

		{name: "API 403", args: []string{"limits"}, env: withEnv, status: 403, body: apiBad, wantErr: "forbidden: no", want: exitAPIError},
		{name: "API 429", args: []string{"limits"}, env: withEnv, status: 429, body: apiBad, wantErr: "forbidden: no", want: exitAPIError},
		{name: "API 500", args: []string{"limits"}, env: withEnv, status: 500, body: apiBad, wantErr: "forbidden: no", want: exitAPIError},
		{name: "foreign 401", args: []string{"limits"}, env: withEnv, status: 401, body: "<html>", wantErr: "id.griklabs.com returned 401 Unauthorized", want: exitAPIError},
		{name: "foreign 502", args: []string{"limits"}, env: withEnv, status: 502, body: "<html>", wantErr: "id.griklabs.com returned 502 Bad Gateway", want: exitAPIError},
		{name: "unreadable reply", args: []string{"keys", "list"}, env: withEnv, status: 200, body: "{", wantErr: "unexpected response from id.griklabs.com", want: exitAPIError},
		{name: "whoami without id", args: []string{"whoami"}, env: withEnv, status: 200, body: `{"account":{}}`, wantErr: "unexpected response from id.griklabs.com", want: exitAPIError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ks := newFakeKeys()
			for k, v := range tt.store {
				ks.m[k] = v
			}
			ks.getErr = tt.getErr
			var reqs []*http.Request
			var out, errOut bytes.Buffer
			a := &app{out: &out, errOut: &errOut, getenv: env(tt.env), http: stub(tt.status, tt.body, &reqs), keys: ks}
			code := a.exec(tt.args)
			if code != tt.want {
				t.Errorf("code = %d, want %d (stderr %q)", code, tt.want, errOut.String())
			}
			want := ""
			if tt.wantErr != "" {
				want = "griklabs: " + tt.wantErr + "\n"
				if out.Len() != 0 {
					t.Errorf("stdout = %q, want empty", out.String())
				}
			}
			if errOut.String() != want {
				t.Errorf("stderr = %q, want %q", errOut.String(), want)
			}
		})
	}
}

func TestExitCodeFailures(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil-like plain", errors.New("x"), exitFailure},
		{"bad reply", &api.ReplyError{}, exitAPIError},
		{"wrapped usage", fmt.Errorf("w: %w", usageErr(errors.New("x"))), exitUsage},
		{"wrapped no key", fmt.Errorf("w: %w", errNoKey), exitSignIn},
		{"keychain delete", errors.New("the key is revoked but still in the system keychain"), exitFailure},
		{"API 400", &api.Error{Status: 400, Code: "x"}, exitAPIError},
	}
	for _, tt := range tests {
		if got := exitCode(tt.err); got != tt.want {
			t.Errorf("%s: code %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestExitNoConnection(t *testing.T) {
	for _, err := range []error{errors.New("connection refused"), context.DeadlineExceeded} {
		hc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, err })}
		var out, errOut bytes.Buffer
		a := &app{out: &out, errOut: &errOut, getenv: env(map[string]string{withKey: testKey}), http: hc, keys: newFakeKeys()}
		if code := a.exec([]string{"limits"}); code != exitFailure || out.Len() != 0 || errOut.Len() == 0 {
			t.Errorf("%v: code %d, stdout %q, stderr %q", err, code, out.String(), errOut.String())
		}
	}
}

// failWriter fails every write.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestExitFailedWrite(t *testing.T) {
	var reqs []*http.Request
	var errOut bytes.Buffer
	a := &app{out: failWriter{}, errOut: &errOut, getenv: env(map[string]string{withKey: testKey}), http: stub(200, `{"limits":[]}`, &reqs), keys: newFakeKeys()}
	if code := a.exec([]string{"limits"}); code != exitFailure {
		t.Errorf("code = %d", code)
	}
}

func TestExitNilErrOut(t *testing.T) {
	a := &app{out: &bytes.Buffer{}, getenv: env(nil), keys: newFakeKeys()}
	if code := a.exec([]string{"nope"}); code != exitUsage {
		t.Errorf("code = %d", code)
	}
}

func TestExitLogin(t *testing.T) {
	tests := []struct {
		name string
		sc   scenario
		want int
	}{
		{"denied", scenario{tokens: []rep{bad("access_denied")}}, exitSignIn},
		{"expired by the server", scenario{tokens: []rep{bad("expired_token")}}, exitSignIn},
		{"expired locally", scenario{authorize: ok(authWith(`"expires_in":3,"interval":5`)), tokens: []rep{ok(tokenOK)}}, exitSignIn},
		{"other code", scenario{tokens: []rep{bad("unsupported_thing")}}, exitAPIError},
		{"malformed reply", scenario{tokens: []rep{ok("not json")}}, exitAPIError},
		{"interrupted", scenario{cancel: "authorize"}, exitFailure},
		{"interrupted waiting", scenario{cancel: "wait", tokens: []rep{bad("authorization_pending")}}, exitFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := play(t, tt.sc)
			if r.err == nil {
				t.Fatal("want an error")
			}
			if got := exitCode(r.err); got != tt.want {
				t.Errorf("code = %d, want %d (%v)", got, tt.want, r.err)
			}
			var ae *api.Error
			if tt.want == exitSignIn && !errors.As(r.err, &ae) {
				t.Errorf("%v does not unwrap to *api.Error", r.err)
			}
		})
	}
}
