// Waits for a person while the phone or the cable changes, with a stand-in for the service.
import { afterEach, beforeEach, expect, test } from "bun:test";
import { chmodSync, mkdtempSync, rmSync } from "node:fs";
import { join } from "node:path";
import { openApp } from "../src/onboard.ts";

const udid = "00001111-AAAA";
const error = (code: string, message: string, fix = "") => Response.json({ code, exit: 1, message, fix }, { status: 500 });
const developer = () => error("needs_human", "not trusted yet", "trust the developer");
const cable = () => error("tunnel_failed", "can't connect over the cable");
const away = () => error("unreachable", "the phone isn't on the cable");
const opened = () => Response.json({});

let dir: string;
let before: string | undefined;
let server: ReturnType<typeof Bun.serve> | undefined;

beforeEach(() => {
  dir = mkdtempSync("/tmp/aw");
  chmodSync(dir, 0o700);
  before = process.env.AIRSWIPE_SOCKET;
  process.env.AIRSWIPE_SOCKET = join(dir, "d.sock");
});
afterEach(() => {
  server?.stop(true);
  if (before === undefined) delete process.env.AIRSWIPE_SOCKET;
  else process.env.AIRSWIPE_SOCKET = before;
  rmSync(dir, { recursive: true, force: true });
});

/** Tries to open the app, which gets these answers in turn, and returns what it asked the person. */
async function asked(answers: (() => Response)[], usb: object[], remote = false): Promise<string> {
  const said: string[] = [];
  server = Bun.serve({
    unix: process.env.AIRSWIPE_SOCKET!,
    fetch(r) {
      const path = new URL(r.url).pathname;
      if (path === "/v1/usb") return Response.json(usb);
      if (path.endsWith("/open")) return answers.shift()!();
      return Response.json({ udid, remote, state: "down" });
    },
  });
  await openApp(udid, (s) => said.push(s), "airswipe device onboard");
  expect(answers).toEqual([]);
  return said.join();
}

test("goes on when the iPhone stops trusting this computer", async () => {
  const said = await asked([developer, cable, opened], [{ udid, trusted: false }]);
  expect(said).toContain("trust the developer");
  expect(said).toContain("tap Trust and enter the passcode");
}, 15_000);

test("goes on when the cable comes out", async () => {
  expect(await asked([away, opened], [])).toContain("Connect the iPhone");
}, 15_000);

test("stops for a problem that a person at the cable can't solve", async () => {
  await expect(asked([cable], [{ udid, trusted: true }])).rejects.toThrow("can't connect over the cable");
});

test("stops if a phone with remote access can't be reached", async () => {
  await expect(asked([away], [], true)).rejects.toThrow("isn't on the cable");
});
