import { spawn } from "node:child_process";
import { dirname } from "node:path";
import { during } from "./busy.ts";
import { running, stop, type Check } from "./daemon.ts";
import { fail } from "./errors.ts";
import { version } from "./version.ts";

const repo = "nicorobinreal/airswipe";
const fromSource = version.includes("dev");

/** What gh prints. The repo is private, so this needs gh. */
async function gh(...args: string[]): Promise<string> {
  const p = spawn("gh", args, {
    stdio: ["ignore", "pipe", "pipe"],
    timeout: 15_000,
    env: { ...process.env, GH_PROMPT_DISABLED: "1", GH_NO_UPDATE_NOTIFIER: "1" },
  });
  let out = "";
  let err = "";
  p.stdout.setEncoding("utf8").on("data", (s) => (out += s));
  p.stderr.setEncoding("utf8").on("data", (s) => (err += s));
  const code = await new Promise<number | null>((resolve, reject) => {
    p.on("close", resolve);
    p.on("error", () => reject(fail("not_configured", "GitHub's gh tool isn't installed", "install it from https://cli.github.com, then run `gh auth login`")));
  });
  if (code === 0) return out;
  if (/gh auth login|HTTP 401/.test(err)) throw fail("not_configured", "gh isn't logged in to GitHub", "run `gh auth login`");
  if (/release not found/.test(err)) throw fail("error", "there is no release yet");
  if (/HTTP 40[34]|Could not resolve to a Repository/.test(err))
    throw fail("not_configured", "gh's GitHub account has no access to airswipe", "run `gh auth login` with an account that has access");
  throw fail("error", "can't reach GitHub: " + (err.trim().split("\n")[0] || "no answer"), "check that this computer is online");
}

/** The newest release, such as "0.2.0". */
async function latest(): Promise<string> {
  const tag = (await gh("release", "view", "-R", `github.com/${repo}`, "--json", "tagName", "--jq", ".tagName")).trim();
  if (!/^v\d+\.\d+\.\d+$/.test(tag)) throw fail("error", `the newest release has an unexpected name: ${tag}`);
  return tag.slice(1);
}

/** The installer of that release, which knows what the release needs. */
async function installer(release: string): Promise<string> {
  const script = await gh("api", "--hostname", "github.com", `repos/${repo}/contents/install.sh?ref=v${release}`, "-H", "Accept: application/vnd.github.raw");
  if (!script.startsWith("#!/bin/sh")) throw fail("error", "GitHub's answer isn't the installer", "run `airswipe update` again");
  return script;
}

const newer = (release: string) => Bun.semver.order(release, version) > 0;

/** For doctor. Never "fail": the phone works without updates. */
export async function checkUpdates(): Promise<Check> {
  const name = "updates";
  try {
    const release = await latest();
    if (fromSource) return { name, status: "ok", detail: `this is built from source; the newest release is ${release}` };
    if (newer(release)) return { name, status: "warn", detail: `${release} is available; this is ${version}`, fix: "run `airswipe update`" };
    return { name, status: "ok", detail: `${version} is the newest` };
  } catch (e) {
    const { message, fix, code } = (e as ReturnType<typeof fail>).failure;
    return { name, status: "warn", detail: message, fix, code };
  }
}

/** Installs the newest release over this one. Returns undefined if this is the newest. */
export async function update(): Promise<string | undefined> {
  if (fromSource) throw fail("usage", "this airswipe is built from source", "update it with git and `npm run build`, or install a release with install.sh");
  const release = await during("looking for a newer version", latest);
  if (!newer(release)) return undefined;
  if ((await running())?.busy) throw fail("busy", "a phone is in use", "run `airswipe wda down`, then try again");
  const script = await during("downloading the installer", () => installer(release));
  const p = spawn("sh", ["-s", `v${release}`], { stdio: ["pipe", 2, 2], env: { ...process.env, AIRSWIPE_BIN: dirname(process.execPath) } });
  p.stdin!.on("error", () => {}).end(script);
  const code = await new Promise((resolve) => p.on("close", resolve));
  if (code !== 0) throw fail("error", "the update failed", "see the message above; run `airswipe update` again");
  if (await running()) await stop(); // the next command starts the new one
  return release;
}
