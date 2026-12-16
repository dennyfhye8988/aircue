# airswipe

Control an iPhone over Tailscale from the command line.

## Install

```sh
gh api repos/nicorobinreal/airswipe/contents/install.sh -H "Accept: application/vnd.github.raw" | sh
```

Installs the newest release in `~/.local/bin`, on a Mac with Apple silicon or on Linux. Update with
`airswipe update`, and start with `airswipe --help`.

To build from source, see [cli](cli/README.md). The design is in [airswipe.md](airswipe.md).
