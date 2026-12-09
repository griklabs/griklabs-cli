# EPIC-06 T4 — Message filters

## Context

`relay messages list` and `relay_list_messages` return the whole message log. To find
the bounced mail, or the mail sent to one person yesterday, you have to page through
everything. The API's `listMessages` already takes `status`, `recipient`, `after` and
`before`, and the pinned spec and generated client have them (`relay.ListMessagesParams`).
So this is CLI and MCP work only. **No spec change and no regeneration.**

Branch: `feat/epic-06-t4-message-filters`. It changes `internal/api/relay.go`, which
sends the key, so it is a sensitive surface: as in T1–T3, the PR is **not auto-merged**.
No new dependency. No anchored issues were found.

## Contract

**Deliverables**
- `--status`, `--recipient`, `--after` and `--before` on `relay messages list`, and the
  same inputs on `relay_list_messages`.
- API: `listMessages` already takes all four.

**Acceptance**
- Each filter, and all four together, return only matching messages, across pages too.

**Out of scope:** filters on any other list (sandbox, suppressions, domains); new output
columns; any change to unfiltered output; spec changes.

## API facts (from the Email Relay API)

- `status` ∈ `queued | delivered | bounced | failed | partial | suppressed` (the
  `MessageStatus` enum, with a generated `Valid()`).
- `recipient`: messages with a delivery to that address (to, cc or bcc), exact match,
  case-insensitive. The API does not log it.
- `after`: created **at or after** (RFC 3339). `before`: created **before** (RFC 3339)
  and must be later than `after`. Otherwise the API returns 400 `invalid_argument`.
- Filters apply to every page. The cursor comes from the filtered query.

## Decisions to approve (these become part of the `semver-contract`)

1. **`--status` is checked locally** against the enum with `relay.MessageStatus.Valid()`.
   Unknown → exit 2 `invalid --status: want queued, delivered, bounced, failed, partial or
   suppressed`, no request. This matches how `--mode` is checked. A new server status would
   need a CLI release, which is acceptable because the enum is in the pinned spec.
2. **`--recipient` is sent as typed**, like `--address` in T3. A value that is blank or
   only spaces → exit 2 `a recipient must not be empty`, nothing echoed, no request.
3. **`--after` / `--before` are RFC 3339 only** (epic decision 3), parsed with
   `time.Parse(time.RFC3339, …)`. Malformed → exit 2 `invalid --after: want an RFC 3339
   time, like 2026-12-01T00:00:00Z`, with the value **not echoed**. When both are given
   and `before` is not later than `after` → exit 2 `--before must be later than --after`,
   no request. The generated client then sends them in RFC 3339 form, so the instant
   is unchanged.
4. **Filters are additive.** With none given, the request and output are byte-identical
   to today. An empty result is an empty table / `{"messages": []}`, exit 0.
5. **MCP `relay_list_messages`** gains `status?`, `recipient?`, `after?`, `before?`
   (strings; empty = not given), checked by the same function as the CLI before the
   key is read. Errors are the same text without the `--` flag prefix. The description adds:
   "Filter by status, by recipient (exact address, ignoring case, any of to/cc/bcc), and
   by creation time: after is inclusive, before is exclusive, both RFC 3339." The result
   shape is unchanged.

## Implementation

1. **`internal/api/relay.go`**:
   - `type RelayMessageFilter struct { Status, Recipient *string; After, Before *time.Time }`.
   - `RelayMessages(ctx, f RelayMessageFilter, limit int)` copies the filter into
     `relay.ListMessagesParams` on **every** page next to `Limit`/`Cursor`. Status is cast to
     `relay.MessageStatus`.
   - Export a small checker `RelayMessageStatuses()` or `ValidRelayStatus(s string) bool` so
     `cmd` does not import the generated package directly (check how cmd uses the generated
     package today, and follow that).
2. **`cmd/griklabs/relay.go`**: a shared `relayMessageFilter(status, recipient, after,
   before string, given func(string) bool, prefix string) (api.RelayMessageFilter, error)`
   implements decisions 1–3. `relayMessagesList` registers the four flags, sets `usage`
   to ` [--status s] [--recipient <address>] [--after <time>] [--before <time>] [--limit n]`,
   and uses `messagesListHelp` (four flag lines + `limitHelp`), like `suppressionsListHelp`.
3. **`cmd/griklabs/mcp_relay_tools.go`**: `relayMessagesIn{Limit, Status, Recipient, After,
   Before}` replaces `listIn` for this tool, with jsonschema descriptions. Validation goes in
   the check func. The fetch func passes the filter.
4. **Docs**: README usage line for `relay messages list` with the new flags, plus a short
   paragraph with an example (`--status bounced --after 2026-12-01T00:00:00Z`). The tool
   count does not change (21/14). This plan goes in `docs/specs/EPIC-06-T4-message-filters.md`.
   On the board, T4 is done and EPIC-06 is marked ✅ Complete. There is no next task.

## Tests

Additions to `internal/api/relay_test.go`, `cmd/griklabs/mcp_relay_test.go`, and a new
`cmd/griklabs/relay_messages_filter_test.go` in the style of `relay_suppressions_test.go`.
No network, no real keychain.
- **Acceptance**: a fake server holds a mixed message set, filters by the query
  (status, case-insensitive recipient, `after` inclusive, `before` exclusive) and pages with
  a small page size. For each filter alone and all four together, CLI table, CLI JSON and
  MCP return exactly the matching IDs, **across ≥2 pages**. The server asserts that every
  page request carries the same filter params as the first.
- **Query**: exact query strings. Params are present only when given. Recipient is URL-encoded
  (`+`, `@`). Times are RFC 3339 and keep their instant (an offset input like
  `+02:00` is kept equal in time). There is no filter param when none is given (the existing tests stay
  unchanged).
- **Usage (exit 2, no request, value not echoed)**: unknown status, blank recipient,
  malformed after/before (date only, a Unix number, a missing zone), and before ≤ after.
  The same cases go through MCP as tool errors before the key is read.
- **Errors**: 400 `invalid_argument` exits 4 with the code. 401 exits 3.
- **`-h`** shows the new flags. **MCP listing**: the description and the input schema hold the
  four new fields. The counts are unchanged.

## Verification

1. In `devenv shell`: `go mod tidy -diff`, `go build ./...`, `go vet ./...`,
   `golangci-lint run`, `go test -race ./...`, `make check-generated` (which must be a no-op).
2. With the built binary and a fake `HOME`: `relay messages list --status nope` exits 2,
   `--after 2026-12-01` exits 2, and with valid filters and no key it exits 3.
3. By hand (owner): `relay messages list --status delivered --after <today>` against the
   real API.

Intended version bump: minor. Nothing is tagged here.
