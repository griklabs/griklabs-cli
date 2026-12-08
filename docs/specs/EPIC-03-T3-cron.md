# EPIC-03 T3 — `cron`

## Context

T1 generated the cron API client and T2 set the output and exit-code contract. This
task adds the first product commands, and the list paging that T4 reuses.

Branch: `feat/epic-03-t3-cron`. It changes `internal/api` and `client.go`, which
handle the API key, so the PR is not auto-merged.

## Contract

**Deliverables**
- `cron jobs list|get|create|pause|resume`. Pause and resume set `enabled` with
  `PATCH /v1/jobs/{id}`.
- `cron runs list <job>` and `cron runs get <run>`. The second shows each attempt
  with its error and response snippet.
- Lists fetch every page, or stop at `--limit`. T4 reuses this.

**Acceptance**
- Each command works in both formats.
- A rejected create shows the API's code, and a list over one page is complete.

**Out of scope:** deleting, editing and triggering jobs; notification settings
(including setting `callback_url`); filters by tag or status; tags, timeout and
retries on create; retrying requests; spec or generated-code changes.

## Decisions to approve

These become the `semver-contract`.

**Commands.** All take `--domain` and `--output`. Options may come before or after
the ID.

```
griklabs cron jobs list [--limit n]
griklabs cron jobs get <job-id>
griklabs cron jobs create --name <name> --url <url> (--cron <expr> | --every <duration>)
                          [--timezone <tz>] [--method <method>]
                          [--header 'Name: value']... [--body <text>]
griklabs cron jobs pause <job-id>
griklabs cron jobs resume <job-id>
griklabs cron runs list <job-id> [--limit n]
griklabs cron runs get <run-id>
```

- `--every` is a duration such as `5m`, in whole seconds. An option not given is not
  sent, so the API's default applies.
- The CLI checks only what it needs to build the request: required options, exactly
  one schedule, `--every`, `--header` syntax, a positive `--limit`, and that an ID is
  a UUID. Failures exit 2, before the key is read, and echo no value. The API checks
  the rest.
- The UUID check matters: an ID goes in the URL path, so `..` would reach another
  endpoint and a pasted key would end up in a URL.
- A failed run is still a successful `runs get`: exit 0.

**Job headers and body are never printed**, in either format: they often hold
credentials. They can be added later; removing them could not.

**JSON.** Lists: `{"jobs": [...]}` and `{"runs": [...]}`. The other commands print
one bare object. Every field is always present, `null` when absent; times in UTC.

```json
{
  "id": "…", "name": "Nightly", "enabled": true,
  "schedule_kind": "cron", "cron_expr": "0 3 * * *", "interval_seconds": null,
  "timezone": "UTC", "target_url": "https://example.com/hook", "http_method": "POST",
  "callback_url": null, "timeout_seconds": 30, "max_retries": 3, "tags": [],
  "floor_clamped": false,
  "last_run_at": null, "next_run_at": "2026-01-03T03:00:00Z",
  "created_at": "…", "updated_at": "…"
}
```

```json
{
  "id": "…", "job_id": "…", "status": "failed", "attempt": 1,
  "scheduled_for": "…", "started_at": "…", "finished_at": "…",
  "response_status": 500, "response_ms": 120, "error": "…", "created_at": "…",
  "attempts": [
    {"attempt_no": 1, "started_at": "…", "finished_at": "…",
     "response_status": 500, "response_ms": 120, "error": "…", "response_snippet": "…"}
  ]
}
```

`attempts` is only in `runs get`. (Shown compact; real output is indented as in T2.)

**Tables.** API order, RFC 3339 UTC times, `-` for none. A paused job's next run is `-`.

```
ID  NAME     SCHEDULE         STATUS  NEXT RUN
…   Nightly  0 3 * * * (UTC)  active  2026-01-03T03:00:00Z
…   Ping     every 5m0s       paused  -

ID  STATUS  SCHEDULED             FINISHED              HTTP  MS
…   failed  2026-01-02T03:00:00Z  2026-01-02T03:00:01Z  500   120
```

`jobs get|create|pause|resume` print `Label:  value` lines, like `whoami`. `runs get`
does too, then one block per attempt with its error and snippet, each on one line.

## Implementation

**`internal/api/page.go`** (new): a generic, unexported
`collect[T](limit, fetch) ([]T, error)`, where `fetch(cursor *string, size int32)`
returns items, next cursor and error. Limit 0 means all.
- Page size 100 (the API's maximum), or what remains of the limit if less. Truncate
  to the limit.
- Stop on a null or empty cursor. An empty page with a cursor is not the end. A cursor
  seen before is an unexpected response, so a bad server cannot loop it forever.
- Any error fails the whole list: never print a partial one as complete.

**`internal/api/client.go`**: raise `maxBody` from 1 MiB to 16 MiB. A page of 100 jobs
with large bodies and headers (each up to 64 KiB) can reach about 13 MiB, and today
would fail as an unexpected response.

**`internal/api/account.go`**: turn `unexpectedID` into a helper that takes the service.

**`internal/api/cron.go`** (new): `Job`, `NewJob`, `Run`, `Attempt`, `RunDetail`;
`Client.Jobs`, `Job`, `CreateJob`, `SetJobEnabled`, `Runs`, `Run`; and `ValidID` (UUID).
- As in `account.go`: `Client.Call` with service `cron` and the generated
  `cron.New…Request` builders; own structs with the JSON tags above; strings through
  `c.clean`; UTC times.
- The methods that take an ID also refuse an invalid one, so EPIC-04 gets the check.
- `SetJobEnabled` sends only `enabled`.
- `clean` drops newlines. Errors and snippets use a variant that keeps `\n` and `\t`,
  still redacting the key; the table view collapses whitespace.
- A missing list or `attempts`, or an item without an ID or creation time, is an
  unexpected response. A null `tags` becomes `[]`; a zero `next_run_at` becomes null.

**`cmd/griklabs/client.go`**: extend `parseFlags` so a command can add its own
options, help text and a number of arguments, with options and arguments in any order.
Existing commands, messages and help stay the same.

**`cmd/griklabs/keys.go`**: move the group logic of `keysGroup` into a shared
`app.group`, which `keys`, `cron`, `cron jobs` and `cron runs` use. An unknown
subcommand is still not echoed.

**`cmd/griklabs/cron.go`, `cron_runs.go`** (new): the commands and their printing.
**`output.go`**: helpers for a time and for label lines.

**Docs**: `main.go` usage and `README.md`; this plan as
`docs/specs/EPIC-03-T3-cron.md`; the board (T3 done, T4 next).

No new dependency.

## Tests

No network, no real keychain.
- **Each command:** exact table and JSON; the request's method, host, path, query, key
  and body; control characters and an echoed key cleaned in both formats.
- **Paging:** one page; several, complete and in order; `--limit` below, at and above a
  page; an empty page with a cursor; a repeated cursor; an error on page two leaves
  stdout empty; a cursor with special characters is encoded; a page over 1 MiB.
- **Create:** minimal and full bodies; cron and interval; unset options absent; each bad
  usage; `quota_exceeded` and `invalid_argument` shown with exit 4.
- **Pause and resume:** the body is exactly `{"enabled":false}` or `{"enabled":true}`.
- **IDs:** missing, extra, `..`, a key: exit 2, no request, no key read, not echoed.
- **Output:** headers and body never shown; paused job; absent optional fields; run with
  no attempts; multi-line snippet.
- **Options:** before and after the ID; `-h` of each command and group. Existing tests
  pass unchanged.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`, `make check-generated`.
2. Run the built binary: `cron`, `cron jobs get ..`, `cron jobs list` with no key; check
   `$?` is 2, 2 and 3.
3. By hand, owner: create, get, pause, resume and list a job, then list and get its runs,
   against a live server.

Intended version bump: minor. Nothing is tagged here.
