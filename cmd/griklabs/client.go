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
	domain, _, handled, err = a.parseFlags(name, args, false)
	return domain, handled, err
}

// parseFlags parses the arguments of a command that takes --domain and, when
// output is set, --output. handled is true when -h printed the usage. Bad
// usage is a usageError.
func (a *app) parseFlags(name string, args []string, output bool) (domain, format string, handled bool, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	d := a.domainFlag(fs)
	o := new(string)
	if output {
		o = fs.String("output", formatTable, "output format")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			text := "Usage: griklabs " + name + " [--domain host]"
			if output {
				text += " [--output table|json]"
			}
			text += "\n  --domain string\n    \tservice domain (default: GRIKLABS_DOMAIN, or griklabs.com)\n"
			if output {
				text += "  --output string\n    \toutput format: table or json (default table)\n"
			}
			// Fixed text: the flag default would echo GRIKLABS_DOMAIN.
			if _, err := io.WriteString(a.out, text); err != nil {
				return "", "", false, err
			}
			return "", "", true, nil
		}
		// flag's own message would echo the argument.
		return "", "", false, usageErr(fmt.Errorf(`invalid option (run "griklabs %s -h")`, name))
	}
	if fs.NArg() > 0 {
		return "", "", false, usageErr(fmt.Errorf("%s takes no arguments", name))
	}
	if output && *o != formatTable && *o != formatJSON {
		return "", "", false, usageErr(errors.New("invalid --output: want table or json"))
	}
	return *d, *o, false, nil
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
			return nil, signInErr(errors.New("invalid API key: GRIKLABS_API_KEY has characters outside visible ASCII"))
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
			return nil, signInErr(errors.New("invalid stored API key"))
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
