// Command specs pins the OpenAPI specs of the GrikLabs APIs and generates the
// Go code in internal/api from them. It is a build tool and is not shipped.
//
//	go run ./internal/specs refresh [service=source ...]
//	go run ./internal/specs generate
//	go run ./internal/specs check
//
// Run it from the repository root, usually through make.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"
)

func main() {
	t := &tool{
		root: ".",
		gen:  oapiCodegen,
		http: &http.Client{Timeout: 30 * time.Second},
		svcs: services,
		out:  os.Stdout,
	}
	if err := t.run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "specs:", err)
		os.Exit(1)
	}
}
