# CLI Reference

## Global Flags

These flags can be passed before any subcommand.

| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--verbose` | bool | `false` | Enable debug logging |
| `--json` | bool | `false` | Enable JSON log output |
| `--no-color` | bool | `false` | Disable colored output |
| `--config` | string | — | Config file path |
| `--private`, `-p` | bool | `false` | Hide device identity (alias, model) during discovery and transfer |
| `-v`, `--version` | — | — | Show version information |
| `-h`, `--help` | — | — | Show help |

---

## `localgo serve`

Starts the receiver server. Runs in the foreground and accepts incoming file transfers and clipboard text from LocalSend-compatible devices.

**Usage:**
```bash
localgo serve [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--port` | int | from config | Port to run the server on |
| `--http` | bool | false | Use HTTP instead of HTTPS |
| `--pin` | string | — | PIN for authentication |
| `--alias` | string | from config | Device alias visible to others |
| `--dir` | string | from config | Directory to save incoming files |
| `--interval` | int | 30 | Discovery announcement interval in seconds |
| `--auto-accept` | bool | false | Auto-accept incoming files without prompting |
| `--no-clipboard` | bool | false | Save incoming text as a file instead of copying to clipboard |
| `--quiet` | bool | false | Quiet mode — minimal output |
| `--verbose` | bool | false | Verbose mode — detailed debug output |
| `--history` | string | ~/.local/share/localgo/history.jsonl | Path to transfer history JSONL file |
| `--exec` | string | — | Shell command to execute after each received file |
| `--daemon`, `-d` | bool | false | Run server as a background daemon |
| `--open` | bool | false | Open download directory after transfer completes |
| `--iface` | string | — | Multicast network interface name |
| `--ipc` | bool | false | Local control socket for third-party apps (status, peers, approve/reject transfers) |
| `--web-upload` | bool | false | Enable the browser dropzone (`GET /drop`) |
| `--max-file-size` | string | 0 | Maximum size per received file (e.g. `500MB`, `2GiB`; 0 = unlimited) |
| `--max-total-size` | string | 0 | Maximum total size per transfer session (0 = unlimited) |
| `--allow-subnet` | stringSlice | — | Restrict clients to these CIDRs (repeatable; default allow all) |

**IPC control socket (`--ipc`):** starts a Unix-domain socket (a 0700
directory under the user cache dir, e.g. `~/.cache/localgo/ipc.sock`; on
Windows use `--auto-accept`) so GUIs, tray apps, and scripts can drive the
running server. Transfer approvals route to this socket instead of the
interactive terminal prompt, which is ideal for headless daemons.

| Endpoint | Description |
|----------|-------------|
| `GET /v1/status` | Alias, fingerprint, port, protocol, version, download dir, auto-accept, pending count |
| `GET /v1/devices` | Recently discovered peers |
| `GET /v1/pending` | Transfers awaiting a decision (each with a `pendingId`) |
| `GET`/`POST /v1/transfer/accept?pendingId=ID` | Approve a pending transfer (404 if unknown/expired) |
| `GET`/`POST /v1/transfer/reject?pendingId=ID` | Reject a pending transfer |
| `GET /v1/events` | SSE stream of live activity (see below) |

```bash
localgo serve --ipc &
# approve the oldest pending transfer
curl -s --unix-socket ~/.cache/localgo/ipc.sock http://ipc/v1/pending
curl -s --unix-socket ~/.cache/localgo/ipc.sock \
  "http://ipc/v1/transfer/accept?pendingId=<ID>"

# tail the event stream
curl -N --unix-socket ~/.cache/localgo/ipc.sock http://ipc/v1/events
```

**Event stream (`GET /v1/events`):** `text/event-stream` of activity, each
frame carrying a monotonic `id`, an `event` name, and a JSON `data` payload:

| Event | Fired when |
|-------|-----------|
| `transfer_pending` | A transfer is awaiting an accept/reject decision |
| `transfer_progress` | Upload progress (throttled to 1% steps) |
| `transfer_complete` | A file finished saving (path, size, sender) |
| `transfer_rejected` | A pending transfer was rejected or timed out |
| `device_discovered` | A peer was found by discovery |

A 15s `: keepalive` comment keeps idle connections open. Send
`Last-Event-ID: <id>` (or `?lastEventId=<id>`) to replay events missed while
disconnected; without it, a new connection starts live and does not receive
history.

**Exec Hook Placeholders:**
| Placeholder | Description |
|-------------|-------------|
| `%f` | Absolute file path |
| `%n` | File name |
| `%s` | File size in bytes |
| `%a` | Sender alias |
| `%i` | Sender IP |

**Examples:**
```bash
localgo serve --exec "notify-send 'Got: %f'"
localgo serve --exec "curl -F 'file=@%f' https://example.com/upload"
localgo serve --daemon
localgo serve --open
```

**Behavior:**
- Starts HTTP/S server on port 53317 (or configured port).
- Joins Multicast group to listen for discovery announcements.
- Accepts upload requests; files are saved to `LOCALSEND_DOWNLOAD_DIR`.
- Incoming `text/plain` transfers are copied to the system clipboard by default (use `--no-clipboard` to save as a file instead).
- To stop, press `Ctrl+C` or use `localgo stop` when running as a daemon.

---

## `localgo share`

Shares files so other devices can download them. Announces itself over multicast with `Download: true`.

**Usage:**
```bash
localgo share --file FILE [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--file` | stringSlice | — | File or directory to share (can be repeated) |
| `--port` | int | from config | Port to run the server on |
| `--http` | bool | false | Deprecated (HTTP is already the default for share) |
| `--https` | bool | false | Use HTTPS with a self-signed certificate (browsers show a security warning) |
| `--once` | bool | false | Stop sharing automatically after the first download completes |
| `--expires` | string | — | Stop sharing after a duration (e.g. `10m`, `1h`) |
| `--max-downloads` | int | 0 | Stop sharing after N completed downloads |
| `--rate-limit` | string | — | Download bandwidth cap (e.g. `10MB/s`) |
| `--pin` | string | — | PIN for authentication |
| `--alias` | string | from config | Device alias |
| `--auto-accept` | bool | false | Auto-accept incoming files without prompting |
| `--no-clipboard` | bool | false | Save incoming text as a file instead of copying to clipboard |
| `--history` | string | — | Path to transfer history JSONL file |
| `--exec` | string | — | Shell command to execute after each received file |
| `--quiet` | bool | false | Quiet mode — minimal output |
| `--zip` | bool | false | Zip directories before sharing |
| `--concurrency` | int | 0 | Max parallel uploads (0 = use default) |
| `--iface` | string | — | Multicast network interface name |

**Examples:**
```bash
localgo share --file document.pdf
localgo share --file document.pdf --file image.jpg
localgo share --file data.zip --pin 1234
localgo share --file mydir --zip
localgo share --file document.pdf --https
localgo share --file photo.jpg --once
```

---

## `localgo pull`

Downloads shared files from another device that is running `serve` or
`share` (the reverse/download side of the protocol). Alias: `download`.

**Usage:**
```bash
localgo pull [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--from` | string | — | Source device alias, IP, or `host:port` (omit to pick interactively) |
| `--dir` | string | from config | Download directory |
| `--pin` | string | — | PIN for the source device |
| `--port` | int | from config | Source device port |
| `--timeout` | int | 0 | Overall timeout in seconds (0 = none) |
| `--all` | bool | false | Download all files without prompting |
| `--file` | stringSlice | — | Only download files matching these globs |
| `--concurrency` | int | 4 | Parallel downloads |
| `--rate-limit` | string | — | Download bandwidth cap (e.g. `10MB/s`) |
| `--json` | bool | false | Machine-readable NDJSON events on stdout |

**Behavior:**
- Verifies the device fingerprint (TOFU) and pins the TLS certificate.
- Handles a `401` PIN challenge with one interactive retry.
- Checks free space, sanitizes remote names, keeps every path inside the
  download directory, and honours the configured conflict resolution.
- Restores timestamps and verifies SHA-256 when the sender provides it.

**Examples:**
```bash
localgo pull --from MyPhone
localgo pull --from 192.168.1.42:53317 --all
localgo pull --from NAS --file '*.tar.gz' --dir ./backups
```

---

## `localgo drop`

Starts a browser dropzone (`serve --web-upload`) so any device on the network
can send files through a web page at `GET /drop`. Defaults to HTTP for browser
compatibility.

**Usage:**
```bash
localgo drop [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--port` | int | from config | Port to run the server on |
| `--dir` | string | from config | Download directory |
| `--pin` | string | — | PIN for the dropzone |
| `--auto-accept` | bool | false | Accept uploads without prompting |
| `--expires` | string | — | Stop after a duration (e.g. `10m`) |
| `--max-file-size` | string | — | Maximum file size (e.g. `500MB`) |
| `--https` | bool | false | Serve over HTTPS (browsers warn) |
| `--quiet` | bool | false | Quiet mode |

**Examples:**
```bash
localgo drop --pin 1234
localgo drop --dir ~/Downloads --expires 10m
```

In a headless environment `drop` requires `--pin` or `--auto-accept`.

---

## `localgo send`

Sends one or more files to a destination device.

**Usage:**
```bash
localgo send [FILES...] [flags]
```

Files may be passed positionally, with `--file` (repeatable), or both.

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--file` | stringSlice | — | File or directory to send (can be repeated) |
| `--to` | string | — | Target device alias (omit to pick interactively) |
| `--ip` | string | — | Target device IP (with optional `:port`, skips discovery) |
| `--port` | int | auto-detect | Target device port |
| `--timeout` | int | 30 | Send timeout in seconds |
| `--alias` | string | from config | Sender alias |
| `--concurrency` | int | 0 | Max parallel uploads (0 = use default) |
| `--iface` | string | — | Multicast network interface name |
| `--clipboard`, `-c` | bool | false | Send current system clipboard text directly |
| `--stdin` | bool | false | Send text read from standard input (stdin) |
| `--quick`, `-q` | bool | false | Fast discovery mode (skip subnet scan) |
| `--pin` | string | — | PIN for sender authentication |
| `--zip`, `-z` | bool | false | Zip directories before sending |
| `--recursive`, `-r` | bool | false | Send directories recursively without zipping |
| `--exclude` | stringSlice | — | Glob patterns to skip when sending directories |
| `--name` | string | — | Filename for `--stdin` content (forces file semantics) |
| `--verify` | bool | false | Send SHA-256 digests for integrity verification |
| `--retries` | int | 2 | Retries for transient upload failures |
| `--rate-limit` | string | — | Upload bandwidth cap (e.g. `10MB/s`) |
| `--json` | bool | false | Machine-readable NDJSON progress events on stdout |

**Directories:** `--zip` compresses a directory to a temporary `<dir>.zip`;
`-r/--recursive` sends the tree as-is (optionally filtered with `--exclude`).
Without either flag a directory is an error. `--recursive` and `--zip` cannot
be combined.

**Binary stdin:** `--stdin` spools input to a temp file. Unnamed UTF-8 text up
to 1 MiB keeps clipboard-message semantics; `--name` or binary/large input is
sent as a real file the receiver saves to disk:
```bash
tar czf - . | localgo send --stdin --name backup.tar.gz --to NAS
```

**Machine-readable output (`--json`):** stdout carries only NDJSON events
(`transfer_start`, `progress`, `file_complete`, `success`, `error`); progress
bars and logs stay on stderr. Intended for wrappers (Python, Node, GUI shells):
```bash
localgo send report.pdf --to MyPhone --json
# {"timestamp":1775080000000,"type":"transfer_start","file":"report.pdf","total":1048576}
# {"timestamp":1775080000123,"type":"file_complete","file":"report.pdf","bytes":1048576,"total":1048576,"percent":100}
# {"timestamp":1775080000130,"type":"success"}
```

**PIN challenge (401):** when the receiver demands a PIN, `send` prompts once on
an interactive terminal and retries a single time. With `--json` it never
prompts and instead emits `{"type":"pin_required"}` so a wrapper can supply the
PIN itself (use `--pin` to pass it non-interactively).

**Interrupting a transfer:** Ctrl+C (or `--timeout` expiring) cancels the
uploads and immediately posts `/cancel` to the receiver — on a detached 1.5s
context, so the receiver frees its session even though the transfer context is
already dead. A successful transfer does not send `/cancel`.

**Integrity failures (422):** if a receiver verifies a sender-declared SHA-256
and it does not match, it answers `422 Unprocessable Entity` and discards the
file; the sender reports it as an integrity failure rather than a generic
upload error.

**Discovery Logic:**
1. **Direct IP** (`--ip`): Skips discovery entirely, sends directly to the given IP:port.
2. **Multicast Burst**: Attempts to find the device via rapid Multicast (1.5s).
3. **HTTP Scan Fallback**: If not found, scans the local subnet (IPs 1–254) via HTTP/S.
4. **Transfer**: Once found, initiates the LocalSend v2 upload protocol.

**Exit Codes:**
- `0`: Success.
- `1`: File not found / Connection error / Timeout.

**Examples:**
```bash
localgo send --file document.pdf --to MyPhone
localgo send --file image.jpg --file text.txt --to MyDevice
localgo send --file data.zip --to RemotePC --timeout 60
localgo send --ip 192.168.1.100:53317 --file doc.pdf
localgo send --clipboard --to MyPhone
cat report.txt | localgo send --stdin --to MyPhone
localgo send --file large.zip --quick
localgo send --file secret.pdf --to MyPhone --pin 1234
```

---

## `localgo discover`

Passive/active discovery tool. Sends an announcement and collects the responses. LocalSend apps answer an announcement with an HTTP `POST /register` request rather than over UDP, so `discover` listens for those on the configured port (`53317` by default) while it runs, as well as for multicast announcements. If the port is taken, for example by a running `serve`, it uses a free port instead; a firewall that only opens `53317` will then block the answers.

**Usage:**
```bash
localgo discover [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--timeout` | int | 10 | Discovery timeout in seconds |
| `--json` | bool | false | Output in JSON format |
| `--quiet` | bool | false | Quiet mode — only show results |

**Output:**
Returns a list of devices currently online and reachable via Multicast.
For devices that block Multicast, use `scan`.

---

## `localgo scan`

Active network scanner. Iterates through the local subnet IP range using HTTP/S requests.

**Usage:**
```bash
localgo scan [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--range` | string | — | CIDR range to scan (e.g. `192.168.1.0/24`) |
| `--timeout` | int | 15 | Scan timeout in seconds |
| `--port` | int | from config | Port to scan |
| `--json` | bool | false | Output in JSON format |
| `--quiet` | bool | false | Quiet mode — only show results |

**Why use this?**
- Use this if `discover` returns nothing.
- Useful in strict corporate networks where UDP Multicast is blocked but TCP is allowed.
- Finds devices running LocalSend in "Hidden" mode (if they respond to direct IP queries).
- Use `--range` to scan a specific CIDR range instead of auto-detected subnets.

---

## `localgo devices`

Shows all recently discovered devices on the network. Reads from the local peer cache.

**Usage:**
```bash
localgo devices [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--json` | bool | false | Output in JSON format |
| `--probe` | bool | false | Probe cached devices to verify if they are currently online |

---

## `localgo history`

Shows the file transfer history log.

**Usage:**
```bash
localgo history [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--limit` | int | 10 | Maximum number of entries to display |
| `--clear` | bool | false | Clear all transfer history logs |

**Examples:**
```bash
localgo history
localgo history --limit 20
localgo history --clear
```

---

## `localgo info`

Prints the current device information and configuration.

**Usage:**
```bash
localgo info [flags]
```

**Flags:**
| Flag | Type | Default | Description |
|------|------|---------|-------------|
| `--json` | bool | false | Output in JSON format |

**Output:**
Displays Alias, Version, Device Model/Type, Fingerprint, Port, Protocol, Download Directory, PIN status, and Multicast address.
Useful for verifying env vars are picked up correctly.

---

## `localgo config`

Manage LocalGo configuration. Reads and writes the YAML config file.

**Usage:**
```bash
localgo config <subcommand> [args]
```

**Subcommands:**

### `localgo config get <key>`
Get a single config value by key.

### `localgo config set <key> <value>`
Set a config value. Automatically detects the type (int, bool, float64, string).

### `localgo config add <key> <value>`
Append a value to a list config key (e.g. `static_peers`, `trusted_fingerprints`).

### `localgo config remove <key> <value>`
Remove a value from a list config key.

### `localgo config open`
Open the config file in the default text editor.

### `localgo config unset <key>`
Unset a config key, reverting it to its default value.

### `localgo config list`
List all config values.

### `localgo config path`
Show the config file path.

**Examples:**
```bash
localgo config get port
localgo config set alias "MyDevice"
localgo config add static_peers "10.0.0.5:53317"
localgo config remove static_peers "10.0.0.5:53317"
localgo config open
localgo config unset port
localgo config list
localgo config path
```

---

## `localgo stop`

Stops a running LocalGo daemon.

**Usage:**
```bash
localgo stop
```

**Behavior:**
- Reads the PID from `localgo.pid`.
- Sends `SIGTERM` (Unix) or kills the process (Windows).
- Removes the PID file.
- Polls for graceful exit up to 5 seconds before sending `SIGKILL`.

---

## `localgo ctl`

Controls a running daemon started with `localgo serve --ipc`, talking to its
Unix control socket.

**Usage:**
```bash
localgo ctl <status|devices|pending|accept|reject|events|watch> [flags]
```

| Subcommand | Description |
|------------|-------------|
| `status` | Show daemon status |
| `devices` | List peers known to the daemon |
| `pending` | List transfers awaiting approval |
| `accept <pendingId>` | Approve a transfer (unique prefix accepted) |
| `reject <pendingId>` | Reject a transfer (unique prefix accepted) |
| `events` | Stream events (`--last-id N` to resume) |
| `watch` | Stream events and prompt to accept/reject |

**Flags:** `--socket <path>` (default user cache dir), `--json`.

If no socket exists the command reports:
`no running LocalGo IPC server found at <path> (start one with 'localgo serve --ipc')`.

---

## `localgo trust`

Manages `trusted_fingerprints` in the config file.

**Usage:**
```bash
localgo trust <list|add|remove> [args]
```

| Subcommand | Description |
|------------|-------------|
| `list` | List trusted fingerprints (with cached alias/IP/last seen) |
| `add <alias\|ip[:port]\|fingerprint>` | Trust a device (deduplicated, case-insensitive) |
| `remove <alias\|fingerprint-prefix>` | Stop trusting a device |

`add` accepts a full 64-char hex fingerprint directly, probes an address via
`/info`, or resolves a cached alias. It confirms on a terminal unless `--yes`.

---

## `localgo doctor`

Runs read-only diagnostics and prints an `ok`/`warn`/`fail` report.

**Usage:**
```bash
localgo doctor [--json] [--port N]
```

Checks: config & TLS certificate (expiry), network interfaces, port
availability (or a running server), multicast bind, download directory and
free space, clipboard backend, notifications, and daemon/IPC status. Exits
non-zero only when a check fails.

---

## `localgo integrate`

Installs user-level file-manager integration ("Send with LocalGo").

**Usage:**
```bash
localgo integrate <install|uninstall|status> [--dry-run] [--yes]
```

| Platform | What is installed |
|----------|-------------------|
| Linux | KDE Dolphin service menu, Nautilus script, XDG desktop action |
| macOS | Finder Quick Action in `~/Library/Services` |
| Windows | `SendTo` shortcut |
| Android | Termux integration hints |

---

## `localgo version`

Shows version information.

**Usage:**
```bash
localgo version
```

**Output:**
Displays the version, git commit, and build date.

---

## `localgo completion`

Generates shell completion scripts.

**Usage:**
```bash
localgo completion [bash|zsh|fish|powershell]
```

**Examples:**
```bash
localgo completion bash > /etc/bash_completion.d/localgo
localgo completion zsh > /usr/local/share/zsh/site-functions/_localgo
localgo completion fish > ~/.config/fish/completions/localgo.fish
```

---

## `localgo docker-start`

Sets up permissions and drops privileges before running `serve` inside a Docker container.

**Usage:**
```bash
localgo docker-start [serve flags...]
```

**Behavior:**
- Reads `PUID`/`PGID` environment variables (default 1000).
- Creates and chowns `/app/downloads` and `/app/config`.
- Drops privileges via `setgid`/`setuid` on Linux.
- Execs the binary with remaining args (forwarded directly to `serve`).

---

## `localgo health`

Runs a health check against the local server.

**Usage:**
```bash
localgo health
```

**Behavior:**
- Sends `GET` to `https://127.0.0.1:<port>/api/localsend/v2/info` with a 3-second timeout.
- Exits 0 on HTTP 200, exits 1 otherwise.
