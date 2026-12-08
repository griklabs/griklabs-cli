# EPIC-04 — Local MCP server

**Goal:** an AI assistant uses GrikLabs through `griklabs mcp`, with the key the
CLI already has.

**Depends on:** EPIC-03.

## Rules for every task

- Stdio only, with the official Go MCP SDK. Stdout carries only the protocol.
- A few tools shaped around tasks, not one per endpoint. Each is a thin wrapper
  over the same clients as the commands.
- Results are summaries and ids. Long text is cut.
- Tools get no way around a product's own limits.

## T1 — `griklabs mcp` with read tools

**Deliverables**
- `griklabs mcp`, using the stored key or `GRIKLABS_API_KEY`.
- `uptime_list_monitors`, `cron_list_jobs`, `cron_list_runs`, `cron_get_run`,
  `email_check`, `keys_list`, `limits_get`, marked read-only.

**Acceptance**
- An MCP client lists the tools and runs one.
- Without a key, a tool returns an error that says to run `griklabs login`.

**Out of scope:** tools that change anything; resources and prompts.

## T2 — Tools that change things, and setup instructions

**Deliverables**
- `uptime_create_monitor`, `uptime_pause_monitor`, `uptime_resume_monitor`,
  `cron_create_job`, `cron_pause_job`, `cron_resume_job`.
- Both pause tools carry the MCP destructive hint: they stop something running.
- README setup for the common assistants.

**Acceptance**
- An MCP client creates a monitor, and sees the pause tools marked destructive.

**Out of scope:** deleting anything; a hosted MCP server.
