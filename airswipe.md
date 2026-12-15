# x — remote iPhone automation over Tailscale: implementation plan

Dec 15, 2026 · @Albin · revised after feasibility tests on a real phone

## Summary

`x` (working name) lets any computer on your Tailscale network control a physical iPhone. You plug the phone in once to set it up. After that, no cable is needed.

How it works:

1. Your main computer (the **master**) pairs with the phone, signs the control app and shares both with your other computers (the **runners**).
2. A small background program (the **daemon**) on each computer opens an encrypted tunnel to the phone over Tailscale.
3. The daemon starts **WebDriverAgent (WDA)** on the phone. WDA performs the taps, screenshots and typing.
4. A lock on the phone stops two computers from using it at the same time.

**Main use:** the owner asks an agent for something from the phone itself, for example in a chat app, and the agent then carries it out on that same phone. It's a personal phone with a passcode, and the owner is usually holding it.

**Status:** the main parts were tested by hand on an iPhone 15 Pro with iOS 26.5.2, and they work. The remaining questions are the gates in milestone M0.

## Feasibility results

Tested Dec 15, 2026 with pymobiledevice3 11.77.1, with no cable and no admin rights.

| Question | Result |
| --- | --- |
| Connect to the phone over Tailscale | Works, about 0.5 s from the Mac and 1.2 s from a Linux VM |
| Two tunnels with the same identity | Both keep working, including when opened at the same moment |
| Copy the pairing record to another computer | Fails with the key alone. Works when the original computer's host identifier is included |
| Phone lock (AFC `FILE_LOCK`) between two computers | Works both ways; a normal release is seen in under 0.5 s |
| Lock release after `kill -9` of the holder | 31 s (three runs) |
| Lock release after the holder loses its network | 30 s (one run) |
| Mount the developer disk image through the tunnel | Works, about 6 s the first time |
| Start WDA through the tunnel | Works, ready in about 1 s |
| Control through the tunnel | Works: home, screenshot (0.16 s), find element (0.4 s), tap (1.4 s) |
| Hold WDA for 60 s, with 20 s idle | 36 of 36 requests succeeded |
| Connect using only Tailscale's SOCKS5 proxy | Works (VM with no Tailscale interface). WDA itself was not run this way |

**Surprises that changed the plan**

- **WDA needs a recent version.** The older WDA on the phone (a 9.8.0-era fork) couldn't bind to the tunnel's IPv6 address and aborted. Appium's 16.15.3 uses different networking code and binds to it without a patch (gate G2).
- **WDA has no password.** When the older version was listening on every interface, it accepted direct connections on the phone's Tailscale address with no pairing key.
- **`tailscale ping` is not a health check.** It failed from the Mac while connections worked, and succeeded from a VM whose connections were blocked by access rules. Always test with a TCP connection to the pairing port.

**Known from earlier testing**

- **The phone must have joined a Wi-Fi network.** On mobile data alone, the phone is reachable but refuses the pairing port (confirmed again on Dec 15). [A published write-up](https://dev.to/kvnpt/how-to-remotely-iterate-deploy-your-sideloaded-ios-apps-over-tailnet-jak) reports the same: the phone must join a network. It also says the network doesn't need internet access, which our tests haven't confirmed.
- **iOS asks for the passcode** ("Enable UI Automation") before the first WDA start. Later starts that day didn't ask again. Developers report that it returns after hours or days. Whether a restart always brings it back is untested.

**Not tested:** WDA from Go (the tests above used Python; G1 then confirmed the connection in Go), go-ios signing, iOS versions other than 26.5.2, a locked or restarted phone, real containers, sessions over one minute.

## Decisions

| Topic | Decision |
| --- | --- |
| Apple account | Paid accounts only, with an App Store Connect API key. No free Apple IDs, no xtool |
| Signing | go-ios signs, on the master only. The API key and signing certificate never leave the master |
| WDA | Appium's WDA, unmodified, pinned to 16.15.3 or later |
| Locking | The AFC lock on the phone, between computers. No central lock and no lease file |
| Several agents on one computer | Allowed, but not coordinated in v1. The user makes sure they don't use one phone at once |
| Phone | The owner's personal phone, with its passcode kept. The owner is present to unlock it and approve prompts |
| Phone state during a task | Unlocked, joined to a Wi-Fi network and connected to Tailscale. Anything else gives a clear error |
| Away from Wi-Fi | Use a hotspot from a second device. A small access point with no internet, such as an ESP32, is an unproven idea (gate G4) |
| iOS versions | 18.2 or later. Only 26.5.2 is tested so far |
| pymobiledevice3 | Reference for behaviour only. It is GPLv3: do not copy or translate its code |

## Scope

**In scope**

- One-time setup over the cable: trust, Developer Mode, pairing, Tailscale link, WDA signing and install.
- Tunnels over Tailscale without admin rights, on demand, with idle shutdown.
- Syncing pairing records and signed WDA builds from the master to runners.
- A Bun CLI with `--json` output for agents, and a Go daemon built on a fork of go-ios.
- macOS and Linux, arm64 and x64.

**Not in scope**

- Appium server, simulators, Android, Windows, a graphical interface.
- Free Apple accounts.
- Coordinating several agents on one computer. A client-side lock can be added later.
- Unlocking the phone, entering its passcode, or recovering it after a restart.
- Unattended use. It would need a separate phone without a passcode.

## Architecture

- **CLI `x` (TypeScript, Bun):** commands, prompts and JSON output. Starts the daemon when needed.
- **Daemon `xd` (Go):** one per user. Serves HTTP on a Unix socket. One actor (goroutine) per phone owns its tunnel, lock, WDA session and timers, and recovers its own panics.
- **Phone:** reached on two TCP ports at its Tailscale IP: the pairing port (usually 49152) and a tunnel port chosen per connection. Everything else runs inside the tunnel.
- **Master:** does onboarding and signing, and serves records with `x sync serve`.

**Network listeners:** by default, the master's sync port is the only TCP port `x` opens. `x wda forward` opens a localhost port when the user asks for one. go-ios's userspace tunnel also opens a localhost port, with no authentication; the fork must replace that with in-process dialing (see M1).

**Repo layout**

```
/cli      Bun CLI
/daemon   Go daemon: router, device actors, sync, signing
/go-ios   fork, as a submodule or Go module replace
/api      OpenAPI schema and type generators for TS and Go
/wda      pinned WDA version, build script, LICENSE
/firmware ESP32 access point for use away from Wi-Fi
/spikes   throwaway test scripts
/docs     design and protocol notes, M0 findings
```

**go-ios fork:** keep patches small and suitable for upstream. go-ios already has pair-verify, the TCP listener request, the TLS-PSK tunnel, the gVisor network stack, disk image mounting, XCUITest launch and App Store Connect signing.

## Protocol

**Connection sequence**

1. TCP to `<phone Tailscale IP>:<pairing port>`. Messages are `RPPairing` + 16-bit big-endian length + JSON.
2. `handshake` with `attemptPairVerify` and `wireProtocolVersion: 19`. The reply includes `peerDeviceInfo`.
3. Pair-verify: X25519 exchange. The host signs (host X25519 key ‖ **host identifier** ‖ phone X25519 key) with its Ed25519 key, then encrypts the payload with ChaCha20-Poly1305.
4. Encrypted control channel, with keys from HKDF-SHA512 (`ClientEncrypt-main`, `ServerEncrypt-main`).
5. `createListener` with transport `tcp`. The reply gives the tunnel port.
6. New TCP connection to that port, with TLS 1.2 PSK. The PSK is the raw X25519 shared secret.
7. `CDTunnel` parameters: the host's tunnel address, `serverAddress` and `serverRSDPort`. After that, raw IPv6 packets.
8. A gVisor stack per tunnel turns the packets into TCP connections.
9. The RSD handshake at `serverRSDPort` lists the phone's services and ports.

If pair-verify fails, the daemon must stop with an error. go-ios falls back to a new pairing; disable that everywhere except the onboarding step.

**Pairing record** (`pairing/<udid>.json`, mode 0600)

| Field | Notes |
| --- | --- |
| `host_identifier` | **Required.** The identifier used when pairing. Never derive it from the local hostname |
| `host_private_key`, `host_public_key` | Ed25519 |
| `udid` | From lockdown, over the cable |
| `rp_identifier` | From the RemotePairing handshake. It may differ from the UDID, so store both |
| `peer_alt_irk` | For recognising the phone over Bonjour |

Anyone with this file has developer access to the phone. All runners share one identity, so access can't be withdrawn from a single runner: pair the phone again and sync the new record.

**Lifetimes**

- Closing the tunnel ends every connection inside it, including WDA.
- The tunnel address changes every time, so WDA must be relaunched with the new address after a reconnect.
- After a restart, the phone isn't reachable until someone unlocks it. The disk image must then be mounted again.

## Using the owner's own phone

- **Taking over the screen:** WDA leaves the app the owner is in. `wda up` records the app in front before it starts WDA, and `wda down` returns to it. `--no-return` turns this off.
- **Passcode prompt:** WDA waits up to 60 s for approval. If it isn't ready after 5 s, send a progress event saying "If the phone asks, enter the passcode to allow UI Automation". If it times out, return `needs_human`.
- **Locking:** if the phone is locked during a task, stop sending input and return `needs_human`. Check whether WDA can keep the screen awake without changing the owner's Auto-Lock setting.
- **Stopping:** `wda down` on the runner that holds the session stops it at once. Locking the phone must also stop input.
- **Blocked apps:** `apps.blocked` is a list of bundle IDs, such as banking, e-ID and authenticator apps. The daemon refuses to launch them, and refuses input and screenshots while one is in front. It prevents mistakes. It doesn't stop someone who has the pairing record, and opening an app between the check and the action can slip past it.

## Away from Wi-Fi

The phone's pairing service only listens once the phone has joined a Wi-Fi network, so a tiny access point can stand in for real Wi-Fi. The suggested hardware is a Seeed XIAO ESP32-C3 powered from the phone's USB-C port.

**This is unproven.** It needs the pairing service to run on Wi-Fi while Tailscale uses mobile data, and that combination hasn't been seen yet. Results from Dec 15, changing the settings of a normal Wi-Fi network:

| Wi-Fi on the phone | Tailscale | Pairing service |
| --- | --- | --- |
| Normal | Works, over Wi-Fi | Running |
| Off | Works, over mobile data | Not running |
| Joined, router address left empty | Works, over mobile data | Not running |
| Joined, router address that doesn't exist | Offline | Unknown |

In these tests the service ran only when iOS used Wi-Fi as its internet connection. Still open: a newly joined network that has a router but no internet, where iOS may keep Wi-Fi connected and use mobile data.

**Configuration to try in G4**

- WPA2 network with a unique name and a strong password; one client at most.
- DHCP gives an address and names the ESP32 as the router. Don't leave the router out.
- No forwarding, no internet and no imitation of Apple's connectivity check.
- Firmware in `/firmware`. The Wi-Fi password is set when flashing and never committed.

Until G4 passes, the supported option when travelling is real Wi-Fi with internet, such as a hotspot from a second device.

## WDA build and signing

**No patch needed.** Use Appium's WDA 16.15.3 or later. The daemon passes `USE_IP=<serverAddress>` at launch; the main server (port 8100) and the video stream (port 9100) both bind to that tunnel address. Don't use older versions: 9.8.0 aborts with an IPv6 address.

After every WDA version change, repeat the G2 port checks before using it. WDA has no password, so binding to the tunnel is what keeps it private.

**Build:** first try Appium's ready-made `WebDriverAgentRunner-Runner.zip` in G3. If it works once signed, Xcode isn't needed. Otherwise build it with Xcode on a Mac, which is tested. Use our own bundle ID, and record the WDA version so the daemon can tell which build is installed.

**Signing (master only, using go-ios)**

1. `x signing setup` stores the path of the API key file, the key ID and the issuer ID. Never print or log the key.
2. Use one development certificate. Import an existing `.p12`, or create one. Apple may refuse to create another if the account already has one. If so, stop and explain; **never revoke certificates**, and never pass go-ios's `--revoke-existing`.
3. For each phone: register its UDID, create a profile and sign WDA. Save it as `wda/<udid>.ipa`. One file per phone means adding a phone doesn't affect the others.
4. Renew when the certificate or profile has less than 30 days left. `x sync serve` checks daily; `x signing renew` does it by hand.

Runners only install the signed file. If it has expired, they stop with exit code 14 and say to renew on the master.

## Commands

Every command supports `--json` and fixed exit codes. Commands marked TTY need a terminal; without one they exit at once and print the command to run.

| Command | TTY | What it does |
| --- | --- | --- |
| `x` | yes | First-time setup: role, master address, dependency checks. Later, prints short help |
| `x config [list \| get \| set]` | no | Read or change settings |
| `x doctor [device]` | no | Check everything and suggest a fix for each failure |
| `x status [device]` | no | Daemon and device state, lock holder, expiry dates, last error |
| `x logs [device]` | no | Daemon or device logs |
| `x device onboard` | yes | Set up a phone over the cable. `--resume`, `--step <name>` |
| `x device remove <device>` | no | Remove it from the registry. Says clearly that old copies of the key still work until the phone is paired again |
| `x wda up <device>` | no | Connect, lock, prepare and start WDA. Safe to repeat |
| `x wda down <device>` | no | Stop WDA and release the lock |
| `x wda forward <device> [--listen 127.0.0.1:PORT] [--detach]` | no | Localhost port for WebDriver libraries that can't use Unix sockets. Ends with the command or, with `--detach`, at `wda down` |
| `x signing setup` / `x signing renew` | setup only | API key and certificate; sign WDA again |
| `x sync` / `x sync serve` | no | Runner: pull now. Master: serve records |

`forward` refuses addresses other than localhost. Other users on the same computer can use the port while it's open; say so in the help text.

**Device argument:** alias, UDID, or unique start of a UDID.

**Exit codes**

| Code | Name | Meaning |
| --- | --- | --- |
| 0 | `ok` | |
| 1 | `error` | Anything not listed |
| 2 | `usage` | Wrong arguments |
| 10 | `busy` | Another computer holds the lock |
| 11 | `not_up` | WDA isn't running |
| 12 | `needs_human` | Phone is reachable but needs a person: locked, passcode prompt, Trust, Developer Mode |
| 13 | `signing_not_configured` | Master has no API key or certificate |
| 14 | `signature_expired` | Renew on the master |
| 15 | `unreachable` | No connection to the pairing port. Could be on mobile data only, restarted, or blocked by access rules; the host can't tell which. Suggest joining Wi-Fi first |
| 16 | `tunnel_failed` | Connected, but the tunnel failed |
| 17 | `not_configured` | Run `x` first |
| 18 | `lost` | The connection or lock was lost during a session |
| 19 | `version_mismatch` | CLI and running daemon differ, and the daemon is busy |
| 20 | `pairing_rejected` | The phone refused the pairing record |

Errors have the form `{code, step, message, fix}`.

## Daemon API

HTTP/1.1 on one Unix socket per user.

| Method and path | Purpose |
| --- | --- |
| `GET /v1/health` | Version, uptime, network mode |
| `GET /v1/devices`, `GET /v1/devices/{d}` | Registry and live state |
| `POST /v1/devices/{d}/up` | Run the `wda up` steps; streams progress as NDJSON |
| `POST /v1/devices/{d}/down` | Stop WDA, release the lock |
| `POST`, `DELETE /v1/devices/{d}/forward` | Open or close a detached localhost port |
| `GET /v1/devices/{d}/doctor` | Step-by-step checks |
| `GET /v1/logs?device={d}` | Recent log lines |
| `POST /v1/sync` | Pull now |
| `POST /v1/onboard/{step}` | One call per onboarding step |
| `ANY /d/{d}/…` | Proxy to WDA on port 8100 in the tunnel |
| `GET /d/{d}/mjpeg` | Proxy to the video stream on port 9100 |

**Progress event:** `{"step":"resolve|tunnel|lock|ddi|install|launch|ready","status":"start|ok|skip|fail","ms":1234,"detail":"…"}`. The last event has `{socket, basePath}` or an error.

**Socket:** `$XDG_RUNTIME_DIR/x/d.sock` on Linux when set, otherwise `/tmp/x-$UID/d.sock`. Keep it under 104 bytes. The folder is mode 0700 and must be owned by the user; refuse to start otherwise.

**Daemon lifetime**

- The CLI starts it, detached, when the socket refuses connections. A lock file prevents two daemons.
- It exits after 60 s with no active phone, client or detached forward.
- If the CLI and daemon versions differ, the CLI restarts an idle daemon. If it's busy, the CLI exits with code 19.

**Repeated and interrupted calls**

- A second `up` for the same phone joins the one in progress and gets the same events.
- If the client disconnects during `up`, the steps continue. The idle timer cleans up if nobody uses the result.
- `down` during `up` cancels it and releases everything.
- v1 doesn't track which agent started a session: any local client can run `down`. This is a known limitation.

## Onboarding

On the master, with the cable. Each step can be repeated and is saved to `onboard/<udid>.json`.

1. **Detect** the phone over USB: UDID, name, model, iOS version (18.2 or later).
2. **Trust:** the person taps Trust and enters the passcode.
3. **Developer Mode:** show the setting, then wait while the person turns it on, the phone restarts and they confirm. Skip if already on.
4. **Phone checklist:** joined to Wi-Fi, Tailscale signed in and always connected, Low Power Mode off. Suggest turning automatic iOS updates off. Explain what the pairing record gives access to, and offer to fill in the blocked apps list.
5. **Pairing record:** create it over the cable through `com.apple.dt.remotepairingdeviced.lockdown`, which shows no prompt. Save every field listed under Pairing record.
6. **Pairing port:** browse `_remotepairing._tcp` on the local network. If nothing is found, use 49152.
7. **Tailscale link:** find online iOS devices in Tailscale, and confirm the right one with pair-verify. Save its stable ID and IP.
8. **Access rules:** connect to the pairing port from the master, and show the rule that runners need.
9. **Signing:** run `x signing setup` if needed, then register, sign and install.
10. **Remote test:** unplug the cable, then run `wda up`, a screenshot and `wda down`.
11. **Save** the phone with its alias and publish it to sync.

## `wda up`

| Step | What happens | Timeout |
| --- | --- | --- |
| `resolve` | Look up the phone's IP by its stable Tailscale ID | 5 s |
| `tunnel` | Pairing port → pair-verify → tunnel → service list | 15 s |
| `lock` | Open `/.x-device.lock` and take the exclusive AFC lock without blocking. On success, write `/.x-device.owner` with `{host, pid, since, version}` | 45 s |
| `ddi` | Mount the disk image if missing, then read the service list again. Needs internet access | 120 s |
| `install` | Install if WDA is missing, its build number differs, or its profile on the phone expires sooner than the synced one | 180 s |
| `launch` | Start XCUITest with `USE_IP` set to the tunnel address | 30 s |
| `ready` | Poll `/status` through the tunnel. Show the passcode hint after 5 s | 75 s |

Any failure releases the lock and closes the tunnel.

**Lock behaviour**

- If the lock is taken and the owner file was written in the last 45 s or names this computer, retry for up to 45 s. The holder may have crashed, and the phone needs about 30 s to notice. Otherwise report `busy` at once, with the owner's details. `--wait` always retries.
- The owner file is only information. The lock itself decides.
- The lock only works between computers running `x`.

**While running**

- Check the lock connection every 5 s. With no success for 15 s, stop using the phone and report `lost`. This must stay well below the 30 s after which another computer can take over.
- Requests and open video streams reset the idle timer (10 min).
- If the tunnel drops, don't reconnect silently: the WebDriver session is gone. Requests in progress get `502 lost`, and the client runs `wda up` again.

**`wda down` or idle timeout:** stop XCUITest → release the lock → close the tunnel after a 30 s grace period.

## Networking

**Mode (`network`, default `auto`)**

- **Direct:** when the computer has a Tailscale network interface.
- **SOCKS5:** otherwise, using `network = socks5://host:port` or `ALL_PROXY`. Both the pairing connection and the tunnel connection must use the proxy.
- Detect the mode from Tailscale's own status, not by testing whether the phone is reachable. A Lima VM can reach the phone through its host Mac's Tailscale, which hides a broken setup.

Use IP addresses, not DNS names, because DNS doesn't go through the proxy.

**Access rules:** the runner needs the phone's pairing and tunnel ports. The tunnel ports seen in testing were 63328 and 63330, which fits the standard range below.

```json
{ "src": ["tag:ios-runner"], "dst": ["<phone IP>"], "ip": ["tcp:49152-65535"] }
```

This also leaves out ports 8100 and 9100, as a second layer of protection for WDA. Runners also need the master's sync port. When `doctor` can see the phone in Tailscale but the pairing port times out, it should suggest checking these rules.

## Sync

- **Server:** `x sync serve` on the master, bound to its Tailscale IP, port 7300. The master must run Tailscale with a normal network interface, or it can't tell callers apart.
- **Access:** check each caller with Tailscale's WhoIs. Allow `tag:ios-runner` (configurable) and the master's own user.
- **Content:** `devices/<udid>.json`, `pairing/<udid>.json`, `wda/<udid>.ipa`, and a manifest with hashes. Never the API key, certificate or lockdown records.
- **Runner pulls:** at daemon start if the last pull is older than 10 min, every 10 min while running, and on `x sync`. If the master is off, use the local copy and warn.
- **Writes:** download to a temporary file, check the hash, then rename.
- **Removals:** the manifest is the full list. Delete local files that aren't in it, after the current session ends.
- **Local state stays separate:** last known IP, last error and similar go in `state/`, which sync never touches. Read the installed build and expiry from the phone.

## Files and settings

```
~/.config/x/config.toml
~/.local/share/x/              (macOS: ~/Library/Application Support/x/)
  devices/ pairing/ wda/       synced
  state/<udid>.json            local only
  signing/                     master only: certificate, API key settings
  lockdown/<udid>.plist        master only
  onboard/<udid>.json          master only
~/.cache/x/                    daemon binary, disk images
```

All secrets are mode 0600 in 0700 folders. Logs must never contain keys, pairing records or request bodies.

| Setting | Default |
| --- | --- |
| `role` | none (`master` or `runner`) |
| `master` | none (`100.x.y.z:7300`) |
| `network` | `auto` |
| `timeouts.wda_idle` | `10m` |
| `timeouts.tunnel_grace` | `30s` |
| `timeouts.daemon_grace` | `60s` |
| `signing.renew_before` | `30d` |
| `apps.blocked` | empty |
| `sync.interval` | `10m` |
| `sync.listen` | Tailscale IP, port 7300 |
| `sync.allow_tags` | `tag:ios-runner` |

Environment variables override these (`X_MASTER`, `X_NETWORK`, …).

## Milestones

Build in order. Each ends with something that runs on the real phone. Record results in `/docs`.

**M0 — Remaining gates**

| Gate | Pass | If it fails |
| --- | --- | --- |
| **G1: Go connection. Passed Dec 15** (see `docs/m0.md`). go-ios opens the tunnel directly to the phone's Tailscale IP and lists services | 10 of 10 attempts connect within 5 s | Compare with pymobiledevice3's messages; fix the fork before continuing |
| **G2: Private WDA. Passed Dec 15 except the Wi-Fi check** (see `docs/m0.md`). Unmodified WDA 16.15.3 binds to the tunnel address | `/status` and the video stream work in the tunnel; 8100 and 9100 are refused on the phone's Tailscale and Wi-Fi addresses | Bind to every interface, require the access rule above, and document the Wi-Fi risk. Ask the user first |
| **G3: go-ios signing.** Sign Appium's ready-made WDA, including its nested test bundle, with the API key, and install it through the tunnel | WDA starts and answers `/status` | If the ready-made build is the problem, use our Xcode build. If signing is, sign with `codesign` on the Mac master, still using go-ios for the profile |

G1 to G3 must pass before the rest is built. G4 can run at any time once the hardware is available, and doesn't block other work.

| Gate | Pass | If it fails |
| --- | --- | --- |
| **G4: No real Wi-Fi.** The phone joins the ESP32 network and uses mobile data | Tailscale stays connected over mobile data, 10 of 10 tunnel connections succeed, and the phone stays joined for 30 minutes with the screen on | Drop the idea and use another device's hotspot |

**M1 — go-ios fork**

- [ ] `RPPairing` framing for a direct TCP connection to a known address. go-ios currently uses RemoteXPC here. Start from the G1 patch.
- [ ] Replace the localhost forwarder with in-process dialing through gVisor. This changes how every go-ios service connects.
- [ ] Replaceable dialer for the outer connections (direct or SOCKS5).
- [ ] Our pairing record format, with `host_identifier`; no automatic pairing.
- [ ] AFC `FILE_LOCK`.
- [ ] Done when: a Go test program connects, locks, starts WDA and takes a screenshot, with no local TCP port open.

**M2 — Daemon**

- [ ] Socket server, router, start lock, idle exit, version check.
- [ ] Device actor with all `wda up` steps except signing; proxy; progress events; error codes.
- [ ] Lock retry, 15 s self-stop, idle timers.
- [ ] Return to the previous app, passcode hint, blocked apps, stop when the phone is locked.
- [ ] Done when: a script controls the phone through the socket, and the phone is released when idle. Use a hand-written device record and a WDA signed in M0.

**M3 — CLI**

- [ ] Commands, JSON output, exit codes, daemon start, settings, `doctor`, `status`, `logs`, `wda forward`.
- [ ] Done when: `wda up` and `wda down` work from a new shell, and a standard WebDriver library works through `wda forward`.

**M4 — Signing and onboarding**

- [ ] `signing setup` and `renew`; the onboarding steps, with resume.
- [ ] Done when: a person sets up a phone from start to finish in one session.

**M5 — Sync and runners**

- [ ] Server, access check, pull, removals.
- [ ] Done when: a Linux VM that never saw the cable runs `wda up`, and a second computer gets `busy`.

**M6 — Packaging**

- [ ] Builds for four targets; daemon embedded in the CLI; macOS signing and notarization; npm packages with one optional dependency per platform.
- [ ] Choose the final name. `x` is too generic for npm; `airswipe` is the suggestion.
- [ ] Done when: a clean machine runs `doctor` with nothing else installed except Tailscale.

**Later:** agent skill, per-agent session ownership, embedded Tailscale (`tsnet`), one process per phone.

## Working without interruptions

**Needed from the user before starting**

- App Store Connect API key file, key ID and issuer ID (for G3 and M4).
- The iPhone on, unlocked, on Wi-Fi and connected to Tailscale, with someone nearby to enter the passcode.
- For G4: try any router with no internet connection first. Only get a XIAO ESP32-C3 if that works.
- The stopped Lima VM `airswipe-test`, as the second computer. It's signed in as the user, so stop it when it isn't needed.

**Allowed without asking:** edit code in this repo, run tests, connect to the test phone, take and release the lock, mount the disk image, install and start our own WDA, take screenshots for tests (delete them afterwards). This is a personal phone: during tests, only use the Home Screen, Settings and our own test apps.

**Always ask first:** creating a certificate, changing Tailscale rules, removing apps or other data from the phone, pairing again, making WDA reachable outside the tunnel, publishing anything. **Never** revoke certificates.

**Needs a person at the phone:** Trust, Developer Mode, unlocking after a restart, and plugging in the cable for M4.

## Testing

- **Without a phone:** message framing, pair-verify with fixed test keys, settings, exit codes, sync, and a fake device for actor timers, `busy` and `lost`.
- **With a phone (`make hw-test DEVICE=…`):** `up` → status, session, screenshot, tap → `down`; a second computer gets `busy`; kill the holder and check release within 45 s; cut the holder's network and check that it stops itself within 15 s; confirm 8100 and 9100 are closed outside the tunnel.
- **Networks:** direct, SOCKS5 in a real container with WDA running, phone on a different Wi-Fi network.
- **Long session:** one hour of use with idle gaps.
- **By hand:** lock the phone during a task. Restart it, unlock it, and check whether the passcode prompt returns.

## Open risks

| Risk | Plan |
| --- | --- |
| An iOS update changes the pairing protocol | Keep automatic updates off; follow go-ios and pymobiledevice3 |
| The lock release time differs on other iOS versions | Measure it in the hardware tests; keep the 15 s self-stop |
| Creating a certificate is refused because one exists | Import the existing certificate as a `.p12` |
| A runner is compromised | Its pairing record gives full developer access. Pair again and sync. Keep runners few and trusted |
| One daemon serves every phone | Accepted for v1; each actor recovers from its own errors |

## References

- [Deploying to an iPhone over Tailscale](https://dev.to/kvnpt/how-to-remotely-iterate-deploy-your-sideloaded-ios-apps-over-tailnet-jak): the Wi-Fi requirement
- [Appium troubleshooting](https://appium.github.io/appium-xcuitest-driver/7.21/guides/troubleshooting): the UI Automation passcode prompt
- [go-ios](https://github.com/danielpaulus/go-ios) (MIT), read at `ce32dae`: `ios/tunnel/`, `ios/signing/`, `ios/testmanagerd/`, `ios/imagemounter/`, `ios/afc/`
- [pymobiledevice3](https://github.com/doronz88/pymobiledevice3) (GPLv3, behaviour reference only), read at `63d5494`: `remote/tunnel_service.py`, `services/afc.py`
- [Appium WebDriverAgent](https://github.com/appium/WebDriverAgent): `WebDriverAgentLib/Routing/FBWebServer.m`, `FBTCPSocket.m`, `Vendor/CocoaAsyncSocket/GCDAsyncSocket.m`
- [Tailscale userspace networking](https://tailscale.com/kb/1112/userspace-networking)
