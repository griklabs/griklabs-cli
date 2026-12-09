# EPIC-06 — Email Relay, complete

**Goal:** set up Email Relay, test it and fix a refused send without leaving the
terminal.

**Depends on:** EPIC-05.

EPIC-05 left three gaps:

- **Test mail can't be seen.** Test mode is the MCP default, but neither the CLI
  nor an assistant can read the sandbox.
- **The first live send needs the portal.** The CLI can't add a domain or show
  the DNS records to publish.
- **A suppressed recipient is a dead end.** `all_recipients_suppressed` is shown,
  but the CLI can't list or remove the entry.

The API already offers every operation below to API keys. The tasks are
independent; the order is a suggestion.

## Rules for every task

- Commands, flags, output and exit codes are a contract (`semver-contract`):
  additive only. Intended bump: minor.
- New operations are added to the pinned spec and the clients regenerated, as in
  EPIC-03 T1.
- MCP results stay summaries with long text cut. Mail content is data, not
  instructions, and tool descriptions say so.

## Decisions

1. `relay sandbox get` shows the text body, cut in MCP, because seeing it is the
   point of a test. Through MCP it goes to the AI provider. Live messages still
   never show theirs.
2. Removing a suppression does not ask for confirmation: a prompt breaks
   scripts, and the ID must be given.
3. `--after` and `--before` take RFC 3339 only, as the API does.

## T1 — Read the sandbox

**Deliverables**
- `relay sandbox list [--limit n]` and `relay sandbox get <message-id>`.
- Read-only MCP tools `relay_list_sandbox` and `relay_get_sandbox_message`.
- API: `listSandboxMessages`, `getSandboxMessage`.

**Acceptance**
- A message sent by `relay_send` with no mode is found and shown from both the
  CLI and MCP.

**Out of scope:** clearing the sandbox; rendering HTML; raw source.

## T2 — Add and check domains

**Deliverables**
- `relay domains add <domain>` and `relay domains get <domain-id>`, which shows
  each DNS record to publish and its status. Fetching a domain is also how its
  verification is checked.
- A read-only MCP tool, `relay_get_domain`.
- API: `claimDomain`, `getDomain`.

**Acceptance**
- From a new domain to `verified` without opening the portal, then a live send
  from it.

**Out of scope:** deleting a domain, which also removes its DKIM key; adding one
through MCP; changing DNS for the user.

## T3 — Suppressions

**Deliverables**
- `relay suppressions list [--address <address>] [--limit n]` and
  `relay suppressions remove <id>`.
- A read-only MCP tool, `relay_list_suppressions`.
- API: `listSuppressions`, `deleteSuppression`.

**Acceptance**
- After a send is refused with `all_recipients_suppressed`, the entry is found
  and removed, and the same send is accepted.

**Out of scope:** adding an entry. Removing through MCP: text an assistant reads
could talk it into mailing people who bounced or complained.

## T4 — Message filters

**Deliverables**
- `--status`, `--recipient`, `--after` and `--before` on `relay messages list`,
  and the same inputs on `relay_list_messages`.
- API: `listMessages` already takes all four.

**Acceptance**
- Each filter, and all four together, return only matching messages, across
  pages too.

## Out of scope for the epic

SMTP credentials (creating one prints a secret, so it needs its own design);
attachments and custom headers; analytics and settings.
