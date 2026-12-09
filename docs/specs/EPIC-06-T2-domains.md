# EPIC-06 T2 — Add and check domains

## Context

Today the first live send needs the portal: the CLI can list domains but can't add one or
show the DNS records to publish. This task adds `relay domains add` and `relay domains get`,
plus a read-only MCP tool, `relay_get_domain`. Fetching a domain is also how its
verification is checked. After this, a user can go from a new domain to `verified` and a
live send without opening the portal.

Branch: `feat/epic-06-t2-domains`. The task changes `internal/api/` and the pinned spec,
which are sensitive surfaces (as in T1), so the PR is **not auto-merged**. How the key is
read and sent does not change. No new dependency. No anchored issues were found.

## Contract

**Deliverables**
- `relay domains add <domain>` and `relay domains get <domain-id>`.
- A read-only MCP tool, `relay_get_domain`.
- API: `claimDomain`, `getDomain`.

**Acceptance**
- From a new domain to `verified` without opening the portal, then a live send from it.

**Out of scope:** deleting a domain (`deleteDomain`); adding one through MCP; changing DNS
for the user; changing `domains list` or `relay_list_domains` (they don't gain
`fallback`); waiting or polling for verification; T3 and T4.

## Decisions to approve (these become the `semver-contract`)

1. **`add` sends the domain as typed.** Like `email check`, the CLI doesn't check its
   syntax; the API refuses a bad domain with `invalid_domain` (exit 4). Options may come
   before or after the domain; `--` before one that starts with `-`. One request, no retry.
   A rerun is safe because the API answers `domain_already_claimed` (409, exit 4).
2. **`add` prints the ownership challenge**, then on stderr:
   `Publish this record, then run "griklabs relay domains get <id>" until the status is verified.`
   The other records (DKIM, return path, DMARC, fallback) come from `get`, as the API
   gives them.
3. **`get` exits 0 whatever the status**, `pending` and `failed` included, like
   `uptime status`. Scripts read `status` from JSON.
4. **Record names and values are printed in full** in the CLI, since the user copies them
   into DNS. Each is passed through `oneLine` only.
5. **MCP cuts:** the domain at `cutAddress` (500). Record name and value at a new
   `cutRecord = 1000`, so a 4096-bit DKIM key (~740 characters) is never cut. Purpose,
   type and status are short API enums and are cleaned only.
6. **`relay_get_domain` description:** it shows the DNS records to publish and each
   record's status, and calling it again checks verification. It changes nothing,
   including DNS. Adding a domain is CLI-only: `griklabs relay domains add`.
7. **The domain ID is checked as a UUID** with `checkID` (CLI) and `checkUUID` (MCP),
   so it exits 2 with no request, as other `get` commands do. The API's `404
   domain_not_found` exits 4.

**JSON.** Every field is always present, `null` when absent; times in UTC.

`domains add`:
```json
{"id": "…", "domain": "shop.example", "status": "pending",
 "claimed_at": "…", "expires_at": "…",
 "challenge": {"type": "TXT", "name": "_griklabs.shop.example", "value": "…"}}
```
`domains get` (also the MCP result):
```json
{"id": "…", "domain": "shop.example", "status": "pending",
 "claimed_at": "…", "verified_at": null, "expires_at": "…", "fallback": "none",
 "records": [{"purpose": "ownership", "type": "TXT", "name": "…", "value": "…",
              "required": true, "status": "pending"}]}
```

**Tables.** `add` prints `Label:  value` lines (ID, Domain, Status, Claimed, Expires),
a blank line, then `TYPE  NAME  VALUE`, one row. `get` prints ID, Domain, Status, Claimed,
Verified, Expires (`-` when absent) and Fallback, a blank line, then
`PURPOSE  TYPE  NAME  VALUE  REQUIRED  STATUS` (REQUIRED is `yes`/`no`), or
`Records:  -` when there are none.

## Implementation

1. **Spec, done by the orchestrator first.**
   - Add `claimDomain` and `getDomain` to the `relay` ops in `internal/specs/tool.go`.
   - Run `make specs SRC="relay=<file>"` on the Email Relay spec from its `origin/main`
     (exported read-only to the scratchpad; already done for planning).
   - Check that only additions appear in `internal/api/specs/relay.json` and
     `relay/relay.gen.go`: new `ClaimDomainRequest`, `ClaimResponse`, `Challenge`, and
     new field descriptions on `Domain`/`DnsRecord`. Read the pinned spec for internal
     details (`public-repo`).
2. **`internal/api/relay.go`.**
   - New types: `DomainChallenge`, `RelayClaim`, `RelayDNSRecord`, `RelayDomainDetail`.
   - `ClaimRelayDomain(ctx, domain)`: one POST via `relay.NewClaimDomainRequest`. A
     reply with no ID, claim time, expiry or challenge is `unexpectedAt("relay")`.
   - `RelayDomain(ctx, id)`: checks `ValidID`, then `relay.NewGetDomainRequest`. Same
     unexpected-reply rule; null `records` becomes `[]`.
   - All text through `c.clean`; times `.UTC()` / `utc()`.
3. **`cmd/griklabs/relay.go`.**
   - `relayDomainsUsage` gains `add` and `get`; `relayUsage` line becomes
     "add, check and list the sending domains".
   - `relayDomainsAdd` (`arg: "domain"`) and `relayDomainsGet` (`arg: "domain-id"`,
     `checkID`). Reuse `parseCmd`, `writeFields`, `writeTable`, `stamp`, `dash`,
     `yesNo`, `oneLine`, `writeJSON`.
4. **`cmd/griklabs/mcp_relay_tools.go`.** `relay_get_domain` with `{domain_id}`,
   built like `relay_get_sandbox_message` using `addReadTool`, `checkUUID` and `cut`.
5. **Docs.**
   - `main.go` usage line.
   - `README.md`: the two commands with a short add → publish → get → send walkthrough;
     20 tools, 13 read-only.
   - This plan as `docs/specs/EPIC-06-T2-domains.md`.
   - Board: T2 done, T3 next.

## Tests

The fixtures are `cmd/griklabs/relay_test.go`, `cmd/griklabs/mcp_relay_test.go`,
`internal/api/relay_test.go`, and T1's `relay_sandbox_test.go` style for a new
`cmd/griklabs/relay_domains_test.go`. No network, no real keychain.
- **Each command and tool:** exact table, JSON and MCP result; exact method, host, path,
  body (`{"domain":"…"}`, nothing else) and key.
- **Acceptance:** a fake server that answers `add` with `pending`, then `get` with
  `pending` records, then `verified`; then `relay send --mode live` from that domain is
  accepted. The same `get` through `relay_get_domain`.
- **Cuts:** a record value of 1000 and 1001 characters through MCP; the CLI prints both in
  full. Control characters stripped; an echoed key redacted.
- **Errors:** `invalid_domain` and `domain_already_claimed` exit 4 with the code;
  `domain_not_found` exits 4; `domains_unavailable` 503 exits 4; 401 exits 3. `add` sends
  exactly one request on a 5xx.
- **Usage:** missing or extra arguments, a bad or `..` ID, a key as the ID exit 2 with no
  request and nothing echoed; `--` before a domain starting with `-`; `-h` for each.
- **Bad replies:** no ID, no claim time, missing challenge, null records.
- **MCP listing:** exactly 20 names, 13 read-only, description text. Existing tests change
  only for the counts.

## Verification

1. In `devenv shell`: `go mod tidy -diff`, `go build ./...`, `go vet ./...`,
   `golangci-lint run`, `go test -race ./...`, `make check-generated`.
2. `make specs SRC=…` a second time changes nothing.
3. Built binary, fake `HOME`: `relay domains get ..` exits 2; `relay domains add x.example`
   with no key exits 3; `tools/list` into `griklabs mcp` shows 20 tools.
4. By hand, owner: `relay domains add <new domain>`, publish the records, `relay domains
   get <id>` until `verified`, then `relay send --mode live` from it. Also
   `relay_get_domain` through an assistant.

Intended version bump: minor. Nothing is tagged here.
