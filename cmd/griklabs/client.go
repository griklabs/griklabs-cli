package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/griklabs/griklabs-cli/internal/api"
	"github.com/griklabs/griklabs-cli/internal/keychain"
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

// parseDomainFlag parses the arguments of a command that takes only --domain.
// handled is true when -h printed the usage.
func (a *app) parseDomainFlag(name string, args []string) (domain string, handled bool, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	d := a.domainFlag(fs)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if _, err := fmt.Fprintf(a.out, "Usage: griklabs %s [--domain host]\n", name); err != nil {
				return "", false, err
			}
			// Fixed text: the flag default would echo GRIKLABS_DOMAIN.
			if _, err := io.WriteString(a.out, "  --domain string\n    \tservice domain (default: GRIKLABS_DOMAIN, or griklabs.com)\n"); err != nil {
				return "", false, err
			}
			return "", true, nil
		}
		// flag's own message would echo the argument.
		return "", false, fmt.Errorf(`invalid option (run "griklabs %s -h")`, name)
	}
	if fs.NArg() > 0 {
		return "", false, fmt.Errorf("%s takes no arguments", name)
	}
	return *d, false, nil
}

// errNoKey means neither GRIKLABS_API_KEY nor the keychain holds a key.
var errNoKey = errors.New(`no API key: run "griklabs login" or set GRIKLABS_API_KEY`)

// envKey is GRIKLABS_API_KEY, trimmed; blank counts as not set.
func (a *app) envKey() string {
	return strings.TrimSpace(a.getenv("GRIKLABS_API_KEY"))
}

// visibleASCII reports whether every character of s is visible ASCII.
func visibleASCII(s string) bool {
	for _, r := range s {
		if r < '!' || r > '~' {
			return false
		}
	}
	return true
}

// newClient builds the API client. It is the only place that reads the key:
// GRIKLABS_API_KEY, else the key stored for the domain.
func (a *app) newClient(domain string) (*api.Client, error) {
	d, err := api.ParseDomain(domain)
	if err != nil {
		return nil, err
	}
	key := a.envKey()
	if key != "" {
		if !visibleASCII(key) {
			return nil, errors.New("invalid API key: GRIKLABS_API_KEY has characters outside visible ASCII")
		}
	} else {
		key, err = a.keys.Get(d)
		if errors.Is(err, keychain.ErrNotFound) {
			return nil, errNoKey
		}
		if err != nil {
			return nil, err
		}
		if key == "" || !visibleASCII(key) {
			return nil, errors.New("invalid stored API key")
		}
	}
	return a.client(d, key), nil
}

// client builds an API client for the parsed domain d. An empty key sends none.
func (a *app) client(d, key string) *api.Client {
	hc := a.http
	if hc == nil {
		hc = api.NewHTTPClient()
	}
	return &api.Client{
		HTTP:      hc,
		Domain:    d,
		Key:       key,
		UserAgent: fmt.Sprintf("griklabs-cli/%s (%s/%s)", strings.Trim(version(), "()"), runtime.GOOS, runtime.GOARCH),
	}
}
