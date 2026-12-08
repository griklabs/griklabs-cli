# EPIC-03 T1 — Generated API clients

## Context

The commands in EPIC-03 call four APIs: account, cron, uptime and email. This
task generates their Go types and request builders from pinned OpenAPI specs, and
moves `whoami` onto them. No command's behavior changes.

Branch: `feat/epic-03-t1-generated-clients`. It changes CI and code that sends an
API key, so the PR is not auto-merged.

## Contract

**Deliverables**
- Proof that a pinned `oapi-codegen` handles the four OpenAPI 3.1 specs.
- Pinned specs and generated Go code, both committed.
- `make specs` refreshes the specs from a URL or a local file, keeping only the
  operations the CLI uses and dropping `servers` and every `description`.
- A CI check that the generated code matches the specs, with no API access.
- `whoami` on the generated client.

**Acceptance**
- `make specs` run twice on the same input changes nothing.
- CI fails when a spec or the generated code is edited alone.
- The pinned specs contain no internal host, issue or plan reference.

**Out of scope:** new commands; moving `login` or `logout`; pagination.

## Generator proof (done)

`oapi-codegen` v2.9.0 generates compiling code from all four trimmed specs.
`type: [T, "null"]` and `anyOf` with null become pointers; `allOf` becomes one
merged struct. No spec is downgraded. Two settings are needed:
- **The generated response parsers are replaced by a comment** (`user-templates`,
  `client-with-responses.tmpl`). Their names collide with schemas such as
  `ListJobsResponse`, and `api.Client` already handles replies: size cap, error
  format, key redaction.
- **`format: uuid` maps to `string`**, so an unusual id cannot fail a reply.

## Decisions

- **Use the generated types and `New…Request` builders; send through
  `api.Client`.** One code path keeps the rules for the key and redirects.
- **Run the generator with `go run …@v2.9.0`**, so it stays out of `go.mod`.
- **One new dependency**: `github.com/oapi-codegen/runtime` v1.10.0, which the
  generated code imports. It brings `google/uuid` and `apapsch/go-jsonmerge`.
- **Pin every EPIC-03 operation now**, so T2 to T5 need no new specs:
  - account: `getWhoami`, `listKeys`, `listAccountLimits`
  - cron: `listJobs`, `getJob`, `createJob`, `updateJob`, `listRunsForJob`, `getRun`
  - uptime: `listMonitors`, `getMonitor`, `createMonitor`, `updateMonitor`, `getDashboard`
  - email: `checkAddress`
- **Trim more than the epic asks**: `summary`, schema `title`, examples, `tags`,
  `externalDocs`, `$comment`, `bearerFormat` and `x-*` are free text too. Security
  schemes other than `http` and `apiKey` are refused.

## Implementation

**`internal/specs/`** (new): a small `main` package, standard library only, not
shipped. It holds the service list, operation ids and generator version.
- `refresh [service=source …]`: read each source (an `https` URL or a file), trim
  it, write `internal/api/specs/<service>.json`, then generate. With no arguments,
  all four come from `https://<service>.griklabs.com/openapi.json`; the account
  API's is `https://id.griklabs.com/v1/openapi.json`. All sources are read and trimmed before anything is
  written. HTTP: a timeout, a size limit, and only status 200 accepted.
- `generate`: write `internal/api/<service>/<service>.gen.go`, ending with a comment
  holding the spec's SHA-256, so any spec edit changes the generated file.
- `check`: trim each pinned spec and generate to a temporary directory; fail,
  naming the file and the command to run, if either differs from what is committed.

**Trimming**
- Keep the listed operations, path-level `parameters`, and only the components
  they reach through `$ref`, plus the security schemes. Fail on a listed
  operation that is missing, or a `$ref` that is external or dangling.
- `info` becomes the service name and the source's version.
- Drop the annotations above by position, not name alone: a schema property, or
  any other user-named key, called `description`, `summary`, `tags` or `headers`
  stays. Values of `enum`, `const`, `default` and `required` are not touched.
- Sorted keys, two-space indent, final newline, no HTML escaping, numbers kept exact.

**`internal/specs/oapi-codegen.yaml`** (new): models and client, with the two
settings above.

**`Makefile`** (new)
- `make specs`, or `make specs SRC="account=../account.json"` for chosen services.
- `make generate` and `make check-generated`.

**`internal/api/client.go`**
- Split `send` into building the request and sending it. Form requests keep
  working as they do now.
- Add a method that takes a service, a generated builder and an output value. It
  passes `https://<service>.<domain>` to the builder and refuses to send unless
  the result still has that scheme and host. `Do` and it share reply decoding.
- `Whoami` uses `account.NewGetWhoamiRequest` and `account.WhoamiResponse`, then
  fills the existing cleaned `api.Whoami`. Callers do not change.

**Other files**
- `.github/workflows/ci.yml`: a `make check-generated` step in `verify`.
- `.gitattributes` (new): generated code and pinned specs marked
  `linguist-generated`, with LF line endings.
- `AGENTS.md`, `.claude/REPO-PROFILE.md`: `make check-generated` in Verify.
- `.github/CODEOWNERS`: `/internal/specs/**` and `/Makefile`.
- `docs/`: this spec as `docs/specs/EPIC-03-T1-generated-clients.md`; the board
  (T1 done, T2 next).

## Tests

No network.
- **Trim:** unlisted operations and unreachable components removed; transitive
  and circular `$ref`s kept; each annotation dropped; properties with those names
  kept; missing operation, external and dangling `$ref` fail; trimming twice
  equals trimming once.
- **Refresh:** file and URL sources (local fake server); a bad source or unknown
  service writes nothing.
- **Check:** with a fake generator, passes when clean; fails on an edited spec, a
  spec edit that leaves the Go code the same, and edited generated code.
- **Pinned specs:** each equals its own trimmed form, and none contains a
  `griklabs.` host, an issue number or an epic reference.
- **Client:** the existing `whoami` tests pass unchanged; a builder that changes
  host or scheme sends nothing.

## Verification

1. `go mod tidy -diff`, `go build ./...`, `go vet ./...`, `golangci-lint run`,
   `go test -race ./...`, `make check-generated`.
2. `make specs SRC=…` twice from local files: the second run changes nothing.
3. Edit a spec alone, then the generated code alone: `make check-generated` fails
   each time. Restore both.
4. Read the four pinned specs in full for internal details before pushing.
5. By hand, owner: `griklabs whoami` against a live server.

Intended version bump: none on its own (no user-visible change). Nothing is
tagged here.

Size: about 1,650 hand-written lines, half of them tests. The generated code (about 3,000
lines) and pinned specs (up to 2,700) are collapsed in the PR.
