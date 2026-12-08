package api

import (
	"context"
	"net/http"

	"github.com/griklabs/griklabs-cli/internal/api/email"
)

// EmailCheck is the signals of one address check. A nil pointer is unknown or
// none. The JSON tags are the CLI's output.
type EmailCheck struct {
	Normalized    *string `json:"normalized"`
	Domain        *string `json:"domain"`
	SyntaxValid   bool    `json:"syntax_valid"`
	MXPresent     *bool   `json:"mx_present"`
	MXProvider    *string `json:"mx_provider"`
	SPF           *bool   `json:"spf"`
	DMARC         *string `json:"dmarc"`
	Disposable    *bool   `json:"disposable"`
	Alias         *bool   `json:"alias"`
	Confusable    *bool   `json:"confusable"`
	Blocklisted   *bool   `json:"blocklisted"`
	Allowlisted   *bool   `json:"allowlisted"`
	Suggestion    *string `json:"suggestion"`
	CanonicalHash *string `json:"canonical_hash"`
	DataVersion   string  `json:"data_version"`
	Partial       bool    `json:"partial"`
	OverCap       bool    `json:"over_cap"`
}

// CheckEmail checks address, which is sent as given.
func (c *Client) CheckEmail(ctx context.Context, address string) (*EmailCheck, error) {
	var g email.CheckResponse
	build := func(server string) (*http.Request, error) {
		return email.NewCheckAddressRequest(server, email.CheckRequest{Email: address})
	}
	if err := c.Call(ctx, "email", build, &g); err != nil {
		return nil, err
	}
	// Without it a failed reply would read as a real "no".
	if g.DataVersion == "" {
		return nil, c.unexpectedAt("email")
	}
	var dmarc *string
	if g.Dmarc != nil {
		v := string(*g.Dmarc)
		dmarc = &v
	}
	return &EmailCheck{
		Normalized:    c.cleanPtr(g.Normalized, false),
		Domain:        c.cleanPtr(g.Domain, false),
		SyntaxValid:   g.SyntaxValid,
		MXPresent:     g.MxPresent,
		MXProvider:    c.cleanPtr(g.MxProvider, false),
		SPF:           g.Spf,
		DMARC:         c.cleanPtr(dmarc, false),
		Disposable:    g.Disposable,
		Alias:         g.Alias,
		Confusable:    g.Confusable,
		Blocklisted:   g.Blocklisted,
		Allowlisted:   g.Allowlisted,
		Suggestion:    c.cleanPtr(g.Suggestion, false),
		CanonicalHash: c.cleanPtr(g.CanonicalHash, false),
		DataVersion:   c.clean(g.DataVersion),
		Partial:       g.Partial,
		OverCap:       g.OverCap,
	}, nil
}
