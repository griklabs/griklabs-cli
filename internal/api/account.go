package api

import (
	"context"
	"net/http"
	"time"

	"github.com/griklabs/griklabs-cli/internal/api/account"
)

// unmeteredCap is the cap from which a limit counts as unmetered.
const unmeteredCap = 1_000_000

// Key is an API key of the account. The JSON tags are the CLI's output.
type Key struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// Limit is one limit of the account. Cap is nil when Unmetered. The JSON tags
// are the CLI's output.
type Limit struct {
	Product   string `json:"product"`
	LimitKey  string `json:"limit_key"`
	Used      int64  `json:"used"`
	Cap       *int64 `json:"cap"`
	Unmetered bool   `json:"unmetered"`
	Level     string `json:"level"`
}

// unexpectedAt is the error for a reply from the service that lacks something.
func (c *Client) unexpectedAt(service string) error {
	d, _ := ParseDomain(c.Domain)
	return Unexpected(service + "." + d)
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// Keys lists the account's keys, revoked ones included, in the API's order.
func (c *Client) Keys(ctx context.Context) ([]Key, error) {
	var g account.KeyList
	if err := c.Call(ctx, "id", account.NewListKeysRequest, &g); err != nil {
		return nil, err
	}
	if g.Keys == nil {
		return nil, c.unexpectedAt("id")
	}
	keys := make([]Key, 0, len(g.Keys))
	for _, k := range g.Keys {
		if k.Id == "" || k.CreatedAt.IsZero() {
			return nil, c.unexpectedAt("id")
		}
		keys = append(keys, Key{
			ID:         c.clean(k.Id),
			Name:       c.clean(k.Name),
			CreatedAt:  k.CreatedAt.UTC(),
			LastUsedAt: utc(k.LastUsedAt),
			RevokedAt:  utc(k.RevokedAt),
		})
	}
	return keys, nil
}

// Limits lists every limit of the account, in the API's order. A cap of
// 1000000 or more is unmetered.
func (c *Client) Limits(ctx context.Context) ([]Limit, error) {
	all := true
	build := func(server string) (*http.Request, error) {
		return account.NewListAccountLimitsRequest(server, &account.ListAccountLimitsParams{All: &all})
	}
	var g account.AccountLimitList
	if err := c.Call(ctx, "id", build, &g); err != nil {
		return nil, err
	}
	if g.Limits == nil {
		return nil, c.unexpectedAt("id")
	}
	limits := make([]Limit, 0, len(g.Limits))
	for _, l := range g.Limits {
		out := Limit{
			Product:  c.clean(l.Product),
			LimitKey: c.clean(l.LimitKey),
			Used:     l.Used,
			Level:    c.clean(string(l.Level)),
		}
		if l.Cap >= unmeteredCap {
			out.Unmetered = true
		} else {
			cp := l.Cap
			out.Cap = &cp
		}
		limits = append(limits, out)
	}
	return limits, nil
}
