// Prints the licenses of everything inside airswipe and airswiped, for the releases: node licenses.mjs > LICENSES.txt
// Reads them from the packages that a build uses. Stops at a license that isn't in `fine`: look at what it asks for first.
import { execFileSync } from "node:child_process";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";

const root = join(import.meta.dirname, "..");
const fine = new Set(["MIT", "MIT-0", "Apache-2.0", "Apache-2.0 WITH LLVM-exception", "BSD-1-Clause", "BSD-2-Clause", "BSD-3-Clause", "ISC", "0BSD", "Zlib", "Unlicense", "CC0-1.0", "Unicode-3.0", "CDLA-Permissive-2.0"]);
// Not permissive, so named one by one. The MPL asks to say where the source of these packages is, and to share changes to
// them. The list has their addresses, and airswipe uses them unchanged.
const checked = { "apple-codesign-quick": "MPL-2.0", "macho-ac": "MPL-2.0" };

const run = (cwd, cmd, ...args) => execFileSync(cmd, args, { cwd: join(root, cwd), encoding: "utf8", maxBuffer: 1 << 28, stdio: ["ignore", "pipe", "inherit"] });
const get = async (url) => {
  const r = await fetch(url);
  if (!r.ok) throw Error(`${url}: ${r.status}`);
  return r.text();
};
const texts = (dir) =>
  readdirSync(dir, { withFileTypes: true })
    .filter((f) => f.isFile() && /^(un)?(licen[sc]e|copying|copyright|notice)/i.test(f.name))
    .map((f) => readFileSync(join(dir, f.name), "utf8"));
/** "MIT OR (Apache-2.0 AND ISC)": one side of an OR is enough. */
const allowed = (license) => {
  const l = license.replace(/ ?\/ ?/g, " OR ");
  return l.split(/ OR (?![^(]*\))/).some((part) => part.replace(/^\((.*)\)$/, "$1").split(" AND ").every((x) => /^\(.* OR .*\)$/.test(x) ? allowed(x.slice(1, -1)) : fine.has(x)));
};
const spdx = (id) => get(`https://raw.githubusercontent.com/spdx/license-list-data/v3.27.0/text/${id}.txt`);

const parts = []; // { name, license, source, texts }

// Go, in airswiped.
const modules = new Map();
for (const [os, arch] of [["darwin", "arm64"], ["linux", "arm64"], ["linux", "amd64"]]) {
  const out = run("daemon", "env", `GOOS=${os}`, `GOARCH=${arch}`, "CGO_ENABLED=0", "go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/airswiped");
  for (const line of out.split("\n").filter(Boolean)) modules.set(line, line.split("\t"));
}
for (const [name, version, dir] of modules.values()) {
  const t = texts(dir);
  if (!t.length) throw Error(`${name} has no license file`);
  if (/GNU (LESSER |AFFERO |LIBRARY )?GENERAL PUBLIC|Mozilla Public/i.test(t.join())) throw Error(`look at the license of ${name}`);
  parts.push({ name: `${name} ${version}`, source: `https://pkg.go.dev/${name}`, texts: t });
}
const go = run("daemon", "go", "env", "GOVERSION").trim().split(/[ -]/)[0];
parts.push({ name: `Go ${go}`, license: "BSD-3-Clause", source: "https://go.dev", texts: [await get(`https://raw.githubusercontent.com/golang/go/${go}/LICENSE`)] });

// Rust, in airswipe-apple.
const crates = new Map();
for (const target of ["aarch64-apple-darwin", "aarch64-unknown-linux-gnu", "x86_64-unknown-linux-gnu"]) {
  const { packages, resolve } = JSON.parse(run("apple", "cargo", "metadata", "--format-version", "1", "--locked", "--filter-platform", target));
  const nodes = new Map(resolve.nodes.map((n) => [n.id, n]));
  const used = new Set();
  const visit = (id) => {
    if (used.has(id)) return;
    used.add(id);
    for (const d of nodes.get(id).deps) if (d.dep_kinds.some((k) => k.kind === null)) visit(d.pkg);
  };
  visit(resolve.root);
  for (const p of packages) if (used.has(p.id) && p.id !== resolve.root) crates.set(p.id, p);
}
for (const p of crates.values()) {
  if (!p.license || !(allowed(p.license) || checked[p.name] === p.license)) throw Error(`look at the license of ${p.name}: ${p.license}`);
  const dir = dirname(p.manifest_path);
  let t = texts(dir);
  // Some packages only name their license.
  if (!t.length) t = await Promise.all(p.license.split(/ OR | ?\/ ?/).map(spdx));
  parts.push({ name: `${p.name} ${p.version}`, license: p.license, source: p.repository ?? `https://crates.io/crates/${p.name}`, by: p.authors.join(", "), texts: t });
}
parts.push({ name: "Rust's standard library", license: "MIT OR Apache-2.0", source: "https://github.com/rust-lang/rust", by: "The Rust Project contributors", texts: await Promise.all(["MIT", "Apache-2.0"].map(spdx)) });

// Bun, in airswipe. The CLI has no other packages.
const { devDependencies, dependencies } = JSON.parse(readFileSync(join(root, "cli/package.json"), "utf8"));
if (dependencies) throw Error("the CLI has packages now; add their licenses here");
parts.push({ name: `Bun ${devDependencies.bun}`, license: "MIT, with parts under other licenses", source: "https://github.com/oven-sh/bun", texts: [await get(`https://raw.githubusercontent.com/oven-sh/bun/bun-v${devDependencies.bun}/LICENSE.md`)] });

const clean = (s) => s.replaceAll("\r", "").trim();
const line = "=".repeat(80);
const byText = new Map();
for (const p of parts) for (const t of new Set(p.texts.map(clean))) byText.set(t, [...(byText.get(t) ?? []), p.name]);

console.log(`airswipe is under the Apache License 2.0:
https://github.com/nicorobinreal/airswipe/blob/main/LICENSE

Its programs contain the software below, under its own licenses. The list comes first, then the texts.
apple-codesign-quick and macho-ac are under the Mozilla Public License 2.0. airswipe uses them unchanged. Their source is
at https://crates.io/crates/apple-codesign-quick and https://crates.io/crates/macho-ac, in the versions listed below.

${line}
The phone app
${line}

${clean(readFileSync(join(root, "app/NOTICE"), "utf8"))}

The licenses are also inside the app, in "licenses" and "web/runtime". Those of iCTRL and Linux are at the end of this file.

${line}
The list
${line}
`);
for (const p of parts.sort((a, b) => a.name.localeCompare(b.name))) console.log([p.name, p.license, p.by && `by ${p.by}`, p.source].filter(Boolean).join("\n    ") + "\n");
for (const [t, names] of byText) console.log(`${line}\n${names.join(", ")}\n${line}\n\n${t}\n`);
console.log(`${line}\niCTRL, in the phone app\n${line}\n\n${clean(readFileSync(join(root, "app/LICENSE-iCTRL"), "utf8"))}`);
console.log(`\n${line}\nLinux and BusyBox, in the phone app\n${line}\n\n${clean(await spdx("GPL-2.0-only"))}`);
