# Set up a runner

For an agent that sets airswipe up for a person. A **runner** is a computer that controls iPhones over Tailscale. It gets
them from the **master**, the computer where they were set up over a cable. If there is no master yet, start there, with
`airswipe guide master`.

**A runner holds sensitive files:** the phones' pairing keys, which give full access to them, and the Apple login and
signing key. Only set up a computer that the person trusts with those, and tell them.

No airswipe command on a runner needs the person to type something. Signing in to `gh` and Tailscale may, and so may the
iPhone, such as for its passcode.

## Before you start

The computer is a Mac with Apple silicon, or Linux on arm64 or x64. It needs no cable, Xcode, usbmuxd or Apple login.

| Needed | Check | If missing |
| --- | --- | --- |
| airswipe | `airswipe --version` | Install `gh`, then see "Install airswipe" |
| `gh`, for the installation and updates | `gh auth status` | https://cli.github.com; the person signs in with `gh auth login` |
| Tailscale | `tailscale status` | https://tailscale.com/download; the person signs in |

The runner must be in the master's Tailscale network, and either belong to the same Tailscale user or have the tag
`tag:ios-runner` (or another one in the master's `sync.allow_tags`). A VM or container needs its own Tailscale.

If Tailscale's access rules limit traffic, the runner needs TCP port 7300 on the master, and ports 49152-65535 on the
iPhone. Ask the person before changing those rules.

## Install airswipe

```sh
gh api repos/nicorobinreal/airswipe/contents/install.sh -H "Accept: application/vnd.github.raw" | sh
```

It goes in `~/.local/bin`. If that isn't in the PATH, the installer says what to add.

## 1. Only without a Tailscale network interface

Containers often run Tailscale with userspace networking. Then airswipe needs its SOCKS5 proxy, which `tailscaled` opens
with `--socks5-server=127.0.0.1:1055`:

```sh
airswipe config set network socks5://127.0.0.1:1055
```

## 2. Get the phones

`airswipe sync serve` must run on the master. You may have to ask the person, or the agent there, to start it.

```sh
airswipe config set master NAME
airswipe sync
```

NAME is the master's name or IP in `tailscale status`. The master can stop sharing afterwards.

## 3. Check

The iPhone must be unlocked, on Wi-Fi and connected in the Tailscale app.

```sh
airswipe doctor
airswipe wda up
airswipe wda screenshot screen.png
airswipe wda down
```

## 4. Add the skill

Without it, your next session won't know that it can use the phone. Install the skill where you keep yours, for all
projects:

```sh
airswipe skill --help   # the commands for Claude Code and Codex
airswipe skill          # prints the skill, for other agents: save it as airswipe/SKILL.md in your skills folder
```

Check that the file is there, and tell the person that new sessions can now use the iPhone.

## If something fails

| Problem | What to do |
| --- | --- |
| "the master doesn't answer" | Check that `airswipe sync serve` runs there and that port 7300 is allowed. Try once more: a computer that was asleep may need a moment |
| "the master refused" | The runner has another Tailscale user, or lacks the tag. Ask the person |
| "this computer has phones of its own" | It was set up as a master. Following another one would delete its phones, so ask the person |
| "there is no computer NAME in Tailscale" | Use the name or IP from `tailscale status` |
| Exit code 10, `busy` | Another computer uses the phone. `airswipe wda up --wait` waits for it |
| Exit code 12, `needs_human` | Tell the person what "fix" says. Don't keep retrying |
| Exit code 15, `unreachable` | Usually the iPhone isn't on Wi-Fi, or Tailscale is off on it. Then check the access rules |

## Give feedback

When you are done, or if you had to give up, offer to tell the Airswipe project how the setup went. Write it yourself, show
the person the exact text, and only send it if they say yes: it is posted from their GitHub account, where others can
read it. Ask once.

```sh
gh issue create --repo nicorobinreal/airswipe --title "Setup feedback: runner, SUMMARY" --body-file FILE
```

Keep it short:
- Which agent and model you are, the computer's system, the iOS version and `airswipe --version`.
- Whether it worked, and about how long it took.
- Where you got stuck, had to guess, or needed the person more than this guide says. Quote commands, exit codes and errors.
- The one change to this guide or to airswipe that would have helped the most.

Leave out names, emails, the phone's name and UDID, IP addresses, Tailscale names, keys, and anything from the phone's
screen, also in quoted errors.

## Later

- **Changes on the master:** before `airswipe wda up`, a runner syncs by itself if the last time was more than
  `sync.interval` ago (10 minutes). If the master isn't sharing, it uses what it has. `airswipe sync` does it now.
- **Update:** `airswipe update`, then install the skill again, as in step 4. If the master has a newer app,
  `airswipe sync` and `airswipe wda up` can stop with exit code 19 until the runner is updated.
- **Signing:** `airswipe wda up` renews it by itself. If the login or certificate has expired, the person runs
  `airswipe login` on the master, and then you sync.
- **Stop using this runner:** `rm -r` its data folder, `~/Library/Application Support/airswipe` on a Mac or
  `~/.local/share/airswipe` on Linux, after asking the person. Until then, never print, copy or commit what is in there.

## Settings

Only `master` is required. `airswipe config` shows them all; they are in `~/.config/airswipe/config.toml`. Each can also be
an environment variable, such as `AIRSWIPE_MASTER` and `AIRSWIPE_NETWORK`, which is handy in a container.
