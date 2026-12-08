package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testID = "11111111-1111-4111-8111-111111111111"

func TestValidID(t *testing.T) {
	for _, s := range []string{testID, "AAAAAAAA-aaaa-4aaa-8aaa-aaaaaaaaaaaa"} {
		if !ValidID(s) {
			t.Errorf("%q is refused", s)
		}
	}
	for _, s := range []string{"", "..", testKey, testID + "/runs", testID + " ", "1111111111114111811111111111111111", "1111111g-1111-4111-8111-111111111111",
		"11111111_1111-4111-8111-111111111111", "11111111-1111-4111-8111-11111111111", "../../v1/keys"} {
		if ValidID(s) {
			t.Errorf("%q is accepted", s)
		}
	}
}

func TestCronRefusesBadID(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent a request") }))
	defer srv.Close()
	c := newClient(srv)
	ctx := context.Background()
	_, e1 := c.Job(ctx, testKey)
	_, e2 := c.SetJobEnabled(ctx, "..", true)
	_, e3 := c.Runs(ctx, "", 0)
	_, e4 := c.Run(ctx, testID+"/x")
	for _, err := range []error{e1, e2, e3, e4} {
		if !errors.Is(err, ErrInvalidID) || strings.Contains(err.Error(), testKey) {
			t.Errorf("err = %v", err)
		}
	}
}

func TestSetJobEnabledSendsOnlyEnabled(t *testing.T) {
	var method, path, body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{"id":"` + testID + `","enabled":false,"created_at":"2026-01-02T00:00:00Z"}`))
	}))
	defer srv.Close()
	j, err := newClient(srv).SetJobEnabled(context.Background(), testID, false)
	if err != nil || j.Enabled || method != "PATCH" || path != "/v1/jobs/"+testID || body != `{"enabled":false}` {
		t.Errorf("job %+v, err %v, %s %s %s", j, err, method, path, body)
	}
}

func TestCronCleansText(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"` + testID + `","attempts":[{"attempt_no":1,"error":"a\nb\tc\u001b ` + testKey + `"}],"created_at":"2026-01-02T00:00:00Z"}`))
	}))
	defer srv.Close()
	r, err := newClient(srv).Run(context.Background(), testID)
	if err != nil || r.Attempts[0].Error == nil || *r.Attempts[0].Error != "a\nb\tc [redacted]" {
		t.Errorf("run %+v, err %v", r, err)
	}
}
