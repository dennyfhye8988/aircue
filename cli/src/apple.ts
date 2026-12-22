import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, renameSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { createInterface } from "node:readline";
import { busy } from "./busy.ts";
import { failure } from "./daemon.ts";
import { fail } from "./errors.ts";
import { daemonPath, dataDir } from "./paths.ts";
import * as settings from "./settings.ts";

interface Team {
  id: string;
  name?: string;
  type?: string;
}

interface Message {
  event: "code" | "done" | "error";
  sms?: boolean;
  numbers?: { id: number; ends: string }[];
  problem?: string;
  code?: string;
  message?: string;
  teams?: Team[];
}

const dir = () => join(dataDir(), "apple");

/** Whether this computer can sign the app. */
export const loggedIn = () => existsSync(join(dir(), "account.json"));

/** Where airswipe-apple is. The service program has it inside, and first makes sure that the data folder fits this version. */
function program(): string {
  const p = spawnSync(daemonPath(), ["helper"], { encoding: "utf8" });
  if (p.status === 0) return p.stdout.trim();
  const said = (p.stderr ?? "").trim().split("\n").at(-1) ?? "";
  throw failure(said) ?? fail("error", said.replace(/^airswiped: /, "") || `can't start the service: ${p.error?.message ?? "no answer"}`, "install airswipe again");
}

/** Runs airswipe-apple, and shows what it is doing. answer replies to its questions, one JSON object per line. */
async function helper(path: string, doing: string, args: string[], input?: object, answer?: (m: Message) => Promise<object>): Promise<Message> {
  const url = settings.get("signing.anisette_url").value as string | null;
  const p = spawn(path, args, { stdio: ["pipe", "pipe", "ignore"], env: { ...process.env, AIRSWIPE_ANISETTE_URL: url ?? "" } });
  const started = new Promise<void>((resolve, reject) => {
    p.on("spawn", resolve);
    p.on("error", () => reject(fail("not_configured", "can't start airswipe-apple", "install airswipe again with install.sh")));
  });
  p.stdin.on("error", () => {});
  await started;
  if (input) p.stdin.write(JSON.stringify(input) + "\n");
  let last: Message | undefined;
  let idle = busy(doing);
  try {
    for await (const line of createInterface({ input: p.stdout })) {
      last = JSON.parse(line) as Message;
      if (last.event !== "code" || !answer) continue;
      idle();
      const reply = await answer(last);
      idle = busy("code" in reply ? "checking the code with Apple" : "asking Apple for a new code");
      p.stdin.write(JSON.stringify(reply) + "\n");
    }
  } finally {
    idle();
    p.kill();
  }
  if (last?.event === "done") return last;
  const fixes: Record<string, string> = {
    login: "check the email and password, and that this computer is online, then run `airswipe login` again",
    session: "run `airswipe login` again",
    certificate: "airswipe never ends other certificates. Use the computer or tool that made it, use another Apple account, or revoke it yourself if nothing needs it",
  };
  throw fail("error", last?.message ? `Apple login: ${last.message}` : "airswipe-apple stopped without an answer", fixes[last?.code ?? ""] ?? "try again");
}

async function ask(question: string, hidden = false): Promise<string> {
  // The terminal itself hides what is typed. It is restored also after Ctrl-C.
  const echo = (on: boolean) => void spawnSync("stty", [on ? "echo" : "-echo"], { stdio: ["inherit", "ignore", "ignore"] });
  const restore = () => {
    echo(true);
    process.stderr.write("\n");
    process.exit(130);
  };
  const rl = createInterface({ input: process.stdin });
  process.stderr.write(question);
  if (hidden) {
    echo(false);
    process.once("SIGINT", restore);
  }
  try {
    return await new Promise((resolve, reject) => {
      rl.once("line", resolve);
      rl.once("close", () => reject(fail("needs_human", "nothing was entered", "run `airswipe login` again")));
    });
  } finally {
    if (hidden) {
      echo(true);
      process.off("SIGINT", restore);
      process.stderr.write("\n");
    }
    rl.removeAllListeners("close");
    rl.close();
  }
}

/** Logs in to Apple, and makes the signing certificate if the account has none. */
export async function login(note: (s: string) => void): Promise<Team> {
  if (settings.get("master").value) throw fail("usage", "this computer follows a master", "log in on the master");
  if (!process.stdin.isTTY) throw fail("needs_human", "logging in to Apple needs a person", "run `airswipe login` in a terminal");
  const path = program(); // before asking for anything
  note("airswipe signs its app with an Apple account. A free one works; a spare one is safest.");
  note("The password goes only to Apple and isn't saved. A server run by iloader's makers helps this computer look");
  note("like a Mac to Apple; it doesn't get your password. To use another: airswipe config set signing.anisette_url URL\n");
  const email = (await ask("Apple account email: ")).trim();
  const password = await ask("Password: ", true);
  if (!email || !password) throw fail("usage", "the email and password can't be empty", "run `airswipe login` again");
  const { teams = [] } = await helper(path, "logging in to Apple", ["login", dir()], { email, password }, async (m) => {
    if (m.problem) note(`Apple said: ${m.problem}`);
    note("If you get more than one code, use the last one.");
    const other = m.sms ? "devices" : m.numbers?.length ? "sms" : "";
    const code = (await ask(`Code from ${m.sms ? "the text message" : "your Apple device"}${other ? ` (or "${other}" to get it ${m.sms ? "on your Apple devices" : "as a text message"})` : ""}: `)).trim();
    if (code === "sms" && m.numbers?.length) return { sms: m.numbers[0]!.id };
    if (code === "devices") return { devices: true };
    return { code: code.replace(/\s/g, "") };
  });
  const chosen = settings.get("signing.team").value;
  const team = teams.length === 1 && !chosen ? teams[0]! : teams.find((t) => t.id === chosen);
  if (!team) {
    const list = teams.map((t) => `${t.id} (${t.name ?? t.type ?? "no name"})`).join(", ") || "none";
    throw fail("not_configured", chosen ? `the account isn't in team ${chosen}; its teams: ${list}` : `the account has these teams: ${list}`, "choose one: airswipe config set signing.team TEAM, then run `airswipe login` again");
  }
  note("  logged in");
  await helper(path, "checking the signing certificate", ["certificate", dir(), team.id]);
  note("  the signing certificate is ready");
  const file = join(dir(), "account.json");
  mkdirSync(dirname(file), { recursive: true, mode: 0o700 });
  writeFileSync(file + ".new", JSON.stringify({ team: team.id }) + "\n", { mode: 0o600 });
  renameSync(file + ".new", file);
  return team;
}
