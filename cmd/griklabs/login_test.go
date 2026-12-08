package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/griklabs/griklabs-cli/internal/keychain"
)

const (
	oldKey  = "gk_old_key"
	newKey  = "gk_new_key"
	devCode = "dev-code-secret"

	authBody    = `{"device_code":"dev-code-secret","user_code":"BCDF-GHJK","verification_uri":"https://portal.example/device","verification_uri_complete":"https://portal.example/device?c=BCDF-GHJK","expires_in":600,"interval":5}`
	tokenOK     = `{"access_token":"gk_new_key","token_type":"Bearer"}`
	whoamiBody  = `{"account":{"id":"a1","display_name":"Ada"},"plan_code":"free","key":{"id":"k1","name":"CLI · laptop"}}`
	loggedIn    = "Open https://portal.example/device and enter the code BCDF-GHJK\nWaiting for approval...\nLogged in to griklabs.com.\n"
	loggedInAcc = loggedIn + "Account:  Ada (a1)\nPlan:     free\nKey:      CLI · laptop\n"
	waiting     = "Open https://portal.example/device and enter the code BCDF-GHJK\nWaiting for approval...\n"
)

// rep is a scripted reply: a transport error when err is set.
type rep struct {
	status int
	body   string
	err    error
}

func ok(body string) rep         { return rep{status: 200, body: body} }
func bad(code string) rep        { return rep{status: 400, body: `{"error":"` + code + `"}`} }
func status(s int, b string) rep { return rep{status: s, body: b} }

// loginKeys is fakeKeys that can refuse to store the new key.
type loginKeys struct {
	*fakeKeys
	setErr error
	events *[]string
}

func (k loginKeys) Set(d, key string) error {
	if k.setErr != nil && key == newKey {
		*k.events = append(*k.events, "set-fail")
		return k.setErr
	}
	*k.events = append(*k.events, "set "+key)
	return k.fakeKeys.Set(d, key)
}

func (k loginKeys) Delete(d string) error {
	*k.events = append(*k.events, "delete")
	return k.fakeKeys.Delete(d)
}

type scenario struct {
	name      string
	old       *string // key stored before the login
	authorize rep     // default: authBody
	tokens    []rep   // polls in order; the last repeats
	revokeOld rep
	revokeNew rep
	whoami    rep
	setErr    error
	noOpener  bool
	openErr   error
	cancel    string // "authorize", "wait", "token": when to interrupt
	host      string // "" means the host name is unknown

	wantOut    string
	wantErr    string
	wantWarn   string
	wantStored string // "" means nothing
	wantReqs   []string
	wantEvents []string
}

func ptr(s string) *string { return &s }

type result struct {
	out, errOut string
	err         error
	stored      string
	reqs        []string
	events      []string
	opened      []string
}

func play(t *testing.T, sc scenario) result {
	t.Helper()
	var res result
	synctest.Test(t, func(t *testing.T) {
		t0 := time.Now()
		ks := newFakeKeys()
		ks.m["other.test"] = "gk_other"
		if sc.old != nil {
			ks.m["griklabs.com"] = *sc.old
		}
		lk := loginKeys{fakeKeys: ks, setErr: sc.setErr, events: &res.events}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		polls := 0
		hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme != "https" || r.URL.RawQuery != "" {
				t.Errorf("request %s: want https and no query", r.URL)
			}
			var form url.Values
			if r.Body != nil {
				b, _ := io.ReadAll(r.Body)
				form, _ = url.ParseQuery(string(b))
			}
			auth := r.Header.Get("Authorization")
			res.reqs = append(res.reqs, strings.TrimSpace(fmt.Sprintf("%s %s%s %v %s", r.Method, r.URL.Host, r.URL.Path, time.Since(t0), auth)))
			var p rep
			switch r.URL.Path {
			case "/v1/device/authorize":
				if auth != "" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
					t.Errorf("authorize: auth %q, type %q", auth, r.Header.Get("Content-Type"))
				}
				want := url.Values{"client_id": {"griklabs-cli"}}
				if sc.host != "" {
					want.Set("host", sc.host)
				}
				if !reflect.DeepEqual(form, want) {
					t.Errorf("authorize form = %v, want %v", form, want)
				}
				p = ok(authBody)
				if sc.authorize != (rep{}) {
					p = sc.authorize
				}
				if sc.cancel == "authorize" {
					cancel()
					p = rep{err: context.Canceled}
				}
			case "/v1/device/token":
				want := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {"griklabs-cli"}, "device_code": {devCode}}
				if auth != "" || !reflect.DeepEqual(form, want) {
					t.Errorf("token: auth %q, form %v", auth, form)
				}
				p = sc.tokens[min(polls, len(sc.tokens)-1)]
				polls++
				if sc.cancel == "token" {
					cancel()
				}
			case "/v1/keys/self/revoke":
				p = rep{status: 204}
				switch auth {
				case "Bearer " + oldKey:
					if sc.revokeOld != (rep{}) {
						p = sc.revokeOld
					}
					if ks.m["griklabs.com"] != newKey && sc.setErr == nil {
						t.Error("old key revoked before the new one was stored")
					}
				case "Bearer " + newKey:
					if sc.revokeNew != (rep{}) {
						p = sc.revokeNew
					}
				default:
					t.Errorf("revoke with %q", auth)
				}
			case "/v1/whoami":
				p = ok(whoamiBody)
				if sc.whoami != (rep{}) {
					p = sc.whoami
				}
			default:
				t.Errorf("unexpected request %s", r.URL)
			}
			if p.err != nil {
				return nil, p.err
			}
			return &http.Response{StatusCode: p.status, Status: fmt.Sprintf("%d %s", p.status, http.StatusText(p.status)),
				Body: io.NopCloser(strings.NewReader(p.body)), Header: http.Header{}}, nil
		})}
		defer func() { res.stored = ks.m["griklabs.com"] }()
		var out, errOut bytes.Buffer
		a := &app{out: &out, errOut: &errOut, getenv: env(nil), http: hc, keys: lk,
			openURL: func(u string) error { res.opened = append(res.opened, u); return nil }}
		if sc.host != "" {
			a.hostname = func() (string, error) { return sc.host, nil }
		}
		if sc.cancel == "wait" {
			time.AfterFunc(7*time.Second, cancel)
		}
		res.err = a.deviceLogin(ctx, "griklabs.com")
		synctest.Wait()
		res.out, res.errOut = out.String(), errOut.String()
		if ks.m["other.test"] != "gk_other" {
			t.Error("another domain was touched")
		}
	})
	return res
}

const (
	authR = "POST id.griklabs.com/v1/device/authorize 0s"
)

func tok(at string) string { return "POST id.griklabs.com/v1/device/token " + at }
func rev(at, key string) string {
	return "POST id.griklabs.com/v1/keys/self/revoke " + at + " Bearer " + key
}
func who(at string) string { return "GET id.griklabs.com/v1/whoami " + at + " Bearer " + newKey }

func authWith(extra string) string {
	return `{"device_code":"dev-code-secret","user_code":"BCDF-GHJK","verification_uri":"https://portal.example/device",` + extra + `}`
}

func check(t *testing.T, sc scenario, r result) {
	t.Helper()
	if sc.wantErr == "" && r.err != nil {
		t.Fatalf("unexpected error: %v", r.err)
	}
	if sc.wantErr != "" && (r.err == nil || r.err.Error() != sc.wantErr) {
		t.Fatalf("err = %v, want %q", r.err, sc.wantErr)
	}
	if r.out != sc.wantOut {
		t.Errorf("output = %q, want %q", r.out, sc.wantOut)
	}
	if r.errOut != sc.wantWarn {
		t.Errorf("warnings = %q, want %q", r.errOut, sc.wantWarn)
	}
	if r.stored != sc.wantStored {
		t.Errorf("stored = %q, want %q", r.stored, sc.wantStored)
	}
	if !reflect.DeepEqual(r.reqs, sc.wantReqs) {
		t.Errorf("requests:\n got %q\nwant %q", r.reqs, sc.wantReqs)
	}
	if sc.wantEvents != nil && !reflect.DeepEqual(r.events, sc.wantEvents) {
		t.Errorf("keychain events = %q, want %q", r.events, sc.wantEvents)
	}
	errText := ""
	if r.err != nil {
		errText = r.err.Error()
	}
	for _, s := range []string{oldKey, newKey, devCode} {
		for _, where := range []string{r.out, r.errOut, errText} {
			// The new key is stored and never shown; the old one may only be stored.
			if strings.Contains(where, s) {
				t.Errorf("%q leaks in %q", s, where)
			}
		}
	}
}

func TestLogin(t *testing.T) {
	tests := []scenario{
		{name: "success", tokens: []rep{bad("authorization_pending"), bad("authorization_pending"), ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), tok("10s"), tok("15s"), who("15s")}, wantEvents: []string{"set " + newKey}},
		{name: "host", host: "laptop", tokens: []rep{ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), who("5s")}},
		{name: "one slow_down", tokens: []rep{bad("slow_down"), ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), tok("15s"), who("15s")}},
		{name: "two slow_downs", tokens: []rep{bad("slow_down"), bad("slow_down"), ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), tok("15s"), tok("30s"), who("30s")}},
		{name: "network error", tokens: []rep{{err: errors.New("boom")}, ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), tok("15s"), who("15s")}},
		{name: "429", tokens: []rep{status(429, `{"error":"temporary_unavailable"}`), ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), tok("15s"), who("15s")}},
		{name: "500", tokens: []rep{status(500, `{"error":"server_error"}`), ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), tok("15s"), who("15s")}},
		{name: "502 page", tokens: []rep{status(502, "<html>"), ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), tok("15s"), who("15s")}},
		{name: "default interval", authorize: ok(authWith(`"expires_in":600`)), tokens: []rep{bad("authorization_pending"), ok(tokenOK)},
			wantOut: loggedInAcc, wantStored: newKey, wantReqs: []string{authR, tok("5s"), tok("10s"), who("10s")}},
		{name: "server interval", authorize: ok(authWith(`"expires_in":600,"interval":2`)), tokens: []rep{bad("authorization_pending"), ok(tokenOK)},
			wantOut: loggedInAcc, wantStored: newKey, wantReqs: []string{authR, tok("2s"), tok("4s"), who("4s")}},
		{name: "browser cannot open", openErr: errors.New("no browser"), tokens: []rep{ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), who("5s")}},
		{name: "no opener", noOpener: true, tokens: []rep{ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), who("5s")}},

		// Ends with nothing stored; the old key stays and is not revoked.
		{name: "denied", old: ptr(oldKey), tokens: []rep{bad("authorization_pending"), bad("access_denied")}, wantOut: waiting, wantStored: oldKey,
			wantErr: "access_denied: the login was denied", wantReqs: []string{authR, tok("5s"), tok("10s")}},
		{name: "expired by the server", old: ptr(oldKey), tokens: []rep{bad("expired_token")}, wantOut: waiting, wantStored: oldKey,
			wantErr: `expired_token: the login expired, run "griklabs login" again`, wantReqs: []string{authR, tok("5s")}},
		{name: "expired locally", old: ptr(oldKey), authorize: ok(authWith(`"expires_in":12,"interval":5`)), tokens: []rep{bad("authorization_pending")}, wantOut: waiting, wantStored: oldKey,
			wantErr: `expired_token: the login expired, run "griklabs login" again`, wantReqs: []string{authR, tok("5s"), tok("10s")}},
		{name: "expires before the first poll", old: ptr(oldKey), authorize: ok(authWith(`"expires_in":3,"interval":5`)), tokens: []rep{ok(tokenOK)}, wantOut: waiting, wantStored: oldKey,
			wantErr: `expired_token: the login expired, run "griklabs login" again`, wantReqs: []string{authR}},
		{name: "unknown code", old: ptr(oldKey), tokens: []rep{bad("unsupported_thing")}, wantOut: waiting, wantStored: oldKey,
			wantErr: "unsupported_thing", wantReqs: []string{authR, tok("5s")}},
		{name: "code that is not a code", old: ptr(oldKey), tokens: []rep{bad("dev-code-secret")}, wantOut: waiting, wantStored: oldKey,
			wantErr: "id.griklabs.com returned 400 Bad Request", wantReqs: []string{authR, tok("5s")}},
		{name: "nested error object", old: ptr(oldKey), tokens: []rep{status(400, `{"error":{"code":"x"}}`)}, wantOut: waiting, wantStored: oldKey,
			wantErr: "id.griklabs.com returned 400 Bad Request", wantReqs: []string{authR, tok("5s")}},
		{name: "malformed reply", old: ptr(oldKey), tokens: []rep{ok("not json")}, wantOut: waiting, wantStored: oldKey,
			wantErr: "unexpected response from id.griklabs.com", wantReqs: []string{authR, tok("5s")}},
		{name: "no access token", old: ptr(oldKey), tokens: []rep{ok(`{"token_type":"Bearer"}`)}, wantOut: waiting, wantStored: oldKey,
			wantErr: "unexpected response from id.griklabs.com", wantReqs: []string{authR, tok("5s")}},
		{name: "bad key", old: ptr(oldKey), tokens: []rep{ok(`{"access_token":"sk_other"}`)}, wantOut: waiting, wantStored: oldKey,
			wantErr: "unexpected response from id.griklabs.com", wantReqs: []string{authR, tok("5s")}},
		{name: "key with escape", old: ptr(oldKey), tokens: []rep{ok(`{"access_token":"gk_a\u001b[2J"}`)}, wantOut: waiting, wantStored: oldKey,
			wantErr: "unexpected response from id.griklabs.com", wantReqs: []string{authR, tok("5s")}},
		{name: "bad verification url", old: ptr(oldKey), authorize: ok(strings.Replace(authBody, "https://portal.example/device\"", "http://portal.example/device\"", 1)),
			wantStored: oldKey, wantErr: "unexpected response from id.griklabs.com", wantReqs: []string{authR}},
		{name: "authorize 400", old: ptr(oldKey), authorize: bad("invalid_client"), wantStored: oldKey, wantErr: "invalid_client", wantReqs: []string{authR}},
		{name: "authorize 429 is not retried", old: ptr(oldKey), authorize: status(429, `{"error":"temporary_unavailable"}`), wantStored: oldKey,
			wantErr: "temporary_unavailable", wantReqs: []string{authR}},
		{name: "authorize 500 is not retried", old: ptr(oldKey), authorize: status(500, `{"error":"server_error"}`), wantStored: oldKey,
			wantErr: "server_error", wantReqs: []string{authR}},
		{name: "authorize unreachable", old: ptr(oldKey), authorize: rep{err: errors.New("boom")}, wantStored: oldKey,
			wantErr: "cannot reach id.griklabs.com: boom", wantReqs: []string{authR}},
		{name: "authorize malformed", old: ptr(oldKey), authorize: ok(`{}`), wantStored: oldKey,
			wantErr: "unexpected response from id.griklabs.com", wantReqs: []string{authR}},

		// Interrupts.
		{name: "interrupt during authorize", old: ptr(oldKey), cancel: "authorize", wantStored: oldKey, wantErr: "login interrupted", wantReqs: []string{authR}},
		{name: "interrupt during the wait", old: ptr(oldKey), cancel: "wait", tokens: []rep{bad("authorization_pending")}, wantOut: waiting, wantStored: oldKey,
			wantErr: "login interrupted", wantReqs: []string{authR, tok("5s")}},
		{name: "interrupt, poll brings a key", old: ptr(oldKey), cancel: "token", tokens: []rep{ok(tokenOK)}, wantOut: waiting, wantStored: oldKey,
			wantErr: "login interrupted", wantReqs: []string{authR, tok("5s"), rev("5s", newKey)}},
		{name: "interrupt, key cannot be revoked", old: ptr(oldKey), cancel: "token", tokens: []rep{ok(tokenOK)}, revokeNew: status(500, "x"), wantOut: waiting, wantStored: oldKey,
			wantErr: "login interrupted, and the new key could not be revoked: revoke it in your account", wantReqs: []string{authR, tok("5s"), rev("5s", newKey)}},
		{name: "interrupt, poll pending", old: ptr(oldKey), cancel: "token", tokens: []rep{bad("authorization_pending")}, wantOut: waiting, wantStored: oldKey,
			wantErr: "login interrupted", wantReqs: []string{authR, tok("5s")}},
		{name: "interrupt, poll denied", old: ptr(oldKey), cancel: "token", tokens: []rep{bad("access_denied")}, wantOut: waiting, wantStored: oldKey,
			wantErr: "login interrupted", wantReqs: []string{authR, tok("5s")}},
		{name: "interrupt, poll fails", old: ptr(oldKey), cancel: "token", tokens: []rep{{err: errors.New("boom")}}, wantOut: waiting, wantStored: oldKey,
			wantErr: "login interrupted", wantReqs: []string{authR, tok("5s")}},
		{name: "interrupt, poll brings a bad key", old: ptr(oldKey), cancel: "token", tokens: []rep{ok(`{"access_token":"x"}`)}, wantOut: waiting, wantStored: oldKey,
			wantErr: "login interrupted", wantReqs: []string{authR, tok("5s")}},

		// A second login.
		{name: "second login", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), rev("5s", oldKey), who("5s")}, wantEvents: []string{"set " + newKey}},
		{name: "old revocation fails", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, revokeOld: status(500, "oops"), wantOut: loggedInAcc, wantStored: newKey,
			wantWarn: "griklabs: warning: the previous key was not revoked: id.griklabs.com returned 500 Internal Server Error\n",
			wantReqs: []string{authR, tok("5s"), rev("5s", oldKey), who("5s")}},
		{name: "old revocation transport error", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, revokeOld: rep{err: errors.New("down " + oldKey + " " + newKey)}, wantOut: loggedInAcc, wantStored: newKey,
			wantWarn: "griklabs: warning: the previous key was not revoked: cannot reach id.griklabs.com: down [redacted] [redacted]\n",
			wantReqs: []string{authR, tok("5s"), rev("5s", oldKey), who("5s")}},
		{name: "old revocation echoes both keys", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, revokeOld: status(400, `{"error":{"code":"bad","message":"`+oldKey+` `+newKey+`"}}`), wantOut: loggedInAcc, wantStored: newKey,
			wantWarn: "griklabs: warning: the previous key was not revoked: bad: [redacted] [redacted]\n",
			wantReqs: []string{authR, tok("5s"), rev("5s", oldKey), who("5s")}},
		{name: "old key already dead", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, revokeOld: status(401, apiDead), wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), rev("5s", oldKey), who("5s")}},
		{name: "foreign 401 warns", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, revokeOld: status(401, "<html>"), wantOut: loggedInAcc, wantStored: newKey,
			wantWarn: "griklabs: warning: the previous key was not revoked: id.griklabs.com returned 401 Unauthorized\n",
			wantReqs: []string{authR, tok("5s"), rev("5s", oldKey), who("5s")}},
		{name: "unusable old key", old: ptr("gk_bad\x1b"), tokens: []rep{ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), who("5s")}},
		{name: "empty old key", old: ptr(""), tokens: []rep{ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), who("5s")}},
		{name: "same key", old: ptr(newKey), tokens: []rep{ok(tokenOK)}, wantOut: loggedInAcc, wantStored: newKey,
			wantReqs: []string{authR, tok("5s"), who("5s")}},

		// Storing fails.
		{name: "store fails, old restored", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, setErr: keychain.ErrUnavailable, wantOut: waiting, wantStored: oldKey,
			wantErr:    "the new key could not be stored and was revoked: check the system keychain",
			wantReqs:   []string{authR, tok("5s"), rev("5s", newKey)},
			wantEvents: []string{"set-fail", "set " + oldKey}},
		{name: "store fails, nothing before", tokens: []rep{ok(tokenOK)}, setErr: keychain.ErrUnavailable, wantOut: waiting,
			wantErr:    "the new key could not be stored and was revoked: check the system keychain",
			wantReqs:   []string{authR, tok("5s"), rev("5s", newKey)},
			wantEvents: []string{"set-fail", "delete"}},
		{name: "store fails, unusable old", old: ptr("gk_bad\x1b"), tokens: []rep{ok(tokenOK)}, setErr: keychain.ErrUnavailable, wantOut: waiting,
			wantErr:    "the new key could not be stored and was revoked: check the system keychain",
			wantReqs:   []string{authR, tok("5s"), rev("5s", newKey)},
			wantEvents: []string{"set-fail", "delete"}},
		{name: "store and revoke fail", old: ptr(oldKey), tokens: []rep{ok(tokenOK)}, setErr: keychain.ErrUnavailable, revokeNew: status(500, "x"), wantOut: waiting, wantStored: oldKey,
			wantErr:  "the new key could not be stored or revoked: revoke it in your account",
			wantReqs: []string{authR, tok("5s"), rev("5s", newKey)}},

		// whoami fails after storing.
		{name: "whoami fails", tokens: []rep{ok(tokenOK)}, whoami: status(500, "x"), wantOut: loggedIn, wantStored: newKey,
			wantWarn: "griklabs: warning: cannot show the account: id.griklabs.com returned 500 Internal Server Error\n",
			wantReqs: []string{authR, tok("5s"), who("5s")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := play(t, tt)
			check(t, tt, r)
		})
	}
}

func TestLoginSendsNothing(t *testing.T) {
	const envSet = "GRIKLABS_API_KEY is set, so nothing was logged in: unset it and try again"
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		chkErr  error
		getErr  error
		wantErr string
		wantOut string
	}{
		{name: "env key", env: map[string]string{"GRIKLABS_API_KEY": newKey}, wantErr: envSet},
		{name: "padded env key", env: map[string]string{"GRIKLABS_API_KEY": "  " + newKey + "\n"}, wantErr: envSet},
		{name: "malformed env key", env: map[string]string{"GRIKLABS_API_KEY": "gk_bad\x1b_key"}, wantErr: envSet},
		{name: "keychain check fails", chkErr: keychain.ErrUnavailable, wantErr: keychain.ErrUnavailable.Error()},
		{name: "keychain read fails", getErr: keychain.ErrUnavailable, wantErr: keychain.ErrUnavailable.Error()},
		{name: "unknown flag", args: []string{"--nope"}, wantErr: `invalid option (run "griklabs login -h")`},
		{name: "extra argument", args: []string{newKey}, wantErr: "login takes no arguments"},
		{name: "bad domain", args: []string{"--domain", "https://x.test"}, wantErr: "invalid domain: want a bare host name such as griklabs.com"},
		{name: "help", args: []string{"-h"}, wantOut: "Usage: griklabs login [--domain host]\n  --domain string\n    \tservice domain (default: GRIKLABS_DOMAIN, or griklabs.com)\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ks := newFakeKeys()
			ks.chkErr, ks.getErr = tt.chkErr, tt.getErr
			var reqs []*http.Request
			var out, errOut bytes.Buffer
			opened := false
			a := &app{out: &out, errOut: &errOut, getenv: env(tt.env), http: stub(200, "", &reqs), keys: ks,
				openURL: func(string) error { opened = true; return nil }}
			err := a.run(append([]string{"login"}, tt.args...))
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if len(reqs) != 0 || opened || out.String() != tt.wantOut || errOut.Len() != 0 {
				t.Errorf("requests %d, opened %v, output %q, warnings %q", len(reqs), opened, out.String(), errOut.String())
			}
			for _, c := range ks.calls {
				if strings.HasPrefix(c, "set") || strings.HasPrefix(c, "delete") {
					t.Errorf("keychain call %q", c)
				}
			}
			assertNoKey(t, out.String(), err)
		})
	}
}

func TestLoginOpensTheCompleteURL(t *testing.T) {
	for _, tt := range []struct{ name, auth, want string }{
		{"complete", authBody, "https://portal.example/device?c=BCDF-GHJK"},
		{"absent", authWith(`"expires_in":600`), "https://portal.example/device"},
		{"invalid", authWith(`"verification_uri_complete":"http://portal.example/x","expires_in":600`), "https://portal.example/device"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := play(t, scenario{authorize: ok(tt.auth), tokens: []rep{ok(tokenOK)}})
			if !reflect.DeepEqual(r.opened, []string{tt.want}) {
				t.Errorf("opened %q, want %q", r.opened, tt.want)
			}
		})
	}
}

func TestLoginUserCodeCleaned(t *testing.T) {
	body := strings.Replace(authBody, "BCDF-GHJK", `\u001b[2JBCDF-GHJK`, 1)
	r := play(t, scenario{authorize: ok(body), tokens: []rep{ok(tokenOK)}})
	if !strings.Contains(r.out, "enter the code [2JBCDF-GHJK\n") {
		t.Errorf("output = %q", r.out)
	}
}
