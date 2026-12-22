import { mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { dirname } from "node:path";
import { configPath } from "./paths.ts";
import { fail } from "./errors.ts";

type Value = string | string[];
interface Setting {
  default: Value | null;
  /** Says what is allowed if the value is wrong. */
  check?: (v: string) => string | undefined;
}

const duration = (v: string) =>
  /^(\d+(\.\d+)?(ms|s|m|h))+$/.test(v) && /[1-9]/.test(v) ? undefined : "use a time such as 30s, 10m or 1h";

export const settings: Record<string, Setting> = {
  master: { default: null, check: (v) => (/^[0-9A-Za-z][0-9A-Za-z.-]*$/.test(v) ? undefined : "use the master's Tailscale name or IP") },
  network: {
    default: "auto",
    check: (v) => (/^(auto|direct|socks5h?:\/\/.+)$/.test(v) ? undefined : "use auto, direct or socks5://host:port"),
  },
  image_dir: { default: null },
  "timeouts.wda_idle": { default: "10m", check: duration },
  "timeouts.tunnel_grace": { default: "30s", check: duration },
  "timeouts.daemon_grace": { default: "60s", check: duration },
  "apps.blocked": { default: [] },
  "sync.interval": { default: "10m", check: duration },
  "sync.allow_tags": { default: ["tag:ios-runner"] },
  "signing.anisette_url": { default: null, check: (v) => (/^https:\/\/[^\s/]+(\/\S*)?$/.test(v) ? undefined : "use an https:// address") },
  "signing.team": { default: null, check: (v) => (/^[A-Z0-9]{10}$/.test(v) ? undefined : "use the 10-character team ID") },
};

/** Settings of later versions and other commands, which must survive a change. */
type Table = { [key: string]: unknown };

function read(): Table {
  let text: string;
  try {
    text = readFileSync(configPath(), "utf8");
  } catch (e) {
    if ((e as NodeJS.ErrnoException).code === "ENOENT") return {};
    throw e;
  }
  try {
    return Bun.TOML.parse(text) as Table;
  } catch (e) {
    throw fail("not_configured", `${configPath()} is not valid: ${(e as Error).message}`, "correct the file");
  }
}

const envName = (key: string) => "AIRSWIPE_" + key.replace(".", "_").toUpperCase();
const split = (v: string) => v.split(/[ ,]+/).filter(Boolean);

function known(key: string): Setting {
  const s = Object.hasOwn(settings, key) ? settings[key] : undefined;
  if (!s) throw fail("usage", `unknown setting ${key}`, "run `airswipe config` to see all settings");
  return s;
}

export function get(key: string): { value: Value | null; source: "environment" | "file" | "default" } {
  const s = known(key);
  const env = process.env[envName(key)];
  if (env !== undefined && (env !== "" || Array.isArray(s.default)))
    return { value: Array.isArray(s.default) ? split(env) : env, source: "environment" };
  const value = key.split(".").reduce<unknown>((t, k) => (t as Table | undefined)?.[k], read());
  if (value !== undefined) return { value: value as Value, source: "file" };
  return { value: s.default, source: "default" };
}

/** Saves a setting, or removes it if value is undefined. */
export function set(key: string, value: string | undefined): void {
  const s = known(key);
  const problem = value !== undefined && s.check?.(value);
  if (problem) throw fail("usage", `${value} is not valid for ${key}`, problem);
  const all = read();
  const [name, section] = key.split(".").reverse() as [string, string?];
  const table = section ? ((all[section] ??= {}) as Table) : all;
  if (value === undefined) delete table[name];
  else table[name] = Array.isArray(s.default) ? split(value) : value;

  const path = configPath();
  mkdirSync(dirname(path), { recursive: true, mode: 0o700 });
  writeFileSync(path + ".new", toToml(all), { mode: 0o600 }); // a proxy URL can hold a password
  renameSync(path + ".new", path);
}

function toToml(all: Table): string {
  const line = ([k, v]: [string, unknown]) => `${k} = ${JSON.stringify(v)}\n`;
  const isTable = (v: unknown) => typeof v === "object" && v !== null && !Array.isArray(v);
  const entries = Object.entries(all);
  let out = "# Written by `airswipe config set`, which doesn't keep comments.\n";
  out += entries.filter(([, v]) => !isTable(v)).map(line).join("");
  for (const [name, t] of entries.filter(([, v]) => isTable(v)) as [string, Table][]) {
    const lines = Object.entries(t).map(line).join("");
    if (lines) out += `\n[${name}]\n${lines}`;
  }
  return out;
}
