# Repo profile — griklabs-cli

## Identity

- **repo**: `griklabs/griklabs-cli` (public)
- **kind**: library: released by tag, not deployed
- **lang**: Go
- **what it is**: `griklabs`, the command-line client for GrikLabs

## Work source (`/task`)

**Epic mode.** `/task <epic> <tasknum>` reads `docs/epics/EPIC-<epic>-*.md § T<n>`;
`/task next` reads the board in `docs/README.md`. Each task's PR updates its row.

C1 is not an epic: its plan is `docs/C1.md`. Other work comes from GitHub issues.

## Docs

- **progress board**: `docs/README.md`
- **epics**: `docs/epics/EPIC-*.md`
- **per-task specs**: `docs/specs/`. They are committed, so `public-repo` applies.
- **design trail**: an issue comment only

## Verify

- **command**:
  ```
  go mod tidy -diff
  go build ./...
  go vet ./...
  golangci-lint run
  go test -race ./...
  make check-generated
  ```
- **needs running**: nothing. `GOWORK=off`, which devenv sets.
- **Required CI check**: `CI OK`

- **Doc-only skip**: `/issue` Phase 3 skips the command above when every changed
  file matches this block (dev-tools' `verify-skip.sh` decides, never the agent).
  No test or lint target reads these files today.
  Before adding a test or lint that reads a listed `.md`, exclude that file here.

```verify-skip
*.md
docs/**/*.md
```

## Datastores and their proofs

None.

## Sensitive surfaces

Changes here get their own PR and are never auto-merged:

- `.github/**` and `.claude/**`
- release configuration and the install script
- any code that reads, stores or sends an API key

Add the paths to `.github/CODEOWNERS` in the PR that creates them.

## Rule names

| name | means |
|---|---|
| `public-repo` | no internal details in files, history, issues, PRs or logs |
| `no-secrets-committed` | never commit, log or print a secret or API key |
| `no-main-push` | no push to `main`, no force-push, no history rewrite |
| `stay-in-scope` | implement exactly the approved plan |
| `lean-deps` | public modules only; justify each one in its PR |
| `semver-contract` | commands, flags, output and exit codes are the contract: additive in minor, breaking only in major |
| `never-tag-from-pipeline` | a release tag is a deliberate, separate step |

## Versioning & release

semver, `v*` tags. Fix: patch. Feature: minor. Major needs the owner's sign-off.

## Areas

`cli`, `release`, plus the shared `docs`, `ci`, `security`.
