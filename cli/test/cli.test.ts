// Runs the built programs in an empty environment, without a phone.
import { afterEach, beforeEach, expect, test } from "bun:test";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const bin = join(import.meta.dir, "..", "dist", "airswipe");
let dir: string;
let env: Record<string, string>;

beforeEach(() => {
  dir = mkdtempSync("/tmp/aw"); // socket paths must be short
  env = {
    PATH: process.env.PATH!,
    HOME: dir,
    AIRSWIPE_SOCKET: join(dir, "s", "d.sock"),
    AIRSWIPE_DATA: join(dir, "data"),
    AIRSWIPE_CONFIG: join(dir, "config.toml"),
    AIRSWIPE_CACHE: dir,
    AIRSWIPE_TIMEOUTS_DAEMON_GRACE: "3s", // none stays behind
  };
});
afterEach(() => rmSync(dir, { recursive: true, force: true }));

async function run(...args: string[]) {
  const p = Bun.spawn([bin, ...args], { env, stdout: "pipe", stderr: "pipe" });
  const [out, err] = await Promise.all([new Response(p.stdout).text(), new Response(p.stderr).text()]);
  return { code: await p.exited, out, err, json: () => JSON.parse(out) };
}

function addPhone(udid: string, alias: string) {
  mkdirSync(join(dir, "data", "devices"), { recursive: true });
  writeFileSync(join(dir, "data", "devices", udid + ".json"), JSON.stringify({ udid, alias, ip: "100.64.0.1" }));
}

test("starts the service when needed, only once", async () => {
  const all = await Promise.all(Array.from({ length: 5 }, () => run("status", "--json")));
  for (const r of all) expect([r.code, r.json()]).toEqual([0, []]);
  const started = readFileSync(join(dir, "daemon.log"), "utf8").match(/"msg":"started"/g);
  expect(started?.length).toBe(1);
});

test("finds the phone", async () => {
  expect((await run("wda", "up", "--json")).json().code).toBe("not_configured");
  addPhone("00001111-AAAA", "one");
  expect((await run("status", "0000", "--json")).json().alias).toBe("one");
  const up = await run("wda", "up", "--json"); // without a pairing record
  expect([up.code, up.json().code, up.json().step]).toEqual([17, "not_configured", "resolve"]);
  addPhone("00002222-BBBB", "two");
  expect([(await run("wda", "up")).code, (await run("status", "0000")).code, (await run("status", "two")).code]).toEqual([2, 2, 0]);
  expect((await run("wda", "forward", "one", "--listen", "0.0.0.0:80")).code).toBe(17);
});

test("removes a phone", async () => {
  addPhone("00001111-AAAA", "one");
  expect((await run("device", "remove")).code).toBe(2);
  expect((await run("device", "remove", "one", "--json")).json()).toEqual({ udid: "00001111-AAAA", removed: true });
  expect((await run("status", "--json")).json()).toEqual([]);
});

test("a follower can't change the master's phones", async () => {
  expect((await run("sync", "--json")).json().code).toBe("not_configured"); // no master set
  addPhone("00001111-AAAA", "one");
  expect((await run("config", "set", "master", "mac")).code).toBe(0);
  expect((await run("device", "remove", "one")).err).toContain("do this on the master");
  expect((await run("sync")).err).toContain("phones of its own");
  expect((await run("sync", "serve", "--json")).json().message).toContain("only the master shares");
  expect((await run("status", "--json")).json().length).toBe(1);
});

test("wrong arguments", async () => {
  for (const args of [["fly"], ["wda"], ["status", "a", "b"], ["status", "--wait"], ["--nope"], ["config", "get"], ["config", "set", "x", "1"], ["logs", "-n", "x"], ["toString"]]) {
    const r = await run(...args, "--json");
    expect([args, r.code, r.json().code]).toEqual([args, 2, "usage"]);
  }
  expect(existsSync(join(dir, "daemon.log"))).toBe(false); // none of them started the service
  expect((await run()).out).toContain("airswipe wda up");
});

test("settings", async () => {
  writeFileSync(env.AIRSWIPE_CONFIG!, 'master = "mac"\n[signing]\nteam = "T"\n');
  await run("status");
  const set = await run("config", "set", "apps.blocked", "com.a, com.b", "--json");
  expect(set.json()).toEqual({ "apps.blocked": ["com.a", "com.b"], applied: true });
  expect((await run("config", "set", "timeouts.wda_idle", "5m")).code).toBe(0);
  expect((await run("config", "set", "timeouts.wda_idle", "soon")).code).toBe(2);
  expect((await run("config", "get", "timeouts.wda_idle")).out).toBe("5m\n");
  expect((await run("config", "unset", "timeouts.wda_idle")).code).toBe(0);
  expect((await run("config", "--json")).json()["timeouts.wda_idle"]).toEqual({ value: "10m", source: "default" });
  expect(Bun.TOML.parse(readFileSync(env.AIRSWIPE_CONFIG!, "utf8")) as object).toEqual({ master: "mac", signing: { team: "T" }, apps: { blocked: ["com.a", "com.b"] } });
  expect((await run("status")).code).toBe(0); // the service accepts the file
});

test("a wrong settings file gives its own message", async () => {
  writeFileSync(env.AIRSWIPE_CONFIG!, '[apps]\nblock = ["com.a"]\n');
  const r = await run("status", "--json");
  expect([r.code, r.json().message]).toEqual([17, "settings: unknown setting apps.block"]);
});

test("settings changed by hand apply to a running service", async () => {
  const starts = () => readFileSync(join(dir, "daemon.log"), "utf8").match(/"msg":"started"/g)?.length;
  await run("status");
  await run("status");
  expect(starts()).toBe(1);
  writeFileSync(env.AIRSWIPE_CONFIG!, '[apps]\nblocked = ["com.a"]\n');
  await run("status");
  expect(starts()).toBe(2);
  writeFileSync(env.AIRSWIPE_CONFIG!, "[apps]\nblock = []\n");
  expect((await run("status")).code).toBe(17);
});

test("replaces an idle service of another version", async () => {
  const old = Bun.spawn([join(import.meta.dir, "..", "dist", "airswiped-old")], { env: { ...env, AIRSWIPE_TIMEOUTS_DAEMON_GRACE: "60s" }, stdout: "ignore", stderr: Bun.file(join(dir, "daemon.log")) });
  while (!existsSync(env.AIRSWIPE_SOCKET!)) await Bun.sleep(20);
  expect((await run("status")).code).toBe(0);
  expect(await old.exited).toBe(0);
  expect(readFileSync(join(dir, "daemon.log"), "utf8")).not.toContain("airswiped:");
});

test("refuses a socket folder that others can open", async () => {
  mkdirSync(join(dir, "s"));
  chmodSync(join(dir, "s"), 0o755);
  expect((await run("status")).err).toContain("only you can open");
});

test("missing service program", async () => {
  env.AIRSWIPE_DAEMON = "/nonexistent";
  expect((await run("status")).err).toContain("can't start the service");
});
