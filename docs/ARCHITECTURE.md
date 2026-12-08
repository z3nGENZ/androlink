# Architecture

## Layers

- **cmd/androlink** — the CLI: flag parsing and presentation only.
- **internal/controller** — the core. Owns the transports and the
  device registry, tracks connection state and health, enforces the
  authorization gate, and writes the audit log. Every feature goes
  through the controller, including scheduled tasks.
- **internal/transport** — the `Transport` interface and shared model
  (`Device`, `Info`, `FileEntry`). New backends implement this
  interface without touching the controller or CLI.
- **internal/adb** — ADB transport. All device operations are
  `adb` invocations with explicit argument lists (no shell), covering
  discovery, USB/wireless connect, pairing, info, exec, ls, push/pull,
  logcat and `get-state` health checks.
- **internal/ssh** — SSH transport for Android environments with an
  SSH server. Drives the system OpenSSH client in batch mode
  (key-based auth only; AndroLink never sees passwords) and SFTP for
  file transfer. Targets come from the config file.
- **internal/transfer** — file listing, push/pull and log collection,
  delegating to the resolved device's transport and auditing each move.
- **internal/scheduler** — interval tasks persisted as JSON. Tasks run
  through the controller's `Exec`, so they are authorized and audited
  like interactive commands.
- **internal/audit** — structured audit events in SQLite
  (`events` table: time, device, action, detail, result), with an
  append-only JSONL fallback if the database cannot be opened.
- **internal/config** — JSON configuration: state dir, exec policy,
  command allowlist, SSH targets.

## Authorization model

Command execution is the dangerous capability, so it is gated twice:

1. **Explicit authorization** — `Exec` refuses to run unless the
   controller's `AllowExec` is set (CLI `--yes` or config
   `allow_exec`). Scheduler tasks are created interactively, which is
   their authorization.
2. **Allowlist** — when `allowed_commands` is configured, only those
   command names may run.

Both denials and executions are written to the audit log with result
`denied` / `ok` / `error`.

## Connection state and health

Discovery merges devices from all transports into one registry keyed
by `transport/id`. Health checks are transport-native (ADB
`get-state`, SSH `true`) and recorded per device. Interrupted
connections surface as offline state on the next discovery/health pass
rather than stale "online" entries — reconnect is simply running
`connect` again; no session state is kept that could go stale.
