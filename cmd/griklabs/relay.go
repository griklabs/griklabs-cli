package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/griklabs/griklabs-cli/internal/api"
)

const relayUsage = `Usage: griklabs relay <subcommand>

Subcommands:
  send           send an email
  messages       list the sent messages and show one
  domains        add, check and list the sending domains
  sandbox        list the test messages and show one
  suppressions   list and remove suppressed addresses
`

const relayMessagesUsage = `Usage: griklabs relay messages <subcommand>

Subcommands:
  list   list the sent messages
  get    show one message with its deliveries
`

const relaySandboxUsage = `Usage: griklabs relay sandbox <subcommand>

Subcommands:
  list   list the test messages
  get    show one test message with its text body
`

const relayDomainsUsage = `Usage: griklabs relay domains <subcommand>

Subcommands:
  add    add a sending domain and show the record that proves you own it
  get    show a domain with the DNS records to publish and their status
  list   list the sending domains
`

const relaySuppressionsUsage = `Usage: griklabs relay suppressions <subcommand>

Subcommands:
  list     list the suppressed addresses
  remove   remove one suppression, so mail to that address is accepted again
`

const suppressionsListHelp = `  --address string
    	show only this address (exact match, ignoring case)
` + limitHelp

const messagesListHelp = `  --status string
    	show only messages with this status: queued, delivered, bounced, failed, partial or suppressed
  --recipient string
    	show only messages with a delivery to this address (to, cc or bcc; exact match, ignoring case)
  --after string
    	show only messages created at or after this time (RFC 3339, like 2026-12-01T00:00:00Z)
  --before string
    	show only messages created before this time (RFC 3339); must be later than --after
` + limitHelp

const sendHelp = `  --from string
    	sender address (required)
  --to string
    	recipient address (required); may be repeated
  --cc string
    	copy address; may be repeated
  --bcc string
    	blind copy address; may be repeated
  --reply-to string
    	reply-to address
  --subject string
    	subject line
  --text string
    	plain-text body; give this, --html or both
  --html string
    	HTML body; give this, --text or both
  --mode string
    	live or test (default live); test goes to the sandbox and is not delivered
  --idempotency-key string
    	1 to 255 visible ASCII characters; makes a rerun after a timeout safe
`

// relayGroup is the "relay" command group.
func (a *app) relayGroup(args []string) error {
	return a.group("relay", relayUsage, []command{
		{"send", a.relaySend}, {"messages", a.relayMessagesGroup}, {"domains", a.relayDomainsGroup}, {"sandbox", a.relaySandboxGroup},
		{"suppressions", a.relaySuppressionsGroup},
	}, args)
}

func (a *app) relayMessagesGroup(args []string) error {
	return a.group("relay messages", relayMessagesUsage, []command{{"list", a.relayMessagesList}, {"get", a.relayMessagesGet}}, args)
}

func (a *app) relaySandboxGroup(args []string) error {
	return a.group("relay sandbox", relaySandboxUsage, []command{{"list", a.relaySandboxList}, {"get", a.relaySandboxGet}}, args)
}

func (a *app) relaySuppressionsGroup(args []string) error {
	return a.group("relay suppressions", relaySuppressionsUsage, []command{{"list", a.relaySuppressionsList}, {"remove", a.relaySuppressionsRemove}}, args)
}

func (a *app) relayDomainsGroup(args []string) error {
	return a.group("relay domains", relayDomainsUsage, []command{{"add", a.relayDomainsAdd}, {"get", a.relayDomainsGet}, {"list", a.relayDomainsList}}, args)
}

func (a *app) relaySend(args []string) error {
	var from, replyTo, subject, text, html, mode, key string
	var to, cc, bcc stringList
	p, err := a.parseCmd(cmdSpec{
		name: "relay send", output: true, options: sendHelp,
		usage: " --from <address> --to <address>... [--cc <address>]... [--bcc <address>]...\n" +
			"  [--reply-to <address>] [--subject <text>] [--text <text>] [--html <html>]\n" +
			"  [--mode live|test] [--idempotency-key <key>]",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&from, "from", "", "")
			fs.Var(&to, "to", "")
			fs.Var(&cc, "cc", "")
			fs.Var(&bcc, "bcc", "")
			fs.StringVar(&replyTo, "reply-to", "", "")
			fs.StringVar(&subject, "subject", "", "")
			fs.StringVar(&text, "text", "", "")
			fs.StringVar(&html, "html", "", "")
			fs.StringVar(&mode, "mode", api.RelayLive, "")
			fs.StringVar(&key, "idempotency-key", "", "")
		},
	}, args)
	if err != nil || p.handled {
		return err
	}
	n, err := newRelayMessage(p, from, replyTo, subject, text, html, mode, key, to, cc, bcc)
	if err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	r, err := c.SendRelayMessage(context.Background(), n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, r)
	}
	return writeFields(a.out, "", [][2]string{{"ID", r.ID}, {"Mode", r.Mode}})
}

// newRelayMessage checks the options of relay send. Options not given stay
// unset, so they are not sent. No error echoes a value.
func newRelayMessage(p *parsed, from, replyTo, subject, text, html, mode, key string, to, cc, bcc []string) (api.NewRelayMessage, error) {
	if strings.TrimSpace(from) == "" {
		return api.NewRelayMessage{}, usageErr(errors.New("--from is required"))
	}
	if len(to) == 0 {
		return api.NewRelayMessage{}, usageErr(errors.New("give at least one --to"))
	}
	for _, list := range [][]string{to, cc, bcc} {
		for _, addr := range list {
			if strings.TrimSpace(addr) == "" {
				return api.NewRelayMessage{}, usageErr(errors.New("an address must not be empty"))
			}
		}
	}
	if p.given["reply-to"] && strings.TrimSpace(replyTo) == "" {
		return api.NewRelayMessage{}, usageErr(errors.New("an address must not be empty"))
	}
	if text == "" && html == "" {
		return api.NewRelayMessage{}, usageErr(errors.New("give a non-empty --text or --html"))
	}
	if mode != api.RelayLive && mode != api.RelayTest {
		return api.NewRelayMessage{}, usageErr(errors.New("invalid --mode: want live or test"))
	}
	if p.given["idempotency-key"] && (key == "" || len(key) > 255 || !visibleASCII(key)) {
		return api.NewRelayMessage{}, usageErr(errors.New("invalid --idempotency-key: want 1 to 255 visible ASCII characters"))
	}
	n := api.NewRelayMessage{From: from, To: to, Cc: cc, Bcc: bcc, Mode: mode}
	if p.given["reply-to"] {
		n.ReplyTo = &replyTo
	}
	if p.given["subject"] {
		n.Subject = &subject
	}
	if text != "" {
		n.Text = &text
	}
	if html != "" {
		n.HTML = &html
	}
	if p.given["idempotency-key"] {
		n.IdempotencyKey = &key
	}
	return n, nil
}

// relayMessageFilter checks the message filters and builds the filter. given
// says whether a value was supplied; prefix is "--" for flags and empty for
// tool inputs. An error never contains a value.
func relayMessageFilter(status, recipient, after, before string, given func(string) bool, prefix string) (api.RelayMessageFilter, error) {
	var f api.RelayMessageFilter
	if given("status") {
		if !api.ValidRelayStatus(status) {
			return f, fmt.Errorf("invalid %sstatus: want queued, delivered, bounced, failed, partial or suppressed", prefix)
		}
		f.Status = &status
	}
	if given("recipient") {
		if strings.TrimSpace(recipient) == "" {
			return f, errors.New("a recipient must not be empty")
		}
		f.Recipient = &recipient
	}
	for _, t := range []struct {
		name, value string
		dst         **time.Time
	}{{"after", after, &f.After}, {"before", before, &f.Before}} {
		if !given(t.name) {
			continue
		}
		v, err := time.Parse(time.RFC3339, t.value)
		if err != nil {
			return f, fmt.Errorf("invalid %s%s: want an RFC 3339 time, like 2026-12-01T00:00:00Z", prefix, t.name)
		}
		*t.dst = &v
	}
	if f.After != nil && f.Before != nil && !f.Before.After(*f.After) {
		return f, fmt.Errorf("%sbefore must be later than %safter", prefix, prefix)
	}
	return f, nil
}

func (a *app) relayMessagesList(args []string) error {
	var limit, status, recipient, after, before string
	p, err := a.parseCmd(cmdSpec{name: "relay messages list", output: true,
		usage: " [--status s] [--recipient <address>] [--after <time>] [--before <time>] [--limit n]", options: messagesListHelp,
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&status, "status", "", "")
			fs.StringVar(&recipient, "recipient", "", "")
			fs.StringVar(&after, "after", "", "")
			fs.StringVar(&before, "before", "", "")
			fs.StringVar(&limit, "limit", "", "")
		}}, args)
	if err != nil || p.handled {
		return err
	}
	f, err := relayMessageFilter(status, recipient, after, before, func(n string) bool { return p.given[n] }, "--")
	if err != nil {
		return usageErr(err)
	}
	n, err := parseLimit(p, limit)
	if err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	msgs, err := c.RelayMessages(context.Background(), f, n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, struct {
			Messages []api.RelayMessage `json:"messages"`
		}{msgs})
	}
	rows := make([][]string, 0, len(msgs))
	for _, m := range msgs {
		rows = append(rows, []string{m.ID, m.From, oneLine(m.Subject), m.Status, strconv.Itoa(m.RecipientCount), stamp(&m.CreatedAt)})
	}
	return writeTable(a.out, []string{"ID", "FROM", "SUBJECT", "STATUS", "RECIPIENTS", "CREATED"}, rows)
}

func (a *app) relayMessagesGet(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "relay messages get", output: true, arg: "message-id"}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "message"); err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	m, err := c.RelayMessage(context.Background(), p.arg)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, m)
	}
	return a.printRelayMessage(m)
}

func (a *app) printRelayMessage(m *api.RelayMessageDetail) error {
	err := writeFields(a.out, "", [][2]string{
		{"ID", m.ID},
		{"From", m.From},
		{"Reply to", dash(m.ReplyTo)},
		{"Subject", oneLine(m.Subject)},
		{"Status", m.Status},
		{"Size", strconv.FormatInt(m.SizeBytes, 10) + " bytes"},
		{"Created", stamp(&m.CreatedAt)},
		{"Completed", stamp(m.CompletedAt)},
	})
	if err != nil {
		return err
	}
	for i, d := range m.Deliveries {
		if _, err := a.out.Write([]byte("\nDelivery " + strconv.Itoa(i+1) + ":\n")); err != nil {
			return err
		}
		err := writeFields(a.out, "  ", [][2]string{
			{"Recipient", d.Recipient},
			{"Kind", d.Kind},
			{"Status", d.Status},
			{"Attempts", strconv.Itoa(d.AttemptCount)},
			{"Response", text(d.LastResponse)},
			{"Next attempt", stamp(d.NextAttemptAt)},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *app) relayDomainsList(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "relay domains list", output: true}, args)
	if err != nil || p.handled {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	ds, err := c.RelayDomains(context.Background())
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, struct {
			Domains []api.RelayDomain `json:"domains"`
		}{ds})
	}
	rows := make([][]string, 0, len(ds))
	for _, d := range ds {
		rows = append(rows, []string{d.ID, d.Domain, d.Status, stamp(d.VerifiedAt)})
	}
	return writeTable(a.out, []string{"ID", "DOMAIN", "STATUS", "VERIFIED"}, rows)
}

func (a *app) relayDomainsAdd(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "relay domains add", output: true, arg: "domain"}, args)
	if err != nil || p.handled {
		return err
	}
	if strings.TrimSpace(p.arg) == "" {
		return usageErr(errors.New(`relay domains add needs a domain (run "griklabs relay domains add -h")`))
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	r, err := c.ClaimRelayDomain(context.Background(), p.arg)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		err = writeJSON(a.out, r)
	} else {
		err = a.printRelayClaim(r)
	}
	if err != nil {
		return err
	}
	if a.errOut != nil {
		_, _ = fmt.Fprintf(a.errOut, "Publish this record, then run \"griklabs relay domains get %s\" until the status is verified.\n", r.ID)
	}
	return nil
}

func (a *app) printRelayClaim(r *api.RelayClaim) error {
	err := writeFields(a.out, "", [][2]string{
		{"ID", r.ID},
		{"Domain", r.Domain},
		{"Status", r.Status},
		{"Claimed", stamp(&r.ClaimedAt)},
		{"Expires", stamp(&r.ExpiresAt)},
	})
	if err != nil {
		return err
	}
	if _, err := a.out.Write([]byte("\n")); err != nil {
		return err
	}
	return writeTable(a.out, []string{"TYPE", "NAME", "VALUE"}, [][]string{
		{oneLine(r.Challenge.Type), oneLine(r.Challenge.Name), oneLine(r.Challenge.Value)},
	})
}

func (a *app) relayDomainsGet(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "relay domains get", output: true, arg: "domain-id"}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "domain"); err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	d, err := c.RelayDomain(context.Background(), p.arg)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, d)
	}
	return a.printRelayDomain(d)
}

func (a *app) printRelayDomain(d *api.RelayDomainDetail) error {
	err := writeFields(a.out, "", [][2]string{
		{"ID", d.ID},
		{"Domain", d.Domain},
		{"Status", d.Status},
		{"Claimed", stamp(&d.ClaimedAt)},
		{"Verified", stamp(d.VerifiedAt)},
		{"Expires", stamp(d.ExpiresAt)},
		{"Fallback", oneLine(d.Fallback)},
	})
	if err != nil {
		return err
	}
	if len(d.Records) == 0 {
		_, err := a.out.Write([]byte("\nRecords:  -\n"))
		return err
	}
	if _, err := a.out.Write([]byte("\n")); err != nil {
		return err
	}
	rows := make([][]string, 0, len(d.Records))
	for _, r := range d.Records {
		rows = append(rows, []string{oneLine(r.Purpose), oneLine(r.Type), oneLine(r.Name), oneLine(r.Value), yesNo(&r.Required), oneLine(r.Status)})
	}
	return writeTable(a.out, []string{"PURPOSE", "TYPE", "NAME", "VALUE", "REQUIRED", "STATUS"}, rows)
}

func (a *app) relaySandboxList(args []string) error {
	var limit string
	p, err := a.parseCmd(cmdSpec{name: "relay sandbox list", output: true, usage: " [--limit n]", options: limitHelp,
		flags: func(fs *flag.FlagSet) { fs.StringVar(&limit, "limit", "", "") }}, args)
	if err != nil || p.handled {
		return err
	}
	n, err := parseLimit(p, limit)
	if err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	msgs, err := c.RelaySandbox(context.Background(), n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, struct {
			Messages []api.SandboxMessage `json:"messages"`
		}{msgs})
	}
	rows := make([][]string, 0, len(msgs))
	for _, m := range msgs {
		rows = append(rows, []string{m.ID, m.From, oneLine(m.Subject), strconv.Itoa(m.RecipientCount), stamp(&m.CreatedAt)})
	}
	return writeTable(a.out, []string{"ID", "FROM", "SUBJECT", "RECIPIENTS", "CREATED"}, rows)
}

func (a *app) relaySandboxGet(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "relay sandbox get", output: true, arg: "message-id"}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "message"); err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	m, err := c.RelaySandboxMessage(context.Background(), p.arg)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, m)
	}
	return a.printSandboxMessage(m)
}

// recipientsOf joins the addresses of one kind, or "-" when there are none.
func recipientsOf(rs []api.RelayRecipient, kind string) string {
	var list []string
	for _, r := range rs {
		if r.Kind == kind {
			list = append(list, oneLine(r.Address))
		}
	}
	if len(list) == 0 {
		return "-"
	}
	return strings.Join(list, ", ")
}

func (a *app) printSandboxMessage(m *api.SandboxMessageDetail) error {
	err := writeFields(a.out, "", [][2]string{
		{"ID", m.ID},
		{"From", m.From},
		{"To", recipientsOf(m.Recipients, "to")},
		{"Cc", recipientsOf(m.Recipients, "cc")},
		{"Bcc", recipientsOf(m.Recipients, "bcc")},
		{"Subject", oneLine(m.Subject)},
		{"Size", strconv.FormatInt(m.SizeBytes, 10) + " bytes"},
		{"Created", stamp(&m.CreatedAt)},
		{"Parsed", yesNo(&m.Parsed)},
		{"HTML", yesNo(&m.HasHTML)},
		{"Attachments", strconv.Itoa(len(m.Attachments))},
	})
	if err != nil {
		return err
	}
	for i, at := range m.Attachments {
		if _, err := a.out.Write([]byte("\nAttachment " + strconv.Itoa(i+1) + ":\n")); err != nil {
			return err
		}
		err := writeFields(a.out, "  ", [][2]string{
			{"Filename", oneLine(at.Filename)},
			{"Type", oneLine(at.ContentType)},
			{"Size", strconv.FormatInt(at.SizeBytes, 10) + " bytes"},
		})
		if err != nil {
			return err
		}
	}
	if m.Text == nil {
		_, err := a.out.Write([]byte("\nText:  -\n"))
		return err
	}
	body := *m.Text
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	_, err = a.out.Write([]byte("\nText:\n" + body))
	return err
}

func (a *app) relaySuppressionsList(args []string) error {
	var limit, address string
	p, err := a.parseCmd(cmdSpec{name: "relay suppressions list", output: true, usage: " [--address <address>] [--limit n]", options: suppressionsListHelp,
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&address, "address", "", "")
			fs.StringVar(&limit, "limit", "", "")
		}}, args)
	if err != nil || p.handled {
		return err
	}
	var addr *string
	if p.given["address"] {
		if strings.TrimSpace(address) == "" {
			return usageErr(errors.New("an address must not be empty"))
		}
		addr = &address
	}
	n, err := parseLimit(p, limit)
	if err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	list, err := c.RelaySuppressions(context.Background(), addr, n)
	if err != nil {
		return err
	}
	if p.format == formatJSON {
		if list == nil {
			list = []api.RelaySuppression{}
		}
		return writeJSON(a.out, struct {
			Suppressions []api.RelaySuppression `json:"suppressions"`
		}{list})
	}
	rows := make([][]string, 0, len(list))
	for _, s := range list {
		rows = append(rows, []string{s.ID, oneLine(s.Address), oneLine(s.Reason), stamp(&s.CreatedAt)})
	}
	return writeTable(a.out, []string{"ID", "ADDRESS", "REASON", "CREATED"}, rows)
}

func (a *app) relaySuppressionsRemove(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "relay suppressions remove", output: true, arg: "suppression-id"}, args)
	if err != nil || p.handled {
		return err
	}
	if err := checkID(p, "suppression"); err != nil {
		return err
	}
	c, err := a.newClient(p.domain)
	if err != nil {
		return err
	}
	if err := c.RemoveRelaySuppression(context.Background(), p.arg); err != nil {
		return err
	}
	if p.format == formatJSON {
		return writeJSON(a.out, struct {
			ID      string `json:"id"`
			Removed bool   `json:"removed"`
		}{p.arg, true})
	}
	_, err = fmt.Fprintf(a.out, "Removed suppression %s.\n", p.arg)
	return err
}
