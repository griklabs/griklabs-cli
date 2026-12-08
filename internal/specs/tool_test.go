package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var testSvcs = []service{
	{"alpha", "a", "/a.json", fixtureOps},
	{"beta", "b", "/b.json", fixtureOps},
}

// fakeGen derives the "generated code" from the spec's property names, so a
// spec edit elsewhere leaves it unchanged.
func fakeGen(name string, spec []byte) ([]byte, error) {
	return []byte("package " + name + "\n\n// props: " + strconv.Itoa(bytes.Count(spec, []byte(`"properties"`))) + "\n"), nil
}

func newTool(t *testing.T) (*tool, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	return &tool{root: t.TempDir(), gen: fakeGen, http: &http.Client{}, svcs: testSvcs, out: &out}, &out
}

func writeSrc(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "src.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func files(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			m[p] = string(b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRefreshFiles(t *testing.T) {
	tl, _ := newTool(t)
	src := writeSrc(t, fixture)
	if err := tl.refresh([]string{"alpha=" + src, "beta=" + src}); err != nil {
		t.Fatal(err)
	}
	spec, err := os.ReadFile(tl.specPath(testSvcs[0]))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := trim([]byte(fixture), "alpha", fixtureOps)
	if !bytes.Equal(spec, want) {
		t.Error("pinned spec is not the trimmed source")
	}
	gen, err := os.ReadFile(tl.genPath(testSvcs[0]))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(spec)
	if !bytes.HasSuffix(gen, []byte("\n\n// Spec SHA-256: "+hex.EncodeToString(sum[:])+"\n")) || !bytes.HasPrefix(gen, []byte("package alpha")) {
		t.Errorf("generated file = %q", gen)
	}

	// A second run with the same input changes nothing and writes nothing.
	before := files(t, tl.root)
	tl2, out2 := newTool(t)
	tl2.root = tl.root
	if err := tl2.refresh([]string{"alpha=" + src, "beta=" + src}); err != nil {
		t.Fatal(err)
	}
	if out2.Len() != 0 {
		t.Errorf("second run wrote: %s", out2)
	}
	after := files(t, tl.root)
	for p, b := range before {
		if after[p] != b {
			t.Errorf("%s changed", p)
		}
	}
	if err := tl.check(); err != nil {
		t.Errorf("check: %v", err)
	}
}

func TestRefreshOneService(t *testing.T) {
	tl, _ := newTool(t)
	if err := tl.refresh([]string{"beta=" + writeSrc(t, fixture)}); err != nil {
		t.Fatal(err)
	}
	if got := files(t, tl.root); len(got) != 2 {
		t.Errorf("wrote %d files, want the spec and code of one service", len(got))
	}
}

func TestRefreshURL(t *testing.T) {
	var path string
	status := http.StatusOK
	body := fixture
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/ok", http.StatusFound)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	tl, _ := newTool(t)
	tl.http = srv.Client()
	if err := tl.refresh([]string{"alpha=" + srv.URL + "/spec.json"}); err != nil {
		t.Fatal(err)
	}
	if path != "/spec.json" {
		t.Errorf("path = %s", path)
	}

	tests := []struct {
		name, src string
		status    int
		body      string
	}{
		{"status 404", "/x", 404, fixture},
		{"status 204", "/x", 204, ""},
		{"redirect", "/redirect", 200, fixture},
		{"too large", "/x", 200, strings.Repeat(" ", maxSpec+1)},
		{"not JSON", "/x", 200, "<html>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body = tt.status, tt.body
			tl, _ := newTool(t)
			tl.http = srv.Client()
			err := tl.refresh([]string{"alpha=" + srv.URL + tt.src})
			if err == nil {
				t.Fatal("want error")
			}
			if strings.Contains(err.Error(), srv.URL) {
				t.Errorf("error shows the URL: %v", err)
			}
			if n := len(files(t, tl.root)); n != 0 {
				t.Errorf("wrote %d files", n)
			}
		})
	}
}

func TestRefreshWritesNothingOnFailure(t *testing.T) {
	good, bad := writeSrc(t, fixture), writeSrc(t, `{"openapi":"3.1.0","info":{"version":"1"},"paths":{}}`)
	tests := []struct {
		name string
		args []string
	}{
		{"second source bad", []string{"alpha=" + good, "beta=" + bad}},
		{"second source missing", []string{"alpha=" + good, "beta=" + filepath.Join(t.TempDir(), "none.json")}},
		{"unknown service", []string{"alpha=" + good, "gamma=" + good}},
		{"duplicate", []string{"alpha=" + good, "alpha=" + good}},
		{"no source", []string{"alpha"}},
		{"http URL", []string{"alpha=http://example.com/x.json"}},
		{"other scheme", []string{"alpha=ftp://example.com/x.json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tl, _ := newTool(t)
			if err := tl.refresh(tt.args); err == nil {
				t.Fatal("want error")
			}
			if n := len(files(t, tl.root)); n != 0 {
				t.Errorf("wrote %d files", n)
			}
		})
	}
	t.Run("generator fails", func(t *testing.T) {
		tl, _ := newTool(t)
		tl.gen = func(string, []byte) ([]byte, error) { return nil, os.ErrInvalid }
		if err := tl.refresh([]string{"alpha=" + good}); err == nil {
			t.Fatal("want error")
		}
		if n := len(files(t, tl.root)); n != 0 {
			t.Errorf("wrote %d files", n)
		}
	})
}

func TestCheck(t *testing.T) {
	setup := func(t *testing.T) *tool {
		tl, _ := newTool(t)
		src := writeSrc(t, fixture)
		if err := tl.refresh([]string{"alpha=" + src, "beta=" + src}); err != nil {
			t.Fatal(err)
		}
		if err := tl.check(); err != nil {
			t.Fatalf("clean tree: %v", err)
		}
		return tl
	}
	edit := func(t *testing.T, path, from, to string) {
		t.Helper()
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), from) {
			t.Fatalf("%s has no %q", path, from)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(b), from, to, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := testSvcs[0]

	t.Run("spec edited", func(t *testing.T) {
		tl := setup(t)
		edit(t, tl.specPath(a), `"3.1.0"`, `"3.1.1"`)
		err := tl.check()
		if err == nil || !strings.Contains(err.Error(), "internal/api/alpha/alpha.gen.go does not match internal/api/specs/alpha.json: run make generate") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("spec edit that leaves the code the same", func(t *testing.T) {
		tl := setup(t)
		edit(t, tl.specPath(a), `"pattern": "<a>&b</a>"`, `"pattern": "<a>&c</a>"`)
		before, _ := tl.render(a, mustRead(t, tl.specPath(a)))
		if !bytes.Contains(before, []byte("// props: ")) {
			t.Fatal("fake generator changed")
		}
		if err := tl.check(); err == nil || !strings.Contains(err.Error(), "make generate") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("spec not trimmed", func(t *testing.T) {
		tl := setup(t)
		edit(t, tl.specPath(a), `"info": {`, `"servers": [], "info": {`)
		if err := tl.check(); err == nil || !strings.Contains(err.Error(), "is not in trimmed form: run make specs") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("generated code edited", func(t *testing.T) {
		tl := setup(t)
		edit(t, tl.genPath(a), "package alpha", "package alpha // edited")
		if err := tl.check(); err == nil || !strings.Contains(err.Error(), "alpha.gen.go does not match") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("files missing", func(t *testing.T) {
		tl := setup(t)
		if err := os.Remove(tl.genPath(testSvcs[1])); err != nil {
			t.Fatal(err)
		}
		if err := tl.check(); err == nil || !strings.Contains(err.Error(), "beta.gen.go") {
			t.Fatalf("err = %v", err)
		}
		if err := os.Remove(tl.specPath(a)); err != nil {
			t.Fatal(err)
		}
		if err := tl.check(); err == nil || !strings.Contains(err.Error(), "specs/alpha.json") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("matches generate", func(t *testing.T) {
		tl := setup(t)
		_ = os.Remove(tl.genPath(a))
		if err := tl.generate(); err != nil {
			t.Fatal(err)
		}
		if err := tl.check(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("writes nothing", func(t *testing.T) {
		tl := setup(t)
		before := files(t, tl.root)
		_ = tl.check()
		for p, b := range files(t, tl.root) {
			if before[p] != b {
				t.Errorf("%s changed", p)
			}
		}
	})
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRun(t *testing.T) {
	tl, _ := newTool(t)
	for _, args := range [][]string{nil, {"nope"}, {"check", "x"}, {"generate", "x"}} {
		if err := tl.run(args); err == nil {
			t.Errorf("run(%v): want error", args)
		}
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRefreshDefaultURLs(t *testing.T) {
	var got []string
	tl, _ := newTool(t)
	tl.svcs = nil
	for _, s := range services {
		s.ops = fixtureOps // the fake source is the fixture
		tl.svcs = append(tl.svcs, s)
	}
	tl.http = &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		got = append(got, r.URL.String())
		return &http.Response{StatusCode: 200, Status: "200 OK", Body: io.NopCloser(strings.NewReader(fixture)), Request: r}, nil
	})}
	if err := tl.refresh(nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"https://id.griklabs.com/v1/openapi.json",
		"https://cron.griklabs.com/openapi.json",
		"https://uptime.griklabs.com/openapi.json",
		"https://email.griklabs.com/openapi.json",
		"https://relay.griklabs.com/openapi.json",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("urls = %v, want %v", got, want)
	}
}
