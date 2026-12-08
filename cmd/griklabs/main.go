// Command griklabs is the command-line client for GrikLabs.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

const usage = `Usage: griklabs <command>

Commands:
  help      show this help
  version   print the version
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "griklabs:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	cmd := "help"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "help", "-h", "--help":
		_, err := io.WriteString(out, usage)
		return err
	case "version", "--version":
		_, err := fmt.Fprintln(out, version())
		return err
	default:
		return fmt.Errorf("unknown command %q (run \"griklabs help\")", cmd)
	}
}

// version is the module version Go records in the binary: the release tag for
// `go install ...@vX.Y.Z`.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
