package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/griklabs/griklabs-cli/internal/api/relay"
)

// Modes of a relay send.
const (
	RelayLive = "live"
	RelayTest = "test"
)

// ErrInvalidMode is the error for a send mode that is not live or test. It
// never contains the value.
var ErrInvalidMode = errors.New("invalid mode: want live or test")

// RelayMessage is a sent message in a list. The body and headers are left out
// on purpose. The JSON tags are the CLI's output.
type RelayMessage struct {
	ID             string     `json:"id"`
	From           string     `json:"from"`
	Subject        string     `json:"subject"`
	Status         string     `json:"status"`
	RecipientCount int        `json:"recipient_count"`
	CreatedAt      time.Time  `json:"created_at"`
	CompletedAt    *time.Time `json:"completed_at"`
}

// RelayEvent is one step in the life of a delivery.
type RelayEvent struct {
	At       time.Time `json:"at"`
	Status   string    `json:"status"`
	Response string    `json:"response"`
}

// RelayDelivery is the delivery of a message to one recipient. Responses may
// span lines.
type RelayDelivery struct {
	ID            string       `json:"id"`
	Recipient     string       `json:"recipient"`
	Kind          string       `json:"kind"`
	Status        string       `json:"status"`
	AttemptCount  int          `json:"attempt_count"`
	LastResponse  *string      `json:"last_response"`
	NextAttemptAt *time.Time   `json:"next_attempt_at"`
	Timeline      []RelayEvent `json:"timeline"`
}

// RelayMessageDetail is a message with its deliveries. Its body, raw source and
// headers are left out on purpose.
type RelayMessageDetail struct {
	ID          string          `json:"id"`
	From        string          `json:"from"`
	ReplyTo     *string         `json:"reply_to"`
	Subject     string          `json:"subject"`
	Status      string          `json:"status"`
	SizeBytes   int64           `json:"size_bytes"`
	CreatedAt   time.Time       `json:"created_at"`
	CompletedAt *time.Time      `json:"completed_at"`
	Deliveries  []RelayDelivery `json:"deliveries"`
}

// RelayDomain is a sending domain.
type RelayDomain struct {
	ID         string     `json:"id"`
	Domain     string     `json:"domain"`
	Status     string     `json:"status"`
	ClaimedAt  time.Time  `json:"claimed_at"`
	VerifiedAt *time.Time `json:"verified_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
}

// NewRelayMessage is what a message is sent from. A nil field, or an empty
// list, is not sent. Mode must be RelayLive or RelayTest and is always sent.
type NewRelayMessage struct {
	From           string
	To, Cc, Bcc    []string
	ReplyTo        *string
	Subject        *string
	Text, HTML     *string
	Mode           string
	IdempotencyKey *string
}

// RelaySent is the reply of a send: the ID of the accepted message and the
// mode it was sent in.
type RelaySent struct {
	ID   string `json:"id"`
	Mode string `json:"mode"`
}

// SendRelayMessage sends a message in one request, and never retries: after a
// timeout the message may have been accepted. It refuses a mode other than
// live or test before any request.
func (c *Client) SendRelayMessage(ctx context.Context, n NewRelayMessage) (*RelaySent, error) {
	if n.Mode != RelayLive && n.Mode != RelayTest {
		return nil, ErrInvalidMode
	}
	mode := relay.SendMessageRequestMode(n.Mode)
	body := relay.SendMessageRequest{
		From:    n.From,
		To:      n.To,
		ReplyTo: n.ReplyTo,
		Subject: n.Subject,
		Text:    n.Text,
		Html:    n.HTML,
		Mode:    &mode,
	}
	if body.To == nil {
		body.To = []string{}
	}
	if len(n.Cc) > 0 {
		body.Cc = &n.Cc
	}
	if len(n.Bcc) > 0 {
		body.Bcc = &n.Bcc
	}
	params := &relay.SendMessageParams{IdempotencyKey: n.IdempotencyKey}
	var g relay.MessageAccepted
	if err := c.Call(ctx, "relay", func(server string) (*http.Request, error) {
		return relay.NewSendMessageRequest(server, params, body)
	}, &g); err != nil {
		return nil, err
	}
	if !ValidID(g.Id) {
		return nil, c.unexpectedAt("relay")
	}
	return &RelaySent{ID: c.clean(g.Id), Mode: n.Mode}, nil
}

func (c *Client) relayMessage(g relay.MessageSummary) (RelayMessage, error) {
	if g.Id == "" || g.CreatedAt.IsZero() {
		return RelayMessage{}, c.unexpectedAt("relay")
	}
	return RelayMessage{
		ID:             c.clean(g.Id),
		From:           c.clean(g.From),
		Subject:        c.clean(g.Subject),
		Status:         c.clean(string(g.Status)),
		RecipientCount: g.RecipientCount,
		CreatedAt:      g.CreatedAt.UTC(),
		CompletedAt:    utc(g.CompletedAt),
	}, nil
}

// RelayMessageFilter narrows a message list. A nil field is not sent. The
// recipient is sent as given; the API matches it exactly, ignoring case, among
// the to, cc and bcc addresses. After is inclusive and Before exclusive.
type RelayMessageFilter struct {
	Status    *string
	Recipient *string
	After     *time.Time
	Before    *time.Time
}

// ValidRelayStatus reports whether s is a message status the API knows.
func ValidRelayStatus(s string) bool { return relay.MessageStatus(s).Valid() }

// RelayMessages lists the account's messages that match the filter, in the
// API's order. The filter is sent with every page. A limit of 0 means all. The
// sandbox is not listed.
func (c *Client) RelayMessages(ctx context.Context, f RelayMessageFilter, limit int) ([]RelayMessage, error) {
	list, err := collect(limit, func(cursor *string, size int32) ([]RelayMessage, *string, error) {
		var g relay.MessageList
		n := int(size)
		build := func(server string) (*http.Request, error) {
			params := &relay.ListMessagesParams{Recipient: f.Recipient, After: f.After, Before: f.Before, Limit: &n, Cursor: cursor}
			if f.Status != nil {
				st := relay.MessageStatus(*f.Status)
				params.Status = &st
			}
			return relay.NewListMessagesRequest(server, params)
		}
		if err := c.Call(ctx, "relay", build, &g); err != nil {
			return nil, nil, err
		}
		if g.Messages == nil {
			return nil, nil, c.unexpectedAt("relay")
		}
		page := make([]RelayMessage, 0, len(g.Messages))
		for _, r := range g.Messages {
			m, err := c.relayMessage(r)
			if err != nil {
				return nil, nil, err
			}
			page = append(page, m)
		}
		return page, g.NextCursor, nil
	})
	if errors.Is(err, errPaging) {
		return nil, c.unexpectedAt("relay")
	}
	return list, err
}

// RelayMessage returns one message with its deliveries. Its body, raw source
// and headers are dropped.
func (c *Client) RelayMessage(ctx context.Context, id string) (*RelayMessageDetail, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	var g relay.MessageDetail
	if err := c.Call(ctx, "relay", func(server string) (*http.Request, error) {
		return relay.NewGetMessageRequest(server, id)
	}, &g); err != nil {
		return nil, err
	}
	if g.Id == "" || g.CreatedAt.IsZero() {
		return nil, c.unexpectedAt("relay")
	}
	d := &RelayMessageDetail{
		ID:          c.clean(g.Id),
		From:        c.clean(g.From),
		ReplyTo:     c.cleanPtr(g.ReplyTo, false),
		Subject:     c.clean(g.Subject),
		Status:      c.clean(string(g.Status)),
		SizeBytes:   g.SizeBytes,
		CreatedAt:   g.CreatedAt.UTC(),
		CompletedAt: utc(g.CompletedAt),
		Deliveries:  make([]RelayDelivery, 0, len(g.Deliveries)),
	}
	for _, r := range g.Deliveries {
		v := RelayDelivery{
			ID:            c.clean(r.Id),
			Recipient:     c.clean(r.Recipient),
			Kind:          c.clean(string(r.Kind)),
			Status:        c.clean(string(r.Status)),
			AttemptCount:  r.AttemptCount,
			LastResponse:  c.cleanPtr(r.LastResponse, true),
			NextAttemptAt: utc(r.NextAttemptAt),
			Timeline:      make([]RelayEvent, 0, len(r.Timeline)),
		}
		for _, e := range r.Timeline {
			v.Timeline = append(v.Timeline, RelayEvent{At: e.At.UTC(), Status: c.clean(e.Status), Response: c.cleanText(e.Response)})
		}
		d.Deliveries = append(d.Deliveries, v)
	}
	return d, nil
}

// RelayDomains lists the account's sending domains in the API's order.
func (c *Client) RelayDomains(ctx context.Context) ([]RelayDomain, error) {
	var g relay.DomainList
	if err := c.Call(ctx, "relay", relay.NewListDomainsRequest, &g); err != nil {
		return nil, err
	}
	if g.Domains == nil {
		return nil, c.unexpectedAt("relay")
	}
	out := make([]RelayDomain, 0, len(g.Domains))
	for _, r := range g.Domains {
		if r.Id == "" || r.ClaimedAt.IsZero() {
			return nil, c.unexpectedAt("relay")
		}
		out = append(out, RelayDomain{
			ID:         c.clean(r.Id),
			Domain:     c.clean(r.Domain),
			Status:     c.clean(string(r.Status)),
			ClaimedAt:  r.ClaimedAt.UTC(),
			VerifiedAt: utc(r.VerifiedAt),
			ExpiresAt:  utc(r.ExpiresAt),
		})
	}
	return out, nil
}

// DomainChallenge is the DNS record that proves the ownership of a domain.
type DomainChallenge struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// RelayClaim is a newly added sending domain with its ownership challenge.
type RelayClaim struct {
	ID        string          `json:"id"`
	Domain    string          `json:"domain"`
	Status    string          `json:"status"`
	ClaimedAt time.Time       `json:"claimed_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	Challenge DomainChallenge `json:"challenge"`
}

// RelayDNSRecord is a DNS record to publish for a domain, with its status.
type RelayDNSRecord struct {
	Purpose  string `json:"purpose"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	Required bool   `json:"required"`
	Status   string `json:"status"`
}

// RelayDomainDetail is a sending domain with the DNS records to publish.
type RelayDomainDetail struct {
	ID         string           `json:"id"`
	Domain     string           `json:"domain"`
	Status     string           `json:"status"`
	ClaimedAt  time.Time        `json:"claimed_at"`
	VerifiedAt *time.Time       `json:"verified_at"`
	ExpiresAt  *time.Time       `json:"expires_at"`
	Fallback   string           `json:"fallback"`
	Records    []RelayDNSRecord `json:"records"`
}

// ClaimRelayDomain adds a sending domain, sent as given, in one request and
// never retries: a rerun is answered with domain_already_claimed.
func (c *Client) ClaimRelayDomain(ctx context.Context, domain string) (*RelayClaim, error) {
	body := relay.ClaimDomainRequest{Domain: domain}
	var g relay.ClaimResponse
	if err := c.Call(ctx, "relay", func(server string) (*http.Request, error) {
		return relay.NewClaimDomainRequest(server, body)
	}, &g); err != nil {
		return nil, err
	}
	ch := g.Challenge
	if g.Id == "" || g.ClaimedAt.IsZero() || g.ExpiresAt.IsZero() || ch.Type == "" || ch.Name == "" || ch.Value == "" {
		return nil, c.unexpectedAt("relay")
	}
	return &RelayClaim{
		ID:        c.clean(g.Id),
		Domain:    c.clean(g.Domain),
		Status:    c.clean(g.Status),
		ClaimedAt: g.ClaimedAt.UTC(),
		ExpiresAt: g.ExpiresAt.UTC(),
		Challenge: DomainChallenge{Type: c.clean(ch.Type), Name: c.clean(ch.Name), Value: c.clean(ch.Value)},
	}, nil
}

// RelayDomain returns one sending domain with its DNS records. Fetching it is
// also how its verification is checked.
func (c *Client) RelayDomain(ctx context.Context, id string) (*RelayDomainDetail, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	var g relay.Domain
	if err := c.Call(ctx, "relay", func(server string) (*http.Request, error) {
		return relay.NewGetDomainRequest(server, id)
	}, &g); err != nil {
		return nil, err
	}
	if g.Id == "" || g.ClaimedAt.IsZero() {
		return nil, c.unexpectedAt("relay")
	}
	d := &RelayDomainDetail{
		ID:         c.clean(g.Id),
		Domain:     c.clean(g.Domain),
		Status:     c.clean(string(g.Status)),
		ClaimedAt:  g.ClaimedAt.UTC(),
		VerifiedAt: utc(g.VerifiedAt),
		ExpiresAt:  utc(g.ExpiresAt),
		Fallback:   c.clean(string(g.Fallback)),
		Records:    make([]RelayDNSRecord, 0, len(g.Records)),
	}
	for _, r := range g.Records {
		d.Records = append(d.Records, RelayDNSRecord{
			Purpose: c.clean(string(r.Purpose)), Type: c.clean(r.Type), Name: c.clean(r.Name),
			Value: c.clean(r.Value), Required: r.Required, Status: c.clean(r.Status),
		})
	}
	return d, nil
}

// RelayRecipient is one recipient of a sandbox message.
type RelayRecipient struct {
	Address string `json:"address"`
	Kind    string `json:"kind"`
}

// SandboxMessage is a test message in a list. Headers, raw source and bodies
// are left out on purpose. The JSON tags are the CLI's output.
type SandboxMessage struct {
	ID             string           `json:"id"`
	From           string           `json:"from"`
	Subject        string           `json:"subject"`
	Recipients     []RelayRecipient `json:"recipients"`
	RecipientCount int              `json:"recipient_count"`
	SizeBytes      int64            `json:"size_bytes"`
	CreatedAt      time.Time        `json:"created_at"`
}

// SandboxAttachment is the metadata of an attachment. Its content is never read.
type SandboxAttachment struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// SandboxMessageDetail is a test message with its text body. Its headers, raw
// source and HTML are left out on purpose; HasHTML says only that there is an
// HTML part.
type SandboxMessageDetail struct {
	ID             string              `json:"id"`
	From           string              `json:"from"`
	Subject        string              `json:"subject"`
	Recipients     []RelayRecipient    `json:"recipients"`
	RecipientCount int                 `json:"recipient_count"`
	SizeBytes      int64               `json:"size_bytes"`
	CreatedAt      time.Time           `json:"created_at"`
	Parsed         bool                `json:"parsed"`
	Text           *string             `json:"text"`
	HasHTML        bool                `json:"has_html"`
	Attachments    []SandboxAttachment `json:"attachments"`
}

func (c *Client) sandboxRecipients(in []relay.SandboxRecipient) []RelayRecipient {
	out := make([]RelayRecipient, 0, len(in))
	for _, r := range in {
		out = append(out, RelayRecipient{Address: c.clean(r.Address), Kind: c.clean(string(r.Kind))})
	}
	return out
}

func (c *Client) sandboxMessage(g relay.SandboxMessageSummary) (SandboxMessage, error) {
	if g.Id == "" || g.CreatedAt.IsZero() {
		return SandboxMessage{}, c.unexpectedAt("relay")
	}
	return SandboxMessage{
		ID:             c.clean(g.Id),
		From:           c.clean(g.From),
		Subject:        c.clean(g.Subject),
		Recipients:     c.sandboxRecipients(g.Recipients),
		RecipientCount: g.RecipientCount,
		SizeBytes:      g.SizeBytes,
		CreatedAt:      g.CreatedAt.UTC(),
	}, nil
}

// RelaySandbox lists the account's test messages in the API's order. A limit
// of 0 means all.
func (c *Client) RelaySandbox(ctx context.Context, limit int) ([]SandboxMessage, error) {
	list, err := collect(limit, func(cursor *string, size int32) ([]SandboxMessage, *string, error) {
		var g relay.SandboxMessageList
		n := int(size)
		build := func(server string) (*http.Request, error) {
			return relay.NewListSandboxMessagesRequest(server, &relay.ListSandboxMessagesParams{Limit: &n, Cursor: cursor})
		}
		if err := c.Call(ctx, "relay", build, &g); err != nil {
			return nil, nil, err
		}
		if g.Messages == nil {
			return nil, nil, c.unexpectedAt("relay")
		}
		page := make([]SandboxMessage, 0, len(g.Messages))
		for _, r := range g.Messages {
			m, err := c.sandboxMessage(r)
			if err != nil {
				return nil, nil, err
			}
			page = append(page, m)
		}
		return page, g.NextCursor, nil
	})
	if errors.Is(err, errPaging) {
		return nil, c.unexpectedAt("relay")
	}
	return list, err
}

// RelaySandboxMessage returns one test message with its text body. Its
// headers, raw source and HTML are dropped.
func (c *Client) RelaySandboxMessage(ctx context.Context, id string) (*SandboxMessageDetail, error) {
	if !ValidID(id) {
		return nil, ErrInvalidID
	}
	var g relay.SandboxMessageDetail
	if err := c.Call(ctx, "relay", func(server string) (*http.Request, error) {
		return relay.NewGetSandboxMessageRequest(server, id)
	}, &g); err != nil {
		return nil, err
	}
	if g.Id == "" || g.CreatedAt.IsZero() {
		return nil, c.unexpectedAt("relay")
	}
	d := &SandboxMessageDetail{
		ID:             c.clean(g.Id),
		From:           c.clean(g.From),
		Subject:        c.clean(g.Subject),
		Recipients:     c.sandboxRecipients(g.Recipients),
		RecipientCount: g.RecipientCount,
		SizeBytes:      g.SizeBytes,
		CreatedAt:      g.CreatedAt.UTC(),
		Parsed:         g.Parsed,
		Text:           c.cleanPtr(g.Text, true),
		HasHTML:        g.Html != nil,
		Attachments:    make([]SandboxAttachment, 0, len(g.Attachments)),
	}
	for _, a := range g.Attachments {
		d.Attachments = append(d.Attachments, SandboxAttachment{
			Filename: c.clean(a.Filename), ContentType: c.clean(a.ContentType), SizeBytes: a.SizeBytes,
		})
	}
	return d, nil
}

// RelaySuppression is an address the relay refuses to send to. The JSON tags
// are the CLI's output.
type RelaySuppression struct {
	ID        string    `json:"id"`
	Address   string    `json:"address"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// RelaySuppressions lists the suppressed addresses, newest first. A non-nil
// address is sent as given; the API matches it exactly, ignoring case. A limit
// of 0 means all.
func (c *Client) RelaySuppressions(ctx context.Context, address *string, limit int) ([]RelaySuppression, error) {
	list, err := collect(limit, func(cursor *string, size int32) ([]RelaySuppression, *string, error) {
		var g relay.SuppressionList
		n := int(size)
		build := func(server string) (*http.Request, error) {
			return relay.NewListSuppressionsRequest(server, &relay.ListSuppressionsParams{Address: address, Limit: &n, Cursor: cursor})
		}
		if err := c.Call(ctx, "relay", build, &g); err != nil {
			return nil, nil, err
		}
		if g.Suppressions == nil {
			return nil, nil, c.unexpectedAt("relay")
		}
		page := make([]RelaySuppression, 0, len(g.Suppressions))
		for _, r := range g.Suppressions {
			if r.Id == "" || r.CreatedAt.IsZero() {
				return nil, nil, c.unexpectedAt("relay")
			}
			page = append(page, RelaySuppression{
				ID:        c.clean(r.Id),
				Address:   c.clean(r.Address),
				Reason:    c.clean(string(r.Reason)),
				CreatedAt: r.CreatedAt.UTC(),
			})
		}
		return page, g.NextCursor, nil
	})
	if errors.Is(err, errPaging) {
		return nil, c.unexpectedAt("relay")
	}
	return list, err
}

// RemoveRelaySuppression removes one suppression in one request, never
// retried: a rerun after success is answered with suppression_not_found.
func (c *Client) RemoveRelaySuppression(ctx context.Context, id string) error {
	if !ValidID(id) {
		return ErrInvalidID
	}
	return c.Call(ctx, "relay", func(server string) (*http.Request, error) {
		return relay.NewDeleteSuppressionRequest(server, id)
	}, nil)
}
