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
	p, err := a.parseCmd(cmdSpec{name: name, output: output}, args)
	if err != nil {
		return "", "", false, err
	}
	if p.handled {
		return "", "", true, nil
	}
	return p.domain, p.format, false, nil
}

// cmdSpec describes the options and argument of a command, for parseCmd.
type cmdSpec struct {
	name    string
	output  bool                   // takes --output
	arg     string                 // name of its one argument; empty for none
	usage   string                 // synopsis after the name; replaces the argument
	options string                 // help lines of its own options
	flags   func(fs *flag.FlagSet) // registers its own options
}

// parsed is the result of parseCmd.
type parsed struct {
	domain, format string
	arg            string          // the argument, when the command takes one
	given          map[string]bool // options set on the command line
	handled        bool            // -h printed the usage
}

// parseCmd parses --domain, --output and the command's own options. Options
// and the argument may come in any order. Bad usage is a usageError that never
// echoes an argument or value.
func (a *app) parseCmd(c cmdSpec, args []string) (*parsed, error) {
	fs := flag.NewFlagSet(c.name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	d := a.domainFlag(fs)
	o := new(string)
	if c.output {
		o = fs.String("output", formatTable, "output format")
	}
	if c.flags != nil {
		c.flags(fs)
	}
	var rest []string
	for {
		err := fs.Parse(args)
		if err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return &parsed{handled: true}, a.help(c)
			}
			// flag's own message would echo the argument.
			return nil, usageErr(fmt.Errorf(`invalid option (run "griklabs %s -h")`, c.name))
		}
		more := fs.Args()
		if len(more) == 0 {
			break
		}
		// After "--" everything is an argument.
		if used := len(args) - len(more); used > 0 && args[used-1] == "--" {
			rest = append(rest, more...)
			break
		}
		rest = append(rest, more[0])
		args = more[1:]
	}
	p := &parsed{domain: *d, format: *o, given: map[string]bool{}}
	fs.Visit(func(f *flag.Flag) { p.given[f.Name] = true })
	switch {
	case c.arg == "" && len(rest) > 0:
		return nil, usageErr(fmt.Errorf("%s takes no arguments", c.name))
	case c.arg != "" && len(rest) == 0:
		return nil, usageErr(fmt.Errorf(`%s needs <%s> (run "griklabs %s -h")`, c.name, c.arg, c.name))
	case len(rest) > 1:
		return nil, usageErr(fmt.Errorf(`%s takes one argument (run "griklabs %s -h")`, c.name, c.name))
	}
	if len(rest) == 1 {
		p.arg = rest[0]
	}
	if c.output && *o != formatTable && *o != formatJSON {
		return nil, usageErr(errors.New("invalid --output: want table or json"))
	}
	return p, nil
}

// help prints the usage of the command. It is fixed text: the flag default
// would echo GRIKLABS_DOMAIN.
func (a *app) help(c cmdSpec) error {
	text := "Usage: griklabs " + c.name
	switch {
	case c.usage != "":
		text += c.usage
	case c.arg != "":
		text += " <" + c.arg + ">"
	}
	text += " [--domain host]"
	if c.output {
		text += " [--output table|json]"
	}
	text += "\n  --domain string\n    \tservice domain (default: GRIKLABS_DOMAIN, or griklabs.com)\n"
	if c.output {
		text += "  --output string\n    \toutput format: table or json (default table)\n"
	}
	text += c.options
	_, err := io.WriteString(a.out, text)
	return err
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
