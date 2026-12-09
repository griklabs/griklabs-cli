// Command griklabs is the command-line client for GrikLabs.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime/debug"

	"github.com/griklabs/griklabs-cli/internal/keychain"
)

const usage = `Usage: griklabs <command>

Commands:
  help      show this help
  version   print the version
  login     sign in through the browser and store an API key
  whoami    show the account the API key belongs to
  logout    revoke the stored API key and delete it
  keys      list the account's API keys (keys list)
  limits    show the account's usage limits
  cron      manage cron jobs and see their runs (cron jobs, cron runs)
  uptime    manage uptime monitors and see their status (uptime monitors, uptime status)
  email     check an email address (email check)
  relay     send email and see what happened to it (relay send, relay messages, relay domains, relay sandbox, relay suppressions)
  mcp       serve GrikLabs tools to an AI assistant over stdio (takes only --domain)

Options of keys list, limits, cron, uptime, email check and relay:
  --domain host            service domain (default: GRIKLABS_DOMAIN, or griklabs.com)
  --output table|json      output format (default table); JSON goes to stdout
  --limit n                stop a list after n items (default: all)
  --window w               period of uptime status, such as 24h (default: the API's)

Messages and errors go to stderr.

Exit codes:
  0  success
  1  other failure (no connection, timeout, interrupted login)
  2  bad usage
  3  sign-in problem (no or invalid key, login denied or expired)
  4  API error, or a reply the CLI cannot read
`

// app holds what commands need from the outside, so tests can replace it.
type app struct {
	in       io.Reader // stdin; only mcp reads it
	out      io.Writer
	errOut   io.Writer // warnings; nil discards
	getenv   func(string) string
	http     *http.Client // nil means api.NewHTTPClient()
	keys     keyStore
	hostname func() (string, error) // nil means unknown
	openURL  func(url string) error // nil opens nothing
}

// keyStore is the stored API key, one per domain.
type keyStore interface {
	Check() error
	Get(domain string) (string, error)
	Set(domain, key string) error
	Delete(domain string) error
}

// command is one entry of a command list. A group of subcommands has its own
// list and calls dispatch again.
type command struct {
	name string
	run  func(args []string) error
}

func main() {
	a := &app{in: os.Stdin, out: os.Stdout, errOut: os.Stderr, getenv: os.Getenv, keys: keychain.Store{}, hostname: os.Hostname, openURL: openBrowser}
	os.Exit(a.exec(os.Args[1:]))
}

// exec runs the command, prints its error to errOut and returns the exit code.
func (a *app) exec(args []string) int {
	err := a.run(args)
	if err == nil {
		return exitOK
	}
	if a.errOut != nil {
		_, _ = fmt.Fprintln(a.errOut, "griklabs:", err)
	}
	return exitCode(err)
}

func (a *app) run(args []string) error {
	help := func([]string) error {
		_, err := io.WriteString(a.out, usage)
		return err
	}
	ver := func([]string) error {
		_, err := fmt.Fprintln(a.out, version())
		return err
	}
	cmds := []command{
		{"help", help}, {"-h", help}, {"--help", help},
		{"version", ver}, {"--version", ver},
		{"login", a.login}, {"whoami", a.whoami}, {"logout", a.logout},
		{"keys", a.keysGroup}, {"limits", a.limits}, {"cron", a.cronGroup}, {"uptime", a.uptimeGroup}, {"email", a.emailGroup}, {"relay", a.relayGroup}, {"mcp", a.mcp},
	}
	if len(args) == 0 {
		args = []string{"help"}
	}
	return dispatch(cmds, args)
}

// dispatch runs the command named by args[0] with the remaining arguments.
func dispatch(cmds []command, args []string) error {
	for _, c := range cmds {
		if c.name == args[0] {
			return c.run(args[1:])
		}
	}
	return usageErr(fmt.Errorf("unknown command %q (run \"griklabs help\")", args[0]))
}

// hasCommand reports whether cmds has a command called name.
func hasCommand(cmds []command, name string) bool {
	for _, c := range cmds {
		if c.name == name {
			return true
		}
	}
	return false
}

// buildVersion is set by the release build.
var buildVersion string

// version is the release version. Without a release build it is the module
// version Go records in the binary, e.g. the tag given to `go install`.
func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
