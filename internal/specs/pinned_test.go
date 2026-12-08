package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var internalRef = regexp.MustCompile(`(?i)griklabs\.|#\d|\bepic\b|\bissues?\b|staging`)

// TestPinned checks the committed specs and generated code.
func TestPinned(t *testing.T) {
	tl := &tool{root: filepath.Join("..", ".."), svcs: services}
	for _, s := range services {
		t.Run(s.name, func(t *testing.T) {
			spec := mustRead(t, tl.specPath(s))
			tr, err := trim(spec, s.name, s.ops)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(tr, spec) {
				t.Error("pinned spec is not equal to its trimmed form")
			}
			if m := internalRef.Find(spec); m != nil {
				t.Errorf("pinned spec contains %q", m)
			}
			if bytes.Contains(spec, []byte(`"description": "`)) {
				t.Error("pinned spec has a description")
			}

			gen := mustRead(t, tl.genPath(s))
			sum := sha256.Sum256(spec)
			if !bytes.HasSuffix(gen, []byte("\n\n// Spec SHA-256: "+hex.EncodeToString(sum[:])+"\n")) {
				t.Error("generated code does not end with the spec's SHA-256")
			}
			if f, err := format.Source(gen); err != nil || !bytes.Equal(f, gen) {
				t.Errorf("generated code is not gofmt-clean (%v)", err)
			}
			for _, bad := range []string{"/Users/", "/private/", "/tmp/", "/var/", "specs-", `C:\`} {
				if strings.Contains(string(gen), bad) {
					t.Errorf("generated code contains the path fragment %q", bad)
				}
			}
			if !bytes.HasPrefix(gen, []byte("// Package "+s.name+" ")) {
				t.Error("unexpected package header")
			}
		})
	}
}

// TestServices checks the service list itself.
func TestServices(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range services {
		if s.name == "" || s.host == "" || len(s.ops) == 0 || seen[s.name] {
			t.Errorf("bad service %+v", s)
		}
		seen[s.name] = true
	}
	if _, err := os.Stat(filepath.Join("oapi-codegen.yaml")); err != nil {
		t.Error(err)
	}
}
