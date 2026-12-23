# cli

The `airswipe` command. Needs Node (for npm) and Go to build. Run `../go-ios/setup.sh` once, then:

```sh
npm install
npm run build      # dist/airswipe and dist/airswiped, which must stay together
npm test           # builds, then tests without a phone
dist/airswipe --help
```

`./build.sh linux arm64` (or `linux x64`, `darwin arm64`) builds for another computer, into
`dist/linux-arm64`. The phone app and `airswipe-apple` go inside `airswiped`; without Rust or a Mac,
put them in `parts/` first, as the release workflow does.

## Release

Push a version tag. GitHub Actions then tests, builds and publishes it:

```sh
git tag v0.1.0 && git push origin v0.1.0
```

To try all of that without publishing: `gh workflow run release.yml --ref BRANCH`. The archives stay with
the run for a week.

## Install

Needs [gh](https://cli.github.com), logged in to an account with access to this repo:

```sh
gh api repos/nicorobinreal/airswipe/contents/install.sh -H "Accept: application/vnd.github.raw" | sh
```

This puts both programs in `~/.local/bin`. Later, `airswipe update` installs the newest
release, with the `install.sh` of that release.

To set it up, see the guides for the [master](../docs/guides/master.md) and for [runners](../docs/guides/runner.md).
