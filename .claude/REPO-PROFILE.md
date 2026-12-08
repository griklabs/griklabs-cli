# Repo profile — griklabs-cli

## Identity

- **repo**: `griklabs/griklabs-cli` (public)
- **kind**: library: released by tag, not deployed
- **lang**: Go
- **what it is**: `griklabs`, the command-line client for GrikLabs

## Work source

GitHub issues. The current milestone's plan is `docs/C1.md`. No epic board.

## Verify

- **command**:
  ```
  go mod tidy -diff
  go build ./...
  go vet ./...
  golangci-lint run
  go test -race ./...
  ```
- **needs running**: nothing. `GOWORK=off`, which devenv sets.
- **Required CI check**: `CI OK`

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
