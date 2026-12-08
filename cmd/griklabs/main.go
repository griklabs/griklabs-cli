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
`

// app holds what commands need from the outside, so tests can replace it.
type app struct {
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
	a := &app{out: os.Stdout, errOut: os.Stderr, getenv: os.Getenv, keys: keychain.Store{}, hostname: os.Hostname, openURL: openBrowser}
	if err := a.run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "griklabs:", err)
		os.Exit(1)
	}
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
	return fmt.Errorf("unknown command %q (run \"griklabs help\")", args[0])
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
