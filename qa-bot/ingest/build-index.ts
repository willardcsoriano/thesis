// Builds src/generated/corpus.json from the files sources.txt allows.
//
// Run from qa-bot/ with `npm run index`. The build refuses to write a
// corpus that contains anything shaped like an email address or an API key:
// the page is public to anyone with the link and the access code, so a leak
// here is a publication.

import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import type { Chunk, Corpus } from "../src/corpus.js";
import { chunkHtml, chunkMarkdown, chunkPptx } from "./chunk.js";

const here = dirname(fileURLToPath(import.meta.url));
const botDir = join(here, "..");
const repoRoot = join(botDir, "..");
const outFile = join(botDir, "src", "generated", "corpus.json");

/** Patterns that must never be published. Each hit fails the build. */
const FORBIDDEN: Array<[string, RegExp]> = [
  ["email address", /[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}/],
  ["Anthropic API key", /sk-ant-[A-Za-z0-9_-]{10,}/],
  ["private key", /-----BEGIN [A-Z ]*PRIVATE KEY-----/],
];

/**
 * The paths sources.txt names, in order. Each line is one path, or
 * "a | b" for a file that has moved: the first alternative git tracks is read.
 * A pattern or an exclusion is refused, so that a file enters the corpus only
 * by being named.
 */
export function readSourceList(text: string): string[][] {
  const lines: string[][] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    if (line.startsWith("!") || /[*?[\]{}]/.test(line)) {
      throw new Error(`sources.txt: "${line}" is a pattern or an exclusion; name each file on a line of its own`);
    }
    const alternatives = line.split("|").map((alt) => alt.trim());
    if (alternatives.some((alt) => !alt || alt.startsWith("/") || alt.split("/").includes(".."))) {
      throw new Error(`sources.txt: "${line}" is not a path inside the repository`);
    }
    lines.push(alternatives);
  }
  return lines;
}

/** Every file git tracks in the repository, relative to its root. */
export function trackedFiles(root: string): Set<string> {
  const out = execFileSync("git", ["ls-files", "-z"], { cwd: root, encoding: "utf8", maxBuffer: 256 * 1024 * 1024 });
  return new Set(out.split("\0").filter(Boolean));
}

/**
 * The files the corpus is built from: the listed paths that git tracks. The
 * working folder is never searched, so a git-ignored or not yet added file
 * cannot enter a local build that then reports itself clean. A line that
 * names no tracked file stops the build: a source that has moved or gone is
 * taken off the list on purpose, not dropped without a word.
 */
export function resolveSources(listText: string, tracked: ReadonlySet<string>): string[] {
  const files = new Set<string>();
  const missing: string[] = [];
  for (const alternatives of readSourceList(listText)) {
    const found = alternatives.find((alt) => tracked.has(alt));
    if (found) files.add(found);
    else missing.push(alternatives.join(" | "));
  }
  if (missing.length) {
    throw new Error(
      "sources.txt names files that git does not track. Add them to git, or take the lines out:\n  " +
        missing.join("\n  "),
    );
  }
  if (files.size === 0) throw new Error("sources.txt names no files");
  return [...files].sort();
}

function git(...args: string[]): string {
  return execFileSync("git", args, { cwd: repoRoot, encoding: "utf8" }).trim();
}

/** Maps an origin remote to its https GitHub URL; other hosts get no links. */
export function githubUrl(remote: string): string | null {
  const m = /github\.com[:/]([^/]+)\/(.+?)(?:\.git)?$/.exec(remote.trim());
  return m ? `https://github.com/${m[1]}/${m[2]}` : null;
}

function originUrl(): string | null {
  try {
    return githubUrl(git("remote", "get-url", "origin"));
  } catch {
    return null;
  }
}

function checkPublishable(chunks: Chunk[]): void {
  const problems: string[] = [];
  for (const chunk of chunks) {
    const text = [chunk.title, ...chunk.paragraphs].join("\n");
    for (const [label, pattern] of FORBIDDEN) {
      if (pattern.test(text)) problems.push(`${chunk.id}: contains an ${label}`);
    }
  }
  if (problems.length) {
    throw new Error(
      "Refusing to build a corpus with private data. Remove it from the source " +
        "or drop the file from sources.txt:\n  " + problems.join("\n  "),
    );
  }
}

function main(): void {
  const files = resolveSources(readFileSync(join(botDir, "sources.txt"), "utf8"), trackedFiles(repoRoot));
  const chunks = files.flatMap((file) => {
    const path = join(repoRoot, file);
    if (/\.pptx$/i.test(file)) return chunkPptx(file, readFileSync(path));
    const text = readFileSync(path, "utf8");
    return /\.html?$/i.test(file) ? chunkHtml(file, text) : chunkMarkdown(file, text);
  });
  checkPublishable(chunks);

  const corpus: Corpus = {
    commit: git("rev-parse", "HEAD"),
    dirty: git("status", "--porcelain", "--", ...files) !== "",
    builtAt: new Date().toISOString(),
    repoUrl: originUrl(),
    chunks,
  };
  mkdirSync(dirname(outFile), { recursive: true });
  writeFileSync(outFile, JSON.stringify(corpus));

  const chars = chunks.reduce((n, c) => n + c.paragraphs.join("").length, 0);
  console.log(
    `corpus: ${files.length} files, ${chunks.length} chunks, ${(chars / 1024).toFixed(0)} KiB of text` +
      ` at ${corpus.commit.slice(0, 7)}${corpus.dirty ? " (uncommitted changes)" : ""}` +
      ` -> ${relative(process.cwd(), outFile)}`,
  );
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) main();
