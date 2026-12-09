# griklabs-cli

Command-line client for GrikLabs.

## Install

On macOS or Linux:

```
curl -fsSL https://raw.githubusercontent.com/griklabs/griklabs-cli/main/install.sh | sh
```

This installs the latest release to `~/.local/bin`. For another version, or a
pre-release, name it:

```
curl -fsSL https://raw.githubusercontent.com/griklabs/griklabs-cli/main/install.sh | sh -s -- v0.1.0-rc.1
```

On Windows, download a zip from the
[releases page](https://github.com/griklabs/griklabs-cli/releases).

## Sign in

```
griklabs login
```

This prints a code and a link, and opens the link in your browser when it can.
Approve the login there. The API key is kept in your system keychain; a second
`griklabs login` replaces it and revokes the old one. `griklabs whoami` shows the
account, and `griklabs logout` revokes the key and deletes it.

In CI, set `GRIKLABS_API_KEY` instead. `login` and `logout` refuse to run while
it is set.

## Commands

```
griklabs keys list     # your API keys, revoked ones marked
griklabs limits        # usage and caps for every product

griklabs cron jobs list [--limit n]
griklabs cron jobs get <job-id>
griklabs cron jobs create --name <name> --url <url> (--cron <expr> | --every <duration>)
                          [--timezone <tz>] [--method <method>]
                          [--header 'Name: value']... [--body <text>]
griklabs cron jobs pause <job-id>
griklabs cron jobs resume <job-id>
griklabs cron runs list <job-id> [--limit n]
griklabs cron runs get <run-id>

griklabs uptime monitors list [--limit n]
griklabs uptime monitors get <monitor-id>
griklabs uptime monitors create --name <name> --url <url> [--type <type>]
                                [--every <duration>] [--method <method>]
                                [--header 'Name: value']... [--keyword <text>]
                                [--expected-status <code>]
griklabs uptime monitors pause <monitor-id>
griklabs uptime monitors resume <monitor-id>
griklabs uptime status [--window <window>] [--limit n]

griklabs email check <address>

griklabs relay send --from <address> --to <address>... [--cc <address>]...
                    [--bcc <address>]... [--reply-to <address>] [--subject <text>]
                    [--text <text>] [--html <html>] [--mode live|test]
                    [--idempotency-key <key>]
griklabs relay messages list [--status s] [--recipient <address>] [--after <time>]
                             [--before <time>] [--limit n]
griklabs relay messages get <message-id>
griklabs relay domains add <domain>
griklabs relay domains get <domain-id>
griklabs relay domains list
griklabs relay sandbox list [--limit n]
griklabs relay sandbox get <message-id>
griklabs relay suppressions list [--address <address>] [--limit n]
griklabs relay suppressions remove <suppression-id>
```

`--output table` (the default) prints a table; `--output json` prints JSON on
stdout. Messages and errors always go to stderr, as text. These commands
also take `--domain`. A cap of 1000000 or more is shown as `unmetered` (JSON: `"cap": null`,
`"unmetered": true`).

For `cron`, options may come before or after the ID. `--every` is a duration in whole seconds, such as `5m`. An option you do not give
is not sent, so the API's default applies. Lists fetch every page, or stop at
`--limit`. `cron runs get` shows each attempt with its error and response snippet; a
failed run is still a successful command. A job's headers and body are never
printed, in either format. IDs must be UUIDs. In JSON, lists are `{"jobs": [...]}`
and `{"runs": [...]}`; the other commands print one object.

The `uptime` commands follow the same rules: options before or after the ID, options you do not
give are not sent, `--every` and `--header` as for `cron`, and a monitor's headers are never
printed. `uptime status` shows each monitor's state and uptime over `--window`, and exits 0 even
when a monitor is down. If your plan keeps less history than the window, the API shortens it: the
table says so on stderr, and JSON has `window`, `requested_window` and `retention_clamped`. In JSON,
`monitors list` is `{"monitors": [...]}`; the other monitor commands print one object, with
`"status": null` after create, pause and resume.

`email check` sends the address exactly as you type it; the CLI does not check its syntax, the
`Valid syntax` line does. Options may come before or after the address; put `--` before one that
starts with `-`. The result is a set of signals, not a verdict, so every completed check exits 0:
invalid syntax, a disposable address, a partial result and an over-cap check too. A signal the API
could not tell shows as `unknown` (JSON: `null`), never as `no`; missing text shows as `-`. In JSON
the command prints one object with the API's field names, all always present, including
`canonical_hash` and `data_version`, which the table leaves out. API errors exit 4 (an invalid
key: 3) with the API's code.

`relay send` sends real email: it is live unless you pass `--mode test`, which sends to the
sandbox, so nothing is delivered and the message is not in `relay messages list`; find it with `relay sandbox list`. `--mode` must be
`live` or `test`; anything else, an empty value included, exits 2, so an unset CI variable never
becomes a live send. Give `--from`, at least one `--to` and a non-empty `--text` or `--html`;
`--to`, `--cc` and `--bcc` repeat, and each value is one address (it is not split on commas). The
CLI sends one request and never retries: after a timeout the message may have been accepted, so
pass `--idempotency-key` (1 to 255 visible ASCII characters) to make a rerun safe. The reply names
the message ID and the mode; a refused send exits 4 with the API's code, such as
`from_domain_not_verified`. `relay messages list` and `get` show live messages: `get` lists each
delivery with its last response and exits 0 even when a delivery failed; the timeline of each
delivery is in JSON only. A message's body, source and headers are never printed, in either
format. In JSON, `messages list` is `{"messages": [...]}` and `domains list` is
`{"domains": [...]}`; every field is always present, `null` when absent, and times are UTC.

`relay messages list` takes filters, which apply to every page: `--status` (`queued`, `delivered`,
`bounced`, `failed`, `partial` or `suppressed`), `--recipient` (an address that got a delivery as to, cc or
bcc; exact match, ignoring case), `--after` (created at or after) and `--before` (created before; it must be
later than `--after`). Times are RFC 3339 only, and a bad value exits 2 without a request. For example,
`relay messages list --status bounced --after 2026-12-01T00:00:00Z`. The MCP tool `relay_list_messages`
takes the same four inputs.

`relay sandbox list` and `get` read the sandbox: the test messages sent with `--mode test` (or by `relay_send`
with no mode), kept 7 days and never delivered. `list` shows each message's ID, sender, subject, recipients,
size and creation time; `get` adds whether it parsed, whether it has an HTML part, the attachments
(filename, type and size only) and the plain-text body, which the CLI prints in full. Headers, raw
source, the HTML body and attachment content are never shown, in either format. In JSON, `sandbox list`
is `{"messages": [...]}` and `get` has `"text": null` when there is no text body; every field is
always present. A missing message exits 4 with `sandbox_message_not_found`.

`relay domains add` adds a sending domain and prints the DNS record that proves you own it; `get`
shows the domain with every record to publish (ownership, DKIM, return path, DMARC and fallback) and
the status of each. The CLI sends the domain exactly as you type it and makes one request, never a
retry; the API refuses a bad domain with `invalid_domain` and one already added with
`domain_already_claimed`, both exit 4. `get` is also how you check verification: run it again
after publishing, and it exits 0 whatever the status, so scripts read `status` from JSON. Record
names and values are printed in full, to copy into DNS. The domain ID must be a UUID. From a new
domain to a live send:

```
griklabs relay domains add shop.example          # prints the ID and the ownership record
# publish that record in your DNS, then:
griklabs relay domains get <domain-id>           # publish the other records; repeat until the status is verified
griklabs relay send --from you@shop.example --to <address> --subject Hi --text Hello
```

In JSON, `add` and `get` print one object; every field is always present, `null` when absent.

When a send is refused with `all_recipients_suppressed` (exit 4), the recipient is on the suppression
list: a hard bounce, a complaint or a manual entry. `relay suppressions list` shows the list, newest
first, and `--address` finds one address (exact match, ignoring case); `remove` takes the ID and
deletes the entry with one request, no confirmation. A rerun exits 4 with `suppression_not_found`.
An empty list is not an error. In JSON, `list` is `{"suppressions": [...]}` and `remove` is
`{"id": "...", "removed": true}`. Adding an entry is not offered. From a refused send to a resend:

```
griklabs relay send --from you@shop.example --to <address> --text Hello   # all_recipients_suppressed
griklabs relay suppressions list --address <address>                      # prints the ID
griklabs relay suppressions remove <suppression-id>
griklabs relay send --from you@shop.example --to <address> --text Hello   # accepted
```

### Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | any other failure: no connection, timeout, interrupted login |
| 2 | bad usage: unknown command, bad option or argument, invalid domain |
| 3 | sign-in problem: no or invalid key, keychain unavailable, login denied or expired |
| 4 | API error: any other error reply, or a reply the CLI cannot read |

## Use with an AI assistant

`griklabs mcp [--domain host]` runs a local MCP server on stdin and stdout, so an AI assistant can
use your account with the key the CLI already has (stored, or `GRIKLABS_API_KEY`). Run
`griklabs login` first: the key then stays out of the assistant's configuration. The key is read
on each call, so a `griklabs login` during a session takes effect at once. Without a key a tool
returns an error that says to run it.

Claude Code:

```
claude mcp add --scope user griklabs -- griklabs mcp
```

Codex:

```
codex mcp add griklabs -- griklabs mcp
```

VS Code: run **MCP: Add Server** in the Command Palette, choose Command (stdio), and enter
`griklabs mcp`.

Claude Desktop: add this to its configuration file, then restart it.

```json
{
  "mcpServers": {
    "griklabs": {
      "command": "griklabs",
      "args": ["mcp"]
    }
  }
}
```

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`
- Linux: `~/.config/Claude/claude_desktop_config.json`

Cursor: add this to `~/.cursor/mcp.json`.

```json
{
  "mcpServers": {
    "griklabs": {
      "type": "stdio",
      "command": "griklabs",
      "args": ["mcp"]
    }
  }
}
```

Desktop apps may not have `~/.local/bin` in their PATH. If one cannot find `griklabs`, use the
full path that `command -v griklabs` prints as the `command`.

There are 21 tools. Fourteen only read: `uptime_list_monitors`, `cron_list_jobs`, `cron_list_runs`,
`cron_get_run`, `email_check`, `keys_list`, `limits_get`, `relay_list_messages`,
`relay_get_message`, `relay_list_domains`, `relay_get_domain`, `relay_list_sandbox`,
`relay_get_sandbox_message` and `relay_list_suppressions`. Seven change things: `uptime_create_monitor`,
`uptime_pause_monitor`, `uptime_resume_monitor`, `cron_create_job`, `cron_pause_job`,
`cron_resume_job` and `relay_send`. The two pause tools are marked destructive, because they
stop something that is running. Nothing is deleted, and the create tools take no request headers
or body, which often hold credentials. Keep your assistant's approval prompt on for the tools
that change things: text an assistant reads, such as a web page, can talk it into a call.

`relay_send` sends an email. Unlike `griklabs relay send`, it is a test unless the call says
`mode` is `live`: a test goes to a sandbox and delivers nothing. It is marked destructive, for
test sends too, because a client reads the mark on the tool, not the call. It takes no
attachments or custom headers. `relay_list_messages` shows live messages only; `relay_list_sandbox` and `relay_get_sandbox_message`
read the test ones, and show the text body cut at 4000 characters.
`relay_get_domain` shows a domain with its DNS records and their status; call it again to check verification. It changes nothing. Adding a domain is CLI-only.
`relay_list_suppressions` lists suppressed addresses, newest first, with an optional exact `address`; removing a suppression is CLI-only: `griklabs relay suppressions remove`.

Results are compact JSON. Lists take an optional `limit` (1 to 100, default 20) and say `more`.
URLs are shown without user info, query and fragment, and long text is cut. A call to
`email_check` counts against your limits. A create tool sends one request and does not retry: after
an error that does not come from the API, list before trying again. `relay_send` also sends one
request, but a test message is listed only by `relay_list_sandbox`, so try again only with the same `idempotency_key` and
the same input, and use a new key to go from test to live. The server exits 0 when the client
closes stdin.

## Verify a download

Release files carry a signed build attestation. With the GitHub CLI:

```
gh attestation verify griklabs_linux_amd64.tar.gz --repo griklabs/griklabs-cli
```

## Run from source

```
go run ./cmd/griklabs help
```
