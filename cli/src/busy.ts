const err = process.stderr;

/** Colors for a person at a terminal, and plain text for anyone else. */
const color = (code: number) => (text: string) => (err.isTTY && !process.env.NO_COLOR ? `\x1b[${code}m${text}\x1b[0m` : text);
export const [bold, dim, red, green, cyan] = [color(1), color(2), color(31), color(32), color(36)] as const;

const frames = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏";

/** What is going on, innermost last. Only that is shown. */
const doing: { text: string; since: number }[] = [];
let timer: ReturnType<typeof setInterval> | undefined;
let drawn = false;
let frame = 0;

function clear(): void {
  if (drawn) err.write("\r\x1b[2K");
  drawn = false;
}

function draw(): void {
  const now = doing.at(-1);
  const ms = now ? Date.now() - now.since : 0;
  if (!now || ms < 200) return clear(); // most steps are done before anyone could read it
  const line = `${frames[frame++ % frames.length]} ${now.text}${ms >= 5000 ? ` (${Math.floor(ms / 1000)} s)` : ""}`;
  clear();
  err.write(line.slice(0, (err.columns || 80) - 1)); // a longer one would wrap, and couldn't be cleared
  drawn = true;
}

/** Shows in a terminal that something is going on, until the returned function is called. */
export function busy(text: string): () => void {
  if (!err.isTTY) return () => {};
  const entry = { text, since: Date.now() };
  doing.push(entry);
  timer ??= setInterval(draw, 100);
  return () => {
    const i = doing.indexOf(entry);
    if (i < 0) return;
    doing.splice(i, 1);
    clear();
    if (doing.length) return;
    clearInterval(timer);
    timer = undefined;
  };
}

/** Shows text while work runs. */
export async function during<T>(text: string, work: () => Promise<T>): Promise<T> {
  const stop = busy(text);
  try {
    return await work();
  } finally {
    stop();
  }
}

/** Prints a line for a person. */
export function note(text: string): void {
  clear();
  err.write(text + "\n");
}
