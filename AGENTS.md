# griklabs-cli — agent instructions

agents-marker: griklabs-cli

Instructions for any coding agent working in this repo. `griklabs` is the
command-line client for GrikLabs: a Go binary, released by `v*` tag.
`.claude/REPO-PROFILE.md` holds the facts workflow tools read.

## This repo is public

Everything here is public: files, git history, branches, issues, pull requests
and CI logs. Never put internal details in any of them: private repos or their
paths, infrastructure, unreleased plans, or agent guardrail files.

## Environment

Use `devenv shell`. It supplies Go, golangci-lint and gh, and sets `GOWORK=off`.
Outside it, set `GOWORK=off` yourself.

## Verify

```
go mod tidy -diff
go build ./...
go vet ./...
golangci-lint run
go test -race ./...
make check-generated
```

## Rules

Definitions are in `.claude/REPO-PROFILE.md`: `public-repo`,
`no-secrets-committed`, `no-main-push`, `stay-in-scope`, `lean-deps`,
`semver-contract`, `never-tag-from-pipeline`.
