// Command griklabs is the command-line client for GrikLabs.
package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime/debug"
)

const usage = `Usage: griklabs <command>

Commands:
  help      show this help
  version   print the version
  whoami    show the account the API key belongs to
`

// app holds what commands need from the outside, so tests can replace it.
type app struct {
	out    io.Writer
	getenv func(string) string
	http   *http.Client // nil means api.NewHTTPClient()
}

// command is one entry of a command list. A group of subcommands has its own
// list and calls dispatch again.
type command struct {
	name string
	run  func(args []string) error
}

func main() {
	a := &app{out: os.Stdout, getenv: os.Getenv}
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
		{"whoami", a.whoami},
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
