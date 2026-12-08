# EPIC-05 — Email Relay

**Goal:** send and inspect email from a terminal, a CI job or an AI assistant.

**Depends on:** EPIC-03 for T1, EPIC-04 for T2.

## Rules for every task

- Sending goes through the product's own domain checks and limits.

## T1 — `relay` commands

**Deliverables**
- The Email Relay spec, pinned and generated as in EPIC-03 T1.
- `relay send`: live by default, because a person typed it; `--mode test` sends to
  the sandbox.
- `relay messages list|get` and `relay domains list`.

**Acceptance**
- A sent message shows in `relay messages list`; a test one is not delivered.
- A refused send shows the API's code.

**Out of scope:** adding domains; suppressions; SMTP credentials.

## T2 — `relay` MCP tools

**Deliverables**
- `relay_send`, `relay_list_messages`, `relay_get_message`, `relay_list_domains`.
- `relay_send` uses test mode unless the call asks for live delivery by name: text
  an assistant reads can talk it into sending mail. It always carries the
  destructive hint.

**Acceptance**
- A `relay_send` call with no mode lands in the sandbox and delivers nothing.

**Out of scope:** anything Email Relay itself does not offer.
