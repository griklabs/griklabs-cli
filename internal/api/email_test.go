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

func TestCheckEmailRequest(t *testing.T) {
	var method, host, path, ct, auth, body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, host, path, ct, auth = r.Method, r.Host, r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{"normalized":"a@example.com","syntax_valid":true,"spf":false,"dmarc":"p\u001bx","data_version":"v1"}`))
	}))
	defer srv.Close()
	g, err := newClient(srv).CheckEmail(context.Background(), "A+x@Example.com")
	if err != nil || method != "POST" || path != "/v1/check" || !strings.HasPrefix(host, "email.") || ct != "application/json" ||
		auth != "Bearer "+testKey || body != `{"email":"A+x@Example.com"}` {
		t.Fatalf("err %v, %s %s %s %s %s %s", err, method, host, path, ct, auth, body)
	}
	if g.SPF == nil || *g.SPF || g.MXPresent != nil || g.DMARC == nil || *g.DMARC != "px" || g.Domain != nil || !g.SyntaxValid {
		t.Errorf("check %+v", g)
	}
	b, _ := json.Marshal(g)
	for _, k := range []string{"normalized", "domain", "mx_present", "canonical_hash", "allowlisted", "over_cap", "data_version"} {
		if !strings.Contains(string(b), `"`+k+`":`) {
			t.Errorf("json lacks %s: %s", k, b)
		}
	}
}

func TestCheckEmailBadReply(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `x`, `[]`, `{"data_version":""}`, `{"data_version":1}`} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
		g, err := newClient(srv).CheckEmail(context.Background(), "a@example.com")
		srv.Close()
		var re *ReplyError
		if g != nil || !errors.As(err, &re) || !strings.Contains(err.Error(), "email.example.com") {
			t.Errorf("%s: check %+v, err %v", body, g, err)
		}
	}
}

func TestCheckEmailAPIError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"rate_limited"}}`))
	}))
	defer srv.Close()
	_, err := newClient(srv).CheckEmail(context.Background(), "a@example.com")
	var ae *Error
	if !errors.As(err, &ae) || ae.Code != "rate_limited" || ae.Status != 429 {
		t.Errorf("err = %v", err)
	}
}
