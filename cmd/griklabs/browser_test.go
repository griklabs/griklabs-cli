package main

import (
	"reflect"
	"testing"
)

func TestBrowserCommand(t *testing.T) {
	const u = "https://portal.example/device"
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want []string // nil means no browser
	}{
		{"macOS", "darwin", nil, []string{"open", u}},
		{"windows", "windows", nil, []string{"rundll32", "url.dll,FileProtocolHandler", u}},
		{"linux with X", "linux", map[string]string{"DISPLAY": ":0"}, []string{"xdg-open", u}},
		{"linux with Wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, []string{"xdg-open", u}},
		{"linux without a display", "linux", nil, nil},
		{"ssh", "darwin", map[string]string{"SSH_CONNECTION": "1 2 3 4"}, nil},
		{"ssh tty", "linux", map[string]string{"SSH_TTY": "/dev/pts/0", "DISPLAY": ":0"}, nil},
		{"other system", "plan9", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, args, ok := browserCommand(tt.goos, env(tt.env), u)
			var got []string
			if ok {
				got = append([]string{name}, args...)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
