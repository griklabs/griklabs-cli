package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	codegenVersion = "v2.9.0"
	defaultDomain  = "griklabs.com"
	maxSpec        = 8 << 20
)

//go:embed oapi-codegen.yaml
var codegenConfig []byte

// service is one API: its name, the host label it is served from, and the
// operations the CLI uses.
type service struct {
	name, host string
	path       string // where the host serves its spec
	ops        []string
}

var services = []service{
	{"account", "id", "/v1/openapi.json", []string{"getWhoami", "listKeys", "listAccountLimits"}},
	{"cron", "cron", "/openapi.json", []string{"listJobs", "getJob", "createJob", "updateJob", "listRunsForJob", "getRun"}},
	{"uptime", "uptime", "/openapi.json", []string{"listMonitors", "getMonitor", "createMonitor", "updateMonitor", "getDashboard"}},
	{"email", "email", "/openapi.json", []string{"checkAddress"}},
	{"relay", "relay", "/openapi.json", []string{"sendMessage", "listMessages", "getMessage", "listDomains", "listSandboxMessages", "getSandboxMessage", "claimDomain", "getDomain", "listSuppressions", "deleteSuppression"}},
}

// generator turns a trimmed spec into Go source for package service.
type generator func(service string, spec []byte) ([]byte, error)

type tool struct {
	root string
	gen  generator
	http *http.Client
	svcs []service
	out  io.Writer
}

func (t *tool) specPath(s service) string {
	return filepath.Join(t.root, "internal", "api", "specs", s.name+".json")
}

func (t *tool) genPath(s service) string {
	return filepath.Join(t.root, "internal", "api", s.name, s.name+".gen.go")
}

func (t *tool) run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: specs refresh [service=source ...] | generate | check")
	}
	switch args[0] {
	case "refresh":
		return t.refresh(args[1:])
	case "generate", "check":
		if len(args) > 1 {
			return fmt.Errorf("%s takes no arguments", args[0])
		}
		if args[0] == "check" {
			return t.check()
		}
		return t.generate()
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// render is the generated file for a pinned spec. It ends with the spec's
// SHA-256, so any edit of the spec changes the file.
func (t *tool) render(s service, spec []byte) ([]byte, error) {
	b, err := t.gen(s.name, spec)
	if err != nil {
		return nil, fmt.Errorf("%s: generate: %w", s.name, err)
	}
	sum := sha256.Sum256(spec)
	b = bytes.TrimRight(b, "\n")
	return append(b, fmt.Sprintf("\n\n// Spec SHA-256: %s\n", hex.EncodeToString(sum[:]))...), nil
}

// refresh reads, trims and generates every chosen service before it writes any.
func (t *tool) refresh(args []string) error {
	src := map[string]string{}
	var order []service
	for _, a := range args {
		name, source, ok := strings.Cut(a, "=")
		if !ok || source == "" {
			return fmt.Errorf("want service=source, got %q", a)
		}
		s, ok := t.find(name)
		if !ok {
			return fmt.Errorf("unknown service %q", name)
		}
		if _, dup := src[name]; dup {
			return fmt.Errorf("service %q given twice", name)
		}
		src[name] = source
		order = append(order, s)
	}
	if len(args) == 0 {
		for _, s := range t.svcs {
			src[s.name] = fmt.Sprintf("https://%s.%s%s", s.host, defaultDomain, s.path)
			order = append(order, s)
		}
	}

	specs := make([][]byte, len(order))
	gens := make([][]byte, len(order))
	for i, s := range order {
		raw, err := t.read(src[s.name])
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		if specs[i], err = trim(raw, s.name, s.ops); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		if gens[i], err = t.render(s, specs[i]); err != nil {
			return err
		}
	}
	for i, s := range order {
		for _, f := range []struct {
			path string
			data []byte
		}{{t.specPath(s), specs[i]}, {t.genPath(s), gens[i]}} {
			if err := t.write(f.path, f.data); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *tool) find(name string) (service, bool) {
	for _, s := range t.svcs {
		if s.name == name {
			return s, true
		}
	}
	return service{}, false
}

// read returns the source: an https URL or a file.
func (t *tool) read(src string) ([]byte, error) {
	if !strings.HasPrefix(src, "https://") {
		if strings.Contains(src, "://") {
			return nil, errors.New("a source is an https URL or a file")
		}
		b, err := os.ReadFile(src)
		if err != nil {
			return nil, err
		}
		if len(b) > maxSpec {
			return nil, errors.New("source too large")
		}
		return b, nil
	}
	hc := *t.http
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Get(src)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the wrapper quotes the URL
		}
		return nil, fmt.Errorf("cannot fetch the source: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("source returned %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSpec+1))
	if err != nil {
		return nil, errors.New("cannot read the source")
	}
	if len(b) > maxSpec {
		return nil, errors.New("source too large")
	}
	return b, nil
}

// write replaces the file unless it already holds data.
func (t *tool) write(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	rel, err := filepath.Rel(t.root, path)
	if err != nil {
		rel = path
	}
	_, err = fmt.Fprintln(t.out, "wrote", filepath.ToSlash(rel))
	return err
}

// generate rewrites the Go code from the pinned specs.
func (t *tool) generate() error {
	gens := make([][]byte, len(t.svcs))
	for i, s := range t.svcs {
		spec, err := os.ReadFile(t.specPath(s))
		if err != nil {
			return err
		}
		if gens[i], err = t.render(s, spec); err != nil {
			return err
		}
	}
	for i, s := range t.svcs {
		if err := t.write(t.genPath(s), gens[i]); err != nil {
			return err
		}
	}
	return nil
}

// check fails when a pinned spec is not in trimmed form or the generated code
// is not what the spec yields. It reads the files on disk, not git.
func (t *tool) check() error {
	var bad []string
	for _, s := range t.svcs {
		sp, gp := filepath.ToSlash(t.relative(t.specPath(s))), filepath.ToSlash(t.relative(t.genPath(s)))
		spec, err := os.ReadFile(t.specPath(s))
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", sp, err))
			continue
		}
		tr, err := trim(spec, s.name, s.ops)
		if err != nil || !bytes.Equal(tr, spec) {
			bad = append(bad, sp+" is not in trimmed form: run make specs")
			continue
		}
		want, err := t.render(s, spec)
		if err != nil {
			return err
		}
		have, err := os.ReadFile(t.genPath(s))
		if err != nil || !bytes.Equal(have, want) {
			bad = append(bad, gp+" does not match "+sp+": run make generate")
		}
	}
	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "\n"))
	}
	return nil
}

func (t *tool) relative(p string) string {
	if r, err := filepath.Rel(t.root, p); err == nil {
		return r
	}
	return p
}

// oapiCodegen runs the pinned generator. It runs from an empty directory, so
// the repository's go.mod and go.sum never see it.
func oapiCodegen(name string, spec []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "specs-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for f, b := range map[string][]byte{"config.yaml": codegenConfig, "spec.json": spec} {
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o600); err != nil {
			return nil, err
		}
	}
	cmd := exec.Command("go", "run", "github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@"+codegenVersion,
		"-config", "config.yaml", "-package", name, "-o", "out.go", "spec.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("oapi-codegen: %w\n%s", err, bytes.TrimSpace(b))
	}
	b, err := os.ReadFile(filepath.Join(dir, "out.go"))
	if err != nil {
		return nil, err
	}
	return format.Source(b)
}
