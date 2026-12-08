package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/griklabs/griklabs-cli/internal/keychain"
)

// fakeKeys is an in-memory key store; no test touches the real keychain.
type fakeKeys struct {
	m      map[string]string
	calls  []string
	getErr error
	delErr error
	chkErr error
	onDel  func() // runs at the start of Delete
}

func newFakeKeys() *fakeKeys { return &fakeKeys{m: map[string]string{}} }

func (f *fakeKeys) Check() error {
	f.calls = append(f.calls, "check")
	return f.chkErr
}

func (f *fakeKeys) Get(d string) (string, error) {
	f.calls = append(f.calls, "get "+d)
	if f.getErr != nil {
		return "", f.getErr
	}
	k, ok := f.m[d]
	if !ok {
		return "", keychain.ErrNotFound
	}
	return k, nil
}

func (f *fakeKeys) Set(d, k string) error {
	f.calls = append(f.calls, "set "+d)
	f.m[d] = k
	return nil
}

func (f *fakeKeys) Delete(d string) error {
	f.calls = append(f.calls, "delete "+d)
	if f.onDel != nil {
		f.onDel()
	}
	if f.delErr != nil {
		return f.delErr
	}
	delete(f.m, d)
	return nil
}

func TestWhoamiKeyChoice(t *testing.T) {
	const stored = "gk_test_stored"
	tests := []struct {
		name      string
		args      []string
		env       map[string]string
		store     map[string]string
		getErr    error
		wantErr   string
		wantAuth  string // Authorization header; empty means no request
		wantCalls int    // store calls
	}{
		{name: "stored key", store: map[string]string{"griklabs.com": stored}, wantAuth: "Bearer " + stored, wantCalls: 1},
		{name: "blank env uses stored", env: map[string]string{"GRIKLABS_API_KEY": " \n"}, store: map[string]string{"griklabs.com": stored}, wantAuth: "Bearer " + stored, wantCalls: 1},
		{name: "env wins, store untouched", env: map[string]string{"GRIKLABS_API_KEY": testKey}, store: map[string]string{"griklabs.com": stored}, wantAuth: "Bearer " + testKey},
		{name: "other domain", args: []string{"--domain", "other.test"}, store: map[string]string{"griklabs.com": stored}, wantErr: "no API key: run \"griklabs login\" or set GRIKLABS_API_KEY", wantCalls: 1},
		{name: "upper-case domain", args: []string{"--domain", "Other.Test"}, store: map[string]string{"other.test": stored}, wantAuth: "Bearer " + stored, wantCalls: 1},
		{name: "nothing stored", wantErr: "no API key: run \"griklabs login\" or set GRIKLABS_API_KEY", wantCalls: 1},
		{name: "no keychain", getErr: keychain.ErrUnavailable, wantErr: keychain.ErrUnavailable.Error(), wantCalls: 1},
		{name: "invalid stored key", store: map[string]string{"griklabs.com": "gk_bad\x1b"}, wantErr: "invalid stored API key", wantCalls: 1},
		{name: "empty stored key", store: map[string]string{"griklabs.com": ""}, wantErr: "invalid stored API key", wantCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ks := newFakeKeys()
			for d, k := range tt.store {
				ks.m[d] = k
			}
			ks.getErr = tt.getErr
			var reqs []*http.Request
			var out bytes.Buffer
			a := &app{out: &out, getenv: env(tt.env), http: stub(200, okBody, &reqs), keys: ks}
			err := a.run(append([]string{"whoami"}, tt.args...))
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if len(ks.calls) != tt.wantCalls {
				t.Errorf("store calls = %v, want %d", ks.calls, tt.wantCalls)
			}
			if tt.wantAuth == "" && len(reqs) != 0 {
				t.Errorf("sent %d requests, want none", len(reqs))
			}
			if tt.wantAuth != "" {
				if len(reqs) != 1 || reqs[0].Header.Get("Authorization") != tt.wantAuth {
					t.Fatalf("requests = %v, want one with %q", reqs, tt.wantAuth)
				}
			}
			for _, k := range []string{stored, testKey} {
				if strings.Contains(out.String(), k) || err != nil && strings.Contains(err.Error(), k) {
					t.Errorf("output or error contains %q", k)
				}
			}
		})
	}
}
