// Logs in with a stand-in for Apple's side, in a stand-in for a terminal window.
import { afterEach, beforeEach, expect, test } from "bun:test";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { generateKeyPairSync } from "node:crypto";
import { dirname, join } from "node:path";

const bin = join(import.meta.dir, "..", "dist", "airswipe");
let dir: string;
let env: Record<string, string>;

function program(name: string, text: string) {
  writeFileSync(join(dir, "bin", name), text, { mode: 0o755 });
}

beforeEach(() => {
  dir = mkdtempSync("/tmp/aw");
  mkdirSync(join(dir, "bin"));
  env = {
    PATH: `${join(dir, "bin")}:${process.env.PATH}`,
    HOME: dir,
    DISPLAY: ":99",
    AIRSWIPE_DATA: join(dir, "data's"), // needs quoting
    AIRSWIPE_CONFIG: join(dir, "config.toml"),
    AIRSWIPE_CACHE: dir,
    AIRSWIPE_DAEMON: join(dir, "bin", "airswiped"),
  };
  program("airswiped", `#!/bin/sh\nif [ "$1" = helper ]; then echo "${dir}/bin/airswipe-apple"; else exec "${dirname(bin)}/airswiped" "$@"; fi\n`);
  program(
    "airswipe-apple",
    `#!/bin/sh
echo "$1 $4" >> "${dir}/calls"
case "$1 $4" in
login*) read -r l; case "$l" in *wrong*) echo '{"event":"error","code":"login","message":"bad password"}'; exit 1;; esac
  echo '{"event":"done","teams":[{"id":"T1","name":"Team"}]}';;
"certificate new") echo '{"event":"full","certificates":["Mac A","Mac B"]}'; read -r l; echo "$l" >> "${dir}/calls"; echo '{"event":"done"}';;
"certificate key") wc -c < "$5" >> "${dir}/calls"; echo '{"event":"done"}';;
*) echo '{"event":"done"}';;
esac
`,
  );
  // The window: a real terminal whose person gives these answers. "CLOSE" closes it.
  program(
    "window",
    `#!/usr/bin/env python3
import json, os, pty, sys
answers = json.load(open("${dir}/answers"))
pid, fd = pty.fork()
if pid == 0: os.execv("/bin/sh", ["sh", sys.argv[-1]])
seen = ""
while True:
    try: data = os.read(fd, 4096)
    except OSError: break
    if not data: break
    seen += data.decode(errors="replace")
    open("${dir}/screen", "a").write(data.decode(errors="replace"))
    if answers and answers[0][0] in seen:
        seen, answer = "", answers.pop(0)[1]
        if answer == "CLOSE": os.close(fd); break
        os.write(fd, (answer + "\\n").encode())
`,
  );
  for (const name of ["open", "xdg-terminal-exec"]) program(name, `#!/bin/sh\n"${dir}/bin/window" "$1" >/dev/null 2>&1 &\n`);
});
afterEach(() => rmSync(dir, { recursive: true, force: true }));

const answers = (...a: [string, string][]) => writeFileSync(join(dir, "answers"), JSON.stringify([["email:", "a@b.c"], ["Password:", "pw"], ...a, ["Press Return", ""]]));
const calls = () => readFileSync(join(dir, "calls"), "utf8").trim().split("\n");

async function login(...args: string[]) {
  const p = Bun.spawn([bin, "login", ...args, "--json"], { env, stdin: "ignore", stdout: "pipe", stderr: "pipe" });
  const [out, err] = await Promise.all([new Response(p.stdout).text(), new Response(p.stderr).text()]);
  return { code: await p.exited, err, ...JSON.parse(out) };
}

test("logs in in a window", async () => {
  answers();
  const waiting = login();
  expect(await waiting).toMatchObject({ code: 0, team: "T1", name: "Team" });
  expect(calls()).toEqual(["login ", "certificate"]);
  expect(await login("--wait")).toMatchObject({ code: 0, team: "T1" }); // also when it was done before
  const screen = readFileSync(join(dir, "screen"), "utf8");
  expect(screen).not.toContain("pw"); // hidden
  expect(screen).toContain("\x1b[1mSign in to Apple\x1b[0m");
  expect(screen).toContain("You can close this window");
  expect(screen).not.toContain("airswipe install"); // the agent does that
});

test("no colors if the person doesn't want them", async () => {
  env.NO_COLOR = "1";
  answers();
  expect((await login()).team).toBe("T1");
  const screen = readFileSync(join(dir, "screen"), "utf8");
  expect(screen).toContain("Sign in to Apple");
  expect(screen).not.toMatch(/\x1b\[\d+m/);
});

test("tells why a login failed, once", async () => {
  writeFileSync(join(dir, "answers"), JSON.stringify([["email:", "a@b.c"], ["Password:", "wrong"], ["Press Return", ""]]));
  expect((await login()).message).toContain("bad password");
  expect(await login("--wait", "--timeout", "1s")).toMatchObject({ code: "needs_human", message: expect.stringContaining("in time") });
  answers();
  const wait = login("--wait", "--timeout", "20s");
  expect((await login()).team).toBe("T1");
  expect((await wait).team).toBe("T1");
});

test("notices a closed window", async () => {
  writeFileSync(join(dir, "answers"), JSON.stringify([["email:", "CLOSE"]]));
  expect(await login()).toMatchObject({ code: "needs_human", message: expect.stringContaining("stopped") });
});

test("no window", async () => {
  env.SSH_CONNECTION = "1";
  const r = await login("--key", "/etc/hosts");
  expect([r.exit, r.fix]).toEqual([12, expect.stringContaining("`airswipe login --key /etc/hosts`")]);
  expect(existsSync(join(dir, "calls"))).toBe(false);
});

test("wrong options", async () => {
  for (const args of [["--key", "/nope"], ["--key", "/etc/hosts", "--new-certificate"], ["--wait", "--new-certificate"], ["--timeout", "soon"]])
    expect([args, (await login(...args)).code]).toEqual([args, "usage"]);
});

test("another certificate, and revoking one only by its name", async () => {
  answers(["name of the one", "Mac"], ["None of them", "Mac B"]);
  expect((await login("--new-certificate")).team).toBe("T1");
  expect(calls()).toEqual(["login ", "certificate new", '{"revoke":"Mac B"}']);
  answers(["name of the one", ""]);
  expect((await login("--new-certificate")).message).toContain("no certificate was revoked");
  expect(calls().slice(3)).toEqual(["login ", "certificate new"]);
});

test("a key from a file", async () => {
  const pem = generateKeyPairSync("rsa", { modulusLength: 2048 }).privateKey.export({ type: "pkcs1", format: "pem" }) as string;
  writeFileSync(join(dir, "my key.pem"), pem);
  answers();
  expect((await login("--key", join(dir, "my key.pem"))).team).toBe("T1");
  expect(calls()[1]).toBe("certificate key");
  expect(Number(calls()[2])).toBeGreaterThan(1100);
  const apple = join(env.AIRSWIPE_DATA!, "apple");
  expect(readdirSync(apple).sort()).toEqual(["account.json", "login.json"]); // the copy is gone
  expect(statSync(join(apple, "login.json")).mode & 0o777).toBe(0o600);

  const made = Bun.spawnSync(["openssl", "req", "-x509", "-key", join(dir, "my key.pem"), "-subj", "/CN=x", "-out", join(dir, "c.pem")]);
  expect(made.exitCode).toBe(0);
  Bun.spawnSync(["openssl", "pkcs12", "-export", "-inkey", join(dir, "my key.pem"), "-in", join(dir, "c.pem"), "-passout", "pass:secret", "-out", join(dir, "k.p12")]);
  writeFileSync(join(dir, "answers"), JSON.stringify([["Password of", "no"], ["is wrong", "secret"], ["email:", "a@b.c"], ["Password:", "pw"], ["Press Return", ""]]));
  expect((await login("--key", join(dir, "k.p12"))).team).toBe("T1");
}, 20_000);
