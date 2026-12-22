import { spawn } from "node:child_process";
import { dirname } from "node:path";
import installer from "../../install.sh" with { type: "text" };
import { during } from "./busy.ts";
import { running, stop, type Check } from "./daemon.ts";
import { fail } from "./errors.ts";
import { version } from "./version.ts";

const repo = "github.com/nicorobinreal/airswipe";
const fromSource = version.includes("dev");

/** The newest release, such as "0.2.0". The repo is private, so this needs gh. */
async function latest(): Promise<string> {
  const p = spawn("gh", ["release", "view", "-R", repo, "--json", "tagName", "--jq", ".tagName"], {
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
  const tag = out.trim();
  if (code === 0 && /^v\d+\.\d+\.\d+$/.test(tag)) return tag.slice(1);
  if (/gh auth login|HTTP 401/.test(err)) throw fail("not_configured", "gh isn't logged in to GitHub", "run `gh auth login`");
  if (/release not found/.test(err)) throw fail("error", "there is no release yet");
  if (/HTTP 40[34]|Could not resolve to a Repository/.test(err))
    throw fail("not_configured", "gh's GitHub account has no access to airswipe", "run `gh auth login` with an account that has access");
  throw fail("error", "can't reach GitHub: " + (err.trim().split("\n")[0] || "no answer"), "check that this computer is online");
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
  const p = spawn("sh", ["-s", `v${release}`], { stdio: ["pipe", 2, 2], env: { ...process.env, AIRSWIPE_BIN: dirname(process.execPath) } });
  p.stdin!.on("error", () => {}).end(installer);
  const code = await new Promise((resolve) => p.on("close", resolve));
  if (code !== 0) throw fail("error", "the update failed", "see the message above; run `airswipe update` again");
  if (await running()) await stop(); // the next command starts the new one
  return release;
}
