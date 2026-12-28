<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/readme/hero-dark.svg">
    <img src="docs/readme/hero-light.svg" width="838" alt="Requests, such as “Find me this band on Apple Music”, fly word by word into the Aircue disk, which then swipes">
  </picture>
</p>

<h1 align="center">Aircue</h1>

<p align="center">
  Say what you want done on your iPhone.<br>
  Aircue does it in the apps you already have.
</p>

<p align="center">
  <a href="#features">Features</a> · <a href="#install">Install</a> · <a href="#set-up">Set up</a> · <a href="#faq">FAQ</a>
</p>

| “Find me this band<br>on Apple Music” | “Add these items<br>to my grocery list” | “What plant is this?<br>Remind me to water it” | “Find me the top rated<br>ramen place in Odenplan” |
| :---: | :---: | :---: | :---: |
| <img src="docs/readme/band.webp" width="200" alt="Aircue looks at a record through the camera, finds Lordi in Apple Music and plays the top song"> | <img src="docs/readme/groceries.webp" width="200" alt="Aircue looks at groceries through the camera and adds them to a list in Reminders"> | <img src="docs/readme/plant.webp" width="200" alt="Aircue looks at a plant through the camera and adds a weekly reminder"> | <img src="docs/readme/ramen.webp" width="200" alt="Aircue finds a ramen place in Google Maps and sends a message about it"> |

<p align="center"><sub>Real recordings. The first three play at 2× speed, the ramen one at 4×.</sub></p>

## Features

- **Uses the apps you have.** It reads the screen, taps, swipes and types, so there is nothing to connect.
- **Keeps listening.** Add something or change your mind while it works in another app.
- **Sees what you see.** Ask about something in front of you, and it looks through the camera.
- **Asks first.** It is made to ask you before it sends, buys or deletes something.
- **Runs on the AI you choose.** Sign in with ChatGPT or Claude Code, or use a key from OpenAI or Anthropic.
- **Works for your agents too.** With the `aircue` command, an agent on your computer can see and use the phone.
- **Stays up to date.** Grok Bot, Hermes or any personal agent that supports Tailscale can renew and update it for you.

## Install

Paste this into Claude Code, Codex or another agent that can use your terminal:

```
install aircue.dev
```

It does the work, and asks you to:

1. Sign in to Apple. A free account works.
2. Connect your iPhone with a cable and unlock it.
3. Turn on Developer Mode and trust Aircue in Settings.

> [!NOTE]
> You need an iPhone with iOS 26.4 or later, and a Mac with Apple silicon or a Linux computer. With a free Apple
> account, the app has to be renewed every 7 days.

<details>
<summary><b>Install it yourself</b></summary>

```sh
curl -fsSL https://aircue.dev/install.sh | sh

aircue login            # sign in to Apple
aircue device onboard   # set up the iPhone on the cable
```

Each step says what to do on the phone, and it continues when you have done it.

</details>

## Set up

1. Open Aircue on the iPhone and sign in with ChatGPT, Claude Code or an API key. Claude Code needs iOS 27.
2. In Aircue's settings, tap **Add the shortcut**.
3. In the iPhone's Settings, choose that shortcut for the **Action Button**.

Then press the Action button and say what you want. Say "stop" to end a task.

### Let your agent use the phone

With [Tailscale](https://tailscale.com) on both, your computer can use the phone without the cable:

```sh
aircue device onboard --remote     # once, with the cable
aircue wda up                      # connect
aircue wda screenshot screen.png   # see the screen
aircue wda down                    # release the phone
aircue skill                       # a skill that tells agents how
```

## FAQ

<details>
<summary><b>Wasn't this called Airswipe?</b></summary>

Yes, up to version 0.4.4. Run `airswipe update` to get Aircue, then `aircue install` for the app. Your phones, settings and
sign-ins stay, and the old command and shortcut still work.

</details>

<details open>
<summary><b>What does the AI get to see?</b></summary>

What you ask, and what is on the screen while it works. That goes to the provider you signed in with. Apple's
local speech-to-text model turns your speech into text, so the audio never leaves the phone. The camera is only used when you ask about something in front of you.

</details>

<details>
<summary><b>Does it need a jailbreak?</b></summary>

No. Aircue is installed as a developer app, signed with your own Apple account. That is why you turn on Developer
Mode.

</details>

<details>
<summary><b>Why do I have to renew it every 7 days?</b></summary>

That is Apple's limit for apps signed with a free account, but a personal agent you trust, such as Hermes or Grok Bot, can
[renew it for you](docs/guides/runner.md) over Tailscale.

</details>

<details>
<summary><b>Which iPhones does it work on?</b></summary>

Those with iOS 26.4 or later. Claude Code needs iOS 27.

</details>

<details>
<summary><b>What does it cost to use?</b></summary>

There is no Aircue account. Tasks use the ChatGPT or Claude plan you sign in with and count towards its limits, or are
billed to your API key.

</details>

<details>
<summary><b>Do I need Tailscale?</b></summary>

Only if a computer or a personal agent should use the phone without the cable. The app on the phone works without it.

</details>

## Contributing

Contributions are welcome. [Open an issue](https://github.com/nicorobinreal/aircue/issues) or send a pull request.

Did an agent set up Aircue for you? Ask it to open an issue about how it went, with what was slow, unclear or failed.

## More

- [Set up a computer](docs/guides/master.md) and [add more computers](docs/guides/runner.md), written for agents
- [Build it from source](cli/README.md)
- [How it works](aircue.md)

<sub>[Apache License 2.0](LICENSE), with some parts under [their own](app/NOTICE). Aircue is not affiliated with Apple, OpenAI or Anthropic. Siri and iPhone are trademarks of Apple Inc.</sub>
