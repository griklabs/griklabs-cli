// Package api is the client for the GrikLabs HTTP APIs.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const maxBody = 1 << 20

// Client calls the services at <service>.<Domain> with the API key.
type Client struct {
	HTTP      *http.Client
	Domain    string
	Key       string
	UserAgent string
}

// NewHTTPClient returns the http.Client the CLI uses by default.
func NewHTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second}
}

// ParseDomain accepts a bare host name and returns it lower-cased. The error
// never contains the value, which may be a key typed by mistake.
func ParseDomain(s string) (string, error) {
	d := strings.ToLower(s)
	ok := d != "" && !strings.HasPrefix(d, ".") && !strings.HasSuffix(d, ".") && !strings.Contains(d, "..")
	for _, r := range d {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.' {
			ok = false
		}
	}
	if !ok {
		return "", errors.New("invalid domain: want a bare host name such as griklabs.com")
	}
	return d, nil
}

// Error is an error reply from the API.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// clean makes server text safe to show. It drops first and redacts second, so
// dropped characters cannot reassemble the key.
func (c *Client) clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
	if c.Key != "" {
		s = strings.ReplaceAll(s, c.Key, "[redacted]")
	}
	return s
}

// Do sends the request to https://<service>.<Domain><path> and decodes a 2xx
// JSON reply into out, or ignores its body when out is nil. Errors never contain the key or raw response body.
func (c *Client) Do(ctx context.Context, method, service, path string, out any) error {
	domain, err := ParseDomain(c.Domain)
	if err != nil {
		return err
	}
	host := service + "." + domain
	req, err := http.NewRequestWithContext(ctx, method, "https://"+host+path, nil)
	if err != nil {
		return errors.New("invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	hc := http.Client{}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	// A redirect could carry the key to another host or to plain HTTP.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	resp, err := hc.Do(req)
	if err != nil {
		// Only the inner cause is shown, cleaned: the url.Error wrapper quotes the URL.
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
			return fmt.Errorf("request to %s timed out", host)
		}
		cause := err
		var ue *url.Error
		if errors.As(err, &ue) {
			cause = ue.Err
		}
		return fmt.Errorf("cannot reach %s: %s", host, c.clean(cause.Error()))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("cannot read the reply from %s", host)
	}

	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct{ Code, Message string }
		}
		if json.Unmarshal(body, &e) != nil || e.Error.Code == "" {
			return fmt.Errorf("%s returned %s", host, c.clean(resp.Status))
		}
		return &Error{Status: resp.StatusCode, Code: c.clean(e.Error.Code), Message: c.clean(e.Error.Message)}
	}
	if out != nil && json.Unmarshal(body, out) != nil {
		return c.unexpected(host)
	}
	return nil
}

func (c *Client) unexpected(host string) error {
	return fmt.Errorf("unexpected response from %s", host)
}

// Whoami is the reply of GET /v1/whoami.
type Whoami struct {
	Account struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"` // null reads as empty
	} `json:"account"`
	PlanCode string `json:"plan_code"`
	Key      struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"key"`
}

// Whoami returns the account the key belongs to.
func (c *Client) Whoami(ctx context.Context) (*Whoami, error) {
	var w Whoami
	if err := c.Do(ctx, http.MethodGet, "id", "/v1/whoami", &w); err != nil {
		return nil, err
	}
	w.Account.ID = c.clean(w.Account.ID)
	w.Account.DisplayName = c.clean(w.Account.DisplayName)
	w.PlanCode = c.clean(w.PlanCode)
	w.Key.ID = c.clean(w.Key.ID)
	w.Key.Name = c.clean(w.Key.Name)
	if w.Account.ID == "" {
		d, _ := ParseDomain(c.Domain)
		return nil, c.unexpected("id." + d)
	}
	return &w, nil
}

// RevokeSelf revokes the key the client holds.
func (c *Client) RevokeSelf(ctx context.Context) error {
	return c.Do(ctx, http.MethodPost, "id", "/v1/keys/self/revoke", nil)
}
