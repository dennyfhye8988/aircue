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
- **Only write when they have something to do or decide.** Don't report checks, or steps that need nothing from them.
- **At a milestone, start with the result in bold, then a short numbered list of what is next.** The messages below are
  examples of that: keep to their length, and answer more only if they ask.

Once airswipe is installed, send a message like this, without the steps that are already done:

> Airswipe is installed on this computer. These steps are left:
>
> 1. Sign in to Apple
> 2. Connect the iPhone and turn on Developer Mode
> 3. Trust the app in the iPhone's Settings
>
> For the first one, I'll open a window where you type your Apple email, your password and the code that Apple sends. A
> free account works. Shall I open it?

## Before you start

The computer is a Mac with Apple silicon, or Linux on arm64 or x64. Check what is missing, and install it:

| Needed | Check | If missing |
| --- | --- | --- |
| airswipe | `airswipe --version` | See "Install airswipe" |
| Tailscale, only for remote access (step 5) | `tailscale status` | https://tailscale.com/download; the person signs in |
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

## 2. Set up the iPhone

Set up only the app first, and offer remote access when it works (step 5). If the person already asked for remote access,
still do this first.

```sh
airswipe device onboard --name iphone
```

Run it in the background and follow its output on stderr. Only lines that start with `→` are for the person: pass them on
word for word, and nothing about the other lines. It continues by itself when they have done it, and waits 10 to 15 minutes for each:

1. Connect the cable, unlock the iPhone, tap Trust and enter the passcode.
2. Turn on Developer Mode in Settings. The iPhone restarts; then they unlock it and confirm.
3. Trust the developer of the app in Settings.

If the iPhone's date is wrong, have the person set it to automatic first (Settings > General > Date & Time). When a wrong
date is corrected, the iPhone can stop trusting the computer, and asks again.

If it stops, do what "fix" says and run the same command again. It continues where it stopped.

## 3. Check

Run `airswipe doctor`. If all is well, send a message like this:

> **Airswipe is on your iPhone.** Unplug the cable, open the app and choose the AI it should use.
>
> Next steps:
>
> 1. Add the airswipe skill, so new sessions can renew and update the app
> 2. Set up remote access, to renew and update it without the cable (optional)
>
> The app works until January 4, and then needs renewing. Shall I add the skill?

Use the date from `airswipe status`. With a paid account it is far away; leave it out.

## 4. Add the skill

Without it, your next session won't know about airswipe, not even how to renew the app. Install the skill where you keep
yours, for all projects, also without remote access.

```sh
airswipe skill --help   # the commands for Claude Code and Codex
airswipe skill          # prints the skill, for other agents: save it as airswipe/SKILL.md in your skills folder
```

Check that the file is there. Then offer remote access:

> **The skill is added.** The last step is optional: remote access. With it, I can renew and update the app without the
> cable, also after an iOS update.
>
> It needs Tailscale, a free app, on this computer and the iPhone. This computer then gets a key with full access to the
> iPhone. Do you want to set it up?

Only talk about renewing and updating here: the person wants the app, and more would confuse them. If they ask what full
access means, or want you to use the phone for them, say that you could then also see the screen, tap and type.

If they say no, the setup is done. Say that they can add it later, and by when to connect the cable and ask you to renew.

## 5. Add remote access

Only if the person wants it. Check Tailscale on this computer, and help them to set it up on the iPhone: signed in to the
same Tailscale network, connected, and on Wi-Fi. Then, with the cable connected:

```sh
airswipe device onboard --remote --name iphone
```

It skips what is done already. Then it asks them to unplug the cable and keep the iPhone unlocked, for a test over
Tailscale. iOS may ask for the passcode once more. It gives this computer a pairing key with full access to the phone;
without it, neither this computer nor a runner can control the phone.

```sh
airswipe doctor
airswipe wda up
airswipe wda screenshot screen.png
airswipe wda down
```

If all is well, send a message like this:

> **Remote access works.** I can now renew and update the app without the cable.
>
> Next steps, both optional:
>
> 1. Let me check every day, and renew the app when it is due
> 2. Add airswipe to an agent that runs elsewhere, such as Hermes or Grok Bot, so it doesn't depend on this computer
>
> Which one do you want, if any?

- **The daily check:** see "Renew on a schedule" below.
- **Another agent:** its computer becomes a runner, so go on with step 6. It must be able to run airswipe and Tailscale; see
  `airswipe guide runner`. Before you share anything, tell the person that it gets full access to the iPhone, the Apple
  login and the signing key, and ask whether they trust it with those. This computer is then only needed for the cable, a
  new Apple login, or changes to share.
- One of the two is enough to renew the app.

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
  again, as in step 4.
- **The login or certificate expired:** `airswipe login`, then share again.
- **A runner is lost or no longer trusted:** `airswipe device onboard --remote --new-key`, with the cable, makes the phone
  refuse the old key. Then share again. This doesn't withdraw the Apple login and signing key that the runner has; tell
  the person, who can change the Apple account's password and replace the certificate.
- **Scrolling lags:** `airswipe device fix-lag`.

## Settings

`airswipe config` shows them all. They are in `~/.config/airswipe/config.toml`, and none is required. Don't set `master`
on the master. The phones, keys and login are in `~/Library/Application Support/airswipe` on a Mac and in
`~/.local/share/airswipe` on Linux. Never print, copy or commit what is in there.
