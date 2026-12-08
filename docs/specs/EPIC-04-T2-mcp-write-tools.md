# EPIC-04 T2 — Tools that change things, and setup instructions

## Context

T1 gave `griklabs mcp` seven read tools. This adds six that create, pause and resume,
and tells people how to connect their assistant. It finishes EPIC-04.

Branch: `feat/epic-04-t2-mcp-write-tools`, from `main`. No change to `internal/api/` or
`client.go`, and no new dependency. The PR is left for the owner to merge: it lets an
assistant change the account with the API key.

## Contract

**Deliverables**
- `uptime_create_monitor`, `uptime_pause_monitor`, `uptime_resume_monitor`,
  `cron_create_job`, `cron_pause_job`, `cron_resume_job`.
- Both pause tools carry the MCP destructive hint: they stop something running.
- README setup for the common assistants.

**Acceptance**
- An MCP client creates a monitor, and sees the pause tools marked destructive.

**Out of scope:** deleting anything; a hosted MCP server; editing a monitor or job;
request headers and bodies in the create tools; a read-only mode; API layer changes.

## Decisions

These become the `semver-contract`.

| Tool | Required input | Optional input | Destructive | Idempotent |
|---|---|---|---|---|
| `uptime_create_monitor` | `name`, `url` | `type`, `interval_seconds`, `method`, `keyword`, `expected_status` | false | false |
| `uptime_pause_monitor` | `monitor_id` | | **true** | true |
| `uptime_resume_monitor` | `monitor_id` | | false | true |
| `cron_create_job` | `name`, `url`, and one of `cron`, `interval_seconds` | `timezone`, `method` | false | false |
| `cron_pause_job` | `job_id` | | **true** | true |
| `cron_resume_job` | `job_id` | | false | true |

- **Hints.** `readOnlyHint` is false, and `destructiveHint` is always sent: MCP reads a
  missing one as true, which would make the pause tools look like the rest.
- **No headers or body.** They often hold credentials, which would pass through the AI
  provider. The commands still take them. Adding them later is a minor change.
- **Optional input.** Empty text and 0 count as not given, as `limit` does in T1, and are
  not sent, so the API's default applies.
- **Checks before the key is read:** a blank name or URL, a bad ID, a negative
  `interval_seconds` or `expected_status`, both or neither of `cron` and
  `interval_seconds`. All other values go to the API, which decides; its error is shown.
- **Result.** One object, the same summary as in the list tools, so URLs lose their user
  info, query and fragment. Job results add `floor_clamped`, as the API returns it.
  These replies have no monitor status, so a running monitor is `"active"`, as in the
  commands, and `status_since` is `null`.
- **No retries.** Each call sends one request. After a timeout the item may exist, so the
  create descriptions say: after an error that does not come from the API, list before
  trying again. They also say that the URL in the result is shortened, so an assistant
  does not take it for a mistake and create a second one.
- **Pause descriptions** say what stops: checks and alerts, or runs.

## Implementation

**`cmd/griklabs/mcp.go`**: turn `addReadTool` into `addTool`, with the
`*mcp.ToolAnnotations` as a parameter and the same body. `addReadTool` becomes a one-line
caller, so the seven tools stay as they are. `mcpServer` also calls `a.addWriteTools`.

**`cmd/griklabs/mcp_tools.go`**: move the two loop bodies that build a summary into
`summarizeMonitor(m, none)` and `summarizeJob(j)`. `none` is the status when the API gave
none: `"unknown"` in the list, `"active"` in the new tools. List output does not change.

**`cmd/griklabs/mcp_write_tools.go`** (new): input types, hints, checks and the six tools.
Reuse `Client.CreateMonitor`, `SetMonitorEnabled`, `CreateJob`, `SetJobEnabled`,
`api.ValidID` and `api.ErrInvalidID`. `newMonitor` and `newJob` are not reused: they take
command-line flags, and their errors name flags.

**`cmd/griklabs/main.go`**: the `mcp` usage line no longer says read-only.

**`README.md`**: the `griklabs mcp` paragraph becomes a section, "Use with an AI assistant":
- Run `griklabs login` first; it keeps the key out of the assistant's configuration.
- Claude Code: `claude mcp add --scope user griklabs -- griklabs mcp`
- Codex: `codex mcp add griklabs -- griklabs mcp`
- VS Code: **MCP: Add Server** in the Command Palette, Command (stdio), `griklabs mcp`.
- Claude Desktop (its config file's path on each system; restart after) and Cursor
  (`~/.cursor/mcp.json`): one shared `mcpServers` snippet with `"type": "stdio"` for Cursor.
- Desktop apps may not have `~/.local/bin` in their PATH: use the full path that
  `command -v griklabs` prints.
- The 13 tools, which ones change things, and advice to keep the assistant's approval
  prompt on for those: text an assistant reads can talk it into a call.

**Docs**: this plan as `docs/specs/EPIC-04-T2-mcp-write-tools.md`; the board (T2 done,
EPIC-05 T1 next).

## Tests

In `cmd/griklabs/mcp_test.go` and a new `mcp_write_test.go`, with T1's `startMCP` helpers.
- **Listing:** exactly 13 names; the seven still read-only. For the six, the raw JSON hints
  match the table, so a missing `destructiveHint` fails.
- **Each tool:** exact result; exact method, host, path, key and body; one request.
- **Create:** only required input sends nothing else; all input; empty and 0 not sent; a cron
  job by `cron` and by `interval_seconds`; `floor_clamped` true.
- **Refused, with no request and no key read:** each check above, missing and unknown
  arguments (including `headers`), wrong types, and an interval over int32.
- **Errors:** API code unchanged (quota), 401, no key, unreadable reply. One request at most;
  the session survives.
- **Privacy:** a URL with user info and query is sent whole and shown shortened; headers
  and body in the reply never show; an echoed key is redacted; long names are cut.
- T1's other tests pass unchanged.

## Verification

1. In `devenv shell`: `go mod tidy -diff`, `go build ./...`, `go vet ./...`,
   `golangci-lint run`, `go test -race ./...`, `make check-generated`.
2. Pipe `initialize`, `tools/list` and a `uptime_create_monitor` call into the built binary,
   with a fake `HOME` and no key: 13 tools, the hints, the login error, only JSON on stdout.
3. By hand, owner: connect an assistant from the README, create a monitor, pause it and see
   the prompt, resume it. The README steps for Cursor and VS Code come from their
   documentation and have not been run here.

Intended version bump: minor. Nothing is tagged here.
