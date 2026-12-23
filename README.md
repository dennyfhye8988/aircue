# airswipe

Control an iPhone over Tailscale from the command line.

## Install

```sh
gh api repos/nicorobinreal/airswipe/contents/install.sh -H "Accept: application/vnd.github.raw" | sh
```

Installs the newest release in `~/.local/bin`, on a Mac with Apple silicon or on Linux. Update with
`airswipe update`, and start with `airswipe --help`.

To control the phone from another computer or an agent, see [Add a computer over Tailscale](docs/tailscale.md).

To set up an iPhone from Linux, also install usbmuxd, for example with `sudo apt install usbmuxd`.

To build from source, see [cli](cli/README.md). The design is in [airswipe.md](airswipe.md).
