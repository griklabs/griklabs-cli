# EPIC-02 — Sign in

**Goal:** `griklabs login` signs in through the browser, `whoami` shows the
account, and `logout` revokes the key. In CI, `GRIKLABS_API_KEY` replaces login.

**Depends on:** C1. Every task handles an API key, so none is auto-merged.

## Rules for every task

- The key never appears in output, logs, errors or process arguments.
- A login ends with an ordinary `gk_` API key, sent as `Authorization: Bearer`.
- `GRIKLABS_API_KEY`, when set, wins over the stored key.
- Service hosts are built in as `<service>.<domain>`, `id.` for the account API.
  The domain is `griklabs.com`; `--domain` or `GRIKLABS_DOMAIN` replaces it.
  There is no setting per service and no discovery call.
- A stored key belongs to the domain it was issued on and is never sent to
  another. All requests use HTTPS.
- Tests use a local fake server: no network, no real key.

## T1 — API client and `whoami`

**Deliverables**
- Command and flag parsing that can hold subcommands, with `help` and `version`
  unchanged.
- An HTTP client with the domain rule, timeouts, and
  `User-Agent: griklabs-cli/<version> (<os>/<arch>)`.
- `griklabs whoami`: `GET /v1/whoami` with `GRIKLABS_API_KEY`. Shows the account,
  the plan and the key's name; the account's display name can be null.
- API errors, `{"error": {"code", "message"}}`, shown with their code unchanged.

**Acceptance**
- With a valid key, `whoami` prints the account. Without one, it says how to
  supply one and exits non-zero.
- A `401` shows `unauthorized`. No error path prints the key.
- `--domain` wins over `GRIKLABS_DOMAIN`, which wins over the default.

**Out of scope:** the stored key, `login`, `--output`.

## T2 — Stored key and `logout`

**Deliverables**
- The key in the OS keychain on macOS, Linux and Windows, one per domain.
  Release builds have cgo off, so the library must work without it.
- A clear error where there is no keychain, pointing to `GRIKLABS_API_KEY`.
- Commands read the stored key when `GRIKLABS_API_KEY` is not set.
- `griklabs logout`: `POST /v1/keys/self/revoke`, then delete the stored key. A
  `401` means the key is already dead, so it is deleted too. On any other
  failure the key is kept and the command fails.

**Acceptance**
- `logout` leaves no stored key, and the server has revoked it.
- With `GRIKLABS_API_KEY` set, `logout` says so, revokes nothing and deletes nothing.
- A key stored for one domain is not used for another.

**Out of scope:** several accounts per domain; a key in a config file.

## T3 — `login`

**Deliverables**
- `griklabs login`, the OAuth device flow (RFC 8628):
  1. `POST /v1/device/authorize`, form-encoded, with `client_id=griklabs-cli` and
     `host` set to the machine's name.
  2. Print the code and the URL, and open the browser when possible.
  3. Poll `POST /v1/device/token` at the server's `interval`, adding 5 seconds on
     each `slow_down`, until a key arrives or the login ends.
  4. Store the key and show the account.
- Device errors are flat, `{"error": "<code>"}`, unlike the rest of the API.
- Logging in again stores the new key, then revokes the old one. If that
  revocation fails, warn; the login still succeeds.
- Check that the keychain works before starting: the server issues the key only
  once.

**Acceptance**
- `login`, `whoami`, `logout` work end to end. The owner checks this against a
  live server.
- A second `login` leaves one live key for the machine.
- Denied, expired and interrupted logins exit non-zero and store nothing.
- Without a browser, the printed code and URL are enough.

**Out of scope:** any other way to sign in.
