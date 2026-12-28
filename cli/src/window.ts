import { spawn } from "node:child_process";
import { mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { during } from "./busy.ts";
import { CliError, fail, type Failure } from "./errors.ts";
import { cacheDir, dataDir } from "./paths.ts";

// A login needs a person at a terminal. An agent has none, so it opens a window, and a file says how
// the login there goes. The same file tells `airswipe login --wait`.

type State =
  | { state: "asked" } // nobody has started it
  | { state: "running"; pid: number; args: string[] }
  | { state: "failed"; failure: Failure }
  | { state: "done"; at: string; team: string; name?: string };

export interface Result {
  team: string;
  name?: string;
}

/** Whether this is the window that was opened for an agent. */
export const opened = () => !!process.env.AIRSWIPE_WINDOW;

const file = () => join(dataDir(), "apple", "login.json");

function read(): State | undefined {
  try {
    return JSON.parse(readFileSync(file(), "utf8")) as State;
  } catch {
    return undefined;
  }
}

function write(s: State): void {
  mkdirSync(dirname(file()), { recursive: true, mode: 0o700 });
  const next = `${file()}.${process.pid}`;
  writeFileSync(next, JSON.stringify(s) + "\n", { mode: 0o600 });
  renameSync(next, file());
}

function alive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

const command = (args: string[]) => ["airswipe", "login", ...args].map((a) => (/^[\w./=:@%+-]+$/.test(a) ? a : quote(a))).join(" ");
const quote = (s: string) => `'${s.replaceAll("'", `'\\''`)}'`;
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Runs a login in this terminal, and lets others follow it. */
export async function followed(args: string[], work: () => Promise<Result>): Promise<Result> {
  write({ state: "running", pid: process.pid, args });
  try {
    const r = await work();
    write({ state: "done", at: new Date().toISOString(), team: r.team, name: r.name });
    return r;
  } catch (e) {
    write({ state: "failed", failure: e instanceof CliError ? e.failure : fail("error", (e as Error).message).failure });
    throw e;
  }
}

/** Waits until the login that was asked for is done. */
export async function wait(ms: number, loggedIn: boolean): Promise<Result | undefined> {
  const end = Date.now() + ms;
  return during("waiting for the login to Apple", async () => {
    for (;;) {
      let s = read();
      if (!s && loggedIn) return undefined; // from before this file existed
      if (s?.state === "running" && !alive(s.pid)) {
        s = read(); // it may have ended normally just now
        if (s?.state === "running") s = { state: "failed", failure: fail("needs_human", "the login was stopped before it was done", "ask the person, then run `airswipe login` again").failure };
      }
      if (s?.state === "done") return { team: s.team, name: s.name };
      if (s?.state === "failed") {
        write({ state: "asked" }); // said once; the next wait is for the next try
        throw new CliError(s.failure);
      }
      if (Date.now() >= end) throw fail("needs_human", "nobody finished the login to Apple in time", "ask the person, then run `airswipe login --wait` to wait longer");
      await sleep(Math.min(300, Math.max(1, end - Date.now())));
    }
  });
}

/** The ways to open a terminal window here, best first. */
function terminals(script: string): string[][] {
  if (process.env.SSH_CONNECTION || process.env.SSH_TTY) return []; // the person is elsewhere
  if (process.platform === "darwin") return [["open", script]];
  if (!process.env.WAYLAND_DISPLAY && !process.env.DISPLAY) return [];
  return [
    ["xdg-terminal-exec", script],
    ["x-terminal-emulator", "-e", script],
    ["gnome-terminal", "--", script],
    ["konsole", "-e", script],
    ["kitty", script],
    ["alacritty", "-e", script],
    ["foot", script],
    ["xterm", "-e", script],
  ].filter(([program]) => Bun.which(program!));
}

function start(argv: string[]): Promise<boolean> {
  return new Promise((resolve) => {
    const p = spawn(argv[0]!, argv.slice(1), { stdio: "ignore", detached: true });
    p.on("error", () => resolve(false));
    p.on("exit", (code) => resolve(code === 0));
    p.unref();
    setTimeout(() => resolve(true), 1000).unref(); // some stay until their window is closed
  });
}

/** Logs in in a new terminal window, and waits for that. */
export async function inWindow(args: string[], ms: number): Promise<Result | undefined> {
  const now = read();
  if (now?.state === "running" && alive(now.pid)) {
    if (now.args.join("\0") === args.join("\0")) return wait(ms, false);
    throw fail("busy", `another login is going on: ${command(now.args)}`, "wait for it with `airswipe login --wait`");
  }
  write({ state: "asked" });
  // The window doesn't get this program's environment.
  const env = Object.entries(process.env).filter(([k]) => k.startsWith("AIRSWIPE_") && k !== "AIRSWIPE_WINDOW").map(([k, v]) => `export ${k}=${quote(v!)}\n`);
  const script = join(cacheDir(), "login.command");
  mkdirSync(cacheDir(), { recursive: true });
  // On a Mac the window stays open by itself.
  const stay = process.platform === "darwin" ? "" : `printf '\\nPress Return to close this window. '\nread -r _\n`;
  writeFileSync(script, `#!/bin/sh\n${env.join("")}export AIRSWIPE_WINDOW=1\n${[process.execPath, "login", ...args].map(quote).join(" ")}\n${stay}`, { mode: 0o700 });
  for (const argv of terminals(script)) {
    if (!(await start(argv))) continue;
    // A window can fail to open without an error, so only trust the login itself.
    const end = Date.now() + 10_000;
    while (Date.now() < end) {
      if (read()?.state !== "asked") return wait(ms, false);
      await sleep(100);
    }
    break; // it may still come; a second window would only confuse
  }
  throw fail("needs_human", "logging in to Apple needs a person, and no terminal window could be opened for them here", `ask them to run \`${command(args)}\` in a terminal on this computer; \`airswipe login --wait\` returns when they are done`);
}
