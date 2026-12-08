# AndroLink — Linux ↔ Android Bridge

One CLI for communication between a Linux workstation and **multiple Android devices**: discovery, connection management, file transfer, authorized command execution, log collection, health monitoring, scheduled tasks and a structured audit log.

```bash
androlink devices
androlink info --all
androlink files push --device ZN5226SP6H ./notes.txt /sdcard/notes.txt
androlink logs collect --all
```

## Features

- **Device discovery** across transports, with USB/wireless detection
- **USB ADB** and **wireless ADB** (including `adb pair` for Android 11+)
- **SSH transport** for Android environments running an SSH server (e.g. Termux) — key-based OpenSSH, file transfer over SFTP
- **Multiple device management** — target one device with `--device`, or all of them with `--all`
- **File transfer** — list, push and pull through the device's transport
- **Command execution with explicit authorization** — nothing runs without `--yes` (or config), plus an optional command allowlist; denials are audited
- **Log collection** — timestamped logcat dumps per device
- **Connection health monitoring**
- **Task scheduler** — recurring device commands, persisted as JSON
- **Structured audit log** — every action in SQLite (JSONL fallback)

## Web console (full control)

`androlink-web` serves a web dashboard on port **8082**
(`http://rex:8082`, Basic Auth, username `admin`). It is a full
control surface over the same operations as the CLI: devices,
per-device info/health, exec, wireless connect/disconnect and ADB
pairing, file list/push/pull, log collection, scheduled tasks, and
the audit log. Every action taken through the console is written to
the audit log. See `cmd/androlink-web/README.md` and deploy with
`./deploy/setup-androlink-web.sh` on Rex.

## Build

```bash
sudo apt install golang-go adb openssh-client   # Debian/Ubuntu
go build ./...
go test ./...
go install ./cmd/androlink
```

CGO is required for the SQLite driver; without it the audit log automatically falls back to JSONL at runtime if the database cannot be opened.

## Usage

```bash
androlink devices                                   # discover all devices
androlink connect --wireless 192.168.1.20:5555      # wireless ADB
androlink connect --pair 192.168.1.20:37123 482916  # wireless pairing (Android 11+)
androlink info --device DEVICE_ID                   # or --all
androlink exec --device DEVICE_ID --yes -- getprop ro.product.model
androlink files list --device DEVICE_ID /sdcard
androlink files push --device DEVICE_ID local.txt /sdcard/local.txt
androlink files pull --device DEVICE_ID /sdcard/local.txt ./local.txt
androlink logs collect --all --out ./logs
androlink health
androlink tasks add --id hourly-logs --device DEVICE_ID --every 3600 -- logcat -d -t 10
androlink tasks run-due
androlink audit --limit 20
```

Configuration lives in `~/.androlink/config.json` (see `configs/config.example.json`): state directory, `allow_exec`, the command allowlist, and SSH targets.

## Architecture

```text
CLI ──► Controller ──► Transport interface ──► ADB transport ──► Android device
              │                    └────────► SSH transport ──► Android (SSH server)
              ├──► Transfer engine (via transports)
              ├──► Scheduler (tasks execute through the controller)
              └──► Audit log (SQLite) — every action, including denials
```

See `docs/ARCHITECTURE.md` for the design and the authorization model.

## Final demonstration

Connect two Android devices to the Linux machine, inspect both with `androlink info --all`, and transfer files to both through the single CLI.

## License

MIT
