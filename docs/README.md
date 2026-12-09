# Plan and progress

The progress board. `/task next` reads this file, and each task's PR updates its
row. An epic's number is its milestone's: C2 is EPIC-02.

Status: ⬜ todo · ⬜ next · ✅ done

### C1 — Installable pre-release

Plan: [C1.md](C1.md). Not run with `/task`. ✅ All five steps are done;
`v0.1.0-rc.1` is the pre-release.

### EPIC-02 — Sign in

Plan: [EPIC-02](epics/EPIC-02-sign-in.md). ✅ Complete.

| Task | Title | Status |
|---|---|---|
| T1 | API client and `whoami` | ✅ done (PR #5) |
| T2 | Stored key and `logout` | ✅ done (PR #6) |
| T3 | `login` | ✅ done (PR #7) |

### EPIC-03 — Commands

Plan: [EPIC-03](epics/EPIC-03-commands.md). ✅ Complete.

| Task | Title | Status |
|---|---|---|
| T1 | Generated API clients | ✅ done (PR #8) |
| T2 | Output, exit codes, `keys list` and `limits` | ✅ done (PR #9) |
| T3 | `cron` | ✅ done (PR #10) |
| T4 | `uptime` | ✅ done (PR #11) |
| T5 | `email check` | ✅ done (PR #12) |

### EPIC-04 — Local MCP server

Plan: [EPIC-04](epics/EPIC-04-mcp.md). ✅ Complete.

| Task | Title | Status |
|---|---|---|
| T1 | `griklabs mcp` with read tools | ✅ done (PR #13) |
| T2 | Tools that change things, and setup instructions | ✅ done (PR #14) |

### EPIC-05 — Email Relay

Plan: [EPIC-05](epics/EPIC-05-relay.md). ✅ Complete.

| Task | Title | Status |
|---|---|---|
| T1 | `relay` commands | ✅ done (PR #15) |
| T2 | `relay` MCP tools | ✅ done (PR #16) |

### EPIC-06 — Email Relay, complete

Plan: [EPIC-06](epics/EPIC-06-relay-complete.md). ✅ Complete.

| Task | Title | Status |
|---|---|---|
| T1 | Read the sandbox | ✅ done (PR #19) |
| T2 | Add and check domains | ✅ done (PR #20) |
| T3 | Suppressions | ✅ done (PR #21) |
| T4 | Message filters | ✅ done (PR #22) |
