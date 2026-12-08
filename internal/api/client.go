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

	"github.com/griklabs/griklabs-cli/internal/api/account"
)

const maxBody = 32 << 20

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

// ErrInvalidDomain is the error of ParseDomain.
var ErrInvalidDomain = errors.New("invalid domain: want a bare host name such as griklabs.com")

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
		return "", ErrInvalidDomain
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
// dropped characters cannot reassemble the key. Each extra secret is redacted
// too.
func (c *Client) clean(s string, extra ...string) string {
	return c.scrub(s, false, extra...)
}

// cleanText is clean for text that may span lines: it keeps \n and \t.
func (c *Client) cleanText(s string, extra ...string) string {
	return c.scrub(s, true, extra...)
}

func (c *Client) scrub(s string, keepSpace bool, extra ...string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) || keepSpace && (r == '\n' || r == '\t') {
			return r
		}
		return -1
	}, s)
	for _, k := range append([]string{c.Key}, extra...) {
		if k != "" {
			s = strings.ReplaceAll(s, k, "[redacted]")
		}
	}
	return s
}

// tempError is a failure worth retrying that has no API error behind it.
type tempError struct{ msg string }

func (e *tempError) Error() string { return e.msg }

// ReplyError is a reply the CLI cannot use: a non-2xx status not in the API's
// format, or a 2xx body it cannot read. It is not an *Error.
type ReplyError struct {
	Status int // 0 when unknown
	msg    string
}

func (e *ReplyError) Error() string { return e.msg }

// Unexpected is the error for a reply from host that the CLI cannot read.
func Unexpected(host string) error {
	return &ReplyError{msg: "unexpected response from " + host}
}

func temporaryStatus(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

// IsTemporary reports whether err is a transport failure, a 429 or a 5xx,
// however it is wrapped.
func IsTemporary(err error) bool {
	var te *tempError
	if errors.As(err, &te) {
		return true
	}
	var re *ReplyError
	if errors.As(err, &re) {
		return temporaryStatus(re.Status)
	}
	var ae *Error
	return errors.As(err, &ae) && temporaryStatus(ae.Status)
}

// IsReply reports whether err is a reply from the server, an *Error or a
// *ReplyError, however it is wrapped.
func IsReply(err error) bool {
	var ae *Error
	var re *ReplyError
	return errors.As(err, &ae) || errors.As(err, &re)
}

// reply is a complete HTTP reply.
type reply struct {
	host   string
	status int
	text   string    // the status, e.g. "404 Not Found"
	body   []byte    // at most maxBody bytes
	at     time.Time // when the headers arrived
}

// send sends the request to https://<service>.<Domain><path>. A non-nil form
// goes in the body, never the query. Authorization is sent only when Key is
// set. Errors never contain the key or secret.
func (c *Client) send(ctx context.Context, method, service, path string, form url.Values, secret string) (*reply, error) {
	host, err := c.host(service)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+host+path, body)
	if err != nil {
		return nil, errors.New("invalid request")
	}
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return c.transmit(req, host, secret)
}

// host is <service>.<Domain>.
func (c *Client) host(service string) (string, error) {
	domain, err := ParseDomain(c.Domain)
	if err != nil {
		return "", err
	}
	return service + "." + domain, nil
}

// transmit adds the User-Agent and Accept headers, sends req to host and reads
// the reply. It follows no redirect. Errors never contain the key or secret.
func (c *Client) transmit(req *http.Request, host, secret string) (*reply, error) {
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
			return nil, &tempError{fmt.Sprintf("request to %s timed out", host)}
		}
		cause := err
		var ue *url.Error
		if errors.As(err, &ue) {
			cause = ue.Err
		}
		return nil, &tempError{fmt.Sprintf("cannot reach %s: %s", host, c.clean(cause.Error(), secret))}
	}
	at := time.Now()
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, &tempError{fmt.Sprintf("cannot read the reply from %s", host)}
	}
	return &reply{host: host, status: resp.StatusCode, text: resp.Status, body: b, at: at}, nil
}

// statusError is the error for a non-2xx reply that is not in the API's format.
func (c *Client) statusError(r *reply, secret string) error {
	msg := fmt.Sprintf("%s returned %s", r.host, c.clean(r.text, secret))
	return &ReplyError{Status: r.status, msg: msg}
}

// Do sends the request to https://<service>.<Domain><path> and decodes a 2xx
// JSON reply into out, or ignores its body when out is nil. Errors never contain the key or raw response body.
func (c *Client) Do(ctx context.Context, method, service, path string, out any) error {
	r, err := c.send(ctx, method, service, path, nil, "")
	if err != nil {
		return err
	}
	return c.decode(r, out)
}

// Call sends the request that build makes for https://<service>.<Domain>, such
// as a generated New...Request, and decodes a 2xx JSON reply into out. It
// sends nothing unless the request is still for that scheme and host, and it
// adds the key only after that check.
func (c *Client) Call(ctx context.Context, service string, build func(server string) (*http.Request, error), out any) error {
	host, err := c.host(service)
	if err != nil {
		return err
	}
	req, err := build("https://" + host)
	if err != nil || req == nil || req.URL == nil {
		return errors.New("invalid request")
	}
	if req.URL.Scheme != "https" || req.URL.Host != host || req.URL.User != nil || (req.Host != "" && req.Host != host) {
		return fmt.Errorf("refusing to send a request that is not for %s", host)
	}
	req = req.WithContext(ctx)
	if req.Header == nil {
		req.Header = http.Header{}
	}
	req.Header.Del("Authorization")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	r, err := c.transmit(req, host, "")
	if err != nil {
		return err
	}
	return c.decode(r, out)
}

// decode turns a reply into an *Error, or fills out from a 2xx body. Errors
// never contain the key or the raw body.
func (c *Client) decode(r *reply, out any) error {
	if r.status/100 != 2 {
		var e struct {
			Error struct{ Code, Message string }
		}
		if json.Unmarshal(r.body, &e) != nil || e.Error.Code == "" {
			return c.statusError(r, "")
		}
		return &Error{Status: r.status, Code: c.clean(e.Error.Code), Message: c.clean(e.Error.Message)}
	}
	if out != nil && json.Unmarshal(r.body, out) != nil {
		return c.unexpected(r)
	}
	return nil
}

func (c *Client) unexpected(r *reply) error {
	return &ReplyError{Status: r.status, msg: "unexpected response from " + r.host}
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
	var g account.WhoamiResponse
	if err := c.Call(ctx, "id", account.NewGetWhoamiRequest, &g); err != nil {
		return nil, err
	}
	var w Whoami
	w.Account.ID = c.clean(g.Account.Id)
	if g.Account.DisplayName != nil {
		w.Account.DisplayName = c.clean(*g.Account.DisplayName)
	}
	w.PlanCode = c.clean(g.PlanCode)
	w.Key.ID = c.clean(g.Key.Id)
	w.Key.Name = c.clean(g.Key.Name)
	if w.Account.ID == "" {
		d, _ := ParseDomain(c.Domain)
		return nil, Unexpected("id." + d)
	}
	return &w, nil
}

// RevokeSelf revokes the key the client holds.
func (c *Client) RevokeSelf(ctx context.Context) error {
	return c.Do(ctx, http.MethodPost, "id", "/v1/keys/self/revoke", nil)
}
