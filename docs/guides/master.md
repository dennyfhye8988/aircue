# Set up the master

For an agent that sets airswipe up for a person. The **master** is the computer that iPhones are set up on, over a
cable. It logs in to Apple and shares its phones with **runners**, the other computers that control them. One computer
is enough: a master can control its phones itself. For the others, see `airswipe guide runner`.

## How to talk to the person

They may not be technical, and only have to do a few things. Do the rest yourself.

- **One step per message.** Say what to do now, in a few short sentences, and wait. Don't explain later steps early.
- **Ask before anything opens or changes** on their computer or phone, such as the window for the Apple login.
- **Keep it plain:** no nested lists, commands, flags or exit codes, unless they ask or must type one.
- When a step is done, say so in a few words, and go on to the next.

Once airswipe is installed, send a message like this, without the steps that are already done:

> Airswipe is installed on this computer. These steps are left:
>
> 1. Sign in to Apple
> 2. Choose whether your computer can use the iPhone remotely
> 3. Connect the iPhone and turn on Developer Mode
> 4. Trust the app in the iPhone's Settings
>
> For the first one, I'll open a window where you type your Apple email, your password and the code that Apple sends. A
> free account works. Shall I open it?

## Before you start

The computer is a Mac with Apple silicon, or Linux on arm64 or x64. Check what is missing, and install it:

| Needed | Check | If missing |
| --- | --- | --- |
| airswipe | `airswipe --version` | See "Install airswipe" |
| Tailscale, only for remote access (step 2) | `tailscale status` | https://tailscale.com/download; the person signs in |
| Only on Linux: usbmuxd | `command -v usbmuxd` or `ls /usr/sbin/usbmuxd` | `sudo apt install usbmuxd` |

To share phones, the master's Tailscale needs its normal network interface, not userspace networking.

The person needs these. Mention each one when its step comes, not all at once:
- An Apple account. A free one works, and a spare one is safest. They type the password themselves; never ask for it.
- An iPhone with iOS 26.4 or later, its passcode, and a cable that carries data.
- Only for remote access: the Tailscale app on the iPhone, signed in to the same Tailscale network and connected. The
  iPhone must be on Wi-Fi.

## Install airswipe

```sh
curl -fsSL https://airswipe.dev/install.sh | sh
```

It goes in `~/.local/bin`. If that isn't in the PATH, the installer says what to add.

## 1. Log in to Apple

This opens a terminal window on their screen. Ask first, as in the message above, and only run it after they say yes:

```sh
airswipe login
```

They type the email, the password and Apple's code there. The command returns when they are done, so run it in the
background and tell them to look for the window.

- **Exit code 12, no window:** ask them to run the command in "fix" in a terminal on this computer. Meanwhile run
  `airswipe login --wait` in the background. It returns when they are done, or with the reason if it failed.
- **The account has a certificate from another computer:** let the person choose. `airswipe login --key FILE` uses that
  certificate, with a `.p12` file from the computer that made it. `airswipe login --new-certificate` makes another one.
- **Never revoke a certificate or answer that question for them.** Apps that were signed with it may stop opening.
- **The account has several teams:** `airswipe config set signing.team TEAM`, then log in again.

## 2. Choose remote access

The app on the iPhone works without it. Explain it and let the person choose, for example:

> Should this computer be able to use your iPhone remotely? Then I, or an agent such as Hermes or Grok Bot, can do these
> without the cable:
>
> - Use the phone for you: see the screen, tap and type
> - Renew the app, which a free Apple account needs every 7 days
> - Update the app
> - Repair it after an iOS update, by installing Apple's developer files again
>
> It needs Tailscale, a free app, on this computer and the iPhone. This computer then gets full access to the phone. You
> can also add it later. Without it, you connect the cable to renew and update the app.

Leave out what doesn't fit, such as the 7 days with a paid account. If they want it, check Tailscale on this computer and
help them to set it up on the iPhone. If the agent runs on another computer, that one becomes a runner after this setup:
read `airswipe guide runner`. Tell them that it also gets the Apple login and the signing key.

## 3. Set up the iPhone

```sh
airswipe device onboard --name iphone            # only the app
airswipe device onboard --remote --name iphone   # with remote access
```

Run it in the background and follow its output on stderr. Lines that start with `→` are for the person: pass them on
word for word. It continues by itself when they have done it, and waits 10 to 15 minutes for each:

1. Connect the cable, unlock the iPhone, tap Trust and enter the passcode.
2. Turn on Developer Mode in Settings. The iPhone restarts; then they unlock it and confirm.
3. Trust the developer of the app in Settings.
4. Only with `--remote`: unplug the cable and keep the iPhone unlocked, for a test over Tailscale. iOS may ask for the
   passcode once more.

If it stops, do what "fix" says and run the same command again. It continues where it stopped.

`--remote` gives this computer a pairing key with full access to the phone; tell the person. Without `--remote` the app
is only installed: neither this computer nor a runner can control the phone. It can be added later.

## 4. Check

Without remote access, `airswipe doctor` is enough: ask the person whether the app opens. With it:

```sh
airswipe doctor
airswipe wda up
airswipe wda screenshot screen.png
airswipe wda down
```

## 5. Add the skill

Without it, your next session won't know that it can use the phone. Install the skill where you keep yours, for all
projects. Skip this if you set the phone up without `--remote`.

```sh
airswipe skill --help   # the commands for Claude Code and Codex
airswipe skill          # prints the skill, for other agents: save it as airswipe/SKILL.md in your skills folder
```

Check that the file is there, and tell the person that new sessions can now use the iPhone.

## 6. Share with runners

Only if another computer should use the phone too.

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

## Later

- **Free Apple accounts** sign for 7 days. `airswipe wda up` and `airswipe install` renew that when 2 days are left, on
  runners too. After more than 7 days without either, run `airswipe install`. Tell the person when that is.
- **Renew on a schedule:** neither happens by itself. With remote access, offer to schedule it, if you can: look at
  `airswipe status` once a day, and run `airswipe install` when 2 days or less are left. The iPhone must be unlocked, on
  Wi-Fi and connected to Tailscale, so choose a time when it is in use, and try again later if it fails.
- **After an iOS update:** `airswipe install`, which also installs Apple's developer disk image if it is gone.
- **Update:** `airswipe update`, on the master and the runners. Then run `airswipe install`, and install the skill
  again, as in step 5.
- **The login or certificate expired:** `airswipe login`, then share again.
- **A runner is lost or no longer trusted:** `airswipe device onboard --remote --new-key`, with the cable, makes the phone
  refuse the old key. Then share again. This doesn't withdraw the Apple login and signing key that the runner has; tell
  the person, who can change the Apple account's password and replace the certificate.
- **Scrolling lags:** `airswipe device fix-lag`.

## Settings

`airswipe config` shows them all. They are in `~/.config/airswipe/config.toml`, and none is required. Don't set `master`
on the master. The phones, keys and login are in `~/Library/Application Support/airswipe` on a Mac and in
`~/.local/share/airswipe` on Linux. Never print, copy or commit what is in there.
