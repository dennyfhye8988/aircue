import { call, wda, type Phone } from "./daemon.ts";
import { CliError, fail } from "./errors.ts";
import * as signing from "./signing.ts";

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
  allowAccountChanges: boolean;
  /** Replace the pairing key, so that all copies of the old one stop working. */
  newKey: boolean;
  up: (p: Phone) => Promise<void>;
  note: (s: string) => void;
}

/** Waits for a person. Says what to do once, and again when that changes. */
async function waitFor<T>(note: (s: string) => void, minutes: number, look: () => Promise<{ done: T } | { ask: string }>): Promise<T> {
  let asked = "";
  for (const end = Date.now() + minutes * 60_000; ; await Bun.sleep(1000)) {
    const r = await look();
    if ("done" in r) return r.done;
    if (r.ask !== asked) note("\n→ " + (asked = r.ask));
    if (Date.now() > end) throw fail("needs_human", "nobody did this in time: " + asked, "run `airswipe device onboard` again; it continues where it stopped");
  }
}

/**
 * Sets up the phone on the cable. Every step first looks at whether it is already done, so
 * running it again continues after a failure. Says whether the disk image is installed. Remote access comes last, and only if asked for.
 */
export async function onboard(o: Options): Promise<{ phone: Phone; image: boolean }> {
  const { note } = o;
  if (process.platform !== "darwin") throw fail("usage", "setting up a phone needs a Mac with Xcode", "do this on the master, then run `airswipe sync` here");
  const onCable = () => call<UsbPhone[]>("GET", "/v1/usb");

  const usb = await waitFor<UsbPhone>(note, 10, async () => {
    const all = await onCable();
    if (all.length > 1) throw fail("usage", "several phones are on the cable", "leave only the one to set up");
    const p = all[0];
    if (!p) return { ask: "Connect the iPhone to this Mac with a cable, and unlock it." };
    if (!p.trusted) return { ask: "On the iPhone, tap Trust and enter the passcode. If it doesn't ask, unplug the cable and plug it in again." };
    if (p.locked) return { ask: "Unlock the iPhone." };
    return { done: p };
  });
  note(`  found ${usb.name}, iOS ${usb.ios}`);
  const [major = 0, minor = 0] = (usb.ios ?? "").split(".").map(Number);
  if (major < 26 || (major === 26 && minor < 4)) throw fail("error", `iOS ${usb.ios} is too old`, "update the iPhone to iOS 26.4 or later");
  const usbPath = `/v1/usb/${usb.udid}`;

  if (!usb.developer_mode) {
    await call("POST", `${usbPath}/developer-mode`);
    await waitFor(note, 15, async () => {
      const p = (await onCable()).find((p) => p.udid === usb.udid);
      if (p?.trusted && p.developer_mode && !p.locked) return { done: true };
      return { ask: "On the iPhone, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts; then unlock it and confirm." };
    });
  }
  note("  Developer Mode is on");

  const known = (await call<Phone[]>("GET", "/v1/devices")).find((p) => p.udid === usb.udid);
  const alias = o.name ?? known?.alias ?? (await freeName());
  await call("POST", `${usbPath}/save?${new URLSearchParams({ alias })}`);

  const signed = await signing.current().catch(() => undefined); // an unreadable file is replaced
  if (!signed?.phones.includes(usb.udid) || Date.parse(signed.expires) < Date.now()) {
    const all = await call<Phone[]>("GET", "/v1/devices");
    const s = await signing.renew(all.map((p) => p.udid), o.allowAccountChanges, usb.udid, note);
    note(`  signed the airswipe app and its companion, build ${s.build}, valid until ${s.expires.slice(0, 10)}`);
  }

  // The companion starts the airswipe app after a restart, with a pairing key of its own that stays on the phone.
  const apps = await call<{ key_replaced: boolean }>("POST", `${usbPath}/apps`);
  if (apps.key_replaced) note("  the phone didn't confirm the companion app's old pairing key, so it got a new one");
  note("  the airswipe app and its companion (airswipe setup) are installed");

  // The companion app can do this too, so a failure doesn't stop the setup.
  let image = true;
  try {
    await call("POST", `${usbPath}/image`);
    note("  Apple's developer disk image is installed, so the airswipe app can run");
  } catch (e) {
    if (!(e instanceof CliError)) throw e;
    image = false;
    note(`  ${e.failure.message}`);
  }
  if (!o.remote) return { phone: await call<Phone>("GET", `/v1/devices/${usb.udid}`), image };

  note("\n→ The iPhone must be on Wi-Fi and connected in the Tailscale app.");
  note("  This computer gets a pairing key that gives full developer access to the phone:");
  note("  anyone with that key and access to your Tailscale network can control it.");

  const link = () => call<{ ip: string }>("POST", `${usbPath}/link?${new URLSearchParams({ alias })}`);
  try {
    if (o.newKey) throw fail("not_configured", "");
    await link(); // works if an earlier run paired it
  } catch (e) {
    // Pair again only if the record is missing or refused, not if the phone can't be reached.
    if (!(e instanceof CliError) || !["not_configured", "pairing_rejected"].includes(e.failure.code)) throw e;
    await call("POST", `${usbPath}/pair`);
    note("  paired over the cable");
    await link();
  }
  note(`  connected over Tailscale; saved as ${alias}`);

  await waitFor(note, 10, async () =>
    (await onCable()).some((p) => p.udid === usb.udid) ? { ask: "Unplug the cable and keep the iPhone unlocked, for a test without it." } : { done: true },
  );
  const phone = await call<Phone>("GET", `/v1/devices/${usb.udid}`);
  // The network can need a moment after the cable is gone.
  for (let attempt = 1; ; attempt++) {
    try {
      await o.up(phone);
      break;
    } catch (e) {
      if (attempt === 4 || !(e instanceof CliError) || !["unreachable", "needs_human"].includes(e.failure.code)) throw e;
      note(`  ${e.failure.message}; trying again`);
      await Bun.sleep(5000);
    }
  }
  try {
    await wda(usb.udid, "GET", "/screenshot");
    note("  took a test screenshot (not saved)");
  } finally {
    await call("POST", `/v1/devices/${usb.udid}/down`);
  }
  return { phone, image };
}

export async function freeName(): Promise<string> {
  const used = new Set((await call<Phone[]>("GET", "/v1/devices")).map((p) => p.alias));
  for (let i = 1; ; i++) {
    const name = i === 1 ? "iphone" : `iphone${i}`;
    if (!used.has(name)) return name;
  }
}
