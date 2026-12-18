import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, join } from "node:path";
import { fail } from "./errors.ts";
import { cacheDir, dataDir } from "./paths.ts";
import * as settings from "./settings.ts";
// The source of the airswipe app and its companion, packed by cli/build.sh.
import apps from "../dist/apps.tar.gz" with { type: "file" };

// The airswipe app answers WebDriverAgent's HTTP API, which is documented there.
export const source = "https://github.com/appium/WebDriverAgent";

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

interface RunOptions {
  cwd?: string;
  input?: Buffer;
  env?: NodeJS.ProcessEnv;
}

async function run(cmd: string, args: string[], opts: RunOptions = {}): Promise<Output> {
  const p = spawn(cmd, args, { cwd: opts.cwd, env: opts.env, stdio: ["pipe", "pipe", "pipe"] });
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

async function must(cmd: string, args: string[], opts: RunOptions = {}): Promise<string> {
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

interface Profile {
  expires: string;
  phones: string[];
  team: string;
}

async function readProfile(app: string): Promise<Profile> {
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

/** The signed files: the airswipe app, which keeps WDA's file name, and its companion. */
const files = () => ({ runner: join(dataDir(), "wda", "WebDriverAgent.ipa"), companion: join(dataDir(), "wda", "Companion.ipa") });

/** Builds and signs the airswipe app and its companion for the given phones. Changes the Apple account only if allowed. */
export async function renew(phones: string[], allowAccountChanges: boolean, usbPhone: string | undefined, note: (s: string) => void): Promise<Signed> {
  if (process.platform !== "darwin") throw fail("usage", "signing needs a Mac with Xcode", "run this on the master");
  const xcode = await run("xcodebuild", ["-version"]).catch(() => undefined);
  if (xcode?.code !== 0) throw fail("not_configured", "Xcode isn't ready: " + (xcode?.err.trim().split("\n").at(-1) ?? "not found"), "install Xcode and open it once");
  const team = await findTeam();

  const work = mkdtempSync(join(tmpdir(), "airswipe-sign-"));
  try {
    writeFileSync(join(work, "apps.tar.gz"), await Bun.file(apps).bytes());
    await must("tar", ["-xzf", "apps.tar.gz"], { cwd: work });
    if (!existsSync(join(cacheDir(), "idevice-v0.1.68"))) note("  downloading the idevice library for the companion app (200 MB, once)");
    note("  building the airswipe app and its companion with Xcode, which takes a few minutes");
    const env = {
      ...process.env,
      TEAM: team,
      AIRSWIPE_CACHE: cacheDir(),
      // Xcode registers only the phone it builds for.
      DESTINATION: allowAccountChanges && usbPhone ? `id=${usbPhone}` : "generic/platform=iOS",
      PROVISIONING: allowAccountChanges ? "-allowProvisioningUpdates -allowProvisioningDeviceRegistration" : "",
    };
    const built = [await buildApp(join(work, "app"), env, phones), await buildApp(join(work, "companion"), env, phones)];

    // Xcode always writes build number 1. A number of its own tells the service when to install.
    const build = new Date().toISOString().replace(/\D/g, "").slice(0, 14);
    const target = files();
    mkdirSync(dirname(target.runner), { recursive: true, mode: 0o700 });
    for (const [i, { app }] of built.entries()) await pack(app, build, [target.runner, target.companion][i]!, join(work, `ipa${i}`));
    renameSync(target.companion + ".new", target.companion);
    renameSync(target.runner + ".new", target.runner);
    const expires = built.map((b) => b.profile.expires).sort((a, b) => Date.parse(a) - Date.parse(b))[0]!;
    return { build, ...built[0]!.profile, expires };
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}

/** Runs an app's build.sh, and checks that its profile covers the phones. */
async function buildApp(dir: string, env: NodeJS.ProcessEnv, phones: string[]): Promise<{ app: string; profile: Profile }> {
  const allowAccountChanges = env.PROVISIONING !== "";
  const built = await run("bash", ["build.sh"], { cwd: dir, env });
  if (built.code !== 0) {
    const log = join(cacheDir(), "xcodebuild.log");
    const full = join(dir, "build", "build.log");
    writeFileSync(log, (existsSync(full) ? readFileSync(full, "utf8") : "") + built.out + built.err, { mode: 0o600 });
    const errors = [...new Set(built.err.split("\n").filter((l) => l.trim()).map((l) => l.replace(/^.*?error: /, "")))];
    const text = errors.slice(0, 3).join(" ") || "see " + log;
    if (/errSec|User interaction is not allowed|keychain/i.test(text)) throw fail("needs_human", "macOS didn't let Xcode use the signing key: " + text, "run this in a terminal on the Mac itself, unlocked, and allow access to the key");
    if (/provision|profile|certificate|account|signing/i.test(text) && !allowAccountChanges) throw fail("wda_not_signed", "Xcode can't sign with what is on this Mac: " + text, accountFix(phones));
    throw fail("error", `couldn't build the ${basename(dir) === "app" ? "airswipe" : "companion"} app: ` + text, "see " + log);
  }
  const app = built.out.trim().split("\n").at(-1)!;
  const profile = await readProfile(app);
  const missing = phones.filter((p) => !profile.phones.includes(p));
  if (missing.length) throw fail("wda_not_signed", `the signing profile doesn't cover ${missing.join(", ")}`, accountFix(missing));
  if (Date.parse(profile.expires) < Date.now()) throw fail("signature_expired", `the signing profile expired on ${profile.expires.slice(0, 10)}`, accountFix([]));
  return { app, profile };
}

/** Gives the app the build number, signs it again as Xcode did, and writes it as an .ipa to file + ".new". */
async function pack(app: string, build: string, file: string, work: string): Promise<void> {
  mkdirSync(work);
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
  renameSync(app, join(payload, basename(app)));
  await must("ditto", ["-c", "-k", "--norsrc", join(work, "ipa"), file + ".new"]);
}

/** What the current signed files cover, or undefined if there are none. */
export async function current(): Promise<{ expires: string; phones: string[] } | undefined> {
  const { runner: file, companion } = files();
  if (!existsSync(file) || !existsSync(companion)) return undefined; // or signed by an older airswipe, with WDA
  const work = mkdtempSync(join(tmpdir(), "airswipe-read-"));
  try {
    await must("ditto", ["-x", "-k", file, work]);
    return await readProfile(join(work, "Payload", readdirSync(join(work, "Payload"))[0]!));
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}
