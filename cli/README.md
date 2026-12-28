# cli

The `aircue` command. Needs Node (for npm) and Go to build. Run `../go-ios/setup.sh` once, then:

```sh
npm install
npm run build      # dist/aircue and dist/aircued, which must stay together
npm test           # builds, then tests without a phone
dist/aircue --help
```

`./build.sh linux arm64` (or `linux x64`, `darwin arm64`) builds for another computer, into
`dist/linux-arm64`. The phone app and `aircue-apple` go inside `aircued`; without Rust or a Mac,
put them in `parts/` first, as the release workflow does.

## Release

Push a version tag. GitHub Actions then tests, builds and publishes it:

```sh
./mac-parts.sh # on a Mac, if app/ or apple/ changed; in the main folder
git tag v0.1.0 && git push origin v0.1.0
```

The first command builds the phone app and `aircue-apple` on your Mac, and saves them for the workflow. Without it, the
workflow waits for one of GitHub's Macs, which can take hours. If it is waiting already: run the command, cancel the
run, and start all its jobs again.

To try all of that without publishing: `gh workflow run release.yml --ref BRANCH`. The archives stay with
the run for a week.

## Install

```sh
curl -fsSL https://aircue.dev/install.sh | sh
```

This puts both programs in `~/.local/bin`. Later, `aircue update` installs the newest
release, with the `install.sh` of that release.

To set it up, see the guides for the [master](../docs/guides/master.md) and for [runners](../docs/guides/runner.md).
