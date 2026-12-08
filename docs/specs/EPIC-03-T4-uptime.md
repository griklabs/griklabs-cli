# EPIC-03 T4 — `uptime`

## Context

T3 added `cron` and list paging. This task adds the uptime commands the same way,
using the uptime client generated in T1.

Branch: `feat/epic-03-t4-uptime`, from `main` with T3 merged. It adds code under
`internal/api/`, a sensitive surface, so the PR is not auto-merged. How the key is
read and sent does not change.

## Contract

**Deliverables**
- `uptime monitors list|get|create|pause|resume`. Pause and resume set `enabled`
  with `PATCH /v1/monitors/{id}`.
- `uptime status`: each monitor's state and uptime, from `GET /v1/dashboard`.

**Acceptance**
- Each command works in both formats.
- A rejected create shows the API's code, and a list over one page is complete.

**Out of scope:** deleting and editing monitors; status pages; maintenance windows;
incidents and latency in `uptime status`; filters by tag; regions, tags, timeout,
confirm threshold and consensus on create; spec or generated-code changes.

## Decisions to approve

These become the `semver-contract`.

**Commands.** All take `--domain` and `--output`, in any order with the ID.

```
griklabs uptime monitors list [--limit n]
griklabs uptime monitors get <monitor-id>
griklabs uptime monitors create --name <name> --url <url> [--type <type>]
                                [--every <duration>] [--method <method>]
                                [--header 'Name: value']... [--keyword <text>]
                                [--expected-status <code>]
griklabs uptime monitors pause <monitor-id>
griklabs uptime monitors resume <monitor-id>
griklabs uptime status [--window <window>] [--limit n]
```

- As in `cron`: an option not given is not sent; bad usage exits 2 before the key is
  read and echoes no value; an ID must be a UUID. The CLI checks `--name` and `--url`
  are present, and the syntax of `--every`, `--header`, `--expected-status` (a whole
  number) and `--limit`. The API checks the rest, including `--type` and `--window`.
- `uptime status` exits 0 even when a monitor is down: the command succeeded.
- **A monitor's headers are never printed**, in either format.
- If the plan keeps less history than `--window` asks for, the API shortens the
  window. The table view says so on stderr; JSON has the fields.

**JSON.** `monitors list` is `{"monitors": [...]}`; the other monitor commands print one
bare object. Every field is always present, `null` when absent; times in UTC.

```json
{
  "id": "…", "name": "Site", "enabled": true, "status": "up", "status_since": "…",
  "check_type": "http", "target_url": "https://example.com", "method": "GET",
  "interval_seconds": 300, "timeout_seconds": 10, "expected_status": 200,
  "keyword": null, "regions": [], "confirm_threshold": 2, "consensus": 1, "tags": [],
  "last_run_at": null, "next_run_at": "…", "created_at": "…", "updated_at": "…"
}
```

The API returns `status` only for list and get, so create, pause and resume print
`"status": null, "status_since": null`.

`uptime status`:

```json
{
  "window": "24h", "requested_window": "24h",
  "retention_clamped": false, "retention_days": 30, "from": "…", "to": "…",
  "monitors": [
    {"id": "…", "name": "Site", "enabled": true, "status": "up", "status_since": "…",
     "uptime_pct": 99.95, "checks": 288, "up_checks": 287}
  ]
}
```

**Tables.** `STATUS` is `paused` for a paused monitor, else `up`, `down` or `unknown`.

```
ID  NAME  TYPE  URL                  INTERVAL  STATUS
…   Site  http  https://example.com  5m0s      up

ID  NAME  STATUS  SINCE                 UPTIME (24h)
…   Site  up      2026-01-02T03:00:00Z  99.95%
…   Old   paused  -                     -
```

- The heading shows the window the API used.
- Uptime has two decimals; `-` if null. Anything under 100 never shows as `100.00%`.
- `SINCE` is `-` for a paused monitor.
- `get|create|pause|resume` print `Label:  value` lines. With no status from the API,
  an enabled monitor shows `active`. A paused monitor's next check is `-`.

## Implementation

**`internal/api/uptime.go`** (new), modelled on `internal/api/cron.go`:
- `Monitor`, `NewMonitor`, `MonitorStatus`, `UptimeStatus`; `Client.Monitors`, `Monitor`,
  `CreateMonitor`, `SetMonitorEnabled`, `UptimeStatus(ctx, window, limit)`.
- Reuse `Client.Call` (service `uptime`), the generated `uptime.New…Request` builders,
  `collect`, `clean`, `cleanPtr`, `utc`, `ValidID`, `unexpectedAt`.
- `MonitorListItem` and `MonitorResponse` are separate generated structs: convert the
  second to the first, with no status, and map once.
- A missing `monitors`, or a monitor without an ID or creation time (dashboard: without
  an ID), is an unexpected response. Null `tags` or `regions` become `[]`; a zero
  `next_run_at` or an empty status becomes null.
- Window fields of `UptimeStatus` come from the first page. `window` is sent on every
  page, or on none.

**`cmd/griklabs/uptime.go`** (new): groups `uptime` and `uptime monitors`, the commands and
their printing. Reuse `app.group`, `parseCmd`, `parseLimit`, `checkID`, `writeTable`,
`writeFields`, `stamp`, `dash`.

**`cmd/griklabs/cron.go`**: move the `--every` and `--header` checks out of `newJob` into
helpers that both creates use. Same behaviour and messages.

**Docs**: `main.go` usage and command list, `README.md`, this plan as
`docs/specs/EPIC-03-T4-uptime.md`, and the board (T4 done, T5 next).

No new dependency.

## Tests

`cmd/griklabs/uptime_test.go`, `internal/api/uptime_test.go`. No network, no real keychain;
reuse `runCron`, `runCronStored` and `one` from `cron_test.go`.
- **Each command:** exact table and JSON; the request's method, host, path, query, key and
  body; control characters and an echoed key cleaned in both formats.
- **Paging**, for `monitors list` and `status`: two pages, complete and in order; `--limit`;
  a repeated cursor; an error on page two leaves stdout empty; `--window` on both pages.
- **Create:** minimal and full bodies; unset options absent; each bad usage;
  `quota_exceeded` and `invalid_argument` shown with exit 4.
- **Pause and resume:** the body is exactly `{"enabled":false}` or `{"enabled":true}`.
- **IDs:** missing, extra, `..`, a key: exit 2, no request, no key read, not echoed.
- **Output:** headers never shown; paused, down and unknown; null uptime; 99.999 is not
  100.00%; clamped window note on stderr in table only; absent optional fields.
- **Bad replies**, empty lists, and `-h` of each command and group. Existing tests pass
  unchanged.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`, `make check-generated`, inside `devenv shell`.
2. Run the built binary: `uptime`, `uptime monitors get ..`, and `uptime status` with no key;
   check `$?` is 2, 2 and 3.
3. By hand, owner: create, get, pause, resume and list a monitor, then `uptime status`,
   against a live server.

Intended version bump: minor. Nothing is tagged here.
