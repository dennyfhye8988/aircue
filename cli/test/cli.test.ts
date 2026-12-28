// Runs the built programs in an empty environment, without a phone.
import { afterEach, beforeEach, expect, test } from "bun:test";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

const bin = join(import.meta.dir, "..", "dist", "aircue");
let dir: string;
let env: Record<string, string>;

beforeEach(() => {
  dir = mkdtempSync("/tmp/aw"); // socket paths must be short
  env = {
    PATH: process.env.PATH!,
    HOME: dir,
    AIRCUE_SOCKET: join(dir, "s", "d.sock"),
    AIRCUE_DATA: join(dir, "data"),
    AIRCUE_CONFIG: join(dir, "config.toml"),
    AIRCUE_CACHE: dir,
    AIRCUE_TIMEOUTS_DAEMON_GRACE: "3s", // none stays behind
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
  expect(up.err).not.toContain("\x1b"); // shows what is going on only in a terminal
  addPhone("00002222-BBBB", "two");
  expect([(await run("wda", "up")).code, (await run("status", "0000")).code, (await run("status", "two")).code]).toEqual([2, 2, 0]);
  expect((await run("wda", "forward", "one", "--listen", "0.0.0.0:80")).code).toBe(17);
});

test("a phone with only the apps", async () => {
  addPhone("00001111-AAAA", "one");
  writeFileSync(join(dir, "data", "devices", "00003333-CCCC.json"), JSON.stringify({ udid: "00003333-CCCC", alias: "apps" }));
  expect((await run("status", "apps", "--json")).json()).toMatchObject({ remote: false, state: "down" });
  expect((await run("status", "apps")).out).toContain("only the app");
  expect((await run("wda", "up", "--json")).json().message).toContain("pairing record"); // chose the other phone
  const up = await run("wda", "up", "apps", "--json");
  expect([up.code, up.json().fix]).toEqual([17, expect.stringContaining("onboard --remote")]);
  expect((await run("doctor", "apps", "--json")).json().checks[0]).toMatchObject({ name: "remote", status: "ok" });
  expect((await run("device", "remove", "apps")).out).toContain("app stays on the phone");
});

test("removes a phone", async () => {
  addPhone("00001111-AAAA", "one");
  expect((await run("device", "remove")).code).toBe(2);
  expect((await run("device", "remove", "one", "--json")).json()).toEqual({ udid: "00001111-AAAA", removed: true });
  expect((await run("status", "--json")).json()).toEqual([]);
});

test("a runner can't change the master's phones", async () => {
  expect((await run("sync", "--json")).json().code).toBe("not_configured"); // no master set
  addPhone("00001111-AAAA", "one");
  expect((await run("config", "set", "master", "mac")).code).toBe(0);
  expect((await run("device", "remove", "one")).err).toContain("do this on the master");
  expect((await run("sync")).err).toContain("phones of its own");
  expect((await run("sync", "serve", "--json")).json().message).toContain("only the master shares");
  expect((await run("status", "--json")).json().length).toBe(1);
});

test("wrong arguments", async () => {
  for (const args of [["fly"], ["wda"], ["status", "a", "b"], ["status", "--wait"], ["device", "onboard", "--new-key"], ["--nope"], ["guide"], ["guide", "x"], ["config", "get"], ["config", "set", "x", "1"], ["logs", "-n", "x"], ["toString"], ["status", "a", "--phone", "b"], ["sync", "--phone", "a"], ["wda", "screenshot"], ["wda", "request", "GET"], ["wda", "request", "PUT", "/a"], ["wda", "request", "GET", "a"], ["wda", "request", "GET", "/mjpeg"], ["wda", "request", "POST", "/a", "{"]]) {
    const r = await run(...args, "--json");
    expect([args, r.code, r.json().code]).toEqual([args, 2, "usage"]);
  }
  expect(existsSync(join(dir, "daemon.log"))).toBe(false); // none of them started the service
  expect((await run()).out).toContain("aircue wda up");
});

test("settings", async () => {
  writeFileSync(env.AIRCUE_CONFIG!, 'master = "mac"\n[signing]\nteam = "T"\n');
  await run("status");
  const set = await run("config", "set", "apps.blocked", "com.a, com.b", "--json");
  expect(set.json()).toEqual({ "apps.blocked": ["com.a", "com.b"], applied: true });
  expect((await run("config", "set", "timeouts.wda_idle", "5m")).code).toBe(0);
  expect((await run("config", "set", "timeouts.wda_idle", "soon")).code).toBe(2);
  expect((await run("config", "get", "timeouts.wda_idle")).out).toBe("5m\n");
  expect((await run("config", "unset", "timeouts.wda_idle")).code).toBe(0);
  expect((await run("config", "--json")).json()["timeouts.wda_idle"]).toEqual({ value: "10m", source: "default" });
  expect(Bun.TOML.parse(readFileSync(env.AIRCUE_CONFIG!, "utf8")) as object).toEqual({ master: "mac", signing: { team: "T" }, apps: { blocked: ["com.a", "com.b"] } });
  expect((await run("status")).code).toBe(0); // the service accepts the file
});

test("a wrong settings file gives its own message", async () => {
  writeFileSync(env.AIRCUE_CONFIG!, '[apps]\nblock = ["com.a"]\n');
  const r = await run("status", "--json");
  expect([r.code, r.json().message]).toEqual([17, "settings: unknown setting apps.block"]);
});

test("settings changed by hand apply to a running service", async () => {
  const starts = () => readFileSync(join(dir, "daemon.log"), "utf8").match(/"msg":"started"/g)?.length;
  await run("status");
  await run("status");
  expect(starts()).toBe(1);
  writeFileSync(env.AIRCUE_CONFIG!, '[apps]\nblocked = ["com.a"]\n');
  await run("status");
  expect(starts()).toBe(2);
  writeFileSync(env.AIRCUE_CONFIG!, "[apps]\nblock = []\n");
  expect((await run("status")).code).toBe(17);
});

test("replaces an idle service of another version", async () => {
  const old = Bun.spawn([join(import.meta.dir, "..", "dist", "aircued-old")], { env: { ...env, AIRCUE_TIMEOUTS_DAEMON_GRACE: "60s" }, stdout: "ignore", stderr: Bun.file(join(dir, "daemon.log")) });
  while (!existsSync(env.AIRCUE_SOCKET!)) await Bun.sleep(20);
  expect((await run("status")).code).toBe(0);
  expect(await old.exited).toBe(0);
  expect(readFileSync(join(dir, "daemon.log"), "utf8")).not.toContain("aircued:");
});

test("refuses a socket folder that others can open", async () => {
  mkdirSync(join(dir, "s"));
  chmodSync(join(dir, "s"), 0o755);
  expect((await run("status")).err).toContain("only you can open");
});

test("missing service program", async () => {
  env.AIRCUE_DAEMON = "/nonexistent";
  expect((await run("status")).err).toContain("can't start the service");
});

test("updates itself from a release", async () => {
  const platform = [process.platform, process.arch];
  const build = (version: string) => {
    // Stand-ins: building the real ones needs Xcode and Rust.
    const parts = join(dir, "parts-" + version);
    mkdirSync(parts);
    for (const f of ["aircue.ipa", "aircue-apple-" + platform.join("-")]) writeFileSync(join(parts, f), `${f} of ${version}`);
    const r = Bun.spawnSync([join(import.meta.dir, "..", "build.sh"), ...platform], { env: { ...process.env, AIRCUE_VERSION: version, AIRCUE_PARTS: parts } });
    expect(r.exitCode).toBe(0);
    return join(import.meta.dir, "..", "dist", platform.join("-"));
  };
  const releases = join(dir, "releases");
  const home = join(dir, "bin");
  for (const d of [releases, home]) mkdirSync(d);
  const sh = (cmd: string) => expect(Bun.spawnSync(["sh", "-c", cmd], { cwd: releases }).exitCode).toBe(0);
  const archive = `aircue-${platform.join("-")}.tar.gz`;
  sh(`tar -czf ${archive} -C ${build("0.0.2")} aircue aircued && (shasum -a 256 ${archive} || sha256sum ${archive}) > SHA256SUMS`);
  const old = build("0.0.1");
  sh(`cp ${old}/aircue ${old}/aircued ${home}/`);

  let broken = false;
  // As GitHub does: /latest redirects to the release's page, and a file to where it is stored.
  using server = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    async fetch(q) {
      const { pathname } = new URL(q.url);
      if (pathname === "/r/latest") return Response.redirect("/r/tag/v0.0.2");
      if (pathname === "/r/tag/v0.0.2") return new Response("a page");
      const name = pathname.match(/^\/r\/download\/v0\.0\.2\/([\w.-]+)$/)?.[1];
      if (name) return Response.redirect("/files/" + name);
      const file = Bun.file(join(releases, pathname.replace("/files/", "")));
      if (!pathname.startsWith("/files/") || !(await file.exists())) return new Response("", { status: 404 });
      return new Response(broken && pathname.endsWith(archive) ? "broken" : file);
    },
  });
  const aircue = async (args: string[], from = `http://127.0.0.1:${server.port}/r`) => {
    const p = Bun.spawn([join(home, "aircue"), ...args, "--json"], { env: { ...env, PATH: "/usr/bin:/bin", AIRCUE_RELEASES: from }, stdout: "pipe", stderr: "pipe" });
    const out = await new Response(p.stdout).text();
    return { code: await p.exited, ...JSON.parse(out) };
  };

  expect(await aircue(["update"], "http://127.0.0.1:1")).toMatchObject({ message: "can't reach 127.0.0.1:1", fix: "check that this computer is online" });
  expect((await aircue(["doctor"], "http://127.0.0.1:1")).checks).toMatchObject([{ name: "phone", status: "fail" }, { name: "updates", status: "warn" }]);
  expect((await aircue(["update"], `http://127.0.0.1:${server.port}/none`)).message).toContain("answered with 404");

  // The release's own installer, not one of this version.
  writeFileSync(join(releases, "install.sh"), readFileSync(join(import.meta.dir, "..", "..", "install.sh"), "utf8") + `\n: >${dir}/ran\n`);
  addPhone("00001111-AAAA", "one");
  expect((await aircue(["doctor"])).checks.at(-1)).toMatchObject({ name: "updates", status: "warn", fix: "run `aircue update`" });

  broken = true;
  expect((await aircue(["update"])).message).toBe("the update failed");
  expect((await aircue(["--version"])).version).toBe("0.0.1");

  broken = false;
  expect(await aircue(["update"])).toMatchObject({ version: "0.0.2", updated: true });
  expect((await aircue(["--version"])).version).toBe("0.0.2");
  expect(await aircue(["update"])).toMatchObject({ version: "0.0.2", updated: false });
  expect((await aircue(["status"])).code).toBe(0); // the new service starts
  expect(readdirSync(home).sort()).toEqual(["aircue", "aircued"]);
  expect(existsSync(join(dir, "ran"))).toBe(true); // the release's installer, not one of this version
  const helper = Bun.spawnSync([join(home, "aircued"), "helper"], { env }).stdout.toString().trim();
  expect(readFileSync(helper, "utf8")).toEndWith("of 0.0.2");
  // Leave no stand-ins for a later build by hand.
  for (const f of ["aircue.ipa", "aircue-apple"]) rmSync(join(import.meta.dir, "..", "..", "daemon", "internal", "parts", "files", f));
}, 60_000);

test("help for every command", async () => {
  const main = (await run("--help")).out;
  expect((await run("help")).out).toBe(main);
  const listed = [...main.matchAll(/^  aircue ((?:wda|device|signing|sync|config)? ?[a-z]+)(?=  | [A-Z])/gm)].map((m) => m[1]!.trim());
  for (const name of ["wda up", "wda request", "wda screenshot", "device onboard", "sync", "sync serve", "skill", "doctor", "update", "config"]) expect(listed).toContain(name);
  for (const name of new Set(listed)) {
    const r = await run(...name.split(" "), "--help");
    expect([r.code, r.out.startsWith(`aircue ${name}`), r.out.includes("undefined")]).toEqual([0, true, false]);
    expect((await run("help", ...name.split(" "))).out).toBe(r.out);
  }
});

test("the guides name only commands and settings that exist", async () => {
  const settings = Object.keys((await run("config", "--json")).json());
  for (const name of ["master", "runner"]) {
    const r = await run("guide", name);
    expect([r.code, (await run("guide", name, "--json")).json().guide.trimEnd()]).toEqual([0, r.out.trimEnd()]);
    const used = [...r.out.matchAll(/^aircue (.+)$|`aircue ([^`]+)`/gm)].map((m) => (m[1] ?? m[2])!);
    expect(used.length).toBeGreaterThan(8);
    for (const line of used) {
      const words = line.split(" ");
      if (words[0] === "config" && words[2]) expect(settings).toContain(words[2]);
      const known = words.filter((w) => /^[a-z][a-z-]*$/.test(w)).slice(0, 2).join(" ");
      const help = await run("help", ...known.split(" "));
      expect([line, help.code, /^aircue [a-z]/.test(help.out) || line.startsWith("--")]).toEqual([line, 0, true]);
      for (const option of words.filter((w) => /^--[a-z-]+$/.test(w) && !["--help", "--version"].includes(w))) expect([line, help.out.includes(option)]).toEqual([line, true]);
    }
  }
});

test("prints the skill", async () => {
  const file = readFileSync(join(import.meta.dir, "..", "..", "skills", "aircue", "SKILL.md"), "utf8");
  expect((await run("skill")).out).toBe(file);
});

test("requests to WDA need a started phone", async () => {
  addPhone("00001111-AAAA", "one");
  addPhone("00002222-BBBB", "two");
  expect((await run("status", "--phone", "two", "--json")).json().alias).toBe("two");
  expect((await run("wda", "request", "GET", "/status", "--json")).json().message).toContain("several phones");
  const r = await run("wda", "request", "get", "/status", "--phone", "one", "--json");
  expect([r.code, r.json().code]).toEqual([11, "not_up"]);
  expect((await run("wda", "screenshot", join(dir, "x.png"), "--phone", "one")).code).toBe(11);
  expect(existsSync(join(dir, "x.png"))).toBe(false);
});

test("refuses data of a newer version", async () => {
  expect((await run("status")).code).toBe(0);
  const file = join(dir, "data", "schema");
  expect(readFileSync(file, "utf8")).toBe("1\n");
  expect((await run("status")).code).toBe(0); // the running service has checked it before
  writeFileSync(file, "99\n");
  while (existsSync(env.AIRCUE_SOCKET!)) await Bun.sleep(50); // until the service ends
  for (const command of [["status"], ["sync", "serve"]]) {
    const r = await run(...command, "--json");
    expect([r.code, r.json().code, r.json().fix]).toEqual([19, "version_mismatch", "run `aircue update`"]);
  }
  expect(readFileSync(file, "utf8")).toBe("99\n");
}, 15_000);

test("has the app and aircue-apple inside", async () => {
  const p = Bun.spawnSync([join(dirname(bin), "aircued"), "helper"], { env });
  const path = p.stdout.toString().trim();
  expect(path).toStartWith(join(dir, "parts"));
  expect(Bun.spawnSync([path], { env }).exitCode).not.toBe(null); // runs here
});

test("takes over the settings from when it was called airswipe", async () => {
  delete env.AIRCUE_CONFIG;
  mkdirSync(join(dir, ".config", "airswipe"), { recursive: true });
  writeFileSync(join(dir, ".config", "airswipe", "config.toml"), 'image_dir = "/tmp/mine"\n');
  env.AIRSWIPE_MASTER = "old";
  expect((await run("config", "get", "image_dir")).out).toBe("/tmp/mine\n");
  expect((await run("config", "get", "master")).out).toBe("old\n");
  expect(readFileSync(join(dir, ".config", "aircue", "config.toml"), "utf8")).toContain("mine");
  expect(existsSync(join(dir, ".config", "airswipe", "config.toml"))).toBe(true); // for older versions
  env.AIRCUE_MASTER = "new";
  expect((await run("config", "get", "master")).out).toBe("new\n");
});
