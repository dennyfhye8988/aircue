# x — remote iPhone automation over Tailscale: implementation plan

Dec 15, 2026 · @Albin

## Goal and scope

`x` (working name) lets any host on a tailnet drive a physical iPhone through WebDriverAgent (WDA), with no USB cable after a one-time onboarding. Hosts include laptops, servers, VMs and agent sandboxes. A person plugs the phone in once; after that, every host talks to it over Tailscale.

**In scope**

- One-time cable onboarding: trust, Developer Mode, RemotePairing record, Tailscale link, WDA signing and install.
- Rootless iOS 17+ CoreDevice tunnels over Tailscale, to a phone on any Wi-Fi network.
- On-demand tunnels and WDA sessions per device, with idle shutdown.
- A device lock on the phone, so hosts never run setup steps on the same device at once.
- Records and signing data synced from a master host to runner hosts.
- A Bun CLI with `--json` output for agents, plus a Go daemon (a fork of go-ios).

**Not in scope (for now)**

- Appium. Clients speak WebDriver to WDA directly.
- iOS 16 and older, simulators, Android.
- A graphical UI or web UI. Onboarding uses an interactive terminal.
- Agent skill installation (a later milestone).
- Coordination between runners. Busy detection uses a lock on the phone only.

**Hard requirements found in testing**

- The phone must be joined to some Wi-Fi network. With Wi-Fi off (cellular only), nothing listens on the RemotePairing port, even though the phone answers ping over Tailscale.
- A direct connection to the phone's Tailscale IP on the RemotePairing port works when the phone is on Wi-Fi, even with the host on a different network.

## Architecture

A runner host runs one daemon per user; clients talk to it over a Unix socket, and the daemon talks to phones and the master over Tailscale. Runners listen on no TCP port; the master's sync port is the only one in the system.

*Diagram: Runners reach each phone over Tailscale; only the master listens on TCP (architecture · runner, phone, master)*

Read it top to bottom: a client request enters the router, the device's actor opens (or reuses) the tunnel to the phone, and WDA traffic flows through that tunnel.

- **Clients:** the `x` CLI (Bun) and any WebDriver client that can speak HTTP over a Unix socket.
- **Daemon `xd` (Go):** the router, plus one actor per device that owns everything for that phone. It starts on demand and exits when idle.
- **Phone:** two TCP ports exposed on its Tailscale IP (RemotePairing and the per-session tunnel listener); everything else is reached inside the tunnel.
- **Master:** onboards phones over the cable, holds the signing login, and serves records and xtool data with `x sync serve`.
- **Busy marker:** an AFC file lock on the phone, so runners never talk to each other.

## Repos, languages and packaging

Two binaries: a Bun CLI and a Go daemon. They share only an HTTP API over a Unix socket, defined once as a schema.

| Part | Language | Why | Built as |
| --- | --- | --- | --- |
| CLI `x` | TypeScript on Bun | Easy cross-compilation, npx distribution, later the agent-skill library | `bun build --compile` per OS/arch |
| Daemon `xd` | Go, on a fork of go-ios | Static binaries with `CGO_ENABLED=0`, gVisor userspace stack, most iOS services already exist | `go build` per OS/arch |
| API schema | OpenAPI (or JSON Schema) | One source for both languages | Types generated for TS and Go |

**Repo layout (suggested monorepo)**

```
/cli          Bun CLI (commands, TTY prompts, --json output, daemon auto-start)
/daemon       Go daemon: router, device actors, sync server/client, signing glue
/go-ios       fork as a git submodule or Go module replace; upstream-friendly patches only
/api          OpenAPI schema + generators
/wda          pinned prebuilt WDA (unsigned, real-device build from Appium releases) + LICENSE
/spikes       throwaway validation scripts (Go and the pymobiledevice3 rp_test.py)
/docs         design notes, protocol notes
```

**Targets:** macOS arm64/x64 and Linux arm64/x64. Windows is out of scope.

**Distribution**

- Each release builds both binaries for each target.
- The CLI embeds the daemon binary and the pinned WDA as assets, and extracts them to the cache folder on first run (one download for users).
- npm: esbuild-style packages, one optional dependency per platform, so `npx x` works.
- No Python, Node or Go is needed at runtime.

**External runtime dependencies:** `xtool` (signing and Apple account) and Tailscale (`tailscaled`, kernel or userspace mode). `x doctor` checks both.

**go-ios fork policy:** keep patches small and upstreamable (RemotePairing over Wi-Fi, AFC lock, SOCKS dialer). Rebase regularly. Use pymobiledevice3 as the behavioural reference when porting.

## Protocol background

The daemon reaches each phone with the RemotePairing path: two TCP ports on the phone's Tailscale IP, then everything else inside a userspace IPv6 tunnel. No Bonjour is used after onboarding. The reference implementation is pymobiledevice3's `remote/tunnel_service.py` (`RemotePairingProtocol`, `create_core_device_tunnel_service_using_remotepairing`).

**Connection sequence**

1. **Control connection:** TCP to `<phone tailnet IP>:<RP port>` (usually 49152; recorded at onboarding). Messages are framed as `RPPairing` + a 16-bit big-endian length + a JSON body: `{"message":{"plain":{"_0":…}},"originatedBy":"host","sequenceNumber":n}`.
2. **Handshake:** the host sends `handshake` (`attemptPairVerify`, `wireProtocolVersion: 19`). The reply's `peerDeviceInfo` gives the identifier and model with no authentication, which is useful for linking a tailnet node to a device.
3. **Pair-verify:** an X25519 exchange; the host signs (host X25519 key ‖ identifier ‖ phone X25519 key) with the Ed25519 key from the RemotePairing pair record; the payload is encrypted with ChaCha20-Poly1305 under an HKDF key. No error back means verified.
4. **Encrypted control channel:** HKDF-SHA512 with `ClientEncrypt-main` / `ServerEncrypt-main` gives the two keys; messages become `streamEncrypted`.
5. **createListener** with transport `tcp`. The key is the raw X25519 shared secret. QUIC tunnels were removed in iOS 18.2+, so implement TCP only.
6. **Tunnel:** a new TCP connection to the listener port, TLS 1.2 PSK (PSK = the shared secret).
7. **Tunnel parameters:** `CDTunnel` + length + JSON (`clientHandshakeRequest`, MTU). The reply gives the host's tunnel address, `serverAddress` and `serverRSDPort`. After that the stream carries raw IPv6 packets.
8. **Userspace stack:** go-ios's gVisor `UserSpaceTUNInterface` turns those packets into TCP connections to `[serverAddress]:port`. Each tunnel gets its own stack, so many devices fit in one process.
9. **Trusted RSD handshake** (RemoteXPC over HTTP/2) at `serverRSDPort` lists every developer service and its port.
10. **Services**, each its own TCP connection through the tunnel: image mounter, installation proxy, AFC (`com.apple.afc.shim.remote`), testmanagerd and DVT for XCUITest, and WDA itself on 8100.

**Pair records**

- The **RemotePairing record** (host Ed25519 key pair, plus the phone's altIRK) is the only credential needed after onboarding. It's created over the cable. Treat it like a root key: it grants full developer access to the phone.
- The **lockdown record** ("Trust This Computer") is only needed during onboarding, and stays on the master.

**Lifetimes**

- WDA lives only while its testmanagerd connections stay open, so the tunnel must outlive the WDA session.
- Closing the tunnel's TLS connection kills every connection inside it.
- After a phone reboot, someone must unlock it once before Tailscale and pairing work again. The disk image must then be mounted again (remotely).

## CLI commands

Twelve commands. Every command supports `--json` and stable exit codes. Commands marked TTY need an interactive terminal; without one they exit immediately and print the exact command to run in a terminal.

| Command | TTY | What it does |
| --- | --- | --- |
| `x` | yes | First-run setup (role, master address, dependency checks). Once configured, prints short help. Without a TTY and unconfigured, prints the `x config set` commands to run. |
| `x config [list \| get <key> \| set <key> <value>]` | no | Role, master address, network mode, WDA version, idle timeouts. The non-interactive way to set up VMs. |
| `x doctor [device]` | no | Checks every layer, with a fix for each failure: dependencies, network mode and reachability, sync, signing login and expiry; per device: Wi-Fi joined, pairing, Developer Mode, disk image, WDA signature, lock holder, plus a step-by-step tunnel test. |
| `x status [device]` | no | Host role, daemon state and devices; with a device: details, WDA state, lock holder, profile expiry, last error and the step it failed at. |
| `x logs [device]` | no | Daemon or device logs. |
| `x device onboard` | yes | The cable flow (see Device lifecycle). `--resume`, `--step <name>`. |
| `x device remove <device>` | no | Remove from the registry; optionally unregister from Apple. |
| `x wda up <device>` | no | Tunnel → lock → disk image → sign/install if needed → launch → ready. One progress event per step with `--json`. Ends with the socket path and base path. Safe to repeat. |
| `x wda down <device>` | no | Stop WDA, release the lock, start the tunnel's grace period. |
| `x wda forward <device> [--listen 127.0.0.1:PORT]` | no | Temporary TCP access for tools that can't use Unix sockets; lasts while the command runs. |
| `x signing login` | yes | Wraps `xtool auth login` (API key or Apple ID) on the master. |
| `x sync` / `x sync serve` | no | Runner: pull now. Master: serve records and signing data on the tailnet. |

**Device argument:** an alias, a UDID, or a unique UDID prefix.

**Exit codes (initial set):** 0 ok · 1 generic error · 2 usage · 10 busy (held by another host) · 11 not up · 12 needs a human (unlock, Developer Mode, Trust) · 13 needs signing login · 14 signature or profile expired and re-sign failed · 15 device unreachable · 16 tunnel setup failed · 17 not configured. `--json` errors carry `{code, step, message, fix}`.

**Typical agent flow:** `x wda up iphone-a --json` → WebDriver requests over the Unix socket at `/d/iphone-a/…` → `x wda down iphone-a`, or let the idle timeout stop it.

## Daemon API

The daemon serves HTTP/1.1 on one Unix socket per user. Control endpoints return JSON. WDA traffic is proxied byte for byte under `/d/<device>/`.

**Socket path:** `$XDG_RUNTIME_DIR/x/d.sock` on Linux; otherwise `/tmp/x-$UID/d.sock` or `~/.x/run/d.sock` on macOS. Keep it under 104 bytes (the macOS limit; Linux allows 108). The folder is mode 0700. On start-up, try connecting first; if refused, remove the stale file and bind.

| Method and path | Purpose |
| --- | --- |
| `GET /v1/health` | Daemon version, uptime, network mode |
| `GET /v1/devices` | Registry plus live state for each device |
| `GET /v1/devices/{d}` | One device: state, lock holder, WDA state, expiry dates, last error |
| `POST /v1/devices/{d}/up` | Run the `wda up` steps; streams progress as NDJSON, one event per step |
| `POST /v1/devices/{d}/down` | Stop WDA, release the lock |
| `GET /v1/devices/{d}/doctor` | Per-device checks, including a step-by-step tunnel test |
| `GET /v1/logs?device={d}` | Recent log lines (streaming optional) |
| `POST /v1/sync` | Pull from the master now |
| `POST /v1/onboard/…` | Onboarding steps, driven by the TTY flow in the CLI (one endpoint per step) |
| `ANY /d/{d}/…` | Proxy to WDA on port 8100 through the tunnel. `409 not_up` if the device isn't up. Each request resets the idle timer |
| `GET /d/{d}/mjpeg` | Proxy to WDA's MJPEG stream on port 9100 |

**Progress events (NDJSON):** `{"step":"tunnel|lock|ddi|sign|install|launch|ready","status":"start|ok|skip|fail","ms":1234,"detail":"…"}`. The final event carries `{socket, basePath}` or an error object.

**Error body (every non-2xx response):** `{"code":"busy","step":"lock","message":"held by runner-3 since 10:42","fix":"wait, or run x status iphone-a","holder":{…}}`. Codes map one to one onto the CLI's exit codes.

**Daemon lifetime**

- Any CLI command that needs the daemon starts it if the socket refuses connections. It starts detached (`setsid`), with a lockfile so two CLIs never start two daemons.
- It stays up while any device actor is active or any client connection is open, plus a grace period (default 60 s). Then it exits.
- No systemd or launchd integration in v1. Agent environments (tini as PID 1, no systemd) work the same way.
- A daemon restart ends running sessions; that's acceptable in v1.

## Device lifecycle

Each device has one actor (a goroutine) in the daemon. It owns the tunnel, the RSD connection, the AFC lock, the XCUITest session and the timers. Recover panics per actor, so one bad device never takes the others down.

**Onboarding (`x device onboard`, on the master, with the cable)**

Each step is resumable, safe to repeat, and saved to `onboard.json` after it finishes. The flow stops only where a person has to act on the phone.

1. **Detect:** find the device over usbmux; read UDID, name, model, iOS version.
2. **Trust:** lockdown pair; the person taps Trust and enters the passcode.
3. **Developer Mode:** reveal the setting (AMFI `action 0`), have the person turn it on, wait for the reboot, have them confirm with the passcode. Skip if already on.
4. **Wi-Fi connections on:** set the lockdown flag (harmless, and helps debugging).
5. **RemotePairing record:** create it over the cable (pair-setup, or a port of pymobiledevice3's prompt-free `com.apple.dt.remotepairingdeviced.lockdown` path). Read the identifier.
6. **RP port:** browse `_remotepairing._tcp` on the local link and store the port (default 49152).
7. **Phone settings checklist (shown to the person):** Tailscale signed in and set to stay connected, Auto-Lock Never, automatic iOS updates off, Low Power and Low Data Mode off, charging limit on, joined to Wi-Fi.
8. **Link the Tailscale node:** wait for an online peer with `OS == "iOS"`, probe each candidate's RP handshake for a matching `peerDeviceInfo.identifier`, confirm with pair-verify, then store the node's StableID and IP.
9. **Signing:** register the UDID with Apple, sign the bundled WDA with fixed bundle IDs, install it, and trust the signer (AMFI) if it's a free account.
10. **Remote test:** with the cable unplugged, run the full `wda up` over Tailscale, then `wda down`.
11. **Save** the device to the registry, with its alias, and publish it to sync.

**`wda up` (any host)**

1. **Resolve address:** look up the node's IP by StableID from the local Tailscale API. If the node is gone, re-probe iOS peers (automatic relink).
2. **Tunnel:** RP connect → pair-verify → TCP tunnel → userspace stack → trusted RSD.
3. **Lock:** AFC open `/.x-device.lock` (mode `a+`), `FILE_LOCK` exclusive and non-blocking. On `OP_WOULD_BLOCK`, read `/.x-device.owner` and fail with `busy`, then close the tunnel. On success, write the owner file `{host, pid, since, version}`.
4. **Disk image:** mount if it isn't mounted (personalized; Cryptex1 on iOS 27+). Needs internet access for Apple's personalization (TSS).
5. **Signature:** if the stored profile expires within the threshold (default 2 days), re-sign with xtool and reinstall through the tunnel.
6. **Install:** if WDA's bundle ID is missing (installation proxy lookup), install it.
7. **Launch:** start XCUITest for the WDA runner as a background task held by the actor.
8. **Ready:** poll `/status` on port 8100 through the tunnel, with a timeout (default 60 s).

**While up**

- AFC keep-alive (`stat` on the lock file) every 15 s. If it fails, the lock is lost: stop the session and mark the device `lost` (self-fencing).
- Each proxied request, and an open MJPEG stream, resets the WDA idle timer (default 10 min).
- If the tunnel drops: retry once, holding no lock; if the lock is now held by someone else, report `taken`.

**`wda down`, or the idle timer firing:** cancel XCUITest → unlock and close AFC → close RSD → start the tunnel's grace timer (default 30 s) → close the tunnel. Each step is skipped if already done.

**Lock semantics:** advisory, honoured only by `x`. The phone drops the lock when the AFC connection closes, including on a crash or a dead tunnel. How fast that happens must be measured (milestone M0). Fallback: a lease file with `expires_at`, refreshed with the keep-alive.

## Networking

The daemon makes only outgoing TCP connections to the tailnet: the phone's RP port and tunnel listener port, and the master's sync port. That makes userspace Tailscale with SOCKS5 enough for hosts without TUN.

**Network mode (config key `network`, default `auto`)**

- **Direct:** the host has an interface with a 100.64.0.0/10 address (kernel Tailscale). Dial normally.
- **SOCKS5:** no such interface. Use, in order: the configured `network = socks5://host:port`, then `ALL_PROXY`. The user runs `tailscaled --tun=userspace-networking --socks5-server=localhost:1055`; `x doctor` prints that command when no route is found.
- **Override:** `network = direct | socks5://…` for unusual setups.
- Use IPs, never MagicDNS names (DNS doesn't go through the proxy). Phone IPs come from the local Tailscale API (`tailscale status --json`), which works in both modes.

**Code changes**

- One `Dialer` interface in the daemon (`golang.org/x/net/proxy` for SOCKS5), injected into the go-ios RemotePairing connect and the sync client.
- Connections inside the tunnel never touch the host network; they go through the gVisor stack.

**Master in userspace mode:** reachable (tailscaled forwards incoming connections to localhost), but every caller then appears to come from localhost, so WhoIs-based access control can't see who it is. v1 requires the master to run Tailscale in kernel mode, and `doctor` warns otherwise.

**Tailscale ACL (documented, not enforced by `x`)**

- `tag:ios-runner` → iOS devices: the RP port and the tunnel listener ports (open all ports to the phones, since the listener port is dynamic).
- `tag:ios-runner` → master: the sync port.
- Nothing else needs to reach the runners: they listen on no TCP port.

**Later option:** embed Tailscale with `tsnet` in the daemon, so sandboxes need no `tailscaled` at all.

## Signing and sync

The master holds the source of truth for device records and xtool's data folder. Runners pull both, so any host can re-sign and reinstall WDA through the tunnel without a cable.

**Signing (xtool as an external binary)**

- **Login:** `x signing login` runs `xtool auth login` with either an App Store Connect API key (paid account: no 2FA, no expiry until revoked, profiles last about a year) or an Apple ID (free account: 2FA when Apple doesn't trust xtool's virtual Mac yet, 7-day profiles, limited to 3 apps per device).
- **xtool data:** `~/.config/xtool/data/` (token, the virtual Mac's identity, the signing certificate's private key). Sync the whole folder, so every host uses one certificate and looks like the same trusted Mac. Never store the Apple ID password.
- **WDA build:** the pinned prebuilt real-device WDA from Appium's releases (no embedded XCTest frameworks; works on iOS 17+). Use fixed bundle IDs per team, so re-signing never uses up App ID quota.
- **Re-sign trigger:** in `wda up`, when the stored profile expiry is within the threshold. `x status` and `doctor` show token and profile expiry.
- **Unverified:** whether `xtool install` handles WDA's test-runner layout (the `.xctest` plug-in, bundle ID remapping). If not, use xtool to provision (device, App ID, profile) and sign with the daemon's own code-signing step (rcodesign-equivalent in Go or a bundled signer).

**Sync**

- **Server:** `x sync serve` on the master, a separate long-running process, bound to the master's tailnet IP on one port (default 7300). Run it as a login item or a launchd/systemd unit.
- **Access control:** every request is checked with Tailscale's LocalAPI WhoIs. Allow only nodes tagged `tag:ios-runner` (configurable) or the master's own user.
- **Content:** a manifest `{items:[{path, sha256, mtime}]}`, then files: `devices/*.json` (registry entries), `pairing/remote_<id>.plist`, `xtool/` (the data folder), `wda/` (the signed `.ipa` cache, optional).
- **Client:** pulls on daemon start when there's no local copy, then every 10 min when the master is reachable, and on `x sync`. It works fully from the local copy when the master is off.
- **Writes back:** none in v1. Only the master onboards devices and logs in. When a runner re-signs, it updates its local copy only; a mismatch with the master is harmless because both certificates come from the same synced folder.
- **At rest:** all synced files mode 0600 in a 0700 folder. Treat pair records and xtool data as secrets.

## Config, state and file layout

Config is one TOML file; state is plain files, so `x status` and `doctor` can read them even when the daemon is down.

```
~/.config/x/config.toml        role, master, network, timeouts, wda version
~/.local/share/x/              (macOS: ~/Library/Application Support/x/)
  devices/<udid>.json          registry entry (alias, UDID, RP identifier, tailnet StableID + last IP, RP port, iOS, WDA version, profile expiry)
  pairing/remote_<id>.plist    RemotePairing record (0600)
  pairing/lockdown_<udid>.plist  master only
  onboard/<udid>.json          resumable onboarding progress
  sync/manifest.json           last pulled manifest
~/.cache/x/                    extracted daemon binary, WDA builds, disk image cache
<runtime>/x/d.sock             daemon socket; d.lock (start lock); d.log
~/.config/xtool/data/          xtool's own folder (synced)
```

**Config keys (initial)**

| Key | Default | Notes |
| --- | --- | --- |
| `role` | none | `master` or `runner` |
| `master` | none | `100.x.y.z:7300` (runners) |
| `network` | `auto` | `auto`, `direct`, `socks5://host:port` |
| `timeouts.wda_idle` | `10m` | WDA stopped after no requests |
| `timeouts.tunnel_grace` | `30s` | Tunnel kept after the last connection closes |
| `timeouts.daemon_grace` | `60s` | Daemon exits after no actors or clients |
| `timeouts.ready` | `60s` | `wda up` waiting for `/status` |
| `signing.resign_before` | `48h` | Re-sign threshold before profile expiry |
| `sync.interval` | `10m` | Runner pull interval |
| `sync.listen` | tailnet IP `:7300` | Master |
| `sync.allow_tags` | `tag:ios-runner` | Master |
| `wda.version` / `wda.path` | bundled | Override the pinned WDA |

Environment variables override config (`X_MASTER`, `X_NETWORK`, …), for VMs and sandboxes that are wiped between sessions.

## Milestones

Build in seven milestones. M0 is a set of throwaway spikes that settle the unverified assumptions before any product code; each later milestone ends with something runnable on a real phone.

**M0 — Validation spikes (one phone, one Mac, one Linux VM)**

- [ ] Go: RP connect to `100.x:port` → pair-verify → TCP tunnel → gVisor stack → trusted RSD, using a pair record made by pymobiledevice3. Compare against `rp_test.py`.
- [ ] Phone still answers RP on its Tailscale IP while the cable is plugged in.
- [ ] WDA launched via XCUITest through the userspace tunnel; `/status` on 8100 answers through the tunnel.
- [ ] Disk image mounts over the TCP tunnel (iOS 18.2+, and iOS 27 Cryptex1 if available).
- [ ] AFC `FILE_LOCK` exclusive: a second host gets `OP_WOULD_BLOCK`; measure how fast the lock frees after `kill -9` of the holder and after a dropped network.
- [ ] Second tunnel from the same identity while one is active: what happens to the first?
- [ ] xtool signs and installs the prebuilt WDA runner (bundle ID remap, `.xctest` plug-in); note the token expiry it reports.
- [ ] SOCKS5: the RP path works from a container without TUN, via userspace tailscaled.

Exit: a short findings note in `/docs/m0.md`. Any failed assumption updates this plan before M1.

**M1 — go-ios fork: RemotePairing over the network**

- [ ] `RPPairing` framing (plain + `streamEncrypted`), handshake, pair-verify, `createListener` (TCP), TLS-PSK tunnel, `CDTunnel` parameters.
- [ ] Userspace stack connected to the RP tunnel; a dial function for `[serverAddress]:port`.
- [ ] Read pymobiledevice3's `remote_<id>.plist` format and write the fork's own.
- [ ] Injectable `Dialer` for the RP leg (SOCKS5).
- [ ] AFC `FILE_LOCK` request.
- [ ] Exit: `go run ./spikes/rp -device <id> -addr 100.x:49152` lists RSD services and launches WDA.

**M2 — Daemon core**

- [ ] Unix-socket HTTP server, router, stale-socket handling, start lock, idle exit.
- [ ] Device actor: tunnel, RSD, lock, timers, panic recovery.
- [ ] `up` / `down` / WDA proxy (`/d/{d}/…`, MJPEG), NDJSON progress, error codes.
- [ ] Network mode detection (direct / SOCKS5).
- [ ] Exit: a WebDriver script drives a phone over the socket, and the device frees itself when idle.

**M3 — CLI**

- [ ] Bun CLI: the twelve commands, `--json`, exit codes, TTY detection, daemon auto-start (`setsid`).
- [ ] Config file + environment overrides; first-run `x` setup.
- [ ] `status`, `doctor` (all checks with fixes), `logs`.
- [ ] Exit: `x wda up` / `x wda down` work end to end from a fresh shell.

**M4 — Onboarding**

- [ ] The 11 onboarding steps, resumable, with the TTY flow in the CLI.
- [ ] Tailscale node linking by RP handshake probe.
- [ ] Signing via xtool: login, register device, sign, install, trust signer.
- [ ] Exit: a fresh phone goes from unpacked to `wda up` over Tailscale in one session.

**M5 — Sync and runners**

- [ ] `x sync serve` with WhoIs + tag checks; manifest + file transfer.
- [ ] Runner pull (start-up, interval, `x sync`); re-sign on runners.
- [ ] Exit: a Linux VM with no cable access runs `wda up` on a phone onboarded on the master; a second runner gets `busy`.

**M6 — Packaging and release**

- [ ] Cross-builds (macOS/Linux × arm64/x64); daemon + WDA embedded in the CLI; npm platform packages.
- [ ] Release CI; smoke test on each target.
- [ ] Exit: `npx x` on a clean machine reaches `doctor` with no other runtime installed.

**Later:** agent skill install, `tsnet` embedding, per-device worker processes (survive daemon restarts), socket activation, a GUI.

## Testing

Most protocol bugs only show up against a real phone, so pair fast offline tests with a small, repeatable hardware suite.

- **Unit tests (no phone):** RPPairing framing, pair-verify crypto against recorded vectors (capture them from pymobiledevice3 with its `--secrets` / debug logging), CDTunnel parsing, config and error mapping, CLI argument and exit-code handling.
- **Golden traces:** record one full RP session from pymobiledevice3 (control messages before encryption, plus key material) and replay the host side in Go to check message-by-message parity.
- **Fake device for the daemon:** an in-process stub that implements the actor interface (tunnel up/down, lock, WDA HTTP), to test the router, timers, idle exit, busy and lost-lock paths without hardware.
- **Hardware suite (`make hw-test DEVICE=…`):** onboard (manual steps prompted) → `up` → WebDriver smoke test (status, session, screenshot, tap) → `down` → second-host `busy` → kill the holder and time the lock release → reboot the phone and check the `needs_human` path.
- **Network matrix:** host in kernel Tailscale mode, host in userspace + SOCKS5, phone on the same Wi-Fi as the host, phone on a different Wi-Fi network.
- **Reference check:** when Go and pymobiledevice3 disagree, pymobiledevice3's behaviour is presumed right until shown otherwise.

## Open questions and risks

| Item | Impact if wrong | Plan |
| --- | --- | --- |
| A second tunnel from the same identity kills the first | Two hosts racing at tunnel setup could break a running session before the lock is checked | M0 test. If it does, check the owner file through a short tunnel first, and back off with a random delay |
| The phone is slow to release the AFC lock after the holder dies | Device stuck `busy` for minutes | M0 timing. Fallback: a lease file with `expires_at` |
| xtool can't sign WDA's runner layout | No unattended re-sign | M0. Fallback: xtool for provisioning only, signing in the daemon |
| xtool Apple ID token lifetime | Free accounts need a person to log in again | M0 notes the expiry; `status` warns ahead of time; prefer API keys |
| Apple ID via private APIs from many IPs (shared virtual Mac) | Apple may flag the account | Recommend a secondary Apple ID or a paid account with API keys |
| Phone not on Wi-Fi, locked, rebooted or updated | Unreachable or `needs_human` | Onboarding checklist; `doctor` explains each case |
| WDA unreachable through the tunnel on 8100 (listens only on some interfaces) | No WebDriver | M0. Fallback: the phone's Tailscale IP on 8100 |
| iOS changes RemotePairing (as with QUIC's removal in 18.2) | Tunnel setup breaks | Track pymobiledevice3 and go-ios releases; keep golden traces |
| One daemon process for all devices | A hang or crash affects every device; a restart ends sessions | Per-actor recovery in v1; per-device worker processes later |
| Pair records and xtool data are full developer and signing credentials | Leak = full control of phones and the signing identity | 0600 files, sync only to tagged nodes, document the risk |
| Apple terms for non-Xcode developer tools | Account risk with Apple ID mode | Documented; API keys preferred |

## References

- [pymobiledevice3](https://github.com/doronz88/pymobiledevice3) (reference implementation, read at its 2 Dec 2026 commit): `pymobiledevice3/remote/tunnel_service.py` (RemotePairing, pair-verify, createListener, TLS-PSK), `remote/userspace_tunnel.py` (`UserspaceRsdTunnel`, `remotepairing_address`), `remote/remote_service_discovery.py` (`open_connection` dialer), `services/afc.py` (`lock`, `AFC_LOCK_EX`), `tunneld/` (`/connect` bridge), [ios17-tunnels guide](https://github.com/doronz88/pymobiledevice3/blob/master/docs/guides/ios17-tunnels.md), [protocol layers notes](https://github.com/doronz88/pymobiledevice3/blob/master/misc/understanding_idevice_protocol_layers.md).
- [go-ios](https://github.com/danielpaulus/go-ios) (base for the fork, read at its 20 Nov 2026 commit): `ios/tunnel/` (`untrusted.go` pair-verify, `tunnel_tcp.go`, `userspace_tunnel.go` gVisor stack), `ios/imagemounter/` (personalized + Cryptex1), `ios/testmanagerd/` and `runwda`, `ios/afc/`.
- [xtool](https://github.com/xtool-org/xtool) (signing; read at its 29 Nov 2026 commit): `Sources/XToolSupport/AuthCommand.swift` (key and password modes), `Sources/XUtils/DirectoryProvider.swift` (`~/.config/xtool`), `Sources/XKit/Integration/` (provision, sign, install).
- [Sideloading an iPhone over Tailscale](https://dev.to/kvnpt/how-to-remotely-iterate-deploy-your-sideloaded-ios-apps-over-tailnet-jak): the Bonjour-spoof relay approach, and the "phone must be on Wi-Fi" finding.
- [Tailscale userspace networking mode](https://tailscale.com/kb/1112/userspace-networking): `--tun=userspace-networking`, `--socks5-server`.
- [Appium: run prebuilt WDA](https://appium.github.io/appium-xcuitest-driver/11.5/guides/run-prebuilt-wda/) and [bundle ID remapping](https://appium.github.io/appium-xcuitest-driver/10.43/getting-started/provisioning-profile/generic-device-config).
- [App Store Connect API: register a device](https://developer.apple.com/documentation/appstoreconnectapi/post-v1-devices).
- Local baseline: `rp_test.py` (pymobiledevice3, direct RP to a Tailscale IP), verified working with the phone on Wi-Fi and the Mac on a different network.
