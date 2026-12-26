import { spawn } from "node:child_process";
import { dirname } from "node:path";
import { during } from "./busy.ts";
import { running, stop, type Check } from "./daemon.ts";
import { fail } from "./errors.ts";
import { version } from "./version.ts";

// Redirects to GitHub, see site/public/_redirects. Also in install.sh.
const releases = process.env.AIRSWIPE_RELEASES || "https://airswipe.dev/releases";
const fromSource = version.includes("dev");

async function get(path: string): Promise<Response> {
  let r: Response;
  try {
    r = await fetch(releases + path, { signal: AbortSignal.timeout(15_000) });
  } catch {
    throw fail("error", `can't reach ${new URL(releases).host}`, "check that this computer is online");
  }
  if (!r.ok) throw fail("error", `${new URL(releases).host} answered with ${r.status}`, "try again later");
  return r;
}

/** The newest release, such as "0.2.0". Its page's address ends in it. */
async function latest(): Promise<string> {
  const { url, body } = await get("/latest");
  await body?.cancel();
  const tag = url.split("/").at(-1)!;
  if (!/^v\d+\.\d+\.\d+$/.test(tag)) throw fail("error", "can't tell which release is the newest");
  return tag.slice(1);
}

/** The installer of that release, which knows what the release needs. */
async function installer(release: string): Promise<string> {
  const script = await (await get(`/download/v${release}/install.sh`)).text();
  if (!script.startsWith("#!/bin/sh")) throw fail("error", "the answer isn't the installer", "run `airswipe update` again");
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
