package main

import (
	"errors"
	"flag"
	"fmt"
	"runtime"
	"strings"

	"github.com/griklabs/griklabs-cli/internal/api"
)

const defaultDomain = "griklabs.com"

// domainFlag registers --domain; GRIKLABS_DOMAIN is its default.
func (a *app) domainFlag(fs *flag.FlagSet) *string {
	def := a.getenv("GRIKLABS_DOMAIN")
	if def == "" {
		def = defaultDomain
	}
	return fs.String("domain", def, "service domain")
}

// newClient builds the API client. It is the only place that reads the key.
func (a *app) newClient(domain string) (*api.Client, error) {
	d, err := api.ParseDomain(domain)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(a.getenv("GRIKLABS_API_KEY"))
	if key == "" {
		return nil, errors.New("no API key: set GRIKLABS_API_KEY")
	}
	for _, r := range key {
		if r < '!' || r > '~' {
			return nil, errors.New("invalid API key: GRIKLABS_API_KEY has characters outside visible ASCII")
		}
	}
	hc := a.http
	if hc == nil {
		hc = api.NewHTTPClient()
	}
	return &api.Client{
		HTTP:      hc,
		Domain:    d,
		Key:       key,
		UserAgent: fmt.Sprintf("griklabs-cli/%s (%s/%s)", strings.Trim(version(), "()"), runtime.GOOS, runtime.GOARCH),
	}, nil
}
