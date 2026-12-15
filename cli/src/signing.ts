import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fail } from "./errors.ts";
import { cacheDir, dataDir } from "./paths.ts";
import * as settings from "./settings.ts";

// Appium's WebDriverAgent. Git checks that the source matches the commit. After a change,
// repeat the port checks in docs/m0.md: WDA has no password.
const wda = { version: "16.15.3", commit: "02cb92f0e93c8b021443bcbb8eeb80932c113220" };
const repository = "https://github.com/appium/WebDriverAgent";
export const source = `${repository}/tree/v${wda.version}`;

// Needs no app ID of its own on the Apple account: a development profile for any app covers it.
const bundleId = "com.nicorobinreal.airswipe.WebDriverAgentRunner";

export interface Signed {
  build: string;
  expires: string;
  phones: string[];
  team: string;
}

interface Output {
  code: number;
  out: string;
  err: string;
}

async function run(cmd: string, args: string[], opts: { cwd?: string; input?: Buffer } = {}): Promise<Output> {
  const p = spawn(cmd, args, { cwd: opts.cwd, stdio: ["pipe", "pipe", "pipe"] });
  let out = "";
  let err = "";
  p.stdout.setEncoding("utf8").on("data", (s) => (out += s));
  p.stderr.setEncoding("utf8").on("data", (s) => (err += s));
  p.stdin.on("error", () => {}).end(opts.input);
  return new Promise((resolve, reject) => {
    p.on("error", reject);
    p.on("close", (code) => resolve({ code: code ?? 1, out, err }));
  });
}

async function must(cmd: string, args: string[], opts: { cwd?: string; input?: Buffer } = {}): Promise<string> {
  const r = await run(cmd, args, opts);
  if (r.code !== 0) throw fail("error", `${cmd} ${args[0]} failed: ${(r.err || r.out).trim().split("\n").slice(-3).join(" ")}`);
  return r.out;
}

/** The signing team: the setting, or the only paid team in Xcode. */
async function findTeam(): Promise<string> {
  const chosen = settings.get("signing.team").value as string | null;
  if (chosen) return chosen;
  const prefs = await run("defaults", ["export", "com.apple.dt.Xcode", "-"]);
  const teams = await run("plutil", ["-extract", "IDEProvisioningTeamByIdentifier", "json", "-o", "-", "-"], { input: Buffer.from(prefs.out) });
  const all = teams.code === 0 ? (Object.values(JSON.parse(teams.out)).flat() as { teamID: string; teamName: string; isFreeProvisioningTeam: unknown }[]) : [];
  const paid = [...new Map(all.filter((t) => !Number(t.isFreeProvisioningTeam)).map((t) => [t.teamID, t])).values()];
  if (paid.length === 1) return paid[0]!.teamID;
  if (paid.length === 0) throw fail("not_configured", "Xcode has no paid Apple developer team", "sign in under Xcode > Settings > Accounts");
  throw fail("not_configured", `Xcode has several teams: ${paid.map((t) => `${t.teamID} (${t.teamName})`).join(", ")}`, "choose one: airswipe config set signing.team TEAM");
}

/** A clean copy of WDA's source with our bundle ID. */
async function download(note: (s: string) => void): Promise<string> {
  const dir = join(cacheDir(), `wda-${wda.version}`);
  if (!existsSync(dir)) {
    note("  downloading the source of WebDriverAgent " + wda.version);
    mkdirSync(cacheDir(), { recursive: true, mode: 0o700 });
    const temp = mkdtempSync(join(cacheDir(), "download-"));
    try {
      await must("git", ["init", "-q", temp]);
      await must("git", ["-C", temp, "fetch", "-q", "--depth", "1", repository, wda.commit]);
      await must("git", ["-C", temp, "checkout", "-q", wda.commit]);
      renameSync(temp, dir);
    } finally {
      rmSync(temp, { recursive: true, force: true });
    }
  }
  await must("git", ["-C", dir, "checkout", "-q", "--force", wda.commit]); // undo earlier changes
  const project = join(dir, "WebDriverAgent.xcodeproj", "project.pbxproj");
  const text = readFileSync(project, "utf8");
  const changed = text.replaceAll("= com.facebook.WebDriverAgentRunner;", `= ${bundleId};`);
  if (changed === text) throw fail("error", "the WebDriverAgent project has an unexpected form");
  writeFileSync(project, changed);
  return dir;
}

async function readProfile(app: string): Promise<{ expires: string; phones: string[]; team: string }> {
  const profile = Buffer.from(await must("security", ["cms", "-D", "-i", join(app, "embedded.mobileprovision")]));
  const extract = async (key: string, format: string) => (await must("plutil", ["-extract", key, format, "-o", "-", "-"], { input: profile })).trim();
  return {
    expires: await extract("ExpirationDate", "raw"),
    phones: JSON.parse(await extract("ProvisionedDevices", "json")),
    team: await extract("TeamIdentifier.0", "raw"),
  };
}

const accountFix = (phones: string[]) =>
  "run `airswipe signing renew --allow-account-changes`" + (phones.length ? " with the phone on the cable" : "") +
  ". Xcode may then register phones, renew profiles or create a certificate on your Apple account. It never revokes certificates";

/** Builds and signs WDA for the given phones. Changes the Apple account only if allowed. */
export async function renew(phones: string[], allowAccountChanges: boolean, usbPhone: string | undefined, note: (s: string) => void): Promise<Signed> {
  if (process.platform !== "darwin") throw fail("usage", "signing needs a Mac with Xcode", "run this on the master");
  const xcode = await run("xcodebuild", ["-version"]).catch(() => undefined);
  if (xcode?.code !== 0) throw fail("not_configured", "Xcode isn't ready: " + (xcode?.err.trim().split("\n").at(-1) ?? "not found"), "install Xcode and open it once");
  const team = await findTeam();
  const project = await download(note);

  const work = mkdtempSync(join(tmpdir(), "airswipe-sign-"));
  try {
    note("  building with Xcode, which takes a minute or two");
    const args = [
      "build-for-testing", "-project", "WebDriverAgent.xcodeproj", "-scheme", "WebDriverAgentRunner", "-configuration", "Debug",
      // Xcode registers only the phone it builds for.
      "-destination", allowAccountChanges && usbPhone ? `id=${usbPhone}` : "generic/platform=iOS",
      "-derivedDataPath", join(work, "build"),
      `DEVELOPMENT_TEAM=${team}`, "CODE_SIGN_STYLE=Automatic", "GCC_TREAT_WARNINGS_AS_ERRORS=NO",
      ...(allowAccountChanges ? ["-allowProvisioningUpdates", "-allowProvisioningDeviceRegistration"] : []),
    ];
    const built = await run("xcodebuild", args, { cwd: project });
    if (built.code !== 0) {
      const log = join(cacheDir(), "xcodebuild.log");
      writeFileSync(log, built.out + built.err, { mode: 0o600 });
      const errors = [...new Set((built.out + "\n" + built.err).split("\n").filter((l) => /\berror: /.test(l)).map((l) => l.replace(/^.*?error: /, "")))];
      const text = errors.slice(0, 3).join(" ") || "see " + log;
      if (/errSec|User interaction is not allowed|keychain/i.test(text)) throw fail("needs_human", "macOS didn't let Xcode use the signing key: " + text, "run this in a terminal on the Mac itself, unlocked, and allow access to the key");
      if (/provision|profile|certificate|account|signing/i.test(text) && !allowAccountChanges) throw fail("wda_not_signed", "Xcode can't sign with what is on this Mac: " + text, accountFix(phones));
      throw fail("error", "Xcode couldn't build WebDriverAgent: " + text, "see " + log);
    }

    const app = join(work, "build/Build/Products/Debug-iphoneos/WebDriverAgentRunner-Runner.app");
    const profile = await readProfile(app);
    const missing = phones.filter((p) => !profile.phones.includes(p));
    if (missing.length) throw fail("wda_not_signed", `the signing profile doesn't cover ${missing.join(", ")}`, accountFix(missing));
    if (Date.parse(profile.expires) < Date.now()) throw fail("signature_expired", `the signing profile expired on ${profile.expires.slice(0, 10)}`, accountFix([]));

    // Xcode always writes build number 1. A number of its own tells the service when to install.
    const build = new Date().toISOString().replace(/\D/g, "").slice(0, 14);
    const certificate = join(work, "certificate");
    const entitlements = join(work, "entitlements.plist");
    await must("codesign", ["-d", `--extract-certificates=${certificate}`, app]);
    await must("codesign", ["-d", "--entitlements", entitlements, "--xml", app]);
    const identity = createHash("sha1").update(readFileSync(certificate + "0")).digest("hex").toUpperCase();
    await must("plutil", ["-replace", "CFBundleVersion", "-string", build, join(app, "Info.plist")]);
    await must("codesign", ["--force", "--sign", identity, "--entitlements", entitlements, app]);
    await must("codesign", ["--verify", "--deep", "--strict", app]);

    const payload = join(work, "ipa", "Payload");
    mkdirSync(payload, { recursive: true });
    renameSync(app, join(payload, "WebDriverAgentRunner-Runner.app"));
    const target = join(dataDir(), "wda");
    mkdirSync(target, { recursive: true, mode: 0o700 });
    const file = join(target, "WebDriverAgent.ipa");
    await must("ditto", ["-c", "-k", "--norsrc", join(work, "ipa"), file + ".new"]);
    renameSync(file + ".new", file);
    return { build, ...profile };
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}

/** What the current signed file covers, or undefined if there is none. */
export async function current(): Promise<{ expires: string; phones: string[] } | undefined> {
  const file = join(dataDir(), "wda", "WebDriverAgent.ipa");
  if (!existsSync(file)) return undefined;
  const work = mkdtempSync(join(tmpdir(), "airswipe-read-"));
  try {
    await must("ditto", ["-x", "-k", file, work]);
    return await readProfile(join(work, "Payload", readdirSync(join(work, "Payload"))[0]!));
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}
