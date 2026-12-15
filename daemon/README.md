# daemon

Run `../go-ios/setup.sh` once, then `go test ./...`.

- `internal/phone`: tunnel to the phone and the lock between computers
- `internal/wda`: start WDA and send it requests
- `cmd/phonecheck`: hardware test. Connects, locks, starts WDA, takes a screenshot (never
  saved), stops and releases

```sh
go build ./cmd/phonecheck
./phonecheck -host <phone Tailscale IP> -record <pairing record.json> -bundle <WDA bundle ID>
```

The phone must be unlocked and on Wi-Fi, with the developer disk image mounted and WDA installed.
