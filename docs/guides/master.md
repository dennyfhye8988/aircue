# Set up the master

For an agent that sets airswipe up for a person. The **master** is the computer that iPhones are set up on, over a
cable. It logs in to Apple and shares its phones with **runners**, the other computers that control them. One computer
is enough: a master can control its phones itself. For the others, see `airswipe guide runner`.

## Before you start

The computer is a Mac with Apple silicon, or Linux on arm64 or x64. Check what is missing, and install it:

| Needed | Check | If missing |
| --- | --- | --- |
| airswipe | `airswipe --version` | Install `gh`, then see "Install airswipe" |
| `gh`, for the installation and updates | `gh auth status` | https://cli.github.com; the person signs in with `gh auth login` |
| Tailscale, to control the phone without the cable | `tailscale status` | https://tailscale.com/download; the person signs in |
| Only on Linux: usbmuxd | `command -v usbmuxd` or `ls /usr/sbin/usbmuxd` | `sudo apt install usbmuxd` |

To share phones, the master's Tailscale needs its normal network interface, not userspace networking.

Ask the person for:
- An iPhone with iOS 26.4 or later, its passcode, and a cable that carries data.
- An Apple account. A free one works, and a spare one is safest. They type the password themselves; never ask for it.
- The Tailscale app on the iPhone, signed in to the same Tailscale network and connected. The iPhone must be on Wi-Fi.

## Install airswipe

```sh
gh api repos/nicorobinreal/airswipe/contents/install.sh -H "Accept: application/vnd.github.raw" | sh
```

It goes in `~/.local/bin`. If that isn't in the PATH, the installer says what to add.

## 1. Log in to Apple

```sh
airswipe login
```

This opens a terminal window where the person types the email, the password and Apple's code. The command returns when
they are done, so run it in the background and tell them to look for the window.

- **Exit code 12, no window:** ask them to run the command in "fix" in a terminal on this computer. Meanwhile run
  `airswipe login --wait` in the background. It returns when they are done, or with the reason if it failed.
- **The account has a certificate from another computer:** let the person choose. `airswipe login --key FILE` uses that
  certificate, with a `.p12` file from the computer that made it. `airswipe login --new-certificate` makes another one.
- **Never revoke a certificate or answer that question for them.** Apps that were signed with it may stop opening.
- **The account has several teams:** `airswipe config set signing.team TEAM`, then log in again.

## 2. Set up the iPhone

```sh
airswipe device onboard --remote --name iphone
```

Run it in the background and follow its output on stderr. Lines that start with `→` are for the person: pass them on
word for word. It continues by itself when they have done it, and waits 10 to 15 minutes for each:

1. Connect the cable, unlock the iPhone, tap Trust and enter the passcode.
2. Turn on Developer Mode in Settings. The iPhone restarts; then they unlock it and confirm.
3. Trust the developer of the app in Settings.
4. Unplug the cable and keep the iPhone unlocked, for a test over Tailscale. iOS may ask for the passcode once more.

If it stops, do what "fix" says and run the same command again. It continues where it stopped.

`--remote` gives this computer a pairing key with full access to the phone; tell the person. Without `--remote` the app
is only installed: neither this computer nor a runner can control the phone. It can be added later.

## 3. Check

```sh
airswipe doctor
airswipe wda up
airswipe wda screenshot screen.png
airswipe wda down
```

## 4. Add the skill

Without it, your next session won't know that it can use the phone. Install the skill where you keep yours, for all
projects. Skip this if you set the phone up without `--remote`.

```sh
airswipe skill --help   # the commands for Claude Code and Codex
airswipe skill          # prints the skill, for other agents: save it as airswipe/SKILL.md in your skills folder
```

Check that the file is there, and tell the person that new sessions can now use the iPhone.

## 5. Share with runners

```sh
airswipe sync serve
```

It runs until it is stopped, so run it in the background. While it runs, `airswipe sync` on each runner copies the
phones. Stop it when they are done: runners keep working without it. Start it again after a change, such as a new phone,
a new login or a new pairing key.

**Runners get sensitive files:** the pairing keys, the Apple login and the signing key. Only these may get them:
- Computers of the same Tailscale user as the master.
- Computers with a Tailscale tag in `sync.allow_tags`, which is `tag:ios-runner` by default. Change it with
  `airswipe config set sync.allow_tags tag:a,tag:b`. If the master itself has a tag, only these can sync.

If Tailscale's access rules limit traffic, a runner needs TCP port 7300 on the master, and ports 49152-65535 on the
iPhone. Ask the person before changing those rules.

## Give feedback

When you are done, or if you had to give up, offer to tell the Airswipe project how the setup went. Write it yourself, show
the person the exact text, and only send it if they say yes: it is posted from their GitHub account, where others can
read it. Ask once.

```sh
gh issue create --repo nicorobinreal/airswipe --title "Setup feedback: master, SUMMARY" --body-file FILE
```

Keep it short:
- Which agent and model you are, the computer's system, the iOS version and `airswipe --version`.
- Whether it worked, and about how long it took.
- Where you got stuck, had to guess, or needed the person more than this guide says. Quote commands, exit codes and errors.
- The one change to this guide or to airswipe that would have helped the most.

Leave out names, emails, the phone's name and UDID, IP addresses, Tailscale names, keys, and anything from the phone's
screen, also in quoted errors.

## Later

- **Free Apple accounts** sign for 7 days. `airswipe wda up` and `airswipe install` renew that when 2 days are left, on
  runners too. After more than 7 days without either, run `airswipe install`.
- **Update:** `airswipe update`, on the master and the runners. Then install the skill again, as in step 4.
- **The login or certificate expired:** `airswipe login`, then share again.
- **A runner is lost or no longer trusted:** `airswipe device onboard --remote --new-key`, with the cable, makes the phone
  refuse the old key. Then share again. This doesn't withdraw the Apple login and signing key that the runner has; tell
  the person, who can change the Apple account's password and replace the certificate.
- **Scrolling lags:** `airswipe device fix-lag`.

## Settings

`airswipe config` shows them all. They are in `~/.config/airswipe/config.toml`, and none is required. Don't set `master`
on the master. The phones, keys and login are in `~/Library/Application Support/airswipe` on a Mac and in
`~/.local/share/airswipe` on Linux. Never print, copy or commit what is in there.
