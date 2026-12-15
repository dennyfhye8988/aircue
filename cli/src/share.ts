import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import { CliError, fail } from "./errors.ts";
import { daemonPath } from "./paths.ts";

/** Shares this computer's phones until Ctrl-C. */
export async function share(ready: (address: string, phones: number) => void, note: (s: string) => void): Promise<void> {
  const p = spawn(daemonPath(), ["share"], { stdio: ["ignore", "pipe", "pipe"] });
  let last = "";
  let asked = false;
  for (const signal of ["SIGINT", "SIGTERM"] as const)
    process.on(signal, () => {
      asked = true;
      p.kill("SIGTERM");
    });
  createInterface({ input: p.stdout }).on("line", (l) => {
    const { address, phones } = JSON.parse(l);
    ready(address, phones);
  });
  createInterface({ input: p.stderr }).on("line", (l) => {
    try {
      const { time, msg, computer, from, reason, error } = JSON.parse(l);
      const what = msg === "sync" ? `${computer} synced` : `${msg} ${from ?? ""} ${reason ?? error ?? ""}`;
      note(`${new Date(time).toLocaleTimeString("sv-SE")} ${what.trim()}`);
    } catch {
      last = l.replace(/^airswiped: /, "");
    }
  });
  const code = await new Promise<number | null>((resolve, reject) => {
    p.on("error", (e) => reject(fail("error", `can't start the service: ${e.message}`, "install airswipe again")));
    p.on("close", resolve);
  });
  if (asked || code === 0) return;
  let failure;
  try {
    failure = JSON.parse(last);
  } catch {
    throw fail("error", last || `sharing stopped with code ${code}`);
  }
  throw new CliError(failure);
}
