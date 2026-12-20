#!/usr/bin/env node
// Fails when a tracked text file contains an em dash (U+2014) or an en dash
// (U+2013). The repository writes ranges and asides with a plain hyphen, a
// comma, a colon, a full stop or parentheses instead, in every language.
//
// Usage:
//   node scripts/check-dashes.mjs [path ...]
//
// With no arguments it checks every file git tracks. Paths given on the
// command line are checked whether or not git tracks them, which makes the
// script usable on a single file while editing.

import { execFileSync } from "node:child_process";
import { readFileSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join, relative, resolve } from "node:path";

const REPO_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");

const BANNED = [
  { code: 0x2014, name: "em dash", escape: "\\u2014" },
  { code: 0x2013, name: "en dash", escape: "\\u2013" },
];

// Extensions that are never text, so the byte scan is unnecessary and a
// chance match in compressed data would only mislead.
const BINARY_EXTENSIONS = new Set([
  ".7z",
  ".avif",
  ".bmp",
  ".bz2",
  ".class",
  ".dll",
  ".dylib",
  ".exe",
  ".gif",
  ".gz",
  ".ico",
  ".jar",
  ".jpeg",
  ".jpg",
  ".lockb",
  ".nupkg",
  ".o",
  ".pdf",
  ".png",
  ".snupkg",
  ".so",
  ".tar",
  ".tgz",
  ".webp",
  ".woff",
  ".woff2",
  ".zip",
]);

function trackedFiles() {
  const raw = execFileSync("git", ["ls-files", "-z"], {
    cwd: REPO_ROOT,
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
  return raw.split("\0").filter(Boolean);
}

function filesFromArguments(paths) {
  return paths.map((path) => {
    const absolute = resolve(process.cwd(), path);
    return relative(REPO_ROOT, absolute);
  });
}

function isBinary(buffer, name) {
  const dot = name.lastIndexOf(".");
  if (dot !== -1 && BINARY_EXTENSIONS.has(name.slice(dot).toLowerCase())) {
    return true;
  }
  const limit = Math.min(buffer.length, 8000);
  for (let index = 0; index < limit; index += 1) {
    if (buffer[index] === 0) {
      return true;
    }
  }
  return false;
}

function position(text, offset) {
  const before = text.slice(0, offset);
  const line = before.split("\n").length;
  const column = offset - (before.lastIndexOf("\n") + 1) + 1;
  return { line, column };
}

const problems = [];
let checked = 0;

const requested = process.argv.slice(2);
const candidates = requested.length > 0 ? filesFromArguments(requested) : trackedFiles();

for (const name of candidates) {
  const absolute = join(REPO_ROOT, name);
  let stats;
  try {
    stats = statSync(absolute);
  } catch {
    continue;
  }
  if (!stats.isFile()) {
    continue;
  }

  const buffer = readFileSync(absolute);
  if (isBinary(buffer, name)) {
    continue;
  }
  checked += 1;

  const text = buffer.toString("utf8");
  for (const banned of BANNED) {
    const character = String.fromCharCode(banned.code);
    let offset = text.indexOf(character);
    while (offset !== -1) {
      const { line, column } = position(text, offset);
      const lineText = text.slice(text.lastIndexOf("\n", offset) + 1).split("\n")[0];
      problems.push({
        file: name,
        line,
        column,
        name: banned.name,
        escape: banned.escape,
        excerpt: lineText.trim().slice(0, 120),
      });
      offset = text.indexOf(character, offset + 1);
    }
  }
}

if (problems.length === 0) {
  console.log(`dashes: ${checked} text files checked, no em dash (U+2014) and no en dash (U+2013)`);
  process.exit(0);
}

for (const problem of problems) {
  console.error(
    `${problem.file}:${problem.line}:${problem.column}: ${problem.name} (${problem.escape})`,
  );
  console.error(`  ${problem.excerpt}`);
}

console.error(
  `\ndashes: ${problems.length} ${problems.length === 1 ? "dash" : "dashes"} in ${checked} text files.`,
);
console.error("Rewrite each one with a comma, a colon, a full stop, parentheses, or a plain hyphen.");
process.exit(1);
