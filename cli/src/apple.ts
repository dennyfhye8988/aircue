import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { createInterface } from "node:readline";
import { bold, busy, cyan, dim, green, red } from "./busy.ts";
import { failure } from "./daemon.ts";
import { CliError, fail } from "./errors.ts";
import { daemonPath, dataDir } from "./paths.ts";
import * as settings from "./settings.ts";
import { followed, inWindow, opened, wait, type Result } from "./window.ts";

interface Team {
  id: string;
  name?: string;
  type?: string;
}

interface Message {
  event: "code" | "full" | "done" | "error";
  sms?: boolean;
  numbers?: { id: number; ends: string }[];
  problem?: string;
  code?: string;
  message?: string;
  teams?: Team[];
  certificates?: string[];
}

const dir = () => join(dataDir(), "apple");

/** Whether this computer can sign the app. */
export const loggedIn = () => existsSync(join(dir(), "account.json"));

/** Where airswipe-apple is. The service program has it inside, and first makes sure that the data folder fits this version. */
function program(): string {
  const p = spawnSync(daemonPath(), ["helper"], { encoding: "utf8" });
  if (p.status === 0) return p.stdout.trim();
  throw serviceError(p);
}

function serviceError(p: { stderr?: string; error?: Error }): Error {
  const said = (p.stderr ?? "").trim().split("\n").at(-1) ?? "";
  return failure(said) ?? fail("error", said.replace(/^airswiped: /, "") || `can't start the service: ${p.error?.message ?? "no answer"}`, "install airswipe again");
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
      if ((last.event !== "code" && last.event !== "full") || !answer) continue;
      idle();
      const reply = await answer(last);
      idle = busy("revoke" in reply ? "revoking that certificate and making a new one" : "code" in reply ? "checking the code with Apple" : "asking Apple for a new code");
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
    certificate: "use that key: airswipe login --key FILE, with a .p12 file from the computer that made the certificate. Or make another certificate, which leaves that one alone: airswipe login --new-certificate",
    key: "use the key of one of those certificates, or make another certificate: airswipe login --new-certificate",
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
  if (hidden) {
    process.once("SIGINT", restore);
    echo(false); // before the question, for fast typing
  }
  process.stderr.write(cyan(question));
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

/** The private key in a file, in a form for airswipe-apple. Asks for the file's password if it has one. */
async function readKey(from: string): Promise<string> {
  const to = join(dir(), "import-key");
  for (let password = "", tries = 0; ; tries++) {
    const p = spawnSync(daemonPath(), ["key", from, to], { encoding: "utf8", input: password });
    if (p.status === 0) return to;
    const e = serviceError(p);
    if (!(e instanceof CliError) || e.failure.code !== "needs_human" || tries === 3) throw e;
    if (tries) process.stderr.write(red("That password is wrong.") + "\n");
    password = await ask(`Password of ${from}: `, true);
  }
}

/** Lets the person choose a certificate to revoke, by typing its name. */
async function askRevoke(names: string[], note: (s: string) => void): Promise<object> {
  note(`\n${bold("Apple allows no more certificates for this account")}\nIt has:`);
  for (const n of names) note(`• ${n}`);
  note(`\nTo make a new one, one of these must be revoked. ${red("That can't be undone, and apps signed with it may stop opening.")}`);
  for (;;) {
    const name = (await ask("Type the name of the one to revoke, or press Return to stop: ")).trim();
    if (!name) throw fail("needs_human", "stopped; no certificate was revoked or made", "to use a certificate that exists: airswipe login --key FILE");
    if (names.includes(name)) return { revoke: name };
    note("None of them has that name.");
  }
}

export interface Options {
  key?: string;
  newCertificate?: boolean;
  /** How long to wait for a person in another window, in ms. */
  timeout?: number;
}

/** Logs in to Apple, in a new window if this isn't a terminal. */
export async function login(note: (s: string) => void, o: Options = {}): Promise<Result | undefined> {
  if (settings.get("master").value) throw fail("usage", "this computer follows a master", "log in on the master");
  if (o.key !== undefined && o.newCertificate) throw fail("usage", "--key uses a certificate that exists, so it doesn't go with --new-certificate");
  const key = o.key === undefined ? undefined : resolve(o.key);
  if (key !== undefined && !existsSync(key)) throw fail("usage", `there is no file ${key}`, "airswipe login --key FILE");
  const args = key !== undefined ? ["--key", key] : o.newCertificate ? ["--new-certificate"] : [];
  program(); // tells problems before anything is opened or asked
  if (process.stdin.isTTY) return followed(args, () => loginHere(note, key, !!o.newCertificate));
  note("Logging in to Apple needs a person. Trying to open a terminal window for them.");
  return inWindow(args, o.timeout ?? 600_000);
}

/** Waits for a login that a person does elsewhere. */
export const waitForLogin = (timeout = 600_000) => wait(timeout, loggedIn());

/** Makes the signing certificate too, if the account has none. */
async function loginHere(note: (s: string) => void, keyFile: string | undefined, newCertificate: boolean): Promise<Result> {
  const path = program(); // before asking for anything
  if (opened() && process.stderr.isTTY) process.stderr.write("\x1b[2J\x1b[H"); // what the shell said while it opened
  note(`\n${bold("Sign in to Apple")}`);
  note("Airswipe signs its iPhone app with your Apple account.\n");
  note("• A free account works. A spare one is safest.");
  note("• Your password goes only to Apple, and isn't saved.");
  note("• Nothing shows while you type the password.");
  note(dim("• A server run by iloader's makers helps this computer look like a Mac to Apple.\n  It doesn't get your password.") + "\n");
  const key = keyFile === undefined ? undefined : await readKey(keyFile);
  try {
    return await withAccount(path, note, key ? ["key", key] : newCertificate ? ["new"] : []);
  } finally {
    if (key) rmSync(key, { force: true });
  }
}

async function withAccount(path: string, note: (s: string) => void, certificate: string[]): Promise<Result> {
  const email = (await ask("Apple account email: ")).trim();
  const password = await ask("Password: ", true);
  if (!email || !password) throw fail("usage", "the email and password can't be empty", "run `airswipe login` again");
  const { teams = [] } = await helper(path, "logging in to Apple", ["login", dir()], { email, password }, async (m) => {
    if (m.problem) note(red(`Apple said: ${m.problem}`));
    note(`\n${bold("Enter the code from Apple")}`);
    note("If you get more than one, use the last one.\n");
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
  note(`\n${green("✓")} Signed in`);
  await helper(path, "checking the signing certificate", ["certificate", dir(), team.id, ...certificate], undefined, (m) => askRevoke(m.certificates ?? [], note));
  note(`${green("✓")} The signing certificate is ready`);
  const file = join(dir(), "account.json");
  mkdirSync(dirname(file), { recursive: true, mode: 0o700 });
  writeFileSync(file + ".new", JSON.stringify({ team: team.id }) + "\n", { mode: 0o600 });
  renameSync(file + ".new", file);
  return { team: team.id, name: team.name };
}
