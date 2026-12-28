import { readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { parseArgs } from "node:util";
import * as apple from "./apple.ts";
import { bold, busy, during, note, red } from "./busy.ts";
import { call, ensure, events, running, stop, wda, type Check, type Phone } from "./daemon.ts";
import { CliError, fail, type Failure } from "./errors.ts";
import * as help from "./help.ts";
import { logPath, socketPath } from "./paths.ts";
import { freeName, onboard, openApp, type UsbPhone } from "./onboard.ts";
import { share } from "./share.ts";
import * as settings from "./settings.ts";
import masterGuide from "../../docs/guides/master.md" with { type: "text" };
import runnerGuide from "../../docs/guides/runner.md" with { type: "text" };
import skill from "../../skills/airswipe/SKILL.md" with { type: "text" };
import { checkUpdates, update } from "./update.ts";
import { version } from "./version.ts";
import { opened } from "./window.ts";

const options = {
  json: { type: "boolean" },
  help: { type: "boolean", short: "h" },
  version: { type: "boolean" },
  wait: { type: "boolean" },
  return: { type: "boolean" },
  listen: { type: "string" },
  detach: { type: "boolean" },
  name: { type: "string" },
  remote: { type: "boolean" },
  "new-key": { type: "boolean" },
  "new-profile": { type: "boolean" },
  key: { type: "string" },
  "new-certificate": { type: "boolean" },
  timeout: { type: "string" },
  phone: { type: "string" },
  lines: { type: "string", short: "n" },
} as const;

type Flags = { -readonly [K in keyof typeof options]?: (typeof options)[K]["type"] extends "boolean" ? boolean : string };

interface Command {
  flags?: (keyof Flags)[];
  maxArgs: number;
  /** Works on a phone: accepts --phone. "argument": the phone can also be the only argument. */
  phone?: "argument" | "option";
  run(args: string[], flags: Flags): Promise<void>;
}

const json = process.argv.includes("--json"); // also for errors in the arguments

/** Prints a result: one JSON object, or text. */
function print(value: unknown, text: string): void {
  process.stdout.write((json ? JSON.stringify(value) : text) + "\n");
}
const phonePath = (name: string) => `/v1/devices/${encodeURIComponent(name)}`;

const noPhone = () =>
  fail("not_configured", "no phone is set up on this computer", settings.get("master").value ? "run `airswipe sync`" : "run `airswipe device onboard`, or on a runner `airswipe config set master NAME`");

/** The phone called name, or the only one, or the only one with remote access. Starts the service. */
async function findPhone(name?: string): Promise<Phone> {
  await ensure();
  if (name) return call<Phone>("GET", phonePath(name));
  const all = await call<Phone[]>("GET", "/v1/devices");
  if (all.length === 1) return all[0]!;
  const remote = all.filter((p) => p.remote);
  if (remote.length === 1) return remote[0]!;
  if (all.length === 0)
    throw noPhone();
  throw fail("usage", "there are several phones; say which one", all.map((p) => p.alias ?? p.udid).join(", "));
}

const nameOf = (p: Phone) => p.alias ?? p.udid;
const time = (iso: string) => new Date(iso).toLocaleTimeString("sv-SE");

function describe(p: Phone): string {
  let s = `${nameOf(p)}  ${p.remote ? p.state : "only the app, no remote access"}`;
  if (p.since) s += ` since ${time(p.since)}`;
  if (p.ip) s += `\n  address     ${p.ip}`;
  if (p.alias) s += `\n  udid        ${p.udid}`;
  if (p.signed_wda) s += `\n  signed app  version ${p.signed_wda.build}, valid until ${p.signed_wda.expires.slice(0, 10)}`;
  if (p.last_error) s += `\n  last error  ${p.last_error.message}`;
  return s;
}

async function up(p: Phone, flags: Flags): Promise<void> {
  const query = new URLSearchParams();
  if (flags.wait) query.set("wait", "true");
  if (flags.return) query.set("return", "true");
  await progress(`${phonePath(p.udid)}/up?${query}`);
}

const install = (p: Phone, newProfile: boolean) => progress(`${phonePath(p.udid)}/install?new_profile=${newProfile}`);

/** What the steps of the service do. */
const steps: Record<string, string> = {
  resolve: "looking up the phone",
  tunnel: "connecting to the phone",
  lock: "checking that no other computer uses the phone",
  check: "checking which version the phone has",
  sign: "signing the app, with a new profile from Apple if needed",
  install: "installing or renewing the app if needed",
  ddi: "installing Apple's developer disk image if needed",
  apps: "checking which app is open",
  ready: "starting airswipe on the phone",
};

/** Shows the steps of a longer request. */
async function progress(path: string): Promise<void> {
  let stop = busy("preparing");
  try {
    for await (const e of events("POST", path)) {
      if (e.status === "done") return;
      if (e.status === "fail" && !e.step) throw new CliError(e.error!);
      if (e.status === "info") {
        note(`  ${e.detail}`);
        continue;
      }
      stop();
      stop = busy(e.status === "start" ? (steps[e.step!] ?? e.step!) : "preparing the next step");
      if (e.status !== "start" && e.status !== "fail")
        note(`  ${e.step!.padEnd(8)} ${e.status}${e.ms ? ` ${e.ms} ms` : ""}${e.detail ? `  ${e.detail}` : ""}`);
    }
  } finally {
    stop();
  }
  throw fail("lost", "the background service stopped", "run `airswipe logs`, then try again");
}

/** The phone to install on: the one called name, the one on the cable, which is added if it is new, or the only one. */
async function phoneToInstall(name?: string): Promise<Phone> {
  if (name) return findPhone(name);
  await ensure();
  const phones = await call<Phone[]>("GET", "/v1/devices");
  const usb = settings.get("master").value
    ? []
    : await call<UsbPhone[]>("GET", "/v1/usb").catch((e) => {
        if (!phones.length) throw e; // it can only be a new one on the cable
        return [];
      });
  if (usb.length !== 1) return findPhone();
  const [{ udid, trusted }] = usb as [UsbPhone];
  const known = phones.find((p) => p.udid === udid);
  if (known) return known;
  if (!trusted) throw fail("needs_human", "the iPhone on the cable doesn't trust this computer", "unlock it, tap Trust and enter the passcode, then try again");
  await call("POST", `/v1/usb/${udid}/save?${new URLSearchParams({ alias: await freeName() })}`);
  return call<Phone>("GET", phonePath(udid));
}

const commands: Record<string, Command> = {
  login: {
    maxArgs: 0,
    flags: ["key", "new-certificate", "wait", "timeout"],
    async run(_, flags) {
      const [, n, unit] = /^(\d+)(s|m|h)$/.exec(flags.timeout ?? "10m") ?? [];
      if (!unit) throw fail("usage", "--timeout is a time such as 90s or 10m", "airswipe login --wait --timeout 10m");
      const timeout = Number(n) * { s: 1000, m: 60_000, h: 3_600_000 }[unit as "s" | "m" | "h"];
      if (flags.wait && (flags.key !== undefined || flags["new-certificate"])) throw fail("usage", "--wait only waits for a login that was already asked for", "airswipe login --wait");
      const t = flags.wait ? await apple.waitForLogin(timeout) : await apple.login(note, { key: flags.key, newCertificate: flags["new-certificate"], timeout });
      if (opened()) return note(`\n${bold("Done.")} You can close this window. Your agent continues.`);
      print({ team: t?.team, name: t?.name }, `Logged in, and ready to sign${t ? ` for ${t.name ?? t.team}` : ""}. Next: airswipe install, with the iPhone on the cable.`);
    },
  },

  install: {
    maxArgs: 1,
    phone: "argument",
    flags: ["new-profile"],
    async run([name], flags) {
      const p = await phoneToInstall(name);
      await install(p, !!flags["new-profile"]);
      // Only wait for a person if one is watching.
      if (process.stderr.isTTY) await openApp(p.udid, note, "airswipe install");
      else await call("POST", `${phonePath(p.udid)}/open`);
      print({ udid: p.udid, installed: true }, `airswipe is installed and open on ${nameOf(p)}.`);
    },
  },

  status: {
    maxArgs: 1,
    phone: "argument",
    async run([name]) {
      if (name) {
        const p = await findPhone(name);
        return print(p, describe(p));
      }
      await ensure();
      const all = await call<Phone[]>("GET", "/v1/devices");
      print(all, all.map(describe).join("\n\n") || "No phone is set up on this computer.");
    },
  },

  doctor: {
    maxArgs: 1,
    phone: "argument",
    async run([name]) {
      await ensure();
      let p: Phone | undefined;
      const phone = async (): Promise<Check[]> => {
        if (name || (await call<Phone[]>("GET", "/v1/devices")).length) {
          p = await findPhone(name);
          return call<Check[]>("GET", `${phonePath(p.udid)}/doctor`);
        }
        const { message, fix, code } = noPhone().failure;
        return [{ name: "phone", status: "fail", detail: message, fix, code }];
      };
      const [checks, updates] = await during("checking the phone and for updates", () => Promise.all([phone(), checkUpdates()]));
      checks.push(updates);
      const mark = { ok: "ok  ", warn: "warn", fail: "FAIL" };
      print(
        { udid: p?.udid, ok: checks.every((c) => c.status !== "fail"), checks },
        checks.map((c) => `${mark[c.status]}  ${c.name.padEnd(11)} ${c.detail ?? ""}${c.fix ? `\n                  Fix: ${c.fix}` : ""}`.trimEnd()).join("\n"),
      );
      if (checks.some((c) => c.status === "fail")) process.exitCode = 1;
    },
  },

  "device onboard": {
    maxArgs: 0,
    flags: ["name", "remote", "new-key"],
    async run(_, flags) {
      if (flags["new-key"] && !flags.remote) throw fail("usage", "--new-key replaces the key for remote access", "airswipe device onboard --remote --new-key");
      await ensure();
      const p = await onboard({ name: flags.name, remote: !!flags.remote, newKey: !!flags["new-key"], up: (p) => up(p, {}), install: (p) => install(p, false), note });
      const next = flags.remote ? "Try: airswipe wda up" : p.remote ? "Remote access is still on." : "To control this phone from your computer, run `airswipe device onboard --remote`.";
      print({ udid: p.udid, alias: p.alias, remote: p.remote, ready: true }, `\n${nameOf(p)} is ready. ${next}`);
    },
  },

  "device remove": {
    maxArgs: 1,
    async run([name]) {
      if (!name) throw fail("usage", "say which phone", "airswipe device remove PHONE");
      await ensure();
      const p = await during("removing the phone", () => call<Phone>("DELETE", phonePath(name)));
      print(
        { udid: p.udid, removed: true },
        `${nameOf(p)} is removed from this computer.` + (!p.remote ? " The app stays on the phone." : ` Copies of its pairing key on other computers still work. To end those, run \`airswipe device onboard --remote --new-key\` before removing it.`),
      );
    },
  },

  "device fix-lag": {
    maxArgs: 1,
    phone: "argument",
    async run([name]) {
      const p = await findPhone(name);
      const { cleared } = await during("clearing what earlier runs left on the phone", () => call<{ cleared: boolean }>("POST", `${phonePath(p.udid)}/fix-lag`));
      print(
        { udid: p.udid, cleared },
        cleared
          ? `Cleared what earlier runs left on ${nameOf(p)}. If it still lags, restart it.`
          : `There was nothing to clear on ${nameOf(p)}, so airswipe isn't what makes it lag.`,
      );
    },
  },

  sync: {
    maxArgs: 0,
    async run() {
      await ensure();
      const r = await during("syncing with the master", () => call<{ master: string; updated: string[]; removed: string[]; phones: number }>("POST", "/v1/sync"));
      const changes = r.updated.length + r.removed.length;
      print(r, `Synced with ${r.master}: ${r.phones} ${r.phones === 1 ? "phone" : "phones"}, ${changes ? `${r.updated.length} files updated, ${r.removed.length} removed` : "nothing changed"}.`);
    },
  },

  "sync serve": {
    maxArgs: 0,
    async run() {
      await share((address, phones) => {
        print({ address, phones }, `Sharing ${phones} ${phones === 1 ? "phone" : "phones"} at ${address}.`);
        const tags = (settings.get("sync.allow_tags").value as string[]).join(", ");
        note(`Computers of your own Tailscale user${tags ? `, and those tagged ${tags},` : ""} can get the pairing keys, and the Apple login and signing key if there are any.`);
        note(`On the other computer: airswipe config set master ${address.split(":")[0]}, then airswipe sync. Ctrl-C stops sharing.`);
      }, note);
    },
  },

  "wda up": {
    maxArgs: 1,
    phone: "argument",
    flags: ["wait", "return"],
    async run([name], flags) {
      const p = await findPhone(name);
      await up(p, flags);
      const basePath = `/d/${p.udid}`;
      print(
        { udid: p.udid, state: "up", socket: socketPath(), base_path: basePath },
        `${nameOf(p)} is up. Next: airswipe wda screenshot FILE, or airswipe wda request METHOD PATH [JSON]. When done: airswipe wda down`,
      );
    },
  },

  "wda screenshot": {
    maxArgs: 1,
    phone: "option",
    async run([file], flags) {
      if (!file) throw fail("usage", "say where to save it", "airswipe wda screenshot FILE");
      const p = await findPhone(flags.phone);
      const image = Buffer.from(String(await during("taking a screenshot", () => wda(p.udid, "GET", "/screenshot"))), "base64");
      writeFileSync(file, image, { mode: 0o600 });
      print({ file: resolve(file), bytes: image.length }, `Saved ${file}.`);
    },
  },

  "wda request": {
    maxArgs: 3,
    phone: "option",
    async run([method, path, body], flags) {
      const usage = (message: string) => fail("usage", message, `airswipe wda request METHOD PATH [JSON], such as: airswipe wda request POST /session '{"capabilities":{}}'`);
      if (!method || !path) throw usage("say which method and path");
      method = method.toUpperCase();
      if (!/^(GET|POST|DELETE)$/.test(method)) throw usage("the method must be GET, POST or DELETE");
      if (!/^\/[!-~]*$/.test(path)) throw usage("the path must start with / and have no spaces or special characters");
      if (/^\/mjpeg\b/.test(path)) throw fail("usage", "the video stream never ends", "read it from the socket; see airswipe --help");
      if (body !== undefined) {
        try {
          JSON.parse(body);
        } catch (e) {
          throw usage("the body isn't JSON: " + (e as Error).message);
        }
      }
      const p = await findPhone(flags.phone);
      const value = await during("waiting for the phone's answer", () => wda(p.udid, method!, path!, body ?? (method === "POST" ? "{}" : undefined)));
      print(value ?? null, typeof value === "string" ? value : JSON.stringify(value ?? null));
    },
  },

  "wda down": {
    maxArgs: 1,
    phone: "argument",
    async run([name]) {
      if (!(await running())) return print({ state: "down" }, "Nothing is running.");
      // Not through ensure: a service of another version must be able to release the phone too.
      const all = await call<Phone[]>("GET", "/v1/devices");
      if (!name && all.length > 1) throw fail("usage", "there are several phones; say which one", all.map(nameOf).join(", "));
      const target = name ?? all[0]?.udid;
      if (!target) return print({ state: "down" }, "Nothing is running.");
      const p = await during("releasing the phone", () => call<Phone>("POST", `${phonePath(target)}/down`));
      print({ udid: p.udid, state: p.state }, `${nameOf(p)} is released.`);
    },
  },

  "wda forward": {
    maxArgs: 1,
    phone: "argument",
    flags: ["wait", "return", "listen", "detach"],
    async run([name], flags) {
      const p = await findPhone(name);
      await up(p, flags);
      const query = new URLSearchParams({ listen: flags.listen ?? "" });
      if (flags.detach) query.set("detach", "true");
      for await (const e of events("POST", `${phonePath(p.udid)}/forward?${query}`)) {
        if (e.status === "fail") throw new CliError(e.error!);
        print({ udid: p.udid, url: e.detail, mjpeg_url: `${e.detail}/mjpeg` }, `${nameOf(p)}: ${e.detail} (video: ${e.detail}/mjpeg)`);
        if (flags.detach) return;
      }
      throw fail("lost", "the background service stopped", "run `airswipe logs`, then try again");
    },
  },

  logs: {
    maxArgs: 1,
    phone: "argument",
    flags: ["lines"],
    async run([name], flags) {
      const count = Number(flags.lines ?? 200);
      if (!Number.isInteger(count) || count < 1) throw fail("usage", "-n needs a number of lines");
      const udid = name && (await findPhone(name)).udid;
      let text = "";
      try {
        text = readFileSync(logPath(), "utf8");
      } catch {
        // nothing has run yet
      }
      const lines = text.split("\n").filter((l) => l && (!udid || l.includes(`"device":"${udid}"`)));
      for (const l of lines.slice(-count)) process.stdout.write((json ? asJson(l) : readable(l)) + "\n");
    },
  },

  update: {
    maxArgs: 0,
    async run() {
      const installed = await update();
      print({ version: installed ?? version, updated: !!installed }, installed ? `Updated from ${version} to ${installed}.` : `${version} is the newest.`);
    },
  },

  guide: {
    maxArgs: 1,
    async run([name]) {
      const guide = { master: masterGuide, runner: runnerGuide }[name ?? ""];
      if (!guide) throw fail("usage", name ? `there is no guide ${name}` : "say which guide", "airswipe guide master, for the computer that iPhones are set up on, or airswipe guide runner, for others that control them");
      print({ guide }, guide.trimEnd());
    },
  },

  skill: {
    maxArgs: 0,
    async run() {
      print({ skill }, skill.trimEnd());
    },
  },

  config: {
    maxArgs: 0,
    async run() {
      const all = Object.fromEntries(Object.keys(settings.settings).map((k) => [k, settings.get(k)]));
      const show = (v: unknown) => (Array.isArray(v) ? v.join(", ") || "none" : String(v));
      print(
        all,
        Object.entries(all).map(([k, s]) => `${k.padEnd(22)} ${show(s.value)}${s.source === "default" ? "" : `  (${s.source})`}`).join("\n"),
      );
    },
  },
  "config get": {
    maxArgs: 1,
    async run([key]) {
      if (!key) throw fail("usage", "say which setting", "airswipe config get KEY");
      const { value } = settings.get(key);
      print({ [key]: value }, Array.isArray(value) ? value.join(",") : String(value));
    },
  },
  "config set": {
    maxArgs: 2,
    async run([key, value]) {
      if (!key || value === undefined) throw fail("usage", "say which setting and its value", "airswipe config set KEY VALUE");
      settings.set(key, value);
      await changed(key);
    },
  },
  "config unset": {
    maxArgs: 1,
    async run([key]) {
      if (!key) throw fail("usage", "say which setting", "airswipe config unset KEY");
      settings.set(key, undefined);
      await changed(key);
    },
  },
};

/** The service reads its settings when it starts, so restart it unless a phone is in use. */
async function changed(key: string): Promise<void> {
  const applied = !(await running()) || (await stop());
  const { value, source } = settings.get(key);
  if (source === "environment") note("An environment variable overrides this setting.");
  print({ [key]: value, applied }, applied ? "Saved." : "Saved. A phone is in use, so this applies after `airswipe wda down`.");
}

// The log is JSON lines, but a crash writes plain text.
function asJson(line: string): string {
  try {
    JSON.parse(line);
    return line;
  } catch {
    return JSON.stringify({ msg: line });
  }
}

function readable(line: string): string {
  try {
    const { time: at, level, msg, device: _, ...rest } = JSON.parse(line);
    return `${time(at)} ${level === "INFO" ? "" : level + " "}${msg} ${Object.entries(rest).map(([k, v]) => `${k}=${v}`).join(" ")}`.trimEnd();
  } catch {
    return line;
  }
}

async function main(): Promise<void> {
  let parsed;
  try {
    parsed = parseArgs({ options, allowPositionals: true });
  } catch (e) {
    throw fail("usage", (e as Error).message, "run `airswipe --help`");
  }
  const flags = parsed.values as Flags;
  const words = parsed.positionals;
  if (flags.version) return print({ version }, version);
  if (words[0] === "help") {
    words.shift();
    flags.help = true;
  }
  const two = words.slice(0, 2).join(" ");
  const name = Object.hasOwn(commands, two) && words.length > 1 ? two : words[0] ?? "";
  if (flags.help || words.length === 0) return void process.stdout.write(Object.hasOwn(help.commands, name) ? help.commands[name] + "\n" : help.main);
  const command = Object.hasOwn(commands, name) ? commands[name] : undefined;
  if (!command) throw fail("usage", `unknown command: ${two}`, "run `airswipe --help`");
  const args = words.slice(name.split(" ").length);
  if (args.length > command.maxArgs) throw fail("usage", `unexpected argument: ${args[command.maxArgs]}`, "run `airswipe --help`");
  for (const f of Object.keys(flags) as (keyof Flags)[])
    if (f !== "json" && !(f === "phone" && command.phone) && !command.flags?.includes(f)) throw fail("usage", `${name} has no option --${f}`, "run `airswipe --help`");
  if (flags.phone !== undefined && command.phone === "argument") {
    if (args.length) throw fail("usage", "the phone is given twice", "use only --phone");
    args.push(flags.phone);
  }
  await command.run(args, flags);
}

process.stdout.on("error", () => process.exit(0)); // the reader left, as with `| head`
try {
  await main();
} catch (e) {
  const f: Failure = e instanceof CliError ? e.failure : { code: "error", exit: 1, message: (e as Error).message };
  if (json) print(f, "");
  else note(`${red("Error:")} ${f.message}${f.fix ? `\n${bold("Fix:")} ${f.fix}` : ""}${opened() ? "\n\nYou can close this window. Your agent sees this too, and can open it again." : ""}`);
  process.exitCode = f.exit;
}
