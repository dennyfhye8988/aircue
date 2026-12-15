# G1: connect from Go

Opens a tunnel to an iPhone at its Tailscale IP and lists its services. It doesn't start
WDA or change anything on the phone.

```sh
./setup.sh     # fetch go-ios and apply go-ios.patch
go build -o g1 .
./g1 -host <phone Tailscale IP> -record <pairing record.json>
```

The record holds `host_identifier`, `host_private_key` (base64) and `udid`. It gives
developer access to the phone: keep it outside this repo, with mode 0600.

`go-ios.patch` adds:

- `ios/tunnel/direct.go`: the pairing protocol over plain TCP, `ConnectDirect` (never starts
  a new pairing) and `DirectTunnel.Dial` (in-process, no local port)
- `ios/rsd_conn.go`: service discovery on an existing connection
