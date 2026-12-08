# EPIC-03 T2 — Output, exit codes, `keys list` and `limits`

## Context

Today every failure exits 1 and no command has machine-readable output. This task
sets the output and exit-code contract that T3 to T5 reuse, and adds its first two
commands. The generated account client from T1 already covers both API calls.

Branch: `feat/epic-03-t2-output-keys-limits`. It changes code that reads and sends
an API key, so the PR is not auto-merged.

## Contract

**Deliverables**
- `--output table|json`, `table` by default. JSON on stdout, messages on stderr.
- Documented exit codes that tell apart bad usage, a sign-in problem and an API error.
- `keys list`: `GET /v1/keys`, revoked keys marked.
- `limits`: `GET /v1/account/limits?all=true`. A cap of 1000000 or more shows as
  unmetered.

**Acceptance**
- Both commands work in both formats; tests pin the JSON.
- Each exit code has a test.

**Out of scope:** creating or revoking other keys; `--output` on `whoami`, `login`
and `logout`; JSON errors; pagination; spec or generated-code changes.

## Decisions to approve

These become the `semver-contract`.

**Exit codes**

| Code | Meaning | Cases |
|---|---|---|
| 0 | success, including help | |
| 1 | any other failure | no connection, timeout, interrupted login, failed write |
| 2 | bad usage | unknown command, bad option or argument, invalid domain (flag or variable) |
| 3 | sign-in problem | no key, invalid key, keychain unavailable, API-format 401, login denied or expired, `login`/`logout` refused because `GRIKLABS_API_KEY` is set |
| 4 | API error | any other error reply (429 and 5xx too), or a reply the CLI cannot read |

A 401 not in the API's format (a proxy's, say) is 4. Existing failures move from
1 to these codes; only a pre-release (`v0.1.0-rc.1`) has shipped, so this is allowed.

**JSON**: an object around the list, so fields can be added later. Two-space
indent, every field always present, times in UTC. Errors stay text on stderr, with
nothing on stdout.

```json
{
  "keys": [
    {
      "id": "k1",
      "name": "CLI · laptop",
      "created_at": "2026-01-02T03:04:05Z",
      "last_used_at": null,
      "revoked_at": null
    }
  ]
}
```

```json
{
  "limits": [
    {
      "product": "cron",
      "limit_key": "jobs",
      "used": 3,
      "cap": 5,
      "unmetered": false,
      "level": "ok"
    }
  ]
}
```

An unmetered limit has `"cap": null` and `"unmetered": true`.

**Tables**: API order, UTC dates, `-` for none, only the header when empty.

```
ID  NAME          CREATED     LAST USED   STATUS
k1  CLI · laptop  2026-01-02  -           active
k2  CI            2026-01-02  2026-01-05  revoked

PRODUCT  LIMIT  USED  CAP        LEVEL
cron     jobs   3     5          ok
email    checks 12    unmetered  ok
```

**`griklabs keys` alone** is bad usage (2). `keys -h`, `--help` and `help` print its
usage. An unknown subcommand is not echoed: it may be a key pasted by mistake.

## Implementation

**`internal/api/client.go`**
- `ErrInvalidDomain`: the existing `ParseDomain` error as a sentinel, same text.
- A typed error for a bad reply, carrying the status, returned by `statusError` and
  `unexpected`; `tempError` is left for transport failures. `IsTemporary` gives the
  same answers as now. It is not an `*Error`, so `logout` still deletes a key only
  on an API-format 401.
- `IsReply(err)`: true for `*Error` and the new type.
- Export the "unexpected response" constructor for `login.go`.

**`internal/api/account.go`** (new): `Key`, `Limit`, `Client.Keys`, `Client.Limits`.
- Use `Client.Call` with `account.NewListKeysRequest`, and
  `account.NewListAccountLimitsRequest` with `All` true.
- Own structs with the JSON tags above, not the generated ones, so a spec refresh
  cannot change the CLI's output. Strings pass through `c.clean`; times become UTC.
- `unmeteredCap = 1_000_000` is applied here, so the MCP tools in EPIC-04 share it.
- A missing or null list, or a key without an id or creation time, is an
  unexpected response.

**`cmd/griklabs/exit.go`** (new): code constants, `usageError` and `signInError`
(each keeps its message and unwraps), and `exitCode(err)`.
- Order: usage or `ErrInvalidDomain` → 2; sign-in, `errNoKey`,
  `keychain.ErrUnavailable` or an `*api.Error` with status 401 → 3; `api.IsReply`
  → 4; otherwise 1.

**`cmd/griklabs/output.go`** (new): `writeJSON` (no HTML escaping) and
`writeTable` (`text/tabwriter`).

**`cmd/griklabs/client.go`**
- Generalize `parseDomainFlag` into a parser that can also take `--output`; the
  commands with only `--domain` behave as now. An invalid value fails before the key
  is read and is not echoed: `invalid --output: want table or json`.
- Mark usage and key errors with the new types. No message changes.

**`cmd/griklabs/keys.go`, `limits.go`** (new): parse, `newClient`, call, print.
`keys` is a group that uses `dispatch`.

**`cmd/griklabs/main.go`**: the new commands and the exit codes in `usage`. Move
error printing and the code into an `app` method that returns the exit code, so
tests cover it; `main` only passes it to `os.Exit`.

**`cmd/griklabs/login.go`, `logout.go`**: mark the errors in the table above. No
change to the sign-in flow.

**Docs**: `README.md` gets the two commands, `--output` and the exit codes; this
plan as `docs/specs/EPIC-03-T2-output-keys-limits.md`; the board (T2 done, T3 next).

No new dependency.

## Tests

No network, no real keychain; existing message assertions pass unchanged.
- **Commands:** for each, exact table and JSON; the request's method, host, path,
  query and key; empty list; null or missing list; bad JSON; control characters and
  an echoed key cleaned in both formats.
- **`keys list`:** active and revoked, used and never used, a non-UTC time.
- **`limits`:** caps of 999999, 1000000 and above; `all=true` is sent.
- **`--output`:** default, both values, invalid (not echoed, no request, no key
  read), `-h`; still rejected by `whoami`.
- **Exit codes:** through the new `app` method, at least one case per code and each
  case in the table above; on failure stdout is empty and stderr has the message.
- **API errors:** `IsReply` and `IsTemporary` for a transport failure, API-format and
  other 4xx and 5xx, and an unreadable reply; `logout` keeps the key on a 401 that
  is not in the API's format.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`, `make check-generated`.
2. Run the built binary with no key, a bad option and an unreachable `--domain`;
   check `$?` is 3, 2 and 1.
3. By hand, owner: `keys list` and `limits` in both formats against a live server.

Intended version bump: minor. Nothing is tagged here.
