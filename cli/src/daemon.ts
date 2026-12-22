import { spawn } from "node:child_process";
import { closeSync, lstatSync, mkdirSync, openSync, readFileSync, renameSync, statSync } from "node:fs";
import { request, type IncomingMessage } from "node:http";
import { dirname } from "node:path";
import { createInterface } from "node:readline";
import { during } from "./busy.ts";
import { CliError, fail, type Failure } from "./errors.ts";
import { daemonPath, logPath, socketPath } from "./paths.ts";
import { version } from "./version.ts";

export interface Event {
  step?: string;
  status: "start" | "ok" | "skip" | "fail" | "info" | "done";
  ms?: number;
  detail?: string;
  error?: Failure;
}

export interface Phone {
  udid: string;
  alias?: string;
  ip?: string;
  /** Can be controlled over Tailscale. Otherwise it only has the app. */
  remote: boolean;
  state: "down" | "starting" | "up";
  since?: string;
  last_error?: Failure;
  signed_wda?: { build: string; expires: string };
}

export interface Check {
  name: string;
  status: "ok" | "warn" | "fail";
  detail?: string;
  fix?: string;
  code?: string;
}

interface Health {
  version: string;
  pid: number;
  uptime_s: number;
  busy: boolean;
  /** The settings changed since it started. */
  stale: boolean;
}

const errno = (e: unknown) => (e as NodeJS.ErrnoException).code;

/** On a shared computer, someone else could create our folder in /tmp and pose as the service. */
function checkSocketFolder(): void {
  const dir = dirname(socketPath());
  let s;
  try {
    s = lstatSync(dir);
  } catch {
    return; // the service creates it
  }
  if (!s.isDirectory() || s.uid !== process.getuid!() || (s.mode & 0o777) !== 0o700)
    throw fail("error", `${dir} must be a folder that only you can open (mode 0700)`, "delete it or correct its mode");
}

function open(method: string, path: string, payload?: string): Promise<IncomingMessage> {
  checkSocketFolder();
  return new Promise((resolve, reject) => {
    request({ socketPath: socketPath(), method, path, headers: { host: "airswipe", ...(payload && { "content-type": "application/json", "content-length": Buffer.byteLength(payload) }) } }, resolve)
      .on("error", reject)
      .end(payload);
  });
}

async function body(res: IncomingMessage): Promise<string> {
  let text = "";
  res.setEncoding("utf8");
  for await (const part of res) text += part;
  return text;
}

async function checked(res: IncomingMessage): Promise<IncomingMessage> {
  if (res.statusCode === 200) return res;
  const text = await body(res);
  let f: Failure & { value?: unknown };
  try {
    f = JSON.parse(text);
  } catch {
    throw fail("error", `the service answered with HTTP ${res.statusCode}`);
  }
  const { value: _, ...failure } = f; // "value" is for WebDriver libraries
  throw new CliError(failure);
}

const lost = () => fail("lost", "the background service stopped", "run `airswipe logs`, then try again");

export async function call<T>(method: string, path: string): Promise<T> {
  try {
    return JSON.parse(await body(await checked(await open(method, path)))) as T;
  } catch (e) {
    throw errno(e) ? lost() : e;
  }
}

/** Sends a request to WDA and returns the "value" of its answer. */
export async function wda(udid: string, method: string, path: string, payload?: string): Promise<unknown> {
  let status: number;
  let text: string;
  try {
    const res = await open(method, `/d/${udid}${path}`, payload);
    status = res.statusCode!;
    text = await body(res);
  } catch (e) {
    throw errno(e) ? lost() : e;
  }
  let answer;
  try {
    answer = JSON.parse(text);
  } catch {
    throw fail("error", `WDA's answer isn't JSON (HTTP ${status})`);
  }
  if (status < 400) return answer?.value;
  const { value, ...own } = answer;
  if (own.code) throw new CliError(own); // from the service, not from WDA
  throw fail("error", `WDA: ${value?.error ?? `HTTP ${status}`}: ${String(value?.message ?? "").trim()}`);
}

/** Yields progress events. Ending the loop closes the connection, which cancels the work. */
export async function* events(method: string, path: string): AsyncGenerator<Event> {
  let res: IncomingMessage | undefined;
  try {
    res = await checked(await open(method, path));
    for await (const line of createInterface({ input: res })) if (line) yield JSON.parse(line) as Event;
  } catch (e) {
    throw errno(e) ? lost() : e;
  } finally {
    res?.destroy();
  }
}

/** The running service, or undefined. */
export async function running(): Promise<Health | undefined> {
  try {
    return JSON.parse(await body(await checked(await open("GET", "/v1/health")))) as Health;
  } catch (e) {
    if (errno(e)) return undefined; // no socket, or it is stopping
    throw e;
  }
}

/** Asks an idle service to stop. Returns false if a phone is in use. */
export async function stop(): Promise<boolean> {
  try {
    await call("POST", "/v1/shutdown");
    return true;
  } catch (e) {
    if (e instanceof CliError && e.failure.code === "busy") return false;
    if (e instanceof CliError && e.failure.code === "lost") return true;
    throw e;
  }
}

/** The error in what the service program wrote before it stopped, if it gave one. */
export function failure(said: string): CliError | undefined {
  if (!said.startsWith("airswiped: {")) return undefined;
  try {
    return new CliError(JSON.parse(said.slice("airswiped: ".length)));
  } catch {
    return undefined;
  }
}

/** Makes sure that a service of our version runs, with the current settings if possible. */
export const ensure = () => during("starting the background service", start);

async function start(): Promise<void> {
  const deadline = Date.now() + 30_000; // an old one may need a while to release a phone
  while (Date.now() < deadline) {
    const health = await running();
    if (health?.version === version && !health.stale) return;
    if (health) {
      const stopping = await stop();
      if (!stopping && health.version === version) return; // new settings wait until the phone is free
      if (!stopping)
        throw fail("version_mismatch", `a service of version ${health.version} is using a phone; this is ${version}`, "run `airswipe wda down`, then try again");
      await Bun.sleep(100);
      continue;
    }
    const log = openLog();
    const before = log.size;
    const child = spawn(daemonPath(), [], { detached: true, cwd: "/", stdio: ["ignore", log.fd, log.fd] });
    closeSync(log.fd);
    let exited: number | null | undefined;
    let missing: Error | undefined;
    child.on("error", (e) => (missing = e));
    child.on("exit", (code) => (exited = code));
    child.unref();
    while (Date.now() < deadline && exited === undefined && !missing) {
      if (await running()) break;
      await Bun.sleep(30);
    }
    if (missing) throw fail("error", `can't start the service: ${missing.message}`, "install airswipe again");
    if (exited !== undefined && exited !== 3) {
      const said = readFileSync(logPath()).subarray(before).toString().trim().split("\n").at(-1) ?? "";
      throw failure(said) ?? fail("not_configured", said.replace(/^airswiped: /, "") || `the service stopped with code ${exited}`, "run `airswipe logs`");
    }
    if (exited === 3) await Bun.sleep(200); // another one is starting or stopping
  }
  throw fail("error", "the background service did not start", "run `airswipe logs`");
}

function openLog(): { fd: number; size: number } {
  const path = logPath();
  mkdirSync(dirname(path), { recursive: true, mode: 0o700 });
  let size = 0;
  try {
    size = statSync(path).size;
    if (size > 1_000_000) {
      renameSync(path, path + ".old");
      size = 0;
    }
  } catch {
    // no log yet
  }
  return { fd: openSync(path, "a", 0o600), size };
}
