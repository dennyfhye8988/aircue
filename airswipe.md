# airswipe — remote iPhone automation over Tailscale: implementation plan

Dec 15, 2026 · @Albin · revised after feasibility tests on a real phone

## Summary

`airswipe` lets any computer on your Tailscale network control a physical iPhone. You plug the phone in once to set it up. After that, no cable is needed.

How it works:

1. Your main computer (the **master**) pairs with the phone, signs the control app and shares both with your other computers (the **runners**).
2. A small background program (the **daemon**) on each computer opens an encrypted tunnel to the phone over Tailscale.
3. The daemon starts **WebDriverAgent (WDA)** on the phone. WDA performs the taps, screenshots and typing.
4. A lock on the phone stops two computers from using it at the same time.

**Main use:** the owner asks an agent for something from the phone itself, for example in a chat app, and the agent then carries it out on that same phone. It's a personal phone with a passcode, and the owner is usually holding it.

**Status:** setup, signing, the daemon and the CLI work on an iPhone 15 Pro with iOS 26.5.2 (milestones M0 to M5, except changes to the Apple account). The daemon also works on Linux. Packaging is next.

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

- **The phone must be on Wi-Fi with internet access.** On mobile data alone, the phone is reachable but refuses the pairing port. See [Wi-Fi requirement](#wi-fi-requirement).
- **iOS asks for the passcode** ("Enable UI Automation") before the first WDA start. Later starts that day didn't ask again. Developers report that it returns after hours or days. Whether a restart always brings it back is untested.

**Not tested:** WDA from Go (the tests above used Python; G1 then confirmed the connection in Go), iOS versions other than 26.5.2, a locked or restarted phone, real containers, sessions over one minute.

## Decisions

| Topic | Decision |
| --- | --- |
| Apple account | Paid accounts only, signed in to Xcode on the master. No API key, no free Apple IDs, no xtool |
| Master | Must be a Mac with Xcode. Runners can be macOS or Linux |
| Signing | Xcode signs, on the master only and only when the user runs `airswipe signing renew`. No other command signs anything |
| WDA | Appium's WDA, unmodified, pinned to 16.15.3 or later |
| Locking | The AFC lock on the phone, between computers. No central lock and no lease file |
| Several agents on one computer | Allowed, but not coordinated in v1. The user makes sure they don't use one phone at once |
| Phone | The owner's personal phone, with its passcode kept. The owner is present to unlock it and approve prompts |
| Phone state during a task | Unlocked, joined to a Wi-Fi network and connected to Tailscale. Anything else gives a clear error |
| Network | The phone must be on Wi-Fi with internet. When travelling, use a hotspot from a second device. Mobile data alone isn't supported |
| iOS versions | 26.4 or later. Only 26.5.2 is tested so far |
| pymobiledevice3 | Reference for behaviour only. It is GPLv3: do not copy or translate its code |

## Scope

**In scope**

- One-time setup over the cable: trust, Developer Mode, pairing, Tailscale link, WDA signing and install.
- Tunnels over Tailscale without admin rights, on demand, with idle shutdown.
- Syncing pairing records and signed WDA builds from the master to runners.
- A Bun CLI with `--json` output for agents, and a Go daemon built on a fork of go-ios.
- macOS and Linux, arm64 and x64, for runners. The master is a Mac with Xcode.

**Not in scope**

- Appium server, simulators, Android, Windows, a graphical interface.
- Free Apple accounts.
- Coordinating several agents on one computer. A client-side lock can be added later.
- Unlocking the phone, entering its passcode, or recovering it after a restart.
- Unattended use. It would need a separate phone without a passcode.

## Architecture

- **CLI `airswipe` (TypeScript, Bun):** commands, prompts and JSON output. Starts the daemon when needed.
- **Daemon `airswiped` (Go):** one per user. Serves HTTP on a Unix socket. One actor (goroutine) per phone owns its tunnel, lock, WDA session and timers.
- **Phone:** reached on two TCP ports at its Tailscale IP: the pairing port (usually 49152) and a tunnel port chosen per connection. Everything else runs inside the tunnel.
- **Master:** a Mac with Xcode. Does onboarding and signing, and serves records with `airswipe sync serve`.

**Network listeners:** by default, the master's sync port is the only TCP port `airswipe` opens. `airswipe wda forward` opens a localhost port when the user asks for one. go-ios's userspace tunnel also opens a localhost port, with no authentication; the fork must replace that with in-process dialing (see M1).

**Repo layout**

```
/cli      Bun CLI
/daemon   Go daemon: router, device actors, sync
/go-ios   our patch for go-ios, and the script that fetches it
/wda      pinned WDA version, build script, LICENSE
/spikes   throwaway test scripts
/docs     design and protocol notes, M0 findings
```

**go-ios fork:** keep patches small and suitable for upstream. go-ios already has pair-verify, the TCP listener request, the TLS-PSK tunnel, the gVisor network stack, disk image mounting and XCUITest launch. We don't use its signing.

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
- After a restart, the phone isn't reachable until someone unlocks it. The disk image stays installed.

## Using the owner's own phone

- **Taking over the screen:** WDA leaves the app the owner is in. By default the phone stays where the task ended. With `--return`, `wda up` records the app in front before it starts WDA, and `wda down` or the idle timeout returns to it, or goes to the Home Screen if that app is blocked.
- **Passcode prompt:** WDA waits up to 60 s for approval. If it isn't ready after 5 s, send a progress event saying "If the phone asks, enter the passcode to allow UI Automation". If it times out, return `needs_human`.
- **Locking:** if the phone is locked during a task, stop sending input and return `needs_human`. Check whether WDA can keep the screen awake without changing the owner's Auto-Lock setting.
- **Stopping:** `wda down` on the runner that holds the session stops it at once. Locking the phone must also stop input.
- **Blocked apps:** `apps.blocked` is a list of bundle IDs, such as banking, e-ID and authenticator apps. The daemon refuses to launch them, and refuses input, screenshots and video while one is in front. Two sources are checked before each request, iOS's own app reports and WDA, and either can refuse; so does a failed check. A running video stream is checked every second. Screen recording is off while any app is blocked. It prevents mistakes. It doesn't stop someone who has the pairing record, and opening an app between the check and the action can slip past it.

## Wi-Fi requirement

The phone must be on Wi-Fi with internet access. The pairing service doesn't listen when the phone uses only mobile data. When travelling, use a hotspot from a second device or a small 4G/5G router (expected to work, not tested). The phone's own hotspot isn't enough.

Results from Dec 15:

| Phone's network | Tailscale | Pairing service |
| --- | --- | --- |
| Wi-Fi with internet | Works | Running |
| Mobile data only | Works | Not running |
| Wi-Fi, router address left empty | Works, over mobile data | Not running |
| Wi-Fi, router address that doesn't exist | Offline | Unknown |
| Wi-Fi off, internet from a Mac over USB | Works | Running, 40 of 40 connections |
| Same USB network, then its internet was cut | Not reachable | Still running |
| Sharing its own mobile data with the Mac | Works | Not running |

An ESP32 giving the phone a network without internet was considered and dropped. In no test did the pairing service run while Tailscale used mobile data. With the USB network's internet cut, the phone didn't switch to mobile data.

## WDA build and signing

**No patch needed.** Use Appium's WDA 16.15.3 or later. The daemon passes `USE_IP=<serverAddress>` at launch; the main server (port 8100) and the video stream (port 9100) both bind to that tunnel address. Don't use older versions: 9.8.0 aborts with an IPv6 address.

After every WDA version change, repeat the G2 port checks before using it. WDA has no password, so binding to the tunnel is what keeps it private.

**Signing (master only, with Xcode)**

`airswipe signing renew` builds and signs WDA from source, pinned to a release tag, with one `xcodebuild build-for-testing` call. The private key stays in Keychain, and `airswipe` stores no signing secrets.

1. Check that Xcode is installed. Use the only signing team, or ask for `signing.team` if there are several.
2. Build with our own bundle ID, then set a build number and sign the app again with the same certificate, so the daemon can tell which build is installed. The team's development profile for any app covers the ID.
3. Build **without** `-allowProvisioningUpdates` first. This uses the existing certificate and profile and changes nothing on the Apple account.
4. Stop and explain if that fails, if the profile leaves out a known phone, or if it has expired. `airswipe signing renew --allow-account-changes` then lets Xcode register phones, renew profiles and, if none exists, create a certificate. **Never revoke certificates.**
5. Save one signed file for all phones, with its build number, expiry date and the phones it covers.

The Mac must be unlocked, and macOS may ask for permission to use the signing key. Over SSH, Keychain may be locked; detect this and say so.

**Being replaced: signing without Xcode.** `airswipe login` and `airswipe install` sign a prebuilt app with any Apple account, also a free one. After a login, `wda up` and sync use that app too. Without one they use the app from Xcode; the rest of this section is about that.

- `app/package.sh` builds `airswipe.ipa`, signed only ad hoc. `app/PIN` is its version; every change to the app must raise it. A phone with a newer version is left alone.
- `apple/` is `airswipe-apple`, a small Rust program that talks to Apple with the isideload library. The service runs it; the login and the key are in `apple/` in the data folder. The password is never saved.
- Only `airswipe login` can make a certificate, and only if the account has none. If there is one whose key isn't here, it stops. Nothing ever revokes one.
- `airswipe install` gets a new profile if the old one is missing, expired, ends within 2 days, or doesn't fit the phone, app or certificate. If only the 2 days are the reason and Apple can't be reached, it uses the old one.
- `wda up` starts the app right away if a note from last time says that its version fits and its profile lasts 2 more days. Otherwise it asks the phone, and does the least: nothing, only a new profile, or an installation. A phone whose app has another certificate gets an installation.
- Tested on iOS 26.5.2: with only a new profile sent, and the one the app was installed with removed from the phone, the app still opens. Not tested: that it opens after the date in the old profile has passed.
- Sync shares the login, the "Mac" it belongs to, the certificate with its key, the profile and the signed app. Followers get new profiles themselves, and keep their own if it lasts longer than the master's. They can't make a certificate. A follower with an older app than the master must be updated first. Whoever may sync can therefore sign as the account.
- After every start of the app's test, the service ends iOS's AutomationModeUI once. iOS never removes that app's touch listeners from earlier tests, and about 30 of them made scrolling lag.

**Nothing signs automatically.** `wda up` and `wda forward` only install a file that is already signed. If it's missing, doesn't cover the phone, or has expired, they stop with exit code 13 or 14. On the master, the error says to run `airswipe signing renew`. On a runner, it says to do that on the master, then run `airswipe sync`. `status` and `doctor` warn 30 days before expiry.

**Tested:** building, signing and installing with an existing certificate and profile. **Not tested:** `--allow-account-changes`, meaning renewing an expired profile or adding a phone.

**Fallback:** signing Appium's ready-made WDA with go-ios and an API key also works (gate G3, `spikes/g3-signing`).

## Commands

Every command supports `--json` and fixed exit codes. Commands marked TTY need a terminal; without one they exit at once and print the command to run.

| Command | TTY | What it does |
| --- | --- | --- |
| `airswipe` | no | Short help |
| `airswipe config [get \| set \| unset]` | no | Read or change settings |
| `airswipe doctor [device]` | no | Check everything and suggest a fix for each failure |
| `airswipe status [device]` | no | Daemon and device state, lock holder, expiry dates, last error |
| `airswipe logs [device]` | no | Daemon or device logs |
| `airswipe device onboard` | no | Log in to Apple if needed and install the app over the cable; with `--remote`, also set up remote access. `--name`, `--new-key` (with `--remote`) |
| `airswipe device remove <device>` | no | Remove it from the registry. Says clearly that old copies of the key still work until the phone is paired again |
| `airswipe wda up <device>` | no | Connect, lock, prepare and start WDA. Safe to repeat |
| `airswipe wda down <device>` | no | Stop WDA and release the lock |
| `airswipe wda forward <device> [--listen 127.0.0.1:PORT] [--detach]` | no | Localhost port for WebDriver libraries that can't use Unix sockets. Ends with the command or, with `--detach`, at `wda down` |
| `airswipe signing renew [--allow-account-changes]` | no | Master only: build and sign WDA with Xcode |
| `airswipe sync` / `airswipe sync serve` | no | Runner: pull now. Master: serve records |

`forward` refuses addresses other than localhost. Other users on the same computer can use the port while it's open; say so in the help text. The daemon refuses requests that come from web pages, because a browser can reach localhost ports too.

**Device argument:** alias, UDID, or unique start of a UDID. It can be left out if there is only one phone.

**`--json`:** the result or error is one JSON object on stdout; progress goes to stderr. `logs` prints one object per line.

**Exit codes**

| Code | Name | Meaning |
| --- | --- | --- |
| 0 | `ok` | |
| 1 | `error` | Anything not listed |
| 2 | `usage` | Wrong arguments |
| 10 | `busy` | Another computer holds the lock |
| 11 | `not_up` | WDA isn't running |
| 12 | `needs_human` | Phone is reachable but needs a person: locked, passcode prompt, Trust, Developer Mode |
| 13 | `wda_not_signed` | No signed WDA for this phone. Run `airswipe signing renew` on the master, then `airswipe sync` on runners |
| 14 | `signature_expired` | Run `airswipe signing renew` on the master, then `airswipe sync` on runners |
| 15 | `unreachable` | No connection to the pairing port. Could be on mobile data only, restarted, or blocked by access rules; the host can't tell which. Suggest checking that the phone is on Wi-Fi with internet first |
| 16 | `tunnel_failed` | Connected, but the tunnel failed |
| 17 | `not_configured` | Run `airswipe` first |
| 18 | `lost` | The connection or lock was lost during a session |
| 19 | `version_mismatch` | CLI and running daemon differ, and the daemon is busy |
| 20 | `pairing_rejected` | The phone refused the pairing record |
| 21 | `blocked` | The owner blocked the app, or the check failed |

Errors have the form `{code, step, message, fix}`. From the WDA proxy they also have WebDriver's `value.error` and `value.message`.

## Daemon API

HTTP/1.1 on one Unix socket per user.

| Method and path | Purpose |
| --- | --- |
| `GET /v1/health` | Version, uptime, network mode |
| `GET /v1/devices`, `GET /v1/devices/{d}` | Registry and live state |
| `POST /v1/devices/{d}/up` | Run the `wda up` steps; streams progress as NDJSON |
| `POST /v1/devices/{d}/down` | Stop WDA, release the lock |
| `POST /v1/devices/{d}/forward?listen=…` | Open a localhost port until the client disconnects or, with `detach=true`, until the phone is released |
| `POST /v1/devices/{d}/install?new_profile=…` | Run the `airswipe install` steps; streams progress as NDJSON |
| `POST /v1/devices/{d}/open` | Open the app without controlling the phone. Fails with `needs_human` until the developer is trusted |
| `GET /v1/devices/{d}/doctor` | Step-by-step checks |
| `POST /v1/shutdown` | Stop, unless a phone is in use |
| `POST /v1/sync` | Pull now |
| `GET /v1/usb`, `POST /v1/usb/{udid}/developer-mode`, `/save`, `/apps`, `/image`, `/pair`, `/link` | Onboarding steps |
| `DELETE /v1/devices/{d}` | Remove a phone |
| `ANY /d/{d}/…` | Proxy to WDA on port 8100 in the tunnel |
| `GET /d/{d}/mjpeg` | Proxy to the video stream on port 9100 |

**Progress event:** `{"step":"resolve|tunnel|lock|ddi|install|apps|ready","status":"start|ok|skip|fail|info","ms":1234,"detail":"…"}`. The last event has status `done`, with the proxy path in `detail`, or status `fail` with an error. Options: `?wait=true`, `?return=false`.

**Socket:** `$XDG_RUNTIME_DIR/airswipe/d.sock` on Linux when set, otherwise `/tmp/airswipe-$UID/d.sock`. Keep it under 104 bytes. The folder is mode 0700 and must be owned by the user; refuse to start otherwise.

**Daemon lifetime**

- The CLI starts it, detached, when the socket refuses connections. A lock file prevents two daemons.
- It exits after 60 s with no active phone, client or detached forward.
- If the CLI and daemon versions differ, the CLI restarts an idle daemon. If it's busy, the CLI exits with code 19.
- If the settings changed since the daemon started, the CLI restarts it as soon as no phone is in use.
- It logs to `~/.cache/airswipe/daemon.log`, crashes included.

**Repeated and interrupted calls**

- A second `up` for the same phone waits for the one in progress, then reports that it's already up.
- If the client disconnects during `up`, the start is cancelled and the phone released. Stopping the command must give the phone back.
- `down` during `up` cancels it and releases everything.
- v1 doesn't track which agent started a session: any local client can run `down`. This is a known limitation.

## Onboarding

On the master (a Mac), with the cable: `airswipe device onboard`. It installs the app. With `--remote` it then also lets this computer control the phone over Tailscale; that can be added later. Each step first checks whether it's already done, so running the command again continues after a problem. After `airswipe login` there is nothing to type, so an agent can run it while a person holds the phone.

1. **Detect** the phone over USB: iOS 26.4 or later, trusted (the person taps Trust) and unlocked.
2. **Developer Mode:** show the setting, then wait while the person turns it on, the phone restarts and they confirm. Skip if already on.
3. **Save** the phone and its alias. Without an IP it has no remote access: `wda up` refuses it, and it isn't synced.
4. **Install:** do what `airswipe install` does: sign the app with the Apple account, install it, and install Apple's developer disk image if the phone has none. Without a login, onboarding starts with `airswipe login`.
5. **Trust:** open the app. iOS refuses with `FBSOpenApplicationErrorDomain` 3 until a person trusts the developer in Settings. Say so, and try again every 5 s until it opens. `airswipe install` does the same in a terminal; without one it fails with exit code 12.

Only with `--remote`:

6. **Explain** what the pairing key gives access to, and that the phone needs Wi-Fi and Tailscale.
7. **Pairing record:** create it over the cable through `com.apple.dt.remotepairingdeviced.lockdown`. Skip if the phone accepts an existing one. `--new-key` replaces the key under the same host identifier, which makes the phone refuse copies of the old one. Keys from other tools or other masters keep working.
8. **Tailscale link:** connect to each online iPhone in Tailscale with the record. Only the right one accepts it. Save its stable ID and IP.
9. **Test without the cable:** wait until it's unplugged, then run `wda up`, take a screenshot and run `wda down`.

**Transport for the disk image over the cable**

The image is installed as a cryptex by the phone's `cryptexd`, which is only reachable through a tunnel. iOS allows that from 26.4, so that is the minimum version. The cryptex works on every phone model and stays on the phone after a restart; an iOS update probably removes it. The older personalized image (`mobile_image_mounter`) isn't used: it is gone after every restart, and only fits the models it lists.

Onboarding always uses the `CoreDeviceProxy` tunnel, with the network stack inside the daemon: no root, no network interface, no `remoted`. The minimum version is from pymobiledevice3.

Without `--remote`, remote access that is already on stays on. A phone without it gets app updates by running onboarding again.

The pairing port is assumed to be 49152. No question is asked about blocked apps.

## `wda up`

| Step | What happens | Timeout |
| --- | --- | --- |
| `resolve` | Look up the phone's IP by its stable Tailscale ID | 5 s |
| `tunnel` | Pairing port → pair-verify → tunnel → service list | 15 s |
| `lock` | Open `/.airswipe.lock` and take the exclusive AFC lock without blocking. On success, write `/.airswipe.owner` with `{host, pid, since, version}` | 45 s |
| `ddi` | If Apple's disk image isn't mounted, check that Developer Mode is on (exit code 12 if not) and install the image, then read the service list again. The daemon downloads image 27.2 once from a public copy on GitHub, pinned by SHA-256, or uses `image_dir`. The companion app carries the same files. This computer needs internet access, to have Apple sign the image for the phone | 120 s |
| `install` | Install if WDA is missing or its build number differs, so `signing renew` must give every build a new number. Never signs: exit code 13 if there is no signed file that fits, 14 if it has expired, even when that build is already installed. The build seen on the phone is remembered, so the next start doesn't ask the phone; if WDA then fails to start, the phone is checked and WDA installed if needed | 180 s |
| `apps` | Follow which apps are on screen, and record the owner's app. Only with `--return` or blocked apps | 10 s |
| `ready` | Start XCUITest with `USE_IP` set to the tunnel address, then poll `/status` through the tunnel. Show the passcode hint after 5 s | 75 s |

Any failure releases the lock and closes the tunnel.

**Lock behaviour**

- If the lock is taken and the owner file was written in the last 45 s or names this computer, retry for up to 45 s. The holder may have crashed, and the phone needs about 30 s to notice. Otherwise report `busy` at once, with the owner's details. `--wait` always retries.
- The owner file is only information. The lock itself decides.
- The lock only works between computers running `airswipe`.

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

- **Server:** `airswipe sync serve` on the master, until Ctrl-C, on its Tailscale IP and port 7300. The master must run Tailscale with a network interface, or it can't tell callers apart. Followers only need it for changes.
- **Access:** check each caller with Tailscale's WhoIs. Allow computers of the master's own Tailscale user, and those with a tag in `sync.allow_tags`. Refuse connections from the master itself, which may come from another local user or a VM without its own Tailscale. Refuse other host names, so a website can't read the key through an allowed computer's browser.
- **Content:** a manifest with hashes, `devices/<udid>.json`, `pairing/<udid>.json`, the signed WDA, and Apple's developer disk image, if the master has downloaded it (a runner can also download it). Nothing else is served. Signing keys stay in the master's Keychain.
- **Runner pulls:** on `airswipe sync`, and before `wda up` if the last one is older than `sync.interval`. If the master is off, use the local copy and say so. Never while a phone is in use.
- **Writes:** accept only known paths, download everything to a temporary folder, check the hashes, then rename.
- **Removals:** the manifest is the full list, and other synced files are deleted. A runner that is offline keeps its copy of the key, so removing a phone doesn't withdraw access.
- **Own phones:** a computer that set up phones itself refuses to follow a master, because that would delete them.

## Files and settings

```
~/.config/airswipe/config.toml
~/.local/share/airswipe/       (macOS: ~/Library/Application Support/airswipe/)
  devices/ pairing/ wda/       synced
  image/                       synced, only on runners
  state/sync.json              local only
~/.cache/airswipe/             daemon log and binary
```

All secrets are mode 0600 in 0700 folders. Logs must never contain keys, pairing records or request bodies.

| Setting | Default |
| --- | --- |
| `master` | none. On a runner: the master's Tailscale name or IP |
| `network` | `auto` |
| `image_dir` | none: the downloaded image. Otherwise the `Restore` folder of another one |
| `timeouts.wda_idle` | `10m` |
| `timeouts.tunnel_grace` | `30s` |
| `timeouts.daemon_grace` | `60s` |
| `signing.team` | the only team, if there is one (master only) |
| `signing.warn_before` | `30d` |
| `apps.blocked` | empty |
| `sync.interval` | `10m` |
| `sync.allow_tags` | `tag:ios-runner` |

Environment variables override these (`AIRSWIPE_MASTER`, `AIRSWIPE_NETWORK`, …). The daemon refuses to start with an unknown setting, so a misspelled `apps.blocked` can't go unnoticed.

## Milestones

Build in order. Each ends with something that runs on the real phone. Record results in `/docs`.

**M0 — Remaining gates**

| Gate | Pass | If it fails |
| --- | --- | --- |
| **G1: Go connection. Passed Dec 15** (see `docs/m0.md`). go-ios opens the tunnel directly to the phone's Tailscale IP and lists services | 10 of 10 attempts connect within 5 s | Compare with pymobiledevice3's messages; fix the fork before continuing |
| **G2: Private WDA. Passed Dec 15** (see `docs/m0.md`). Unmodified WDA 16.15.3 binds to the tunnel address | `/status` and the video stream work in the tunnel; 8100 and 9100 are refused on the phone's Tailscale and Wi-Fi addresses | Bind to every interface, require the access rule above, and document the Wi-Fi risk. Ask the user first |
| **G3: go-ios signing. Passed Dec 15** (see `docs/m0.md`). Sign Appium's ready-made WDA, including its nested test bundle, with the API key, and install it through the tunnel | WDA starts and answers `/status` | If the ready-made build is the problem, use our Xcode build. If signing is, sign with `codesign` on the Mac master, still using go-ios for the profile |

G1 to G3 must pass before the rest is built.

**M1 — go-ios fork. Done Dec 15** (see `docs/m1.md`)

- [x] `RPPairing` framing for a direct TCP connection to a known address. go-ios currently uses RemoteXPC here. Start from the G1 patch.
- [x] Replace the localhost forwarder with in-process dialing through gVisor. This changes how every go-ios service connects.
- [x] Replaceable dialer for the outer connections.
- [x] Test it with SOCKS5 (a small local proxy, see `docs/m2.md`).
- [x] Test it on Linux.
- [x] Our pairing record format, with `host_identifier`; no automatic pairing.
- [x] AFC `FILE_LOCK`.
- [x] Done when: a Go test program connects, locks, starts WDA and takes a screenshot, with no local TCP port open.

**M2 — Daemon. Done Dec 15** (see `docs/m2.md`)

- [x] Socket server, router, start lock, idle exit. The CLI does the version check (M3).
- [x] Device actor with all `wda up` steps except signing; proxy; progress events; error codes.
- [x] Lock retry, 15 s self-stop, idle timers.
- [x] Return to the previous app, passcode hint, blocked apps, stop when the phone is locked.
- [x] Done when: a script controls the phone through the socket, and the phone is released when idle. Use a hand-written device record and a WDA signed in M0.

**M3 — CLI. Done Dec 15** (see `docs/m3.md`)

- [x] Commands, JSON output, exit codes, daemon start, settings, `doctor`, `status`, `logs`, `wda forward`.
- [x] Done when: `wda up` and `wda down` work from a new shell, and a standard WebDriver library works through `wda forward`.

**M4 — Signing and onboarding. Done Dec 15, except the open items** (see `docs/m4.md`)

- [x] `signing renew` with Xcode; expiry warnings and errors; the onboarding steps, with resume.
- [ ] Test `--allow-account-changes`. Ask the user first.
- [x] Test `--new-key`: the old key must stop working.
- [x] Done when: a person sets up a phone from start to finish in one session.

**M5 — Sync and runners. Done Dec 15** (see `docs/m5.md`)

- [x] Server, access check, pull, removals.
- [x] Done when: a Linux VM that never saw the cable runs `wda up`, and a second computer gets `busy`.

**M6 — Packaging**

- [x] A version tag makes GitHub Actions test, build and publish a release to the private repo: Mac arm64, Linux arm64 and x64. The two programs stay separate files.
- [x] `install.sh`, and `airswipe update`, which runs the same script. Both use `gh`, because the repo is private. Updates are never automatic; `doctor` says when there is a newer release, and whether `gh` has access.
- [ ] Only if others will use it: public repo, licences, macOS notarization, npm.
- [x] Name: `airswipe`. It was free on npm on Dec 15.
- [ ] Done when: a clean machine runs `doctor` with nothing else installed except Tailscale.

**For agents:** `airswipe --help` has enough for normal use, and each command's own `--help` has the details. The skill in `skills/airswipe` only says when to be careful and points to the CLI.

**Later:** per-agent session ownership, embedded Tailscale (`tsnet`), one process per phone.

## Working without interruptions

**Needed from the user before starting**

- A Mac with Xcode signed in to the paid Apple account (for M4).
- The iPhone on, unlocked, on Wi-Fi and connected to Tailscale, with someone nearby to enter the passcode.
- The stopped Lima VM `airswipe-test`, as the second computer. It's signed in as the user, so stop it when it isn't needed.

**Allowed without asking:** edit code in this repo, run tests, connect to the test phone, take and release the lock, mount the disk image, install and start our own WDA, take screenshots for tests (delete them afterwards). This is a personal phone: during tests, only use the Home Screen, Settings and our own test apps.

**Always ask first:** creating a certificate or changing anything else on the Apple account, changing Tailscale rules, removing apps or other data from the phone, pairing again, making WDA reachable outside the tunnel, publishing anything. **Never** revoke certificates.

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
| The certificate exists but its private key isn't on this Mac | Stop and explain. The user can export it from the Mac that has it. Never revoke it |
| Keychain is locked or asks for permission during signing | Signing is always run by a person at the Mac |
| A runner is compromised | Its pairing record gives full developer access. Pair again and sync. Keep runners few and trusted |
| One daemon serves every phone, so a crash for one phone stops all | Accepted for v1. The phones free their locks after about 30 s |

## References

- [Deploying to an iPhone over Tailscale](https://dev.to/kvnpt/how-to-remotely-iterate-deploy-your-sideloaded-ios-apps-over-tailnet-jak): the Wi-Fi requirement
- [Appium troubleshooting](https://appium.github.io/appium-xcuitest-driver/7.21/guides/troubleshooting): the UI Automation passcode prompt
- [go-ios](https://github.com/danielpaulus/go-ios) (MIT), read at `ce32dae`: `ios/tunnel/`, `ios/signing/`, `ios/testmanagerd/`, `ios/imagemounter/`, `ios/afc/`
- [pymobiledevice3](https://github.com/doronz88/pymobiledevice3) (GPLv3, behaviour reference only), read at `63d5494`: `remote/tunnel_service.py`, `services/afc.py`
- [Appium WebDriverAgent](https://github.com/appium/WebDriverAgent): `WebDriverAgentLib/Routing/FBWebServer.m`, `FBTCPSocket.m`, `Vendor/CocoaAsyncSocket/GCDAsyncSocket.m`
- [Tailscale userspace networking](https://tailscale.com/kb/1112/userspace-networking)
