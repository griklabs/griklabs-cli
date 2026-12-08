# EPIC-05 T1 — `relay` commands

## Context

EPIC-03 gave the CLI generated clients and commands for four APIs. This task adds
the fifth, Email Relay, so a person or a CI job can send email and see what
happened to it. T2 adds the same to the MCP server.

Branch: `feat/epic-05-t1-relay`. It changes `internal/api/` and `internal/specs/`,
sensitive surfaces, so the PR is not auto-merged. How the key is read and sent does
not change.

## Contract

**Deliverables**
- The Email Relay spec, pinned and generated as in EPIC-03 T1.
- `relay send`: live by default; `--mode test` sends to the sandbox.
- `relay messages list|get` and `relay domains list`.

**Acceptance**
- A sent message shows in `relay messages list`; a test one is not delivered.
- A refused send shows the API's code.

**Out of scope:** adding domains; suppressions; SMTP credentials; MCP tools (T2);
reading the sandbox; attachments and custom headers on send; list filters other than
`--limit`; a domain's DNS records; a message's body and headers.

## Decisions to approve

These become the `semver-contract`.

**Commands.** All take `--domain` and `--output`.

```
griklabs relay send --from <address> --to <address>... [--cc <address>]...
                    [--bcc <address>]... [--reply-to <address>] [--subject <text>]
                    [--text <text>] [--html <html>] [--mode live|test]
                    [--idempotency-key <key>]
griklabs relay messages list [--limit n]
griklabs relay messages get <message-id>
griklabs relay domains list
```

- **Bad usage exits 2, before the key is read, and echoes no value.** `relay send`
  needs `--from`, at least one `--to`, and a non-empty `--text` or `--html`. No empty
  address. `--to`, `--cc` and `--bcc` repeat; a value is one address, never split on
  commas. The API checks the addresses themselves.
- **`--mode` must be `live` or `test`, and is always sent.** An empty or mistyped
  value, such as an unset CI variable, must never become a live send.
- **One request, no retry by the CLI.** After a timeout the message may have been accepted.
  `--idempotency-key` (1 to 255 visible ASCII characters) makes a rerun safe.
- **A test message is not in `messages list`:** the API keeps it in the separate sandbox.
  The output names the mode and the README says where the message went.
- `messages get` exits 0 even when a delivery failed: the command succeeded.
- **A message's body, raw source and headers are never printed**, in either format.

**JSON.** Every field is always present, `null` when absent; times in UTC.

`relay send`: `{"id": "…", "mode": "live"}`

`messages list`:

```json
{"messages": [
  {"id": "…", "from": "a@example.com", "subject": "Hi", "status": "delivered",
   "recipient_count": 1, "created_at": "…", "completed_at": null}
]}
```

`messages get`:

```json
{
  "id": "…", "from": "a@example.com", "reply_to": null, "subject": "Hi",
  "status": "delivered", "size_bytes": 512, "created_at": "…", "completed_at": "…",
  "deliveries": [
    {"id": "…", "recipient": "b@example.com", "kind": "to", "status": "delivered",
     "attempt_count": 1, "last_response": "250 OK", "next_attempt_at": null,
     "timeline": [{"at": "…", "status": "delivered", "response": "250 OK"}]}
  ]
}
```

`domains list`:

```json
{"domains": [
  {"id": "…", "domain": "example.com", "status": "verified", "claimed_at": "…",
   "verified_at": "…", "expires_at": null}
]}
```

**Tables**

```
ID:    …
Mode:  live

ID  FROM           SUBJECT  STATUS     RECIPIENTS  CREATED
…   a@example.com  Hi       delivered  1           2026-01-02T03:00:00Z

ID  DOMAIN       STATUS    VERIFIED
…   example.com  verified  2026-01-02T03:00:00Z
```

`messages get` prints `Label:  value` lines (ID, From, Reply to, Subject, Status, Size,
Created, Completed), then one indented block per delivery (Recipient, Kind, Status,
Attempts, Response, Next attempt), laid out as `cron runs get` does attempts. The timeline
is JSON only. An empty subject shows as `-`.

## Implementation

**Spec.** In `internal/specs/tool.go` add service `relay` (host `relay`,
`/openapi.json`) with `sendMessage`, `listMessages`, `getMessage`, `listDomains`; T2
needs no more. The orchestrator refreshes it from a local file with
`make specs SRC="relay=<file>"`, giving `internal/api/specs/relay.json` and
`internal/api/relay/relay.gen.go`. Do this first: it proves the generator handles the
spec. Reword the `Makefile` comment that says "all four".

**`internal/api/relay.go`** (new), modelled on `internal/api/uptime.go`:
- `RelayMessage`, `RelayMessageDetail`, `RelayDelivery`, `RelayEvent`, `RelayDomain`,
  `NewRelayMessage`, `RelaySent`; `Client.SendRelayMessage`, `RelayMessages(ctx, limit)`,
  `RelayMessage(ctx, id)`, `RelayDomains(ctx)`.
- Reuse `Client.Call` (service `relay`), the generated `relay.New…Request` builders,
  `collect`, `clean`, `cleanPtr`, `cleanText`, `utc`, `ValidID`, `unexpectedAt`.
- A missing list, a send reply whose ID is not a UUID, or an item without an ID or
  creation time (domain: claim time) is an unexpected response. Null `deliveries` or
  `timeline` become `[]`. Server responses may span lines: keep newlines in JSON, use
  `oneLine` in tables.
- `SendRelayMessage` refuses a mode other than `live` or `test`, so T2 gets the same guard.

**`internal/api/client.go`**: raise `maxBody` from 16 to 32 MiB. `getMessage` carries the raw
message, up to about 27 MiB as base64; today a large one would fail as unreadable.

**`cmd/griklabs/relay.go`** (new): groups `relay`, `relay messages`, `relay domains`, the
commands and their printing. Reuse `app.group`, `parseCmd`, `parseLimit`, `checkID`,
`stringList`, `writeTable`, `writeFields`, `stamp`, `dash`, `oneLine`, `visibleASCII`.

**Docs**: `main.go` usage and command list, `README.md`, this plan as
`docs/specs/EPIC-05-T1-relay.md`, and the board (T1 done, T2 next).

No new dependency.

## Tests

`cmd/griklabs/relay_test.go`, `internal/api/relay_test.go`. No network, no real keychain;
reuse `runCron`, `runCronStored` and `one` from `cron_test.go`.
- **Each command:** exact table and JSON; the request's method, host, path, query, key
  and body; control characters and an echoed key cleaned in both formats.
- **Send:** minimal body (exactly `from`, `to`, `text`, `mode: live`) and full body; `--mode
  test` sends `"mode":"test"`; repeated recipients in order; `Idempotency-Key` sent only
  when given; a 500 or a timeout makes one request.
- **Send, bad usage:** each missing option; `--mode ""` and `--mode Test`; an empty address;
  empty, 256-character and non-ASCII idempotency keys: exit 2, no request, no key read,
  value not echoed.
- **Refused send:** `from_domain_not_verified`, `all_recipients_suppressed`,
  `quota_exceeded` and `sandbox_daily_cap_exceeded` shown unchanged with exit 4; 401 exits 3.
- **Paging** for `messages list`: two pages, complete and in order; `--limit`; a repeated
  cursor; an error on page two leaves stdout empty.
- **IDs:** missing, extra, `..`, a key: exit 2, no request, not echoed.
- **Output:** body, raw source and headers never shown; a multi-line server response; absent
  optional fields; a message reply over 16 MiB is read.
- **Bad replies**, empty lists, and `-h` of each command and group. Existing tests pass
  unchanged.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`, `make check-generated`, inside `devenv shell`.
2. `make specs SRC=…` a second time changes nothing; read the pinned spec in full for
   internal details before pushing.
3. Run the built binary: `relay`, `relay messages get ..`, `relay send` with no options,
   `relay domains list` with no key; check `$?` is 2, 2, 2 and 3.
4. By hand, owner: `relay domains list`; `relay send --mode test`, which must not arrive;
   `relay send` live, then find it with `relay messages list` and `get`.

Intended version bump: minor. Nothing is tagged here.
