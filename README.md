# airswipe

Control an iPhone over Tailscale from the command line.

## Install

```sh
gh api repos/nicorobinreal/airswipe/contents/install.sh -H "Accept: application/vnd.github.raw" | sh
```

Installs the newest release in `~/.local/bin`, on a Mac with Apple silicon or on Linux. Update with
`airswipe update`, and start with `airswipe --help`.

Then follow the guide for the [master](docs/guides/master.md), the computer that iPhones are set up on, or for a
[runner](docs/guides/runner.md), another computer that controls them. Agents can read them with `airswipe guide master`
and `airswipe guide runner`.

To build from source, see [cli](cli/README.md). The design is in [airswipe.md](airswipe.md).
