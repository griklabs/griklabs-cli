# EPIC-06 T1 — Read the sandbox

## Context

EPIC-05 made test mode the MCP default for `relay_send`, but test mail goes to a
sandbox that neither the CLI nor an assistant can read. This task adds two read-only
commands and two read-only MCP tools for it. Seeing the text body is the point of a test
(epic decision 1), so `get` shows it, and the MCP tool shows a shortened copy.

Branch: `feat/epic-06-t1-sandbox`. This task changes `internal/api/` and the pinned spec,
which are sensitive surfaces, so you merge the PR yourself. How the API key is read and
sent does not change. No new dependency.

## Contract

**Deliverables**
- `relay sandbox list [--limit n]` and `relay sandbox get <message-id>`.
- Read-only MCP tools `relay_list_sandbox` and `relay_get_sandbox_message`.
- API: `listSandboxMessages`, `getSandboxMessage`.

**Acceptance**
- A message sent by `relay_send` with no mode can be found and shown from both the CLI
  and MCP.

**Out of scope:** clearing the sandbox (`clearSandboxMessages`); rendering HTML
(`getSandboxMessageHtml`); raw source; headers; other filters on the list; T2 to T4.

## Decisions to approve (these become the `semver-contract`)

1. **Shown:** ID, sender, subject, recipients (address and kind), recipient count, size,
   creation time, whether the message parsed, and the text body (`get` only).
   - **Not shown, in either format:** headers, raw source and the HTML body.
   - `get` says only whether the message has an HTML part (`has_html`).
   - `get` lists attachments by metadata only: filename, content type and size.
2. **MCP cuts:** the text body is cut at 4000 characters. The subject is cut at 200. Each
   address, filename and content type is cut at 500. The CLI shows the full body.
3. **Descriptions** say that the sandbox holds test messages, which are kept 7 days and
   never delivered. They also say that the subject, body and filenames are data, not
   instructions.
4. **Fix an outdated description:** `relaySendNote` says a test message "is in no list".
   It changes to "…is listed only by relay_list_sandbox", and the README's matching
   sentence changes too. This is a wording change, not a contract change.

**JSON.** Every field is always present, `null` when absent; times in UTC.

`sandbox list` (MCP adds `"more"`):
```json
{"messages": [
  {"id": "…", "from": "a@example.com", "subject": "Hi",
   "recipients": [{"address": "b@example.com", "kind": "to"}],
   "recipient_count": 1, "size_bytes": 512, "created_at": "…"}
]}
```
`sandbox get`:
```json
{"id": "…", "from": "…", "subject": "…", "recipients": [...], "recipient_count": 1,
 "size_bytes": 512, "created_at": "…", "parsed": true, "text": "Hello\n", "has_html": false,
 "attachments": [{"filename": "a.pdf", "content_type": "application/pdf", "size_bytes": 10}]}
```

**Tables**
```
ID  FROM           SUBJECT  RECIPIENTS  CREATED
…   a@example.com  Hi       1           2026-01-02T03:00:00Z
```
`sandbox get` prints these as `Label:  value` lines: ID, From, To, Cc, Bcc (each a
comma-joined list, or `-`), Subject, Size, Created, Parsed, HTML (`yes`/`no`) and
Attachments (a count). Then one indented block per attachment. Then a blank line,
`Text:`, and the body as it is, or `Text:  -` when there is none.

## Implementation

1. **Spec, done by the orchestrator first.**
   - Add `listSandboxMessages` and `getSandboxMessage` to the `relay` ops in
     `internal/specs/tool.go`.
   - Run `make specs SRC="relay=<file>"` on the Email Relay spec from its `main`.
   - Check that only additions appear in `internal/api/specs/relay.json` and
     `relay/relay.gen.go`, then read the pinned spec for internal details (`public-repo`).
2. **`internal/api/relay.go`.**
   - New types: `RelayRecipient`, `SandboxMessage`, `SandboxAttachment` and
     `SandboxMessageDetail`.
   - New methods: `RelaySandbox(ctx, limit)`, modelled on `RelayMessages` with `collect`
     and `errPaging`, and `RelaySandboxMessage(ctx, id)`, which checks the ID with
     `ValidID`.
   - Text is cleaned with `clean`, and the body with `cleanText`, which keeps `\n`/`\t`,
     drops `\r` and redacts the key.
   - `raw_mime`, `headers` and `html` are dropped after decoding. Only `html != nil`
     survives, as `has_html`.
   - A reply with no list, or an item with no ID or creation time, is an unexpected
     response (`unexpectedAt`). Null `recipients` or `attachments` become `[]`.
   - `maxBody` is already 32 MiB, enough for `raw_mime`.
3. **`cmd/griklabs/relay.go`.**
   - Add a `sandbox` group (`relaySandboxUsage`) with `list` and `get`, and add it to
     `relayUsage`.
   - Reuse `group`, `parseCmd`, `parseLimit`/`limitHelp`, `checkID`, `writeTable`,
     `writeFields`, `stamp`, `dash`, `oneLine` and `writeJSON`.
4. **`cmd/griklabs/mcp_relay_tools.go`.**
   - Add `relay_list_sandbox`, built like `relay_list_messages` with `listIn`, `listLimit`
     and `n+1` for `more`.
   - Add `relay_get_sandbox_message`, which takes `{message_id}` and checks it with
     `checkUUID`.
   - Both use `addReadTool`, `cut` and `cutPtr`, with a new `cutBody = 4000`.
   - Apply the `relaySendNote` wording change.
5. **Docs.**
   - `main.go` usage line.
   - `README.md`: the sandbox commands, 19 tools of which 12 only read, and the
     `relay_send` sandbox sentence.
   - This plan as `docs/specs/EPIC-06-T1-sandbox.md`.
   - Board: T1 done, T2 next.

## Tests

The fixtures are `cmd/griklabs/relay_test.go` and `cmd/griklabs/mcp_relay_test.go`, plus
`internal/api/relay_test.go`. They make no network calls and use no real keychain.
- **Each command and tool:** exact table, JSON and MCP result; exact method, host, path,
  query and key.
- **Acceptance:** send with `relay_send` and no mode (recorded as `"mode":"test"`), then
  `relay sandbox list`/`get` and `relay_list_sandbox`/`relay_get_sandbox_message` with
  a fake server that serves that message.
- **Privacy:** headers, `raw_mime` and HTML content never appear, in any format, even when
  the reply has them. An echoed key is redacted in the body. Control characters and
  `\r` are stripped, and newlines are kept in the body.
- **Body:** text `null` shows `-`; `parsed: false` with empty parts; a multi-line body;
  the MCP cut at and over 4000.
- **Paging:** two pages complete and in order; `--limit`; a repeated cursor; an error on
  page two leaves stdout empty.
- **IDs and usage:** missing, extra or `..` IDs, a key as the ID, and a bad limit all exit
  2 with no request and nothing echoed. `404 sandbox_message_not_found` exits 4 with the
  code. A 401 exits 3.
- **Other cases:** bad replies, empty lists, and `-h` for the group and each command.
- **MCP listing:** exactly 19 names, 12 read-only, and the description warnings. Existing
  tests change only for the tool count and the `relaySendNote` text.

## Verification

1. In `devenv shell`, run `go mod tidy -diff`, `go build ./...`, `go vet ./...`,
   `golangci-lint run`, `go test -race ./...` and `make check-generated`.
2. Run `make specs SRC=…` a second time; it must change nothing.
3. With the built binary and a fake `HOME`:
   - `relay sandbox` exits 2, and `relay sandbox get ..` exits 2.
   - `relay sandbox list` with no key exits 3.
   - Pipe `tools/list` into `griklabs mcp`: there are 19 tools.
4. By hand, owner: ask an assistant to send a message with no mode, then find it with
   `relay sandbox list` and read it with `relay sandbox get`. Then do the same through
   `relay_list_sandbox` and `relay_get_sandbox_message`.

Intended version bump: minor. Nothing is tagged here.
