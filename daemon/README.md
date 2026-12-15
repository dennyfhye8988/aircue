# daemon

Run `../go-ios/setup.sh` once, then `go test ./...`.

- `internal/phone`: tunnel to the phone and the lock between computers
- `internal/wda`: start WDA and send it requests
- `internal/device`: one controller per phone: start, stop, idle release, and the checks on every
  request to WDA (locked phone, blocked apps)
- `internal/server`: the HTTP API on a Unix socket
- `internal/config`, `registry`, `network`, `fault`: settings, known phones, Tailscale, error codes
- `cmd/airswiped`: the background service
- `cmd/phonecheck`: hardware test. Connects, locks, starts WDA, takes a screenshot (never
  saved), stops and releases

```sh
go build ./cmd/phonecheck
./phonecheck -host <phone Tailscale IP> -record <pairing record.json> -bundle <WDA bundle ID>
```

The phone must be unlocked and on Wi-Fi, with the developer disk image mounted and WDA installed.

## Running the service by hand

Normally `airswipe` (see `../cli`) starts it. Until onboarding exists, put the phone's files in the data folder (`AIRSWIPE_DATA`, or on a Mac
`~/Library/Application Support/airswipe`): `devices/<udid>.json` and `pairing/<udid>.json`.

```sh
go build ./cmd/airswiped && ./airswiped &
S=/tmp/airswipe-$(id -u)/d.sock
curl --unix-socket $S -X POST http://x/v1/devices/<name>/up
curl --unix-socket $S http://x/d/<name>/screenshot
curl --unix-socket $S -X POST http://x/v1/devices/<name>/down
```
