package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    string
		wantErr bool
	}{
		{name: "no arguments", want: usage},
		{name: "help", args: []string{"help"}, want: usage},
		{name: "help flag", args: []string{"--help"}, want: usage},
		{name: "version", args: []string{"version"}, want: version() + "\n"},
		{name: "unknown", args: []string{"nope"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			a := &app{out: &out, getenv: func(string) string { return "" }, keys: newFakeKeys()}
			err := a.run(tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !strings.Contains(err.Error(), tt.args[0]) {
				t.Errorf("error %q does not name the command", err)
			}
			if out.String() != tt.want {
				t.Errorf("output = %q, want %q", out.String(), tt.want)
			}
		})
	}
}
