package main

import (
	"net/http"
	"strings"
	"testing"
)

const emailFull = `{"normalized":"jane@example.com","domain":"example.com","syntax_valid":true,"mx_present":true,"mx_provider":null,` +
	`"spf":true,"dmarc":"reject","disposable":false,"alias":false,"confusable":false,"blocklisted":false,"allowlisted":null,` +
	`"suggestion":null,"canonical_hash":"h1","data_version":"v1","partial":true,"over_cap":false}`

const emailFullJSON = `{
  "normalized": "jane@example.com",
  "domain": "example.com",
  "syntax_valid": true,
  "mx_present": true,
  "mx_provider": null,
  "spf": true,
  "dmarc": "reject",
  "disposable": false,
  "alias": false,
  "confusable": false,
  "blocklisted": false,
  "allowlisted": null,
  "suggestion": null,
  "canonical_hash": "h1",
  "data_version": "v1",
  "partial": true,
  "over_cap": false
}
`

const emailFullText = `Address:       jane@example.com
Domain:        example.com
Valid syntax:  yes
MX:            yes
MX provider:   -
SPF:           yes
DMARC:         reject
Disposable:    no
Alias:         no
Confusable:    no
Blocklisted:   no
Allowlisted:   unknown
Suggestion:    -
Partial:       yes
Over cap:      no
`

func TestEmailCheckOutput(t *testing.T) {
	allTrue := `{"normalized":"a@b.test","domain":"b.test","syntax_valid":true,"mx_present":true,"mx_provider":"Acme","spf":true,"dmarc":"quarantine",` +
		`"disposable":true,"alias":true,"confusable":true,"blocklisted":true,"allowlisted":true,"suggestion":"a@c.test","canonical_hash":"h","data_version":"v","partial":false,"over_cap":true}`
	allFalse := `{"normalized":"a@b.test","domain":"b.test","syntax_valid":false,"mx_present":false,"mx_provider":"","spf":false,"dmarc":"none",` +
		`"disposable":false,"alias":false,"confusable":false,"blocklisted":false,"allowlisted":false,"suggestion":null,"canonical_hash":"h","data_version":"v","partial":false,"over_cap":false}`
	allNull := `{"normalized":null,"domain":null,"syntax_valid":false,"mx_present":null,"mx_provider":null,"spf":null,"dmarc":null,` +
		`"disposable":null,"alias":null,"confusable":null,"blocklisted":null,"allowlisted":null,"suggestion":null,"canonical_hash":null,"data_version":"v","partial":false,"over_cap":false}`
	tests := []struct {
		name, body, text string
	}{
		{"mixed", emailFull, emailFullText},
		{"all true", allTrue, "Address:       a@b.test\nDomain:        b.test\nValid syntax:  yes\nMX:            yes\nMX provider:   Acme\nSPF:           yes\nDMARC:         quarantine\n" +
			"Disposable:    yes\nAlias:         yes\nConfusable:    yes\nBlocklisted:   yes\nAllowlisted:   yes\nSuggestion:    a@c.test\nPartial:       no\nOver cap:      yes\n"},
		{"all false", allFalse, "Address:       a@b.test\nDomain:        b.test\nValid syntax:  no\nMX:            no\nMX provider:   \nSPF:           no\nDMARC:         none\n" +
			"Disposable:    no\nAlias:         no\nConfusable:    no\nBlocklisted:   no\nAllowlisted:   no\nSuggestion:    -\nPartial:       no\nOver cap:      no\n"},
		{"all null", allNull, "Address:       -\nDomain:        -\nValid syntax:  no\nMX:            unknown\nMX provider:   -\nSPF:           unknown\nDMARC:         -\n" +
			"Disposable:    unknown\nAlias:         unknown\nConfusable:    unknown\nBlocklisted:   unknown\nAllowlisted:   unknown\nSuggestion:    -\nPartial:       no\nOver cap:      no\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name+" table", func(t *testing.T) {
			c := runCron([]string{"email", "check", "jane@example.com"}, nil, one(200, tt.body))
			if c.code != exitOK || c.errOut != "" || c.out != tt.text {
				t.Errorf("code %d, stderr %q, stdout:\n%s\nwant:\n%s", c.code, c.errOut, c.out, tt.text)
			}
		})
	}
	t.Run("json", func(t *testing.T) {
		c := runCron([]string{"email", "check", "jane@example.com", "--output", "json"}, nil, one(200, emailFull))
		if c.code != exitOK || c.errOut != "" || c.out != emailFullJSON {
			t.Errorf("code %d, stderr %q, stdout:\n%s", c.code, c.errOut, c.out)
		}
	})
	t.Run("json all null", func(t *testing.T) {
		c := runCron([]string{"email", "check", "x", "--output=json"}, nil, one(200, allNull))
		for _, k := range []string{"normalized", "domain", "mx_present", "spf", "dmarc", "disposable", "alias", "confusable", "blocklisted", "canonical_hash"} {
			if !strings.Contains(c.out, `"`+k+`": null`) {
				t.Errorf("%s is not null:\n%s", k, c.out)
			}
		}
		if c.code != exitOK || c.errOut != "" || strings.Contains(c.out, "unknown") {
			t.Errorf("code %d, stderr %q", c.code, c.errOut)
		}
	})
}

func TestEmailCheckRequest(t *testing.T) {
	for _, args := range [][]string{
		{"email", "check", "jane@example.com", "--domain", "Other.Test", "--output", "json"},
		{"email", "check", "--domain=Other.Test", "--output", "json", "jane@example.com"},
	} {
		c := runCron(args, nil, one(200, emailFull))
		if c.code != exitOK || c.errOut != "" || len(c.reqs) != 1 {
			t.Fatalf("%v: code %d, stderr %q, %d requests", args, c.code, c.errOut, len(c.reqs))
		}
		r := c.reqs[0]
		if r.Method != "POST" || r.URL.String() != "https://email.other.test/v1/check" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}
		if c.bodies[0] != `{"email":"jane@example.com"}` {
			t.Errorf("body = %q", c.bodies[0])
		}
	}
}

func TestEmailCheckAddressAsTyped(t *testing.T) {
	tests := []struct {
		name string
		args []string
		body string
	}{
		{"capitals", []string{"Jane.DOE@Example.COM"}, `{"email":"Jane.DOE@Example.COM"}`},
		{"tag", []string{"jane+news@example.com"}, `{"email":"jane+news@example.com"}`},
		{"non-ASCII", []string{"jané@exämple.com"}, `{"email":"jané@exämple.com"}`},
		{"quotes", []string{`"a b"@example.com`}, `{"email":"\"a b\"@example.com"}`},
		{"not an address", []string{"nope"}, `{"email":"nope"}`},
		{"spaces kept", []string{" a@example.com "}, `{"email":" a@example.com "}`},
		{"dash dash", []string{"--", "-a@example.com"}, `{"email":"-a@example.com"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(append([]string{"email", "check"}, tt.args...), nil, one(200, emailFull))
			if c.code != exitOK || len(c.bodies) != 1 || c.bodies[0] != tt.body {
				t.Errorf("code %d, bodies %q, want %s", c.code, c.bodies, tt.body)
			}
		})
	}
}

func TestEmailCheckUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no subcommand", []string{"email"}},
		{"unknown subcommand", []string{"email", "verify", "a@example.com"}},
		{"missing", []string{"email", "check"}},
		{"empty", []string{"email", "check", ""}},
		{"blank", []string{"email", "check", " \t "}},
		{"extra", []string{"email", "check", "a@example.com", "b@example.com"}},
		{"bad option", []string{"email", "check", "a@example.com", "--nope"}},
		{"bad output", []string{"email", "check", "a@example.com", "--output", "xml"}},
		{"dash address", []string{"email", "check", "-a@example.com"}},
		{"bad domain", []string{"email", "check", "a@example.com", "--domain", "a/b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(tt.args, map[string]string{}, one(200, emailFull))
			if c.code != exitUsage || c.out != "" || len(c.reqs) != 0 || len(c.keys.calls) != 0 {
				t.Errorf("code %d, stdout %q, %d requests, keychain %v", c.code, c.out, len(c.reqs), c.keys.calls)
			}
			for _, s := range []string{"example.com", "xml", "a/b", "nope", "verify"} {
				if strings.Contains(c.errOut, s) {
					t.Errorf("stderr echoes %q: %q", s, c.errOut)
				}
			}
		})
	}
}

func TestEmailCheckErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		code   string
		exit   int
	}{
		{"invalid", 400, "invalid_argument", exitAPIError},
		{"rate limited", 429, "rate_limited", exitAPIError},
		{"internal", 500, "internal", exitAPIError},
		{"unauthorized", 401, "unauthorized", exitSignIn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron([]string{"email", "check", "secret@example.com"}, nil, one(tt.status, `{"error":{"code":"`+tt.code+`"}}`))
			if c.code != tt.exit || c.out != "" || !strings.Contains(c.errOut, tt.code) || strings.Contains(c.errOut, "secret@") {
				t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
			}
		})
	}
	t.Run("no key", func(t *testing.T) {
		c := runCronStored([]string{"email", "check", "a@example.com"}, map[string]string{}, "", one(200, emailFull))
		if c.code != exitSignIn || c.out != "" || len(c.reqs) != 0 || strings.Contains(c.errOut, "a@example.com") {
			t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
		}
	})
}

func TestEmailCheckBadReplies(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `not json`, `[]`, `{"data_version":3}`, `{"data_version":"","partial":true}`, `{"data_version":"v","syntax_valid":"yes"}`} {
		for _, f := range []string{"table", "json"} {
			c := runCron([]string{"email", "check", "secret@example.com", "--output", f}, nil, one(200, body))
			if c.code != exitAPIError || c.out != "" || !strings.Contains(c.errOut, "unexpected response from email.griklabs.com") || strings.Contains(c.errOut, "secret@") {
				t.Errorf("%s %s: code %d, stdout %q, stderr %q", f, body, c.code, c.out, c.errOut)
			}
		}
	}
}

func TestEmailCheckCleansText(t *testing.T) {
	body := `{"normalized":"a\u001b@b.test ` + testKey + `","domain":"b\u0007.test","syntax_valid":true,"mx_provider":"P\nQ","dmarc":"re\u001bject",` +
		`"suggestion":"s\t` + testKey + `","canonical_hash":"h\u001b","data_version":"v\u001b","partial":false,"over_cap":false}`
	for _, f := range []string{"table", "json"} {
		c := runCron([]string{"email", "check", "a@b.test", "--output", f}, nil, one(200, body))
		if c.code != exitOK || strings.Contains(c.out, testKey) || strings.ContainsAny(c.out, "\x1b\x07\t") || !strings.Contains(c.out, "[redacted]") {
			t.Errorf("%s: code %d, stdout %q", f, c.code, c.out)
		}
		if f == "table" && (!strings.Contains(c.out, "reject\n") || !strings.Contains(c.out, "PQ\n") || !strings.Contains(c.out, "b.test\n")) {
			t.Errorf("table: %q", c.out)
		}
	}
}

func TestEmailHelp(t *testing.T) {
	for _, f := range []string{"-h", "--help", "help"} {
		c := runCron([]string{"email", f}, map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
		if c.code != exitOK || c.out != emailUsage || c.errOut != "" || len(c.reqs) != 0 {
			t.Errorf("email %s: code %d, stdout %q", f, c.code, c.out)
		}
	}
	for _, f := range []string{"-h", "--help"} {
		c := runCron([]string{"email", "check", f, "a@example.com"}, map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
		first := "Usage: griklabs email check <address> [--domain host] [--output table|json]\n"
		if c.code != exitOK || c.errOut != "" || !strings.HasPrefix(c.out, first) || strings.Contains(c.out, "secret.test") ||
			len(c.reqs) != 0 || len(c.keys.calls) != 0 {
			t.Errorf("check %s: code %d, stdout %q, stderr %q", f, c.code, c.out, c.errOut)
		}
	}
}

func TestEmailListedInUsage(t *testing.T) {
	for _, s := range []string{"  email ", "email check"} {
		if !strings.Contains(usage, s) {
			t.Errorf("usage lacks %q", s)
		}
	}
	c := runCron([]string{"help"}, nil, func(int, *http.Request) reply { return reply{} })
	if c.code != exitOK || !strings.Contains(c.out, "email check") {
		t.Errorf("help = %q", c.out)
	}
}
