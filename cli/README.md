# cli

The `airswipe` command. Needs Node (for npm) and Go to build. Run `../go-ios/setup.sh` once, then:

```sh
npm install
npm run build      # dist/airswipe and dist/airswiped, which must stay together
npm test           # builds, then tests without a phone
dist/airswipe --help
```

For a Linux follower, `./build.sh linux arm64` (or `x64`) writes both programs to
`dist/linux-arm64`. Copy them into one folder there. Then, with `airswipe sync serve` running on
the master:

```sh
airswipe config set master <the master's Tailscale name>
airswipe sync
```

If Tailscale has no network interface there, first point airswipe at its SOCKS5 proxy, for
example `airswipe config set network socks5://127.0.0.1:1055`.
