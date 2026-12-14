# AGENTS.md

Guidance for coding agents and contributors working in **LocalGo** (`github.com/bethropolis/localgo`), a CGo-free Go implementation of the **LocalSend v2.2** LAN file-sharing protocol targeting Linux, macOS, Windows, and Android/Termux.

---

## Core Constraints & Policies

- **Go toolchain:** Pinned to **Go 1.26.3** in `go.mod`, `.github/workflows/`, and Dockerfiles (security pin: GO-2026-4971, GO-2026-4918). Local `mise` environments may resolve newer Go releases (e.g. 1.27.x adds ~4.7% binary size via `.go.type` metadata); keep **1.26.3** for releases and verify builds against it.
- **Zero CGo & lean dependencies:** Builds must succeed with `CGO_ENABLED=0`. Prefer stdlib (`net/http.ServeMux`, `log/slog`, `crypto/*`) and platform CLI tools over heavy dependencies. Do not reintroduce `viper`, `zap`, `gorilla/mux`, `beeep`, or UPX compression.
- **Required pre-commit verification:** Every change must pass:
  ```bash
  go build ./...
  go vet ./...
  go test -race ./...
  ```
- **API stability:** Keep `storage.SaveStreamToFileWithMetadata` with positional parameters (do not refactor into an Options struct).
- **Formatting & linting discipline:** `hk.pkl` requires `hk >= 2.13.0` (`gomod_tidy` builtin). The repo has pre-existing `gofmt` drift and `golangci-lint` backlog (~294 issues); format only the files you touch rather than running repo-wide `hk fix` unless doing a dedicated formatting PR. `.golangci.yml` uses golangci-lint v2 format.

---

## Architecture Map

Trace features end-to-end across these boundaries:

- **CLI entry (`cmd/localgo/`):**
  - `main.go` owns `Version`, `GitCommit`, and `BuildDate` (injected via `-ldflags "-X main.Version=..."`) and forwards them via `cmd.SetVersionInfo()`.
  - `cmd/root.go` runs `PersistentPreRunE` to initialize logging, load config (`pkg/config`), wire client TLS certs into `pkg/discovery`, and apply global flags (`--private`, `--verbose`, `--json`, `--no-color`). Keep container bootstrap and lightweight commands from unexpectedly creating root-owned config/security files.
  - Subcommands: `serve`, `share`, `send`, `discover`, `scan`, `devices`, `history`, `config`, `info`, `stop`, `health`, `completion`, `version`, `docker-start`.
- **Configuration (`pkg/config/`):**
  - Hand-rolled `Source` over `gopkg.in/yaml.v3` (`source.go`). Precedence: programmatic overrides > `LOCALSEND_*` env vars > YAML config file > defaults.
  - `config set` writes only explicitly-set keys (do not dump merged defaults).
  - DTO factories (`ToRegisterDto`, `ToInfoDto`, `ToMulticastDto`) enforce `--private` anonymization and must obtain fingerprints via `Config.GetFingerprint()` (so custom TLS certificates override the default cert hash).
- **Server (`pkg/server/`):**
  - `server.go` mounts Go 1.22 method-patterned routes on `net/http.ServeMux` behind `securityMiddleware` (security headers + strict `Origin` validation).
  - `handlers/`: discovery (`/info`, `/register`, plus protocol v3 `/nonce` + `/register` in `v3.go` backed by `services.NonceService`), receive (`/prepare-upload`, `/upload`, `/cancel`), download/web-share (`/prepare-download`, `/download`, `GET /`), transfer prompts (`prompt.go`), external approval registry (`pending.go`), post-receive hooks (`exec.go`), and JSONL history (`history_log.go`).
  - `services/`: thread-safe transfer/peer state (`ReceiveService`, `SendService`, `RegistryService`).
- **Send pipeline (`pkg/send/`):**
  - Tiered discovery (`PeerCache` → `static_peers` → multicast + HTTP `/register` listener → subnet scan, skipped in `fast`/`--quick` mode).
  - TOFU fingerprint verification (`verify.go`) + TLS connection pinning (`VerifyConnection`).
  - `/prepare-upload` (with 401 PIN challenge + single TTY retry, or `pin_required` event in `--json` mode), concurrent uploads with 15s stall timeout (`IdleTimeoutReader`), and detached-context `/cancel` cleanup on failure/SIGINT.
  - Optional `--verify` (SHA-256), `--retries` (transient/5xx only), `--rate-limit` (shared limiter), `-r/--recursive` + `--exclude`, and binary `--stdin --name`.
  - Recipient matching (`target.go`): exact → case-insensitive → unique prefix/fingerprint → ambiguity error.
- **Pull client (`pkg/pull/`):** reverse/download API client for `localgo pull` (device resolution, PIN, concurrent verified downloads).
- **Discovery (`pkg/discovery/`):**
  - Multi-interface UDP multicast (`multicast.go`, `announce.go`), HTTP subnet/unicast probing (`http_discovery.go`), temporary HTTP `/register` listener for one-off discovery (`register_listener.go`), persistent 14-day / 50-entry LRU peer cache (`peercache.go`), and shared client TLS config (`tlsclient.go`).
- **IPC & Events (`pkg/ipc/`, `pkg/events/`):**
  - `serve --ipc` exposes a Unix-domain control socket (`/v1/status`, `/v1/devices`, `/v1/pending`, `/v1/transfer/{accept,reject}`, SSE `/v1/events` with `Last-Event-ID` replay and live-only default).
- **Supporting packages:**
  - `pkg/model`: LocalSend v2.2 protocol DTOs and domain structs.
  - `pkg/storage`: buffered streaming saves, SHA-256 verification (`ErrChecksumMismatch` → HTTP 422), timestamp restoration, OS disk-space checks (`_unix.go`, `_windows.go`).
  - `pkg/metadata`: pure-stdlib JPEG (APP1/APP13) and PNG (`tEXt`/`zTXt`/`iTXt`/`eXIf`) stripping. In `--private` mode, `send` strips to a temporary copy (`StripTo`) without modifying the user's original file.
  - `pkg/clipboard`, `pkg/cli`, `pkg/network`: OS-gated via build tags (`_unix.go`, `_windows.go`, `_darwin.go`, `_android.go`, `_other.go`). Respect build tags when editing cross-platform code.
  - `pkg/ratelimit`: stdlib token-bucket limiter (`NewReader`/`NewWriter`, shared limiter, context-aware).
  - `pkg/doctor`: structured diagnostics (`localgo doctor`).

---

## Critical Invariants & Gotchas

1. **LocalSend v2.2 mutual-TLS handshakes:** Official LocalSend apps request a client certificate during HTTPS handshakes and advertise a CA list our self-signed cert cannot match. Static `tls.Config.Certificates` silently sends nothing and fails the handshake. Always wire `StoredSecurityContext.ClientCertificateFunc()` into `tls.Config.GetClientCertificate`.
2. **HTTP `/register` replies during discovery:** Official LocalSend v2.2 clients answer multicast announcements via HTTP `POST /api/localsend/v2/register`, not UDP. One-off discovery paths (`discover`, `send`, `discovery.DiscoverDevices`) must run a `RegisterListener` and announce its bound port/protocol.
3. **macOS Unix socket path limit (104 bytes):** `sun_path` is 104 bytes on macOS/BSD. `pkg/ipc` enforces `maxUnixSocketPathLen` upfront; IPC tests must use `os.MkdirTemp("", "lgipc")` instead of `t.TempDir()`.
4. **Progress bar deadlocks (`mpb`):** Bars created with `EnableTriggerComplete()` cause `MultiProgress.Wait()` to block forever if a transfer fails or cancels early. Always call `Abort()` before `Wait()` on failure/cancel/session-close paths.
5. **Headless, non-TTY, and `--json` discipline:**
   - Interactive `huh` prompts must fail closed immediately when stdin is not a TTY or inside a container, and never queue behind another active prompt (`TryLock` → HTTP 409).
   - In `send --json` mode, stdout must remain pure NDJSON (`cli.Print*` no-ops, discard logger, no TUI prompts).
6. **Clipboard vs. text files:** Only transfers whose full content is embedded in `FileDto.Preview` (LocalSend clipboard signal / `--clipboard` / `--stdin`) route to the system clipboard. Regular `text/plain` files must always save to disk.
7. **Android / Termux isolation:** Android SELinux blocks netlink (`net.Interfaces()` returns `EPERM`). Keep ioctl-based enumeration isolated in `pkg/network/interfaces_android.go` (`//go:build android`) and gate Termux fallbacks (`termux-notification`, `termux-open`, multicast default-interface fallback, non-fatal discovery start) on `runtime.GOOS == "android"`.
8. **Security boundaries:**
   - Never interpolate untrusted remote strings (filenames, sender aliases) unescaped into shell commands (`--exec`); use safe escaping or `LOCALGO_*` environment variables.
   - Cap incoming HTTP JSON request bodies with `http.MaxBytesReader`.
   - Validate CORS `Origin` headers by parsed host, never string prefixes.
   - Stage uploads in unique temp files and verify resolved destination paths remain strictly inside `DownloadDir` (never equal to `DownloadDir` itself).
   - `share` defaults to HTTP for browser compatibility (opt into HTTPS via `--https`).
9. **Module quirks:** `github.com/charmbracelet/huh/spinner` is a separate module from `github.com/charmbracelet/huh`.

---

## Development & Testing Commands

```bash
make build              # Release-style stripped binary (-trimpath -ldflags "-s -w")
make build-fast         # Fast local build
make test               # go test -race -timeout 60s ./...
make vet                # go vet ./...
make check              # fmt + vet + lint
make snapshot           # Local GoReleaser dry run (no publish)
hk check --all          # Full read-only lint suite (optional tools skippable via HK_SKIP_STEPS)
```

---

## Release & Packaging Notes

- **Protocol roadmap:** `v0.6.x` stays on **LocalSend v2.2** (`config.ProtocolVersion = "2.2"`). **Protocol v3** is targeted for **v0.7.0**.
- **CI & Releases:**
  - `.github/workflows/ci.yml` runs `go mod tidy` diff check, `go test -v -race ./...`, and `go build` on Linux, macOS, and Windows.
  - `.github/workflows/dev-build.yml` runs GoReleaser snapshots on `dev` with `--skip=docker`.
  - `.github/workflows/release.yml` runs on `v*` tags via GoReleaser v2 (`.goreleaser.yaml`): GitHub release archives/deb/rpm, multi-arch GHCR images (`dockers_v2`: alpine + scratch), Homebrew cask, Scoop bucket, and AUR (`localgo-bin`).
- **Release operational rules:**
  - `release.yml` validates `AUR_SSH_KEY` with `ssh-keygen -y -f` before GoReleaser runs so bad secrets fail before publishing GitHub assets.
  - Do not move or delete published release tags—Homebrew, Scoop, and AUR checksums are pinned to published assets.
  - GoReleaser's generated changelog is cumulative; replace GitHub release notes with a curated summary scoped to `<prev-tag>..<new-tag>`.
  - `Dockerfile.scratch` has no shell; container startup relies on `ENTRYPOINT ["/localgo", "docker-start"]` to fix bind-mount ownership and drop privileges.
