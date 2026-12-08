# EPIC-02 T1 — API client and `whoami`

## Context

The CLI only has `help` and `version`. This adds the first API call, `whoami`,
and the HTTP client and command handling that later sign-in tasks build on.
Branch: `feat/epic-02-t1-whoami`. It handles an API key, so the PR gets its own
human review and is not auto-merged.

## Contract

**Deliverables**
- Command and flag parsing that can hold subcommands; `help` and `version`
  behave as before (the help text gains `whoami`).
- An HTTP client with the domain rule, timeouts, and
  `User-Agent: griklabs-cli/<version> (<os>/<arch>)`.
- `griklabs whoami`: `GET /v1/whoami` with `GRIKLABS_API_KEY`.
- API errors shown with their code unchanged.

**Acceptance**
- With a valid key, `whoami` prints the account. Without one, it says how to
  supply one and exits non-zero.
- A `401` shows `unauthorized`. No error path prints the key.
- `--domain` wins over `GRIKLABS_DOMAIN`, which wins over `griklabs.com`.

**Out of scope:** the stored key, `login`, `--output`, distinct exit codes,
retries, generated clients.

## Decisions

- **Standard library only** (`flag`, `net/http`), per `lean-deps`. Nested commands
  such as `cron jobs list` reuse the same dispatch function.
- **Flags follow the command**: `griklabs whoami --domain example.com`. Flags
  before the command can be added later without breaking anything.
- **Redirects are not followed**, so the key cannot reach another host or HTTP.
- **Every failure exits 1.** EPIC-03 T2 defines exit codes.

## Output

```
$ griklabs whoami
Account:  Ada (3f1c2a52-8a5e-4a53-9f1e-0d6b7a2c9e11)
Plan:     free
Key:      CLI · laptop
```

With a null or empty display name, the account line shows only the id. Errors
go to stderr:

```
griklabs: unauthorized: authentication required
griklabs: no API key: set GRIKLABS_API_KEY
griklabs: id.griklabs.com returned 502 Bad Gateway
```

## Implementation

**`internal/api/client.go`** (new)
- `Client{HTTP *http.Client, Domain, Key, UserAgent string}`, and
  `NewHTTPClient()` with a 30 s total timeout. `Client` refuses redirects
  whichever `http.Client` it is given, without modifying the caller's.
- `ParseDomain(s) (string, error)`: lower-cases and accepts only a bare host name
  (letters, digits, hyphens, dots). Rejects a scheme, port, path, user info or
  empty value, without echoing the value.
- `(*Client) Do(ctx, method, service, path string, out any) error`: sends to
  `https://<service>.<domain><path>` with the bearer key, `User-Agent` and
  `Accept: application/json`. Reads at most 1 MiB. Success is any 2xx.
- `Error{Status int, Code, Message string}`, printed as `code: message`. A
  non-2xx reply without a valid error body (empty `code` included) becomes
  `<host> returned <status>`; the body is never printed.
- Text from the server passes through one cleaner before display: replace any
  occurrence of the key with `[redacted]`, and drop non-printable characters so
  a reply cannot send terminal escapes. Invalid JSON on success gives
  `unexpected response from <host>`.
- `(*Client) Whoami(ctx) (*Whoami, error)`, service `id`. The response is
  `{"account": {"id", "display_name": string|null}, "plan_code",
  "key": {"id", "name"}}`. A reply without an account id is an unexpected
  response.

**`cmd/griklabs/main.go`**
- An `app` struct carries stdout, `getenv` and the `*http.Client`, so tests
  can inject them. `run` becomes its method.
- A `command{name, run}` list and a `dispatch` function that a command group can
  call again for its own subcommands. `help` and `version` aliases, and the
  unknown-command error, stay as they are.

**`cmd/griklabs/client.go`** (new): the only place that reads the key.
- Registers `--domain` on a command's `FlagSet`; the default is
  `GRIKLABS_DOMAIN`, or `griklabs.com` when that is unset or empty.
- Reads `GRIKLABS_API_KEY`, trimmed. Empty: `no API key: set GRIKLABS_API_KEY`.
  Characters outside visible ASCII: an error that does not show the value.
- User-Agent from `version()`, with the parentheses trimmed from `(devel)`.

**`cmd/griklabs/whoami.go`** (new): parse flags, call the API, print. `-h` prints
the command's usage and exits 0. Extra arguments are an error that does not echo
them.

**`.github/CODEOWNERS`**: add `/internal/api/**` and `/cmd/griklabs/client.go`.

**`docs/`**: this spec as `docs/specs/EPIC-02-T1-whoami.md`; the progress board
row updated (T1 done, T2 next).

## Tests

Table-driven, no network, no real key: `httptest.NewTLSServer`, or a stub
`RoundTripper` where only the request matters.

- **Success:** named account, null name, empty name; exact output.
- **Request:** method, `https`, host `id.<domain>`, path, bearer and User-Agent.
- **Domain:** flag over env over default; empty env; each invalid form, with no
  request sent.
- **Key:** unset, blank, surrounding whitespace, invalid characters; no request
  sent when there is no usable key.
- **Errors:** 401 and 429 with the code unchanged; non-JSON 502; a 2xx with bad
  JSON or no account id; timeout; connection failure.
- **Leaks:** every error case asserts that the key is absent, including a server
  that echoes it in `message`. A redirect is not followed: the target gets no
  request.
- **Terminal escapes** in the display name, key name and error message are removed.
- **Commands:** existing tests keep passing; `whoami -h`, unknown flag, extra argument.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`.
2. Run the built binary: `help`, `version`, and `whoami` with no key (exit 1).
3. By hand, owner: `GRIKLABS_API_KEY=… griklabs whoami` against a live server.

Intended version bump: minor (new command). Nothing is tagged here.
