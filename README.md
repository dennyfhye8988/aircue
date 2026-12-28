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
  <a href="#features">Features</a> · <a href="#install">Install</a> · <a href="#app-set-up">App set up</a> · <a href="#faq">FAQ</a>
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
- **Stays up to date.** [Grok Bot](https://docs.grok.com/grok-bot/overview), [Hermes](https://hermesagent.com/) or any personal agent that supports Tailscale can renew and update it for you.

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

## Manual installation

```sh
curl -fsSL https://aircue.dev/install.sh | sh

aircue login            # sign in to Apple
aircue device onboard   # set up the iPhone on the cable
```

Each step says what to do on the phone, and it continues when you have done it.

<details>
<summary><b>All commands</b></summary>

| Set up | |
| --- | --- |
| `aircue login` | Log in to Apple, to sign the app. A free account works |
| `aircue device onboard` | Set up the iPhone on the cable: log in to Apple if needed, and install the app |
| `aircue device onboard --remote` | Also control the iPhone from this computer, over Tailscale |
| `aircue install` | Sign the app and install it on the iPhone, over the cable or Tailscale. Also renews it |
| `aircue device remove PHONE` | Forget a phone |
| `aircue config` | Show the settings. Change them with `aircue config set KEY VALUE` and `aircue config unset KEY` |

| Check and fix | |
| --- | --- |
| `aircue status` | Show the phones, whether they are in use, and the last error |
| `aircue doctor` | Check everything, with a fix for each problem |
| `aircue logs` | Show the log of the background service |
| `aircue update` | Install the newest release of the command. Then run `aircue install` to update the app |
| `aircue device fix-lag` | Make scrolling smooth again if the iPhone feels slow after much use |

| Use the phone from a computer | |
| --- | --- |
| `aircue wda up` | Connect to the phone and start controlling it |
| `aircue wda screenshot FILE` | Save the screen as a PNG image |
| `aircue wda request METHOD PATH [JSON]` | Send a request, such as a tap or typing, and print the answer |
| `aircue wda forward` | Open a local port for WebDriver libraries |
| `aircue wda down` | Release the phone. Always do this when done |

| Agents and other computers | |
| --- | --- |
| `aircue skill` | Print the skill that tells agents how to use Aircue |
| `aircue guide master` | Print how to set up the computer that iPhones are connected to |
| `aircue guide runner` | Print how to set up another computer that controls them |
| `aircue sync serve` | Share this computer's phones with your other computers |
| `aircue sync` | Get the phones from the computer that shares them |

With several phones, add `--phone NAME`. `aircue COMMAND --help` shows the options and details of a command.

</details>

## App set up

1. Open Aircue on the iPhone and sign in with ChatGPT, Claude Code or an API key. Claude Code needs iOS 27.
2. Tap the microphone and say what you want. Say "stop" to end a task.

**Optional:** to start talking from any app, tap **Add the shortcut** in Aircue's settings. Then choose that shortcut for
the **Action Button** in the iPhone's Settings, if your iPhone has one.

In the app's settings you can change the AI account, the model and how much it thinks, the language, the vocabulary,
the microphone sounds, and whether Aircue starts listening when it opens.

## Remote updates and renewals

A personal agent such as [Hermes](https://hermesagent.com/) or [Grok Bot](https://docs.grok.com/grok-bot/overview) can update Aircue and renew it before it expires, without the cable. Its
computer and the iPhone need to be on the same [Tailscale](https://tailscale.com) network.

1. On the computer where you installed Aircue, with the iPhone on the cable, turn on remote access and share the phone:

   ```sh
   aircue device onboard --remote
   aircue sync serve   # keep it running until step 2 is done
   ```

2. Ask your agent to install Aircue from `aircue.dev` on its own computer and follow `aircue guide runner`.
3. Ask it to check `aircue status` once a day, and do this when needed:

   ```sh
   aircue install                    # renew, when 2 days or less are left
   aircue update && aircue install   # update to the newest version
   ```

The iPhone must be unlocked, on Wi-Fi and connected to Tailscale while it is renewed or updated.

> [!IMPORTANT]
> The agent's computer gets full access to the iPhone, your Apple login and the signing key. Only use one you trust.

More in the [guide for the agent's computer](docs/guides/runner.md).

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
<summary><b>Why do I see “Automation Running” when I use the app?</b></summary>

iOS shows that text while an XCTest app runs. XCTest is Apple's framework for testing apps, and its UI tests can read the
screen, tap, swipe and type in other apps. Normal iPhone apps can't do that, so Aircue runs as an XCTest app. It can't
hide the text, but saying "stop" closes Aircue, and the text goes away with it.

</details>

<details>
<summary><b>Why do I have to renew it every 7 days?</b></summary>

That is Apple's limit for apps signed with a free account, but a personal agent you trust, such as [Hermes](https://hermesagent.com/) or [Grok Bot](https://docs.grok.com/grok-bot/overview), can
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
