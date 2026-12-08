package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"
)

// Output formats of --output.
const (
	formatTable = "table"
	formatJSON  = "json"
)

// writeJSON writes v as indented JSON.
func writeJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// writeTable writes the header and rows as columns padded with two spaces.
func writeTable(w io.Writer, header []string, rows [][]string) error {
	tw := tabwriter.NewWriter(w, 0, 8, 2, ' ', 0)
	for _, row := range append([][]string{header}, rows...) {
		for i, cell := range row {
			if i > 0 {
				_, _ = fmt.Fprint(tw, "\t")
			}
			_, _ = fmt.Fprint(tw, cell)
		}
		_, _ = fmt.Fprintln(tw)
	}
	return tw.Flush()
}

// day is t as a UTC date, or "-" when nil.
func day(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.UTC().Format(time.DateOnly)
}

// stamp is t as RFC 3339 in UTC, or "-" when nil.
func stamp(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.UTC().Format(time.RFC3339)
}

// oneLine collapses every run of white space in s to one space, "-" if none is left.
func oneLine(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return strings.Join(f, " ")
	}
	return "-"
}

// writeFields writes "Label:  value" lines, values aligned like whoami's.
func writeFields(w io.Writer, indent string, fields [][2]string) error {
	width := 0
	for _, f := range fields {
		width = max(width, len(f[0]))
	}
	var b strings.Builder
	for _, f := range fields {
		b.WriteString(indent + f[0] + ":" + strings.Repeat(" ", width-len(f[0])+2) + f[1] + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}
