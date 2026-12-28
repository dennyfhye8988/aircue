import * as apple from "./apple.ts";
import { busy, during } from "./busy.ts";
import { call, wda, type Phone } from "./daemon.ts";
import { CliError, fail } from "./errors.ts";

export interface UsbPhone {
  udid: string;
  name?: string;
  ios?: string;
  trusted: boolean;
  locked: boolean;
  developer_mode: boolean;
}

export interface Options {
  name?: string;
  /** Also let this computer control the phone over Tailscale. */
  remote: boolean;
  /** Replace the pairing key, so that all copies of the old one stop working. */
  newKey: boolean;
  up: (p: Phone) => Promise<void>;
  install: (p: Phone) => Promise<void>;
  note: (s: string) => void;
}

/** Waits for a person. Says what to do once, and again when that changes. doing is shown until there is something to do. */
async function waitFor<T>(note: (s: string) => void, doing: string, minutes: number, look: () => Promise<{ done: T } | { ask: string }>, pause = 1000, again = "airswipe device onboard"): Promise<T> {
  let asked = "";
  let stop = busy(doing);
  try {
    for (const end = Date.now() + minutes * 60_000; ; await Bun.sleep(pause)) {
      const r = await look();
      if ("done" in r) return r.done;
      if (r.ask !== asked) {
        stop();
        note("\n→ " + (asked = r.ask));
        stop = busy("waiting for you; this continues by itself");
      }
      if (Date.now() > end) throw fail("needs_human", "nobody did this in time: " + asked, `run \`${again}\` again; it continues where it stopped`);
    }
  } finally {
    stop();
  }
}

/** What a person has to do, if that is what went wrong. */
const askFor = (e: unknown) => (e instanceof CliError && e.failure.code === "needs_human" ? `${e.failure.message}: ${e.failure.fix}` : undefined);

const askConnect = "Connect the iPhone to this computer with a cable, and unlock it.";
const askTrust = "On the iPhone, tap Trust and enter the passcode. If it doesn't ask, unplug the cable and plug it in again.";

/** What a person has to do if the cable was the problem: it came out, or the phone stopped trusting this computer. */
async function askForCable(udid: string, e: unknown): Promise<string | undefined> {
  if (!(e instanceof CliError) || !["tunnel_failed", "unreachable"].includes(e.failure.code)) return undefined;
  try {
    const usb = (await call<UsbPhone[]>("GET", "/v1/usb")).find((p) => p.udid === udid);
    if (usb) return usb.trusted ? undefined : askTrust;
    return (await call<Phone>("GET", `/v1/devices/${udid}`)).remote ? undefined : askConnect;
  } catch {
    return undefined; // the first error says more
  }
}

/** Opens the airswipe app. The first time, iOS refuses until a person trusts the developer; this waits for that. */
export async function openApp(udid: string, note: (s: string) => void, again: string): Promise<void> {
  await waitFor(
    note,
    "opening the airswipe app",
    10,
    async () => {
      try {
        await call("POST", `/v1/devices/${udid}/open`);
        return { done: true };
      } catch (e) {
        const ask = askFor(e) ?? (await askForCable(udid, e));
        if (!ask) throw e;
        return { ask };
      }
    },
    2000,
    again,
  );
}

/**
 * Sets up the phone on the cable. Every step first looks at whether it is already done, so
 * running it again continues after a failure. Remote access comes last, and only if asked for.
 */
export async function onboard(o: Options): Promise<Phone> {
  const { note } = o;
  const onCable = () => call<UsbPhone[]>("GET", "/v1/usb");
  await onCable(); // on a runner, or without usbmuxd, this fails before anything is asked
  if (!apple.loggedIn()) await apple.login(note);

  const usb = await waitFor<UsbPhone>(note, "looking for the iPhone", 10, async () => {
    const all = await onCable();
    if (all.length > 1) throw fail("usage", "several phones are on the cable", "leave only the one to set up");
    const p = all[0];
    if (!p) return { ask: askConnect };
    if (!p.trusted) return { ask: askTrust };
    if (p.locked) return { ask: "Unlock the iPhone." };
    return { done: p };
  });
  note(`  found ${usb.name}, iOS ${usb.ios}`);
  const [major = 0, minor = 0] = (usb.ios ?? "").split(".").map(Number);
  if (major < 26 || (major === 26 && minor < 4)) throw fail("error", `iOS ${usb.ios} is too old`, "update the iPhone to iOS 26.4 or later");
  const usbPath = `/v1/usb/${usb.udid}`;

  if (!usb.developer_mode) {
    await call("POST", `${usbPath}/developer-mode`);
    await waitFor(note, "checking Developer Mode", 15, async () => {
      const p = (await onCable()).find((p) => p.udid === usb.udid);
      if (p?.trusted && p.developer_mode && !p.locked) return { done: true };
      return { ask: "On the iPhone, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts; then unlock it and confirm." };
    });
  }
  note("  Developer Mode is on");

  const known = (await call<Phone[]>("GET", "/v1/devices")).find((p) => p.udid === usb.udid);
  const alias = o.name ?? known?.alias ?? (await freeName());
  await call("POST", `${usbPath}/save?${new URLSearchParams({ alias })}`);

  await o.install(await call<Phone>("GET", `/v1/devices/${usb.udid}`));
  await openApp(usb.udid, note, "airswipe device onboard");
  note("  the airswipe app is installed, and it opens");
  if (!o.remote) return call<Phone>("GET", `/v1/devices/${usb.udid}`);

  note("\n→ The iPhone must be on Wi-Fi and connected in the Tailscale app.");
  note("  This computer gets a pairing key that gives full developer access to the phone:");
  note("  anyone with that key and access to your Tailscale network can control it.");

  const link = () => during("connecting over Tailscale", () => call<{ ip: string }>("POST", `${usbPath}/link?${new URLSearchParams({ alias })}`));
  try {
    if (o.newKey) throw fail("not_configured", "");
    await link(); // works if an earlier run paired it
  } catch (e) {
    // Pair again only if the record is missing or refused, not if the phone can't be reached.
    if (!(e instanceof CliError) || !["not_configured", "pairing_rejected"].includes(e.failure.code)) throw e;
    await during("pairing; unlock the iPhone if it is locked", () => call("POST", `${usbPath}/pair`));
    note("  paired over the cable");
    await link();
  }
  note(`  connected over Tailscale; saved as ${alias}`);

  await waitFor(note, "checking the cable", 10, async () =>
    (await onCable()).some((p) => p.udid === usb.udid) ? { ask: "Unplug the cable and keep the iPhone unlocked, for a test without it." } : { done: true },
  );
  const phone = await call<Phone>("GET", `/v1/devices/${usb.udid}`);
  let lost = 0; // the network can need a moment after the cable is gone
  await waitFor(
    note,
    "connecting without the cable",
    10,
    async () => {
      try {
        await o.up(phone);
        return { done: true };
      } catch (e) {
        const ask = askFor(e);
        if (ask) return { ask };
        if (!(e instanceof CliError) || e.failure.code !== "unreachable" || ++lost === 4) throw e;
        note(`  ${e.failure.message}; trying again`);
        return { ask: "Keep the iPhone unlocked, on Wi-Fi and connected to Tailscale." };
      }
    },
    5000,
  );
  try {
    await during("taking a test screenshot", () => wda(usb.udid, "GET", "/screenshot"));
    note("  took a test screenshot (not saved)");
  } finally {
    await during("releasing the phone", () => call("POST", `/v1/devices/${usb.udid}/down`));
  }
  return phone;
}

export async function freeName(): Promise<string> {
  const used = new Set((await call<Phone[]>("GET", "/v1/devices")).map((p) => p.alias));
  for (let i = 1; ; i++) {
    const name = i === 1 ? "iphone" : `iphone${i}`;
    if (!used.has(name)) return name;
  }
}
