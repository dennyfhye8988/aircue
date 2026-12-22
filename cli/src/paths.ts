import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { existsSync } from "node:fs";

// The daemon uses the same rules, in config.go and server.go.
export const configPath = () =>
  process.env.AIRSWIPE_CONFIG || join(homedir(), ".config", "airswipe", "config.toml");

export function socketPath(): string {
  if (process.env.AIRSWIPE_SOCKET) return process.env.AIRSWIPE_SOCKET;
  const runtime = process.env.XDG_RUNTIME_DIR;
  if (runtime) {
    const path = join(runtime, "airswipe", "d.sock");
    if (Buffer.byteLength(path) < 100) return path;
  }
  return `/tmp/airswipe-${process.getuid!()}/d.sock`;
}

export const dataDir = () =>
  process.env.AIRSWIPE_DATA ||
  (process.platform === "darwin" ? join(homedir(), "Library", "Application Support", "airswipe") : join(homedir(), ".local", "share", "airswipe"));

export const cacheDir = () => process.env.AIRSWIPE_CACHE || join(homedir(), ".cache", "airswipe");
export const logPath = () => join(cacheDir(), "daemon.log");

/** The program that talks to Apple. The service looks for it in the same places. */
export const applePath = () => process.env.AIRSWIPE_APPLE || join(dirname(daemonPath()), "airswipe-apple");

/** The service is next to this program, or in dist/ when running from source. */
export function daemonPath(): string {
  if (process.env.AIRSWIPE_DAEMON) return process.env.AIRSWIPE_DAEMON;
  const beside = join(dirname(process.execPath), "airswiped");
  return existsSync(beside) ? beside : join(import.meta.dir, "..", "dist", "airswiped");
}
