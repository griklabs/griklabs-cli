package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRelayRefusesBadInput(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent a request") }))
	defer srv.Close()
	c := newClient(srv)
	ctx := context.Background()
	_, e1 := c.RelayMessage(ctx, testKey)
	_, e2 := c.RelayMessage(ctx, "..")
	for _, err := range []error{e1, e2} {
		if !errors.Is(err, ErrInvalidID) || strings.Contains(err.Error(), testKey) {
			t.Errorf("err = %v", err)
		}
	}
	for _, mode := range []string{"", "Live", "TEST", "live ", testKey} {
		_, err := c.SendRelayMessage(ctx, NewRelayMessage{From: "a@example.com", To: []string{"b@example.com"}, Mode: mode})
		if !errors.Is(err, ErrInvalidMode) || strings.Contains(err.Error(), testKey) {
			t.Errorf("mode %q: err = %v", mode, err)
		}
	}
}

func TestSendRelayMessageBody(t *testing.T) {
	var method, host, path, key, body string
	var keys int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, host, path = r.Method, r.Host, r.URL.Path
		key, keys = r.Header.Get("Idempotency-Key"), len(r.Header.Values("Idempotency-Key"))
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"` + testID + `"}`))
	}))
	defer srv.Close()
	c := newClient(srv)
	s, err := c.SendRelayMessage(context.Background(), NewRelayMessage{From: "a@example.com", To: []string{"b@example.com"}, Mode: RelayTest})
	if err != nil || s.ID != testID || s.Mode != "test" || method != "POST" || path != "/v1/messages" || !strings.HasPrefix(host, "relay.") || keys != 0 {
		t.Fatalf("sent %+v, err %v, %s %s %s, %d keys", s, err, method, host, path, keys)
	}
	if body != `{"from":"a@example.com","mode":"test","to":["b@example.com"]}` {
		t.Errorf("body = %s", body)
	}
	k, sub, txt, html, rt := "k-1", "S", "t", "<p>", "r@example.com"
	_, err = c.SendRelayMessage(context.Background(), NewRelayMessage{From: "a@example.com", To: []string{"b@example.com", "c@example.com"},
		Cc: []string{"d@example.com"}, Bcc: []string{}, ReplyTo: &rt, Subject: &sub, Text: &txt, HTML: &html, Mode: RelayLive, IdempotencyKey: &k})
	var got map[string]any
	if err != nil || json.Unmarshal([]byte(body), &got) != nil || key != "k-1" || keys != 1 {
		t.Fatalf("err %v, body %s, key %q", err, body, key)
	}
	want := map[string]any{"from": "a@example.com", "to": []any{"b@example.com", "c@example.com"}, "cc": []any{"d@example.com"},
		"reply_to": rt, "subject": "S", "text": "t", "html": "<p>", "mode": "live"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %s", body)
	}
}

func TestSendRelayMessageBadID(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"id":"x"}`)) }))
	defer srv.Close()
	_, err := newClient(srv).SendRelayMessage(context.Background(), NewRelayMessage{From: "a", To: []string{"b"}, Mode: RelayLive})
	var re *ReplyError
	if !errors.As(err, &re) {
		t.Errorf("err = %v", err)
	}
}

func TestRelayMessageDropsBody(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"` + testID + `","from":"a\u001b@example.com","subject":"s\n` + testKey + `","status":"queued","size_bytes":3,` +
			`"headers":{"X":"secret"},"raw_mime":"c2VjcmV0","body_retained":true,"created_at":"2026-01-02T03:00:00+01:00","deliveries":null}`))
	}))
	defer srv.Close()
	m, err := newClient(srv).RelayMessage(context.Background(), testID)
	if err != nil || m.From != "a@example.com" || m.Subject != "s[redacted]" || m.Deliveries == nil || len(m.Deliveries) != 0 || m.CreatedAt.Hour() != 2 || m.CreatedAt.Location().String() != "UTC" {
		t.Fatalf("message %+v, err %v", m, err)
	}
	b, _ := json.Marshal(m)
	for _, s := range []string{"secret", "headers", "raw_mime", "body", "c2VjcmV0"} {
		if strings.Contains(string(b), s) {
			t.Errorf("json shows %q: %s", s, b)
		}
	}
}

func TestRelayListsNeverNull(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "domains") {
			_, _ = w.Write([]byte(`{"domains":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"messages":[]}`))
	}))
	defer srv.Close()
	c := newClient(srv)
	ms, e1 := c.RelayMessages(context.Background(), 0)
	ds, e2 := c.RelayDomains(context.Background())
	if e1 != nil || e2 != nil || ms == nil || ds == nil {
		t.Errorf("%v %v, err %v %v", ms, ds, e1, e2)
	}
}

func TestRelayMessagesPaging(t *testing.T) {
	var queries []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		next := "null"
		if r.URL.Query().Get("cursor") == "" {
			next = `"c1"`
		}
		_, _ = w.Write([]byte(`{"messages":[{"id":"` + testID + `","created_at":"2026-01-02T00:00:00Z"}],"next_cursor":` + next + `}`))
	}))
	defer srv.Close()
	ms, err := newClient(srv).RelayMessages(context.Background(), 0)
	if err != nil || len(ms) != 2 || strings.Join(queries, "|") != "limit=100|limit=100&cursor=c1" {
		t.Errorf("messages %d, err %v, queries %q", len(ms), err, queries)
	}
}

func TestRelaySandboxRefusesBadID(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent a request") }))
	defer srv.Close()
	for _, id := range []string{testKey, "..", ""} {
		_, err := newClient(srv).RelaySandboxMessage(context.Background(), id)
		if !errors.Is(err, ErrInvalidID) || strings.Contains(err.Error(), testKey) {
			t.Errorf("id %q: err = %v", id, err)
		}
	}
}

func TestRelaySandboxMessageDropsHiddenParts(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"` + testID + `","from":"a","subject":"s","recipients":null,"recipient_count":0,"size_bytes":3,` +
			`"created_at":"2026-01-02T03:00:00+01:00","parsed":true,"text":"a\r\nb\u001b ` + testKey + `","html":"<p>SECRET</p>",` +
			`"headers":[{"name":"X","value":"secret"}],"raw_mime":"c2VjcmV0","attachments":null}`))
	}))
	defer srv.Close()
	m, err := newClient(srv).RelaySandboxMessage(context.Background(), testID)
	if err != nil || !m.HasHTML || m.Text == nil || *m.Text != "a\nb [redacted]" || m.Recipients == nil || m.Attachments == nil ||
		m.CreatedAt.Location().String() != "UTC" {
		t.Fatalf("message %+v, err %v", m, err)
	}
	b, _ := json.Marshal(m)
	for _, s := range []string{"secret", "SECRET", "headers", "raw_mime", "c2VjcmV0"} {
		if strings.Contains(string(b), s) {
			t.Errorf("json shows %q: %s", s, b)
		}
	}
}

func TestRelayDomainRefusesBadID(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent a request") }))
	defer srv.Close()
	for _, id := range []string{testKey, "..", ""} {
		_, err := newClient(srv).RelayDomain(context.Background(), id)
		if !errors.Is(err, ErrInvalidID) || strings.Contains(err.Error(), testKey) {
			t.Errorf("id %q: err = %v", id, err)
		}
	}
}

func TestClaimRelayDomainSendsOneRequest(t *testing.T) {
	var n int
	var body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := newClient(srv).ClaimRelayDomain(context.Background(), "Shop.Example"); err == nil {
		t.Error("no error on a 500")
	}
	if n != 1 || body != `{"domain":"Shop.Example"}` {
		t.Errorf("%d requests, body %q", n, body)
	}
}

func TestRelaySuppressionsRequests(t *testing.T) {
	var got []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI())
		if r.Method == "DELETE" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"suppressions":[{"id":"` + testID + `","address":"a@x.test","reason":"manual","created_at":"2026-01-02T03:00:00+01:00"}]}`))
	}))
	defer srv.Close()
	c := newClient(srv)
	addr := "A+b@x.test"
	list, err := c.RelaySuppressions(context.Background(), &addr, 0)
	if err != nil || len(list) != 1 || list[0].CreatedAt.Location() != time.UTC || list[0].Reason != "manual" {
		t.Errorf("list %+v, err %v", list, err)
	}
	if err := c.RemoveRelaySuppression(context.Background(), testID); err != nil {
		t.Errorf("remove: %v", err)
	}
	want := "GET /v1/suppressions?address=A%2Bb%40x.test&limit=100|DELETE /v1/suppressions/" + testID
	if strings.Join(got, "|") != want {
		t.Errorf("requests = %q, want %q", got, want)
	}
}

func TestRelaySuppressionsRefuseBadID(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent a request") }))
	defer srv.Close()
	for _, id := range []string{"", "..", testKey, testID + "/x"} {
		if err := newClient(srv).RemoveRelaySuppression(context.Background(), id); !errors.Is(err, ErrInvalidID) || strings.Contains(err.Error(), testKey) {
			t.Errorf("id %q: err = %v", id, err)
		}
	}
}

func TestRelaySuppressionsNeverNullAndBadReplies(t *testing.T) {
	reply := func(body string) *Client {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		t.Cleanup(srv.Close)
		return newClient(srv)
	}
	ss, err := reply(`{"suppressions":[]}`).RelaySuppressions(context.Background(), nil, 0)
	if err != nil || ss == nil {
		t.Errorf("empty list = %v, err %v", ss, err)
	}
	for _, body := range []string{`{}`, `{"suppressions":null}`,
		`{"suppressions":[{"address":"a","reason":"manual","created_at":"2026-01-02T03:00:00Z"}]}`,
		`{"suppressions":[{"id":"` + testID + `","address":"a","reason":"manual"}]}`} {
		if _, err := reply(body).RelaySuppressions(context.Background(), nil, 0); err == nil {
			t.Errorf("%s: no error", body)
		}
	}
}
