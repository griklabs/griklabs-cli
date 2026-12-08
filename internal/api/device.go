package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

const (
	clientID      = "griklabs-cli"
	deviceGrant   = "urn:ietf:params:oauth:grant-type:device_code"
	defaultPoll   = 5 * time.Second
	maxDeviceTime = time.Hour
)

// deviceMessages are shown after the code of the errors that end a login.
var deviceMessages = map[string]string{
	"access_denied": "the login was denied",
	"expired_token": `the login expired, run "griklabs login" again`,
}

// DeviceExpired is the error for a code that has run out, as the server
// reports it.
func DeviceExpired() *Error {
	return &Error{Status: http.StatusBadRequest, Code: "expired_token", Message: deviceMessages["expired_token"]}
}

// DeviceAuth is the reply of the device authorization request.
type DeviceAuth struct {
	DeviceCode              string // secret: never shown
	UserCode                string
	VerificationURI         string
	VerificationURIComplete string // empty when absent or invalid
	ExpiresIn               time.Duration
	Interval                time.Duration
	Issued                  time.Time // when the reply started to arrive
}

func visibleASCII(s string) bool {
	for _, r := range s {
		if r < '!' || r > '~' {
			return false
		}
	}
	return true
}

// validVerificationURL accepts an https URL with a host, no user info and only
// visible ASCII.
func validVerificationURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && s != "" && visibleASCII(s) && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// seconds converts a count of seconds, capped at an hour.
func seconds(n int64) time.Duration {
	return min(time.Duration(min(n, int64(maxDeviceTime/time.Second)))*time.Second, maxDeviceTime)
}

// DeviceAuthorize starts a device login at the id service. It sends no key.
// host names this machine and is left out when empty.
func (c *Client) DeviceAuthorize(ctx context.Context, host string) (*DeviceAuth, error) {
	form := url.Values{"client_id": {clientID}}
	if host != "" {
		form.Set("host", host)
	}
	r, err := c.send(ctx, http.MethodPost, "id", "/v1/device/authorize", form, "")
	if err != nil {
		return nil, err
	}
	if r.status/100 != 2 {
		return nil, c.deviceError(r, "")
	}
	var v struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int64  `json:"expires_in"`
		Interval                int64  `json:"interval"`
	}
	if json.Unmarshal(r.body, &v) != nil {
		return nil, c.unexpected(r.host)
	}
	user := c.clean(v.UserCode, v.DeviceCode)
	if v.DeviceCode == "" || user == "" || v.ExpiresIn <= 0 || !validVerificationURL(v.VerificationURI) {
		return nil, c.unexpected(r.host)
	}
	a := &DeviceAuth{
		DeviceCode:      v.DeviceCode,
		UserCode:        user,
		VerificationURI: v.VerificationURI,
		ExpiresIn:       seconds(v.ExpiresIn),
		Interval:        defaultPoll,
		Issued:          r.at,
	}
	if validVerificationURL(v.VerificationURIComplete) {
		a.VerificationURIComplete = v.VerificationURIComplete
	}
	if v.Interval > 0 {
		a.Interval = seconds(v.Interval)
	}
	return a, nil
}

// DeviceToken asks once whether the login was approved and returns the new
// API key. While it is not, the error is an *Error with the code
// authorization_pending or slow_down. It sends no key.
func (c *Client) DeviceToken(ctx context.Context, deviceCode string) (string, error) {
	form := url.Values{"grant_type": {deviceGrant}, "client_id": {clientID}, "device_code": {deviceCode}}
	r, err := c.send(ctx, http.MethodPost, "id", "/v1/device/token", form, deviceCode)
	if err != nil {
		return "", err
	}
	if r.status/100 != 2 {
		return "", c.deviceError(r, deviceCode)
	}
	var v struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(r.body, &v) != nil || v.AccessToken == "" {
		return "", c.unexpected(r.host)
	}
	return v.AccessToken, nil
}

// isCode reports whether s is lower-case letters and underscores.
func isCode(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && r != '_' {
			return false
		}
	}
	return true
}

// deviceError turns a non-2xx reply in the flat format {"error": "<code>"}
// into an *Error. Any other code or shape is shown as the status only, so a
// reply cannot echo a secret.
func (c *Client) deviceError(r *reply, secret string) error {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(r.body, &e) != nil || !isCode(e.Error) {
		return c.statusError(r, secret)
	}
	return &Error{Status: r.status, Code: e.Error, Message: deviceMessages[e.Error]}
}
