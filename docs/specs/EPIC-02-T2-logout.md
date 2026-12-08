# EPIC-02 T2 — Stored key and `logout`

## Context

The CLI only takes its key from `GRIKLABS_API_KEY`. This adds a key stored in the
OS keychain, which T3's `login` will write, and `logout`, which revokes and
deletes it. Branch: `feat/epic-02-t2-logout`. It handles an API key, so the PR
gets its own human review and is not auto-merged.

## Contract

**Deliverables**
- The key in the OS keychain on macOS, Linux and Windows, one per domain, with
  cgo off.
- A clear error where there is no keychain, pointing to `GRIKLABS_API_KEY`.
- Commands read the stored key when `GRIKLABS_API_KEY` is not set.
- `griklabs logout`: `POST /v1/keys/self/revoke`, then delete the stored key. A
  `401` deletes it too. On any other failure the key is kept and the command fails.

**Acceptance**
- `logout` leaves no stored key, and the server has revoked it.
- With `GRIKLABS_API_KEY` set, `logout` says so, revokes nothing and deletes nothing.
- A key stored for one domain is not used for another.

**Out of scope:** `login`; several accounts per domain; a key in a config file;
distinct exit codes; workflow files.

## Decisions

- **New dependency: `github.com/zalando/go-keyring` v0.2.8** (MIT), plus its
  `wincred`, `godbus/dbus` and `x/sys`. It covers all three systems without cgo,
  and on macOS passes the key on stdin, not in process arguments. The standard
  library has no keychain access.
- **macOS limit:** without cgo, access goes through `/usr/bin/security`, so other
  programs run by the same user can read the key without a prompt.
- **Every write and delete is read back.** The library can report success when
  the user dismisses a keychain prompt.
- **`logout` with `GRIKLABS_API_KEY` set exits 1**: nothing was logged out.
- **`logout` with no stored key exits 0**: it is already done.
- **A blank `GRIKLABS_API_KEY` counts as not set**, as in T1.
- **Only a `401` in the API's error format counts as a dead key.** Any other
  `401` did not come from the API, so the key is kept.

## Output

On stdout, exit 0:

```
Logged out of griklabs.com.
Not logged in to griklabs.com.
```

On stderr, exit 1:

```
griklabs: GRIKLABS_API_KEY is set, so nothing was logged out: unset it and try again
griklabs: cannot use the system keychain: set GRIKLABS_API_KEY instead
griklabs: the key is revoked but still in the system keychain: run "griklabs logout" again
griklabs: invalid stored API key
```

With neither key, the error stays `no API key: set GRIKLABS_API_KEY`. A failed
revocation shows the API or network error as it is.

## Implementation

**`internal/keychain/keychain.go`** (new): the only importer of go-keyring.
- `Store struct{}` with `Get(domain) (string, error)`, `Set(domain, key) error`
  and `Delete(domain) error`. Service `griklabs-cli`, user = domain.
- `ErrNotFound`, and `ErrUnavailable` with the text above. Every library error
  maps to one of them; its own text is never shown.
- `Set` reads the key back and compares. `Delete` requires a following `Get` to
  find nothing; deleting a missing key succeeds. A mismatch is `ErrUnavailable`.
- `Set` has no caller until T3.

**`internal/api/client.go`**
- `Do` with a nil `out` ignores the body of a 2xx reply.
- `(*Client) RevokeSelf(ctx) error`: `POST /v1/keys/self/revoke`, service `id`.

**`cmd/griklabs/client.go`**: still the only place that reads the key.
- `app.keys`, an interface with the three `Store` methods; `main` sets
  `keychain.Store{}`.
- `newClient(domain)`: parse the domain; use the env key if not blank; otherwise
  `keys.Get` with the parsed, lower-cased domain. The keychain is not touched when
  the env key is set. The visible-ASCII check covers both; an empty or bad stored
  key gives `invalid stored API key`.
- `ErrNotFound` becomes a named `errNoKey` (text unchanged), so `logout` can
  detect it with `errors.Is`.
- `parseDomainFlag(name, args)`: the flag parsing and `-h` text now in `whoami`,
  shared with `logout`. `whoami`'s output does not change.

**`cmd/griklabs/logout.go`** (new):
1. Parse flags and the domain.
2. Env key not blank: the error above, even if that key is malformed.
3. `newClient`. `errNoKey`: print `Not logged in to <domain>.`
4. `RevokeSelf`. Continue on success or on `*api.Error` with status 401; return
   any other error.
5. `keys.Delete`. Failure: the "revoked but still in the system keychain" error.
   Running again gets a 401 and deletes it.
6. Print `Logged out of <domain>.`

**`cmd/griklabs/main.go`**: the `keys` field, the `logout` command, its help line.

**`.github/CODEOWNERS`**: add `/internal/keychain/**` and `/cmd/griklabs/logout.go`.

**`docs/`**: this spec as `docs/specs/EPIC-02-T2-logout.md`; the board (T2 done,
T3 next).

## Tests

No network, no real key, no real keychain: an in-memory fake store in
`cmd/griklabs`, go-keyring's `MockInit` in `internal/keychain`.

- **Keychain:** round trip; two domains kept apart; overwrite; delete of a missing
  key; not found; a library error containing the key does not show it.
  Read-back failures are tested through an unexported provider seam.
- **Key choice** (`whoami`): stored key sent when env is unset or blank; env wins
  and the store gets no calls; a key for another domain sends no request; domain
  upper-cased on the command line finds its key; no keychain; invalid or empty
  stored key sends no request.
- **Logout success:** exact output; one HTTPS `POST` to `id.<domain>` with the
  stored key; the key gone afterwards; other domains' keys kept; 200 and 204.
- **Logout 401:** deleted, exit 0. A 401 without an API error body: kept, fails.
- **Logout kept:** 403, 429, 500, a redirect, a timeout, a connection failure.
- **Logout, env set** (valid and malformed): no request, no store call.
- **Logout, other:** nothing stored; no keychain; delete failure, then a second
  run that succeeds; `-h`; unknown flag; extra argument; bad domain.
- **Order:** no delete before the revocation reply.
- **Leaks:** every case asserts that the key is absent from output and errors.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`.
2. `CGO_ENABLED=0 go build ./...` for darwin, linux and windows on amd64 and arm64.
3. Run the built binary: `help`, `logout -h`, and `logout` with a dummy
   `GRIKLABS_API_KEY` (exit 1). No request is sent.
4. By hand, owner, macOS, with a disposable key:
   `security add-generic-password -s griklabs-cli -a griklabs.com -w` (it prompts),
   then `griklabs whoami`, `griklabs logout`, and `griklabs whoami` again, which
   reports no API key.

Intended version bump: minor (new command). Nothing is tagged here.
