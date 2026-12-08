package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	devCode = "dev-code-secret"
	authOK  = `{"device_code":"dev-code-secret","user_code":"BCDF-GHJK","verification_uri":"https://portal.example/device","verification_uri_complete":"https://portal.example/device?c=BCDF-GHJK","expires_in":600,"interval":5}`
)

// deviceServer answers every request with status and body and records the last.
func deviceServer(t *testing.T, status int, body string) (*Client, *http.Request, *url.Values) {
	t.Helper()
	var got http.Request
	var form url.Values
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = *r
		_ = r.ParseForm()
		form = r.PostForm
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c := newClient(srv)
	c.Key = "" // device calls send no key
	return c, &got, &form
}

func TestDeviceAuthorize(t *testing.T) {
	c, req, form := deviceServer(t, 200, authOK)
	before := time.Now()
	a, err := c.DeviceAuthorize(context.Background(), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	want := &DeviceAuth{DeviceCode: devCode, UserCode: "BCDF-GHJK", VerificationURI: "https://portal.example/device",
		VerificationURIComplete: "https://portal.example/device?c=BCDF-GHJK", ExpiresIn: 600 * time.Second, Interval: 5 * time.Second, Issued: a.Issued}
	if !reflect.DeepEqual(a, want) || a.Issued.Before(before) {
		t.Errorf("got %+v, want %+v", a, want)
	}
	if req.Method != "POST" || req.URL.Path != "/v1/device/authorize" || req.URL.RawQuery != "" || req.Host != "id.example.com" {
		t.Errorf("request = %s %s?%s on %s", req.Method, req.URL.Path, req.URL.RawQuery, req.Host)
	}
	if req.Header.Get("Authorization") != "" || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		t.Errorf("headers = %v", req.Header)
	}
	if !reflect.DeepEqual(*form, url.Values{"client_id": {"griklabs-cli"}, "host": {"laptop"}}) {
		t.Errorf("form = %v", *form)
	}
}

func TestDeviceAuthorizeNoHost(t *testing.T) {
	c, _, form := deviceServer(t, 200, authOK)
	if _, err := c.DeviceAuthorize(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*form, url.Values{"client_id": {"griklabs-cli"}}) {
		t.Errorf("form = %v", *form)
	}
}

func TestDeviceAuthorizeValues(t *testing.T) {
	tests := []struct {
		name         string
		body         string
		wantComplete string
		wantUser     string
		wantExpires  time.Duration
		wantInterval time.Duration
	}{
		{"defaults", `{"device_code":"d","user_code":"U","verification_uri":"https://p.example/d","expires_in":60}`, "", "U", time.Minute, 5 * time.Second},
		{"zero interval", `{"device_code":"d","user_code":"U","verification_uri":"https://p.example/d","expires_in":60,"interval":0}`, "", "U", time.Minute, 5 * time.Second},
		{"capped", `{"device_code":"d","user_code":"U","verification_uri":"https://p.example/d","expires_in":99999999999,"interval":9999999999}`, "", "U", time.Hour, time.Hour},
		{"user code cleaned", `{"device_code":"d","user_code":"\u001b[2JU\u0007","verification_uri":"https://p.example/d","expires_in":60}`, "", "[2JU", time.Minute, 5 * time.Second},
		{"http complete dropped", `{"device_code":"d","user_code":"U","verification_uri":"https://p.example/d","verification_uri_complete":"http://p.example/d","expires_in":60}`, "", "U", time.Minute, 5 * time.Second},
		{"user info complete dropped", `{"device_code":"d","user_code":"U","verification_uri":"https://p.example/d","verification_uri_complete":"https://a:b@p.example/d","expires_in":60}`, "", "U", time.Minute, 5 * time.Second},
		{"space complete dropped", `{"device_code":"d","user_code":"U","verification_uri":"https://p.example/d","verification_uri_complete":"https://p.example/d x","expires_in":60}`, "", "U", time.Minute, 5 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _ := deviceServer(t, 200, tt.body)
			a, err := c.DeviceAuthorize(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			if a.VerificationURIComplete != tt.wantComplete || a.UserCode != tt.wantUser || a.ExpiresIn != tt.wantExpires || a.Interval != tt.wantInterval {
				t.Errorf("got %+v", a)
			}
		})
	}
}

func TestDeviceAuthorizeInvalid(t *testing.T) {
	const pre = `{"device_code":"d","user_code":"U","verification_uri":`
	for name, body := range map[string]string{
		"not json":                `nope`,
		"no device code":          `{"user_code":"U","verification_uri":"https://p.example/d","expires_in":60}`,
		"no user code":            `{"device_code":"d","verification_uri":"https://p.example/d","expires_in":60}`,
		"user code only controls": `{"device_code":"d","user_code":"\u001b","verification_uri":"https://p.example/d","expires_in":60}`,
		"no expiry":               pre + `"https://p.example/d"}`,
		"zero expiry":             pre + `"https://p.example/d","expires_in":0}`,
		"negative expiry":         pre + `"https://p.example/d","expires_in":-5}`,
		"fractional expiry":       pre + `"https://p.example/d","expires_in":1.5}`,
		"no uri":                  `{"device_code":"d","user_code":"U","expires_in":60}`,
		"http uri":                pre + `"http://p.example/d","expires_in":60}`,
		"other scheme":            pre + `"javascript:alert(1)","expires_in":60}`,
		"no host":                 pre + `"https:///d","expires_in":60}`,
		"user info":               pre + `"https://a@p.example/d","expires_in":60}`,
		"non ascii":               pre + `"https://p.example/é","expires_in":60}`,
		"escape":                  pre + `"https://p.example/\u001b[2J","expires_in":60}`,
		"space":                   pre + `"https://p.example/a b","expires_in":60}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _, _ := deviceServer(t, 200, body)
			_, err := c.DeviceAuthorize(context.Background(), "")
			if err == nil || err.Error() != "unexpected response from id.example.com" || IsTemporary(err) {
				t.Errorf("err = %v, temporary %v", err, IsTemporary(err))
			}
		})
	}
}

func TestDeviceToken(t *testing.T) {
	c, req, form := deviceServer(t, 200, `{"access_token":"gk_new","token_type":"Bearer"}`)
	k, err := c.DeviceToken(context.Background(), devCode)
	if err != nil || k != "gk_new" {
		t.Fatalf("got %q, %v", k, err)
	}
	if req.Method != "POST" || req.URL.Path != "/v1/device/token" || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "" {
		t.Errorf("request = %s %s?%s, auth %q", req.Method, req.URL.Path, req.URL.RawQuery, req.Header.Get("Authorization"))
	}
	want := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {"griklabs-cli"}, "device_code": {devCode}}
	if !reflect.DeepEqual(*form, want) {
		t.Errorf("form = %v", *form)
	}
}

func TestDeviceTokenErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		want      string
		temporary bool
	}{
		{"pending", 400, `{"error":"authorization_pending"}`, "authorization_pending", false},
		{"slow down", 400, `{"error":"slow_down"}`, "slow_down", false},
		{"denied", 400, `{"error":"access_denied"}`, "access_denied: the login was denied", false},
		{"expired", 400, `{"error":"expired_token"}`, `expired_token: the login expired, run "griklabs login" again`, false},
		{"unknown code", 400, `{"error":"brand_new"}`, "brand_new", false},
		{"429", 429, `{"error":"temporary_unavailable"}`, "temporary_unavailable", true},
		{"500", 500, `{"error":"server_error"}`, "server_error", true},
		{"echoed device code", 400, `{"error":"` + devCode + `"}`, "id.example.com returned 400 Bad Request", false},
		{"upper case", 400, `{"error":"Access_Denied"}`, "id.example.com returned 400 Bad Request", false},
		{"empty code", 400, `{"error":""}`, "id.example.com returned 400 Bad Request", false},
		{"object error", 400, `{"error":{"code":"x","message":"y"}}`, "id.example.com returned 400 Bad Request", false},
		{"html 502", 502, `<html>` + devCode, "id.example.com returned 502 Bad Gateway", true},
		{"html 429", 429, `x`, "id.example.com returned 429 Too Many Requests", true},
		{"html 404", 404, `x`, "id.example.com returned 404 Not Found", false},
		{"redirect", 302, ``, "id.example.com returned 302 Found", false},
		{"2xx without key", 200, `{"token_type":"Bearer"}`, "unexpected response from id.example.com", false},
		{"2xx not json", 200, `x`, "unexpected response from id.example.com", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _ := deviceServer(t, tt.status, tt.body)
			_, err := c.DeviceToken(context.Background(), devCode)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if IsTemporary(err) != tt.temporary || IsTemporary(fmt.Errorf("wrapped: %w", err)) != tt.temporary {
				t.Errorf("temporary = %v, want %v", IsTemporary(err), tt.temporary)
			}
			if strings.Contains(err.Error(), devCode) {
				t.Error("error shows the device code")
			}
		})
	}
}

func TestDeviceErrorType(t *testing.T) {
	c, _, _ := deviceServer(t, 400, `{"error":"slow_down"}`)
	_, err := c.DeviceToken(context.Background(), devCode)
	var ae *Error
	if !errors.As(fmt.Errorf("wrapped: %w", err), &ae) || ae.Status != 400 || ae.Code != "slow_down" {
		t.Fatalf("err = %#v", err)
	}
}

func TestDeviceTransportErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"timeout", context.DeadlineExceeded, "request to id.example.com timed out"},
		{"connection", errors.New("refused " + devCode), "cannot reach id.example.com: refused [redacted]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{Domain: "example.com", HTTP: &http.Client{Transport: errTransport{tt.err}}}
			_, err := c.DeviceToken(context.Background(), devCode)
			if err == nil || err.Error() != tt.want || !IsTemporary(err) || !IsTemporary(fmt.Errorf("w: %w", err)) {
				t.Fatalf("err = %v, temporary %v", err, IsTemporary(err))
			}
		})
	}
}

func TestDeviceInvalidDomainSendsNothing(t *testing.T) {
	c := &Client{HTTP: &http.Client{Transport: failTransport{t}}, Domain: "evil.test/x"}
	if _, err := c.DeviceAuthorize(context.Background(), ""); err == nil || IsTemporary(err) {
		t.Errorf("err = %v", err)
	}
	if _, err := c.DeviceToken(context.Background(), devCode); err == nil {
		t.Error("want error")
	}
}

func TestIsTemporary(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain", errors.New("x"), false},
		{"429", &Error{Status: 429, Code: "x"}, true},
		{"500", &Error{Status: 500, Code: "x"}, true},
		{"503 wrapped", fmt.Errorf("w: %w", &Error{Status: 503, Code: "x"}), true},
		{"400", &Error{Status: 400, Code: "x"}, false},
		{"401", &Error{Status: 401, Code: "x"}, false},
	} {
		if got := IsTemporary(tt.err); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

func TestDoUnchangedSendsKey(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("Content-Type") != "" {
			t.Errorf("headers = %v", r.Header)
		}
	}))
	defer srv.Close()
	if err := newClient(srv).RevokeSelf(context.Background()); err != nil {
		t.Fatal(err)
	}
}
