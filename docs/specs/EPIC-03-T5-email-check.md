# EPIC-03 T5 — `email check`

## Context

The last EPIC-03 command. T1 already generated the email client; this task adds
the command over it, shaped like `uptime`. EPIC-04's `email_check` tool will reuse
the API method.

Branch: `feat/epic-03-t5-email-check`, from `main` with T4 merged. It adds code under
`internal/api/`, a sensitive surface, so the PR is not auto-merged. How the key is
read and sent does not change.

## Contract

**Deliverables**
- `email check <address>`: `POST /v1/check`. The result is a set of signals, not a
  verdict, so any completed check exits 0.

**Acceptance**
- Works in both formats, and shows unknown and partial results as such.

**Out of scope:** allow and block lists; domain checks; bulk checks; reading the
address from stdin; the request's optional `client` field; spec or generated-code
changes.

## Decisions

These become the `semver-contract`.

**Command.** `griklabs email check <address> [--domain host] [--output table|json]`,
options before or after the address.

- The address is sent exactly as typed. The CLI does not check its syntax:
  `syntax_valid` is one of the signals. Only an empty or all-space address is bad
  usage.
- A missing, empty or extra argument exits 2 before the key is read. No error the CLI
  writes echoes the address.
- Exit 0 for every completed check, including invalid syntax, disposable, partial and
  over cap. API errors exit 4 (401: 3), with the API's code, as elsewhere.

**JSON.** One bare object, the API's field names, every field always present.
`null` means unknown or none.

```json
{
  "normalized": "jane@example.com", "domain": "example.com", "syntax_valid": true,
  "mx_present": true, "mx_provider": null, "spf": true, "dmarc": "reject",
  "disposable": false, "alias": false, "confusable": false,
  "blocklisted": false, "allowlisted": null, "suggestion": null,
  "canonical_hash": "…", "data_version": "…", "partial": true, "over_cap": false
}
```

**Table.** `Label:  value` lines, in this order:

```
Address:       jane@example.com
Domain:        example.com
Valid syntax:  yes
MX:            yes
MX provider:   -
SPF:           yes
DMARC:         reject
Disposable:    no
Alias:         no
Confusable:    no
Blocklisted:   no
Allowlisted:   unknown
Suggestion:    -
Partial:       yes
Over cap:      no
```

- A yes/no signal the API returns as null shows as `unknown`, never `no`.
- Null text, and null DMARC, show as `-`: the API's null does not tell "no record" from
  "not known".
- `canonical_hash` and `data_version` are in JSON only.
- No extra note on stderr: the `Partial` and `Over cap` lines are always there.

## Implementation

**`internal/api/email.go`** (new), modelled on `internal/api/uptime.go`:
- `EmailCheck` struct, JSON tags and order as above; pointers for nullable fields.
- `Client.CheckEmail(ctx, address) (*EmailCheck, error)`: `Client.Call`, service `email`,
  `email.NewCheckAddressRequest` with only `Email` set.
- Text through `clean` / `cleanPtr`; an unrecognised DMARC value passes through cleaned.
- A reply with no `data_version` (so also `{}` or `null`) is an unexpected response, via
  `unexpectedAt("email")`: otherwise it would print as a real "no".

**`cmd/griklabs/email.go`** (new): `emailGroup`, `emailCheck`, `printEmailCheck`, and a
`yesNo(*bool)` helper. Reuse `app.group`, `parseCmd` (`arg: "address"`), `newClient`,
`writeJSON`, `writeFields`, `dash`.

**Docs**: `main.go` usage and command list; `README.md`; this plan as
`docs/specs/EPIC-03-T5-email-check.md`; the board (T5 done, EPIC-04 T1 next).

No new dependency.

## Tests

`cmd/griklabs/email_test.go`, `internal/api/email_test.go`. No network, no real keychain;
reuse `runCron`, `runCronStored` and `one` from `cron_test.go`. Table-driven.
- **Both formats:** exact output; one `POST https://email.<domain>/v1/check`, the key,
  `Content-Type`, and body exactly `{"email":"…"}`; options before and after the address.
- **Signals:** all true; all false; all null; partial; over cap; invalid syntax with null
  domain. Each exits 0 with empty stderr.
- **Address as typed:** capitals, `+tag`, non-ASCII, quotes, and `--` before one that
  starts with `-`.
- **Usage:** missing, empty, blank, extra, bad option, unknown subcommand: exit 2, no
  request, no key read, not echoed.
- **Errors:** `invalid_argument`, `rate_limited` and `internal` exit 4 with the code;
  `unauthorized` exits 3; no key exits 3; stdout empty.
- **Bad replies:** `{}`, `null`, not JSON, wrong type: exit 4.
- **Cleaning:** control characters and an echoed key, in both formats.
- `-h` of group and command, and the command in `griklabs help`. Existing tests pass
  unchanged.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`, `make check-generated`, inside `devenv shell`.
2. Run the built binary with a fake `HOME` and no key: `email`, `email check`,
   `email check a@example.com`; check `$?` is 2, 2 and 3.
3. By hand, owner: check a real, a disposable and a malformed address against a live
   server.

Intended version bump: minor. Nothing is tagged here.
