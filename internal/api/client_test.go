package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "gk_test_fake"

func newClient(srv *httptest.Server) *Client {
	// httptest routes example.com and its subdomains to the server.
	return &Client{HTTP: srv.Client(), Domain: "example.com", Key: testKey, UserAgent: "griklabs-cli/test (x/y)"}
}

func TestParseDomain(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{in: "griklabs.com", want: "griklabs.com"},
		{in: "Staging-1.Example.COM", want: "staging-1.example.com"},
		{in: "localhost", want: "localhost"},
		{in: "", wantErr: true},
		{in: "https://griklabs.com", wantErr: true},
		{in: "griklabs.com:8443", wantErr: true},
		{in: "griklabs.com/path", wantErr: true},
		{in: "user@griklabs.com", wantErr: true},
		{in: "griklabs.com ", wantErr: true},
		{in: ".griklabs.com", wantErr: true},
		{in: "griklabs..com", wantErr: true},
		{in: "gk_test_fake", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseDomain(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("got %q, %v; want %q, err %v", got, err, tt.want, tt.wantErr)
			}
			if err != nil && tt.in != "" && strings.Contains(err.Error(), tt.in) {
				t.Errorf("error %q echoes the value", err)
			}
		})
	}
}

func TestWhoami(t *testing.T) {
	tests := []struct {
		name string
		body string
		want Whoami
	}{
		{name: "named", body: `{"account":{"id":"a1","display_name":"Ada"},"plan_code":"free","key":{"id":"k1","name":"CLI"}}`,
			want: Whoami{Account: acct("a1", "Ada"), PlanCode: "free", Key: key("k1", "CLI")}},
		{name: "null name", body: `{"account":{"id":"a1","display_name":null},"plan_code":"free","key":{"id":"k1","name":"CLI"}}`,
			want: Whoami{Account: acct("a1", ""), PlanCode: "free", Key: key("k1", "CLI")}},
		{name: "escapes removed", body: `{"account":{"id":"a1","display_name":"A\u001b[31mda"},"plan_code":"free","key":{"id":"k1","name":"C\u0007L\nI"}}`,
			want: Whoami{Account: acct("a1", "A[31mda"), PlanCode: "free", Key: key("k1", "CLI")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got *http.Request
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			w, err := newClient(srv).Whoami(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if *w != tt.want {
				t.Errorf("got %+v, want %+v", *w, tt.want)
			}
			if got.Method != "GET" || got.URL.Path != "/v1/whoami" || got.Host != "id.example.com" {
				t.Errorf("request = %s %s host %s", got.Method, got.URL.Path, got.Host)
			}
			if got.TLS == nil {
				t.Error("request was not HTTPS")
			}
			if h := got.Header.Get("Authorization"); h != "Bearer "+testKey {
				t.Errorf("Authorization = %q", h)
			}
			if h := got.Header.Get("User-Agent"); h != "griklabs-cli/test (x/y)" {
				t.Errorf("User-Agent = %q", h)
			}
			if h := got.Header.Get("Accept"); h != "application/json" {
				t.Errorf("Accept = %q", h)
			}
		})
	}
}

func acct(id, name string) (a struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}) {
	a.ID, a.DisplayName = id, name
	return a
}

func key(id, name string) (k struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}) {
	k.ID, k.Name = id, name
	return k
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{name: "401", status: 401, body: `{"error":{"code":"unauthorized","message":"authentication required"}}`, want: "unauthorized: authentication required"},
		{name: "429", status: 429, body: `{"error":{"code":"rate_limited","message":"slow down"}}`, want: "rate_limited: slow down"},
		{name: "code only", status: 403, body: `{"error":{"code":"forbidden"}}`, want: "forbidden"},
		{name: "non-JSON", status: 502, body: `<html>Bad gateway</html>`, want: "id.example.com returned 502 Bad Gateway"},
		{name: "empty code", status: 500, body: `{"error":{"code":"","message":"x"}}`, want: "id.example.com returned 500 Internal Server Error"},
		{name: "echoed key", status: 400, body: `{"error":{"code":"bad","message":"key ` + testKey + ` rejected"}}`, want: "bad: key [redacted] rejected"},
		{name: "split key", status: 400, body: `{"error":{"code":"bad","message":"gk_te\u001bst_fake"}}`, want: "bad: [redacted]"},
		{name: "escapes", status: 400, body: `{"error":{"code":"bad","message":"\u001b[2Jhi\r\n"}}`, want: "bad: [2Jhi"},
		{name: "bad JSON on success", status: 200, body: `{"account":`, want: "unexpected response from id.example.com"},
		{name: "no account id", status: 200, body: `{"account":{"display_name":"Ada"}}`, want: "unexpected response from id.example.com"},
		{name: "quoting decoder", status: 200, body: `{"account":"` + testKey + `"}`, want: "unexpected response from id.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			_, err := newClient(srv).Whoami(context.Background())
			if err == nil || err.Error() != tt.want {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if strings.Contains(err.Error(), testKey) {
				t.Error("error contains the key")
			}
		})
	}
}

func TestErrorType(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"m"}}`))
	}))
	defer srv.Close()
	_, err := newClient(srv).Whoami(context.Background())
	var e *Error
	if !errors.As(err, &e) || e.Status != 401 || e.Code != "unauthorized" {
		t.Fatalf("err = %#v", err)
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	var hits int
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer target.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	c := newClient(srv)
	orig := c.HTTP.CheckRedirect
	_, err := c.Whoami(context.Background())
	if err == nil || err.Error() != "id.example.com returned 302 Found" {
		t.Fatalf("err = %v", err)
	}
	if hits != 0 {
		t.Error("redirect target received a request")
	}
	if (orig == nil) != (c.HTTP.CheckRedirect == nil) {
		t.Error("caller's http.Client was modified")
	}
}

func TestTimeout(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-done }))
	defer srv.Close()
	defer close(done)
	c := newClient(srv)
	hc := *c.HTTP
	hc.Timeout = 50 * time.Millisecond
	c.HTTP = &hc
	_, err := c.Whoami(context.Background())
	if err == nil || err.Error() != "request to id.example.com timed out" {
		t.Fatalf("err = %v", err)
	}
}

func TestConnectionFailure(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	c := newClient(srv)
	srv.Close()
	_, err := c.Whoami(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "cannot reach id.example.com: ") || strings.HasSuffix(err.Error(), ": ") {
		t.Fatalf("err = %v", err)
	}
}

func TestInvalidDomainSendsNothing(t *testing.T) {
	c := &Client{HTTP: &http.Client{Transport: failTransport{t}}, Domain: "evil.test/x", Key: testKey}
	if _, err := c.Whoami(context.Background()); err == nil {
		t.Fatal("want error")
	}
}

type failTransport struct{ t *testing.T }

func (f failTransport) RoundTrip(*http.Request) (*http.Response, error) {
	f.t.Error("request sent")
	return nil, errors.New("no")
}

func TestTransportErrorCleaned(t *testing.T) {
	c := &Client{Domain: "example.com", Key: testKey, HTTP: &http.Client{Transport: errTransport{errors.New("dial " + testKey + "\x1b[2J failed")}}}
	_, err := c.Whoami(context.Background())
	want := "cannot reach id.example.com: dial [redacted][2J failed"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

type errTransport struct{ err error }

func (e errTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, e.err }

func TestRevokeSelf(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
	}{
		{"200 with body", 200, `{"ok":true}`},
		{"200 not JSON", 200, `not json`},
		{"204", 204, ``},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got *http.Request
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			if err := newClient(srv).RevokeSelf(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got.Method != "POST" || got.URL.Path != "/v1/keys/self/revoke" || !strings.HasPrefix(got.Host, "id.") {
				t.Errorf("request = %s %s %s", got.Method, got.Host, got.URL.Path)
			}
			if got.Header.Get("Authorization") != "Bearer "+testKey {
				t.Error("missing key")
			}
		})
	}
}

func TestRevokeSelfError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"no"}}`))
	}))
	defer srv.Close()
	err := newClient(srv).RevokeSelf(context.Background())
	var ae *Error
	if !errors.As(err, &ae) || ae.Status != 401 {
		t.Errorf("err = %v, want *Error 401", err)
	}
}
