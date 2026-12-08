# EPIC-02 T3 — `login`

## Context

The CLI can use and revoke a stored key, but nothing creates one. This adds
`griklabs login`, the OAuth device flow (RFC 8628), and completes EPIC-02.
Branch: `feat/epic-02-t3-login`. It handles an API key, so the PR gets human
review and is not auto-merged.

## Contract

**Deliverables**
- `griklabs login`: start the flow, print the code and URL, open the browser when
  possible, poll for the key, store it, show the account.
- Poll at the server's `interval`, adding 5 seconds on each `slow_down`.
- Flat device errors, `{"error": "<code>"}`.
- A second login stores the new key, then revokes the old one. If the revocation
  fails, warn; the login still succeeds.
- The keychain is checked before starting: the server issues the key only once.

**Acceptance**
- `login`, `whoami`, `logout` work end to end (owner, live server).
- A second `login` leaves one live key for the machine.
- Denied, expired and interrupted logins exit non-zero and store nothing.
- Without a browser, the printed code and URL are enough.

**Out of scope:** any other way to sign in; flags beyond `--domain`; distinct exit
codes; simultaneous logins on one machine.

## Decisions

The epic leaves these open:

- **With `GRIKLABS_API_KEY` set, `login` refuses and exits 1**, as `logout` does.
  The variable wins over the stored key, so the new key would go unused.
- **Keychain check:** write, read back and delete a dummy entry named `_check`,
  which cannot be a domain. The real entry is not touched.
- **An interrupt never loses a key.** A poll in flight is allowed to finish. If it
  brought a key, that key is revoked, not stored. A second Ctrl-C quits at once.
- **If storing fails,** revoke the new key and put back what was there before.
- **Temporary poll failures are retried** until the code expires: network errors,
  429 and 5xx, each adding 5 seconds to the interval.
- **If `whoami` fails after the key is stored,** warn and exit 0.
- **The "no API key" error now also suggests `griklabs login`.**
- **No new dependencies.** The browser is opened with the system's own command.

## Output

On stdout, exit 0 (the last three lines are `whoami`'s):

```
Open https://<portal>/device and enter the code BCDF-GHJK
Waiting for approval...
Logged in to griklabs.com.
Account:  Ada (a1)
Plan:     free
Key:      CLI · laptop
```

Warnings on stderr, exit 0:

```
griklabs: warning: the previous key was not revoked: <error>
griklabs: warning: cannot show the account: <error>
```

Errors on stderr, exit 1:

```
griklabs: GRIKLABS_API_KEY is set, so nothing was logged in: unset it and try again
griklabs: access_denied: the login was denied
griklabs: expired_token: the login expired, run "griklabs login" again
griklabs: login interrupted
griklabs: the new key could not be stored and was revoked: check the system keychain
griklabs: the new key could not be stored or revoked: revoke it in your account
griklabs: login interrupted, and the new key could not be revoked: revoke it in your account
griklabs: no API key: run "griklabs login" or set GRIKLABS_API_KEY
```

Other API and network errors are shown as they are.

## Implementation

**`internal/api/client.go`**: move the sending half of `Do` (URL, headers, no
redirects, size limit, transport errors) into a helper that can also take a form
body, shared with the device calls. Send `Authorization` only when `Key` is set.
`Do` behaves as before.

**`internal/api/device.go`** (new), service `id`, no key sent:
- `DeviceAuthorize(ctx, host) (*DeviceAuth, error)`: form `client_id=griklabs-cli`
  and `host`. Require a device code, a user code, a positive `expires_in`, and an
  `https` `verification_uri` with a host, no user info and only visible ASCII. An
  invalid `verification_uri_complete` is dropped. Interval defaults to 5; both
  durations are capped at an hour. The user code is cleaned for display.
- `DeviceToken(ctx, deviceCode) (string, error)`: form `grant_type`
  (`urn:ietf:params:oauth:grant-type:device_code`), `client_id`, `device_code`.
- Flat errors become the existing `*Error`. A code is shown only if it is
  lower-case letters and underscores; anything else gives `<host> returned
  <status>`, so a reply cannot echo a secret.
- `IsTemporary(err)`: transport failures, 429, 5xx.

**`internal/keychain/keychain.go`**: `Store.Check() error`, using `Set` and
`Delete`. Also added to the `keyStore` interface and its fake.

**`cmd/griklabs/client.go`**: split the keyless part of `newClient` into a helper
that takes the parsed domain and a key. New `errNoKey` text.

**`cmd/griklabs/whoami.go`**: split out the request and printing, for `login`.

**`cmd/griklabs/login.go`** (new): `login(args)` parses the arguments, refuses when
the env key is set, sets up the interrupt and SIGTERM context (restoring the
default handler after the first signal), and calls `deviceLogin(ctx, domain)`:
1. `keys.Check`, then `keys.Get` for the old key. Not found is fine; an unusable
   old value is overwritten and not revoked; any other error stops here.
2. `DeviceAuthorize`. Print the URL and code, then open
   `verification_uri_complete`, else `verification_uri`. Ignore a failure to open.
3. Loop until the deadline: wait the interval or the interrupt, then
   `DeviceToken` with `context.WithoutCancel`. `authorization_pending`: continue.
   `slow_down` or temporary: interval + 5 s. Anything else ends the login.
4. The key must start with `gk_` and be visible ASCII. If interrupted by now,
   revoke it and fail. From here, interrupts are ignored.
5. `keys.Set`. On failure: revoke the new key, restore the old one (or delete),
   and fail.
6. Revoke the old key if there was one and it differs. A `401` in the API's
   format means it is already dead: no warning.
7. Print `Logged in to <domain>.` and the account.

**`cmd/griklabs/browser.go`** (new): `open` on macOS, `xdg-open` on Linux, `rundll32
url.dll,FileProtocolHandler` on Windows; started without waiting, no output. Not
tried over SSH, or on Linux without a display.

**`cmd/griklabs/main.go`**: the `login` command and help line; `errOut`,
`hostname` and `openURL` fields on `app`.

**`.github/CODEOWNERS`**: add `/cmd/griklabs/login.go`. **`README.md`**: a short
"Sign in" section. **`docs/`**: this spec as `docs/specs/EPIC-02-T3-login.md`; the
board (T3 done, EPIC-03 T1 next).

## Tests

No network, real key, real keychain or browser. Polling uses `testing/synctest`,
so time is fake and no clock needs injecting; these tests call `deviceLogin`,
since signal handling does not run inside it.

- **Success:** exact output; the order and form of every request, all HTTPS to
  `id.<domain>`; no `Authorization` on device calls; the key stored for the
  lower-cased domain only.
- **Polling:** exact times for pending, one and two `slow_down`s, a network error,
  429 and 500; default interval.
- **Ends, nothing stored, old key kept and not revoked:** denied, expired by the
  server, expired locally, unknown code, malformed reply, bad key, bad URL.
- **Interrupt:** during authorize, during the wait, and during a poll that returns
  a key (revoked, not stored; and when that revocation fails).
- **Second login:** set before revoke; revocation fails (warns, exit 0); 401 (no
  warning); unusable old key; other domains untouched.
- **Storing fails:** new key revoked, old restored; and when revoking fails too.
- **No request sent:** env key set (valid or malformed), keychain check fails, bad
  arguments, `-h`.
- **Other:** `whoami` fails after storing; browser cannot open; no host name.
- **Keychain `Check`:** success leaves nothing; write, read-back and delete failures.
- **Leaks:** every case asserts that no key or device code is in output or errors.
- Existing tests change only for the new `errNoKey` text and the fake's `Check`.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`.
2. `CGO_ENABLED=0 go build ./...` for darwin, linux and windows on amd64 and arm64.
3. Run the built binary: `help`, `login -h`, and `login` with a dummy
   `GRIKLABS_API_KEY` (exit 1). No request is sent.
4. By hand, owner, live server: `login`, `whoami`, `login` again (one `CLI · <host>`
   key left in the account), `logout`; then `login` denied, and `login` with Ctrl-C.

Intended version bump: minor (new command). Nothing is tagged here.
