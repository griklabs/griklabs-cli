package main

import (
	"os"
	"os/exec"
	"runtime"
)

// browserCommand is the system command that opens url, or false when no
// browser should be tried: over SSH, or on Linux without a display.
func browserCommand(goos string, getenv func(string) string, url string) (name string, args []string, ok bool) {
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_CLIENT") != "" || getenv("SSH_TTY") != "" {
		return "", nil, false
	}
	switch goos {
	case "darwin":
		return "open", []string{url}, true
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}, true
	case "linux":
		if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return "", nil, false
		}
		return "xdg-open", []string{url}, true
	}
	return "", nil, false
}

// openBrowser starts the browser without waiting and without output. url must
// be a validated https URL. No shell is involved.
func openBrowser(url string) error {
	name, args, ok := browserCommand(runtime.GOOS, os.Getenv, url)
	if !ok {
		return nil
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap the child
	return nil
}
