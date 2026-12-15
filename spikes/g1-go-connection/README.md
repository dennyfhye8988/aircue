# G1: connect from Go

Opens a tunnel to an iPhone at its Tailscale IP and lists its services. It doesn't start
WDA or change anything on the phone.

```sh
../../go-ios/setup.sh     # once; fetches go-ios and applies our patch
go build -o g1 .
./g1 -host <phone Tailscale IP> -record <pairing record.json>
```

The record holds `host_identifier`, `host_private_key` (base64) and `udid`. It gives
developer access to the phone: keep it outside this repo, with mode 0600.
