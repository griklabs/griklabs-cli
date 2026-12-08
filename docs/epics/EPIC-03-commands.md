# EPIC-03 — Commands

**Goal:** manage API keys, limits, cron jobs, uptime monitors and email checks
from a terminal or a script.

**Depends on:** EPIC-02.

## Rules for every task

- The CLI uses only the public API that any customer can call.
- A small set of commands, not one per endpoint. It grows with demand.
- An API error code reaches the user unchanged.
- Commands and their JSON output are a contract (`semver-contract`).

## T1 — Generated API clients

**Deliverables**
- First, prove that a pinned `oapi-codegen` handles the four OpenAPI 3.1 specs
  (account, cron, uptime, email), including `type: [T, "null"]` and `allOf`. If it
  can't, use another generator; don't downgrade the specs.
- Pinned copies of the specs and the generated Go code, both committed.
- `make specs` refreshes the copies from a URL or a local file. It keeps only the
  operations the CLI uses and drops `servers` and every `description`, because
  the sources can carry internal details (`public-repo`).
- A CI check that the generated code matches the pinned specs, needing no network
  access to the API.
- `whoami` moved to the generated client.

**Acceptance**
- `make specs` run twice on the same input changes nothing.
- CI fails when a spec or the generated code is edited alone.
- The pinned specs contain no internal host, issue or plan reference.

**Out of scope:** new commands.

## T2 — Output, exit codes, `keys list` and `limits`

**Deliverables**
- `--output table|json`, `table` by default. JSON goes to stdout and messages to
  stderr.
- Documented exit codes that let a script tell apart at least bad usage, a
  sign-in problem and an API error.
- `keys list`: `GET /v1/keys`, revoked keys marked.
- `limits`: `GET /v1/account/limits?all=true`. A cap of 1000000 or more shows as
  unmetered.

**Acceptance**
- Both commands work in both formats; tests pin the JSON.
- Each exit code has a test.

**Out of scope:** creating or revoking other keys. The API does not let a key
create a key.

## T3 — `cron`

**Deliverables**
- `cron jobs list|get|create|pause|resume`. Pause and resume set `enabled` with
  `PATCH /v1/jobs/{id}`.
- `cron runs list <job>` and `cron runs get <run>`. The second shows each attempt
  with its error and response snippet: the API has no separate run log.
- Lists fetch every page, or stop at `--limit`. T4 reuses this.

**Acceptance**
- Each command works in both formats.
- A rejected create shows the API's code, and a list over one page is complete.

**Out of scope:** deleting, editing and triggering jobs; notification settings.

## T4 — `uptime`

**Deliverables**
- `uptime monitors list|get|create|pause|resume`. Pause and resume set `enabled`
  with `PATCH /v1/monitors/{id}`.
- `uptime status`: each monitor's state and uptime, from `GET /v1/dashboard`.

**Acceptance**
- Each command works in both formats.
- A rejected create shows the API's code, and a list over one page is complete.

**Out of scope:** deleting and editing monitors; status pages; maintenance windows.

## T5 — `email check`

**Deliverables**
- `email check <address>`: `POST /v1/check`. The result is a set of signals, not a
  verdict, so any completed check exits 0.

**Acceptance**
- Works in both formats, and shows unknown and partial results as such.

**Out of scope:** allow and block lists; domain checks; bulk checks.
