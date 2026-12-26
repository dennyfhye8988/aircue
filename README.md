<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/readme/hero-dark.svg">
    <img src="docs/readme/hero-light.svg" width="838" alt="Requests, such as “Find me this band on Apple Music”, fly word by word into the Airswipe disk, which then swipes">
  </picture>
</p>

<h1 align="center">Airswipe</h1>

<p align="center">
  Say what you want done on your iPhone.<br>
  Airswipe does it in the apps you already have.
</p>

<p align="center">
  <a href="#features">Features</a> · <a href="#install">Install</a> · <a href="#set-up">Set up</a> · <a href="#faq">FAQ</a>
</p>

| “Find me this band<br>on Apple Music” | “Add these items<br>to my grocery list” | “What plant is this?<br>Remind me to water it” | “Find me the top rated<br>ramen place in Odenplan” |
| :---: | :---: | :---: | :---: |
| <img src="docs/readme/band.webp" width="200" alt="Airswipe looks at a record through the camera, finds Lordi in Apple Music and plays the top song"> | <img src="docs/readme/groceries.webp" width="200" alt="Airswipe looks at groceries through the camera and adds them to a list in Reminders"> | <img src="docs/readme/plant.webp" width="200" alt="Airswipe looks at a plant through the camera and adds a weekly reminder"> | <img src="docs/readme/ramen.webp" width="200" alt="Airswipe finds a ramen place in Google Maps and sends a message about it"> |

<p align="center"><sub>Real recordings. The first three play at 2× speed, the ramen one at 4×.</sub></p>

## Features

- **Uses the apps you have.** It reads the screen, taps, swipes and types, so there is nothing to connect.
- **Keeps listening.** Add something or change your mind while it works in another app.
- **Sees what you see.** Ask about something in front of you, and it looks through the camera.
- **Asks first.** It is made to ask you before it sends, buys or deletes something.
- **Runs on the AI you choose.** Sign in with ChatGPT or Claude Code, or use a key from OpenAI or Anthropic.
- **Works for your agents too.** With the `airswipe` command, an agent on your computer can see and use the phone.
- **Stays up to date.** Grok Bot, Hermes or any personal agent that supports Tailscale can renew and update it for you.

## Install

Paste this into Claude Code, Codex or another agent that can use your terminal:

```
install github.com/nicorobinreal/airswipe
```

It does the work, and asks you to:

1. Sign in to Apple. A free account works.
2. Connect your iPhone with a cable and unlock it.
3. Turn on Developer Mode and trust Airswipe in Settings.

> [!NOTE]
> You need an iPhone with iOS 26.4 or later, and a Mac with Apple silicon or a Linux computer. With a free Apple
> account, the app has to be renewed every 7 days.

<details>
<summary><b>Install it yourself</b></summary>

This needs GitHub's [`gh`](https://cli.github.com) tool, signed in.

```sh
gh api repos/nicorobinreal/airswipe/contents/install.sh \
  -H "Accept: application/vnd.github.raw" | sh

airswipe login            # sign in to Apple
airswipe device onboard   # set up the iPhone on the cable
```

Each step says what to do on the phone, and it continues when you have done it.

</details>

## Set up

1. Open Airswipe on the iPhone and sign in with ChatGPT, Claude Code or an API key. Claude Code needs iOS 27.
2. In Airswipe's settings, tap **Add the shortcut**.
3. In the iPhone's Settings, choose that shortcut for the **Action Button**.

Then press the Action button and say what you want. Say "stop" to end a task.

### Let your agent use the phone

With [Tailscale](https://tailscale.com) on both, your computer can use the phone without the cable:

```sh
airswipe device onboard --remote     # once, with the cable
airswipe wda up                      # connect
airswipe wda screenshot screen.png   # see the screen
airswipe wda down                    # release the phone
airswipe skill                       # a skill that tells agents how
```

## FAQ

<details open>
<summary><b>What does the AI get to see?</b></summary>

What you ask, and what is on the screen while it works. That goes to the provider you signed in with. Your speech
becomes text on the phone. The camera is only used when you ask about something in front of you.

</details>

<details>
<summary><b>Can it buy or send something by mistake?</b></summary>

It is made to ask you before it taps something that sends, buys or deletes, and it is told never to type passwords or
payment details. It is still an AI and can get things wrong, so keep an eye on it with things that matter.

</details>

<details>
<summary><b>Does it need a jailbreak?</b></summary>

No. Airswipe is installed as a developer app, signed with your own Apple account. That is why you turn on Developer
Mode.

</details>

<details>
<summary><b>Why do I have to renew it every 7 days?</b></summary>

That is Apple's limit for apps signed with a free account. Run `airswipe install` to renew it, over the cable or
Tailscale.

Or let a personal agent, such as Grok Bot or Hermes, renew and update it on a schedule. Ask it to follow the
[guide for more computers](docs/guides/runner.md). It gets full access to the iPhone and your Apple login, so only use
one that you trust with those.

</details>

<details>
<summary><b>Which iPhones does it work on?</b></summary>

Those with iOS 26.4 or later. It is tested on an iPhone 15 Pro. Without an Action button, open the app or ask Siri to run
the shortcut.

</details>

<details>
<summary><b>What does it cost to use?</b></summary>

There is no Airswipe account. Tasks use the ChatGPT or Claude plan you sign in with and count towards its limits, or are
billed to your API key.

</details>

<details>
<summary><b>Do I need Tailscale?</b></summary>

Only if a computer or a personal agent should use the phone without the cable. The app on the phone works without it.

</details>

## More

- [Set up a computer](docs/guides/master.md) and [add more computers](docs/guides/runner.md), written for agents
- [Build it from source](cli/README.md)
- [How it works](airswipe.md)

<sub>Airswipe is not affiliated with Apple. Siri and iPhone are trademarks of Apple Inc.</sub>
