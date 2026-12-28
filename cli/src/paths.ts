import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { existsSync, lstatSync, readlinkSync, renameSync, symlinkSync } from "node:fs";

const exists = (path: string) => !!lstatSync(path, { throwIfNoEntry: false });

/**
 * The folder "aircue" in parent. If there is only one with the old name, airswipe, it is moved first, and a link stays in
 * its place for older versions. If it can't be moved, it is used where it is. The daemon has the same rules, in
 * files/renamed.go, and either can be first.
 */
function folder(...parent: string[]): string {
  const path = join(...parent, "aircue");
  const old = join(...parent, "airswipe");
  if (exists(path) || !exists(old)) return path;
  if (lstatSync(old).isSymbolicLink() && ["aircue", path].includes(readlinkSync(old))) return path; // moved earlier, and deleted since
  try {
    renameSync(old, path);
  } catch {
    return exists(path) ? path : old; // it exists if the daemon was faster
  }
  try {
    symlinkSync("aircue", old);
  } catch {
    // only older versions need it
  }
  return path;
}

// The daemon uses the same rules, in config.go and server.go.
export const configPath = () =>
  process.env.AIRCUE_CONFIG || join(folder(homedir(), ".config"), "config.toml");

/** It has the old name of aircue, so that a new version finds the service of an old one, and replaces it. */
export function socketPath(): string {
  if (process.env.AIRCUE_SOCKET) return process.env.AIRCUE_SOCKET;
  const runtime = process.env.XDG_RUNTIME_DIR;
  if (runtime) {
    const path = join(runtime, "airswipe", "d.sock");
    if (Buffer.byteLength(path) < 100) return path;
  }
  return `/tmp/airswipe-${process.getuid!()}/d.sock`;
}

export const dataDir = () =>
  process.env.AIRCUE_DATA ||
  (process.platform === "darwin" ? folder(homedir(), "Library", "Application Support") : folder(homedir(), ".local", "share"));

export const cacheDir = () => process.env.AIRCUE_CACHE || folder(homedir(), ".cache");
export const logPath = () => join(cacheDir(), "daemon.log");

/** The service is next to this program, or in dist/ when running from source. */
export function daemonPath(): string {
  if (process.env.AIRCUE_DAEMON) return process.env.AIRCUE_DAEMON;
  const beside = join(dirname(process.execPath), "aircued");
  return existsSync(beside) ? beside : join(import.meta.dir, "..", "dist", "aircued");
}
