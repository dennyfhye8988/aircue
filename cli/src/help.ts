import { source as wda } from "./signing.ts";
import { version } from "./version.ts";

const release = version.includes("dev") ? "" : ` -- --branch v${version}`;

/** Enough for normal use, also by agents. Each command's own help has its options and details. */
export const main = `airswipe ${version}: control an iPhone over Tailscale

Use the phone
  airswipe wda up                   Connect and start WDA (the airswipe app)
  airswipe wda screenshot FILE      Save the screen as a PNG image
  airswipe wda request METHOD PATH [JSON]
                                    Send a request to WDA and print the answer
  airswipe wda forward              Open a local http:// port for WebDriver libraries
  airswipe wda down                 Stop WDA and release the phone. Always do this when done

Example
  airswipe wda up
  airswipe wda screenshot screen.png
  airswipe wda request GET /source                           # what is on screen, as XML
  airswipe wda request POST /session '{"capabilities":{}}'   # returns the sessionId, here ID
  airswipe wda request POST /session/ID/wda/tap '{"x":100,"y":200}'
  airswipe wda request POST /session/ID/wda/keys '{"value":["hello"]}'
  airswipe wda down

Direct access
  \`airswipe wda up --json\` returns "socket" and "base_path" (/d/UDID):
  curl --unix-socket SOCKET http://airswipe/d/UDID/status
  Video: /d/UDID/mjpeg. The phone is released after 10 minutes without requests.

Check and fix
  airswipe status                   Phones, whether they are in use, last error
  airswipe doctor                   Check everything, with a fix for each problem
  airswipe logs                     Log of the background service
  airswipe update                   Install the newest release

Set up
  airswipe login                    Log in to Apple, to sign the app. A free account works
  airswipe install                  Sign the app and install it on the iPhone, over the cable or Tailscale
  airswipe device onboard           Install the apps on the iPhone on the cable (Mac with Xcode)
  airswipe device onboard --remote  Also control it from this computer, over Tailscale
  airswipe device remove PHONE      Forget a phone
  airswipe signing renew            Build and sign the phone apps again (Mac with Xcode)
  airswipe sync serve               Share this Mac's phones with your other computers
  airswipe sync                     Get the phones from the master Mac
  airswipe config                   Show the settings; also config get, set and unset
  airswipe skill                    Print the skill that tells agents how to use airswipe

With several phones, add --phone NAME.
Every command accepts --json. Errors include a "fix".
Options and details: airswipe COMMAND --help

Source code, for debugging (private, needs gh):
  gh repo clone nicorobinreal/airswipe${release}
  WDA's API, which the airswipe app answers: ${wda}
`;

const up = `  --wait        Wait while another computer uses the phone
  --return      Go back afterwards to the app that is open now. Takes a second or two longer`;
const upCodes = `Exit codes
  10 busy           Another computer uses the phone. Use --wait
  12 needs_human    Ask the person to do what "fix" says; don't keep retrying
  15 unreachable    Check the phone's Wi-Fi and Tailscale, for example with airswipe doctor`;
const phone = "  --phone NAME  An alias, a UDID or the start of one. Not needed if there is only one";

export const commands: Record<string, string> = {
  login: `airswipe login: log in to an Apple account, which signs the airswipe app. A free account works.

Asks for the email, the password and the code that Apple sends. The password isn't saved; the login lasts about a
year. Makes a signing certificate if the account has none, and never revokes one. Needs a person at a terminal.
Run it again when the login or the certificate has expired.

Settings: signing.team, for an account with several teams; signing.anisette_url, for another anisette server

--json returns {"team", "name"}`,

  install: `airswipe install [PHONE]: sign the airswipe app and install it, over the cable if the phone is on it, or else over
Tailscale. A new phone on the cable is added. Needs \`airswipe login\` once.

  --new-profile  Get a new profile from Apple even if the old one is fine
${phone}

Free accounts have profiles of 7 days. This and \`airswipe wda up\` get a new one when 2 days are left. Without either
of them the app stops opening after 7 days, until you run one again.

Exit codes
  12 needs_human       Ask the person to do what "fix" says; don't keep retrying
  17 not_configured    Run airswipe login
  19 version_mismatch  The phone has a newer app: run airswipe update`,

  "wda up": `airswipe wda up: connect to the phone and start WDA. Does nothing if it is already up.

${up}
${phone}

--json returns {"udid", "state", "socket", "base_path"}. Progress goes to stderr.

${upCodes}`,

  "wda screenshot": `airswipe wda screenshot FILE: save the screen as a PNG image. Needs airswipe wda up first.

${phone}

--json returns {"file", "bytes"}
The image is in pixels, but taps use points: see airswipe wda request --help`,

  "wda request": `airswipe wda request METHOD PATH [JSON]: send a request to WDA and print the "value" of its answer.
Needs airswipe wda up first.

${phone}

Without a session
  GET  /source                           The screen as XML, with coordinates
  GET  /wda/accessibleSource             Shorter and faster, but without coordinates
  GET  /wda/activeAppInfo                The app in front
  GET  /wda/screen                       Size in points, and scale (pixels per point)
  POST /wda/homescreen
  POST /session                          {"capabilities":{}}, returns the sessionId

With a session, under /session/ID
  POST /wda/apps/launch                  {"bundleId":"com.apple.Preferences"}
  POST /wda/tap                          {"x":100,"y":200}
  POST /wda/swipe                        {"direction":"up"}
  POST /wda/keys                         {"value":["hello"]}, into the focused field
  POST /element                          {"using":"accessibility id","value":"General"},
                                         returns the element's ID as "ELEMENT"
  POST /element/ELEMENT/click            {}
  POST /element/ELEMENT/value            {"text":"hello"}
  POST /element/ELEMENT/clear            {}

Coordinates are in points: divide the pixels of a screenshot by the scale.

Exit codes
   1 error          WDA refused the request; the message says why
  11 not_up         Run airswipe wda up
  12 needs_human    Ask the person to do what "fix" says; don't keep retrying
  18 lost           Run airswipe wda up and start a new session
  21 blocked        The owner blocked this app. Don't work around it

All endpoints: ${wda}`,

  "wda forward": `airswipe wda forward: start WDA and open a port on localhost for WebDriver libraries, until Ctrl-C.
Other users and programs on this computer can use the port too.

  --listen 127.0.0.1:PORT   Default: a free port
  --detach      Return at once; the port stays open until the phone is released
${up}
${phone}

--json returns {"udid", "url", "mjpeg_url"}

${upCodes}`,

  "wda down": `airswipe wda down: stop WDA and release the phone. Returns to the owner's app
if airswipe wda up had --return.
Also stops a start in progress.

${phone}`,

  status: `airswipe status: the phones, whether they are in use, and the last error.

${phone}`,

  doctor: `airswipe doctor: check Tailscale, the connection, the phone, WDA and updates. Changes nothing.
Exits with 1 if a check fails.

${phone}

--json returns {"udid", "ok", "checks": [{"name", "status": "ok"|"warn"|"fail", "detail", "fix"}]}`,

  logs: `airswipe logs: the log of the background service. With --json, one JSON object per line.

  -n, --lines N Number of lines, 200 by default
${phone}`,

  update: `airswipe update: install the newest release over this one. Refused while a phone is in use.
Needs GitHub's gh tool, logged in to an account with access.`,

  "device onboard": `airswipe device onboard: install the airswipe app and its companion on the iPhone on the cable.
Needs a Mac with Xcode, iOS 26.4 or later and a person at the phone. Run it again to continue after a problem, or to
update the apps on a phone without remote access.

  --name NAME   Alias for the phone
  --remote      Also let this computer control the phone over Tailscale, and test that without the
                cable. Can be added later. Without it, remote access that is already on stays on
  --new-key     With --remote: replace the pairing key; copies of the old one stop working
  --allow-account-changes
                Let Xcode change the Apple account if it must: register the phone, renew profiles or
                create a certificate. It never revokes certificates`,

  "device remove": `airswipe device remove PHONE: forget a phone on this computer. Copies of its pairing key on other
computers still work; to end those, first run
airswipe device onboard --remote --new-key.`,

  "signing renew": `airswipe signing renew: build and sign the airswipe app and its companion with Xcode, for all
phones. The next airswipe wda up installs them; phones without remote access get them on the cable,
with airswipe device onboard. Other computers get it with airswipe sync.

  --allow-account-changes
                Let Xcode change the Apple account if it must: register phones, renew profiles or
                create a certificate. It never revokes certificates`,

  "sync serve": `airswipe sync serve: on the master, share its phones over Tailscale until Ctrl-C. Your own
Tailscale user's computers, and those with a tag in sync.allow_tags, can get the pairing keys.`,

  sync: `airswipe sync: on a follower, get the phones, pairing keys and signed apps from the master, where
airswipe sync serve must be running. First: airswipe config set master NAME`,

  skill: `airswipe skill: print the skill that tells agents how to use airswipe.

For example, install the skill to Claude Code:
  mkdir -p ~/.claude/skills/airswipe
  airswipe skill > ~/.claude/skills/airswipe/SKILL.md

Or to Codex:
  mkdir -p ~/.agents/skills/airswipe
  airswipe skill > ~/.agents/skills/airswipe/SKILL.md

Run the same commands again after an update.`,

  config: `airswipe config: show all settings.

  airswipe config get KEY
  airswipe config set KEY VALUE
  airswipe config unset KEY`,
};
for (const c of ["get", "set", "unset"]) commands[`config ${c}`] = commands.config!;
