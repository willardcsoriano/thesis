// What the bot reads. The corpus is built from the files sources.txt names,
// and only from files git tracks; superseded material stays out; and the
// section sent with every answer is the current one. Each of these was wrong
// once (an audit of 2027-01-02), so each has a test that fails if it returns.

import { execFileSync } from "node:child_process";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { readSourceList, resolveSources, trackedFiles } from "../ingest/build-index.js";
import { ORIENTATION_ID, retrieve } from "../src/answer.js";
import type { Corpus } from "../src/corpus.js";
import corpusJson from "../src/generated/corpus.json" with { type: "json" };
import { MODE_SETTINGS } from "../src/prompt.js";
import { SearchIndex } from "../src/search.js";

const botDir = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = join(botDir, "..");
const listText = readFileSync(join(botDir, "sources.txt"), "utf8");
const corpus = corpusJson as Corpus;
const corpusFiles = [...new Set(corpus.chunks.map((c) => c.path))].sort();

/** Files and folders that must never be a source again, and why. */
const KEPT_OUT: Array<[RegExp, string]> = [
  [/^thesis 1\//, "the Thesis 1 proposal, its slides and outline are superseded"],
  [/^prototype\/build-order\.md$/, "its status says the held-out evaluation does not exist"],
  [/^prototype\/README\.md$/, "its status table says the held-out evaluation does not exist"],
  [/^README\.md$/, "a team list and a directory tree"],
  [/^docs\/session\.md$/, "a git-ignored handoff note"],
  [/^docs\/retrospective\.md$/, "a session process log"],
  [/^research-methods\//, "frozen records and other authors' papers"],
  [/^\.claude\//, "agent configuration"],
  [/\.pptx$/i, "no slide deck is a source"],
];

describe("sources.txt", () => {
  it("names no superseded or private file", () => {
    const named = readSourceList(listText).flat();
    for (const [pattern, why] of KEPT_OUT) {
      expect(named.filter((path) => pattern.test(path)), why).toEqual([]);
    }
  });

  it("names only files git tracks, and the corpus is built from exactly those", () => {
    const tracked = trackedFiles(repoRoot);
    const resolved = resolveSources(listText, tracked);
    expect(corpusFiles.filter((file) => !tracked.has(file)), "files in the corpus that git does not track").toEqual([]);
    expect(corpusFiles).toEqual(resolved);
  });

  it("keeps superseded material out of the built corpus", () => {
    for (const [pattern, why] of KEPT_OUT) {
      expect(corpusFiles.filter((path) => pattern.test(path)), why).toEqual([]);
    }
  });
});

describe("readSourceList", () => {
  it("reads one path per line, with comments, blank lines and alternatives", () => {
    expect(readSourceList("# a comment\n\ndocs/a.md\n  thesis 2/paper.html  \nnew/b.md | old/b.md\n")).toEqual([
      ["docs/a.md"],
      ["thesis 2/paper.html"],
      ["new/b.md", "old/b.md"],
    ]);
  });

  it.each(["docs/*.md", "docs/**", "docs/a?.md", "docs/[ab].md", "docs/{a,b}.md", "!docs/a.md"])(
    "refuses the pattern or exclusion %s",
    (line) => {
      expect(() => readSourceList(`docs/a.md\n${line}\n`)).toThrow(/pattern or an exclusion/);
    },
  );

  it.each(["/etc/passwd", "../outside.md", "docs/../../outside.md", "docs/a.md |", "| docs/a.md"])(
    "refuses %s, which is not a path inside the repository",
    (line) => {
      expect(() => readSourceList(line)).toThrow(/not a path inside the repository/);
    },
  );
});

describe("resolveSources", () => {
  const tracked = new Set(["docs/a.md", "docs/b.md", "old/c.md"]);

  it("returns the named files that are tracked, sorted and once each", () => {
    expect(resolveSources("docs/b.md\ndocs/a.md\ndocs/b.md\n", tracked)).toEqual(["docs/a.md", "docs/b.md"]);
  });

  it("takes the first alternative that is tracked", () => {
    expect(resolveSources("new/c.md | old/c.md\n", tracked)).toEqual(["old/c.md"]);
    expect(resolveSources("docs/a.md | docs/b.md\n", tracked)).toEqual(["docs/a.md"]);
  });

  it("stops, naming every line, when a line names no tracked file", () => {
    expect(() => resolveSources("docs/a.md\ndocs/gone.md\nx.md | y.md\n", tracked)).toThrow(
      /git does not track[^]*docs\/gone\.md[^]*x\.md \| y\.md/,
    );
  });

  it("stops on an empty list", () => {
    expect(() => resolveSources("# nothing\n", tracked)).toThrow(/names no files/);
  });
});

// The real thing: a repository with a tracked file, a git-ignored file and a
// file nobody added, and the build run on it as a process.
describe("the build, on a repository with untracked files", () => {
  let repo = "";
  const git = (...args: string[]) =>
    execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", ...args], {
      cwd: repo,
      encoding: "utf8",
      env: { ...process.env, GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_SYSTEM: "/dev/null" },
    });
  const put = (path: string, text: string) => {
    mkdirSync(dirname(join(repo, path)), { recursive: true });
    writeFileSync(join(repo, path), text);
  };
  /** Runs the real build script on the stand-in repository. */
  const build = (sources: string): { status: number; output: string; corpus: Corpus | null } => {
    put("qa-bot/sources.txt", sources);
    rmSync(join(repo, "qa-bot/src/generated"), { recursive: true, force: true });
    let status = 0;
    let output = "";
    try {
      output = execFileSync(process.execPath, ["--import", "tsx", join(repo, "qa-bot/ingest/build-index.ts")], {
        cwd: botDir,
        encoding: "utf8",
        stdio: ["ignore", "pipe", "pipe"],
      });
    } catch (err) {
      const failed = err as { status: number; stdout: string; stderr: string };
      status = failed.status;
      output = failed.stdout + failed.stderr;
    }
    let built: Corpus | null = null;
    try {
      built = JSON.parse(readFileSync(join(repo, "qa-bot/src/generated/corpus.json"), "utf8")) as Corpus;
    } catch {
      built = null;
    }
    return { status, output, corpus: built };
  };

  beforeAll(() => {
    repo = mkdtempSync(join(tmpdir(), "bot-sources-"));
    git("init", "-q");
    put("docs/tracked.md", "## Overview\n\nA tracked document.\n");
    put("docs/ignored.md", "## Overview\n\nA handoff note that git ignores.\n");
    put("docs/new.md", "## Overview\n\nA document nobody has added.\n");
    put(".gitignore", "docs/ignored.md\nqa-bot/src/generated/\nqa-bot/node_modules\n");
    // The build script and what it imports, copied so that it resolves its
    // repository from where it sits, as it does in the real one.
    for (const file of ["ingest/build-index.ts", "ingest/chunk.ts", "src/corpus.ts"]) {
      put(`qa-bot/${file}`, readFileSync(join(botDir, file), "utf8"));
    }
    put("qa-bot/package.json", '{ "type": "module" }\n');
    symlinkSync(join(botDir, "node_modules"), join(repo, "qa-bot/node_modules"));
    git("add", ".gitignore", "docs/tracked.md", "qa-bot");
    git("commit", "-q", "-m", "stand-in");
  });

  afterAll(() => {
    if (repo) rmSync(repo, { recursive: true, force: true });
  });

  it("builds from a tracked file and reports itself clean", () => {
    const { status, output, corpus: built } = build("docs/tracked.md\n");
    expect(status, output).toBe(0);
    expect([...new Set(built!.chunks.map((c) => c.path))]).toEqual(["docs/tracked.md"]);
    expect(built!.dirty).toBe(false);
  });

  it("stops on a git-ignored file that is named, and writes no corpus", () => {
    const { status, output, corpus: built } = build("docs/tracked.md\ndocs/ignored.md\n");
    expect(status).not.toBe(0);
    expect(output).toMatch(/git does not track[^]*docs\/ignored\.md/);
    expect(built).toBeNull();
  });

  it("stops on a file nobody has added", () => {
    const { status, output, corpus: built } = build("docs/tracked.md\ndocs/new.md\n");
    expect(status).not.toBe(0);
    expect(output).toMatch(/git does not track[^]*docs\/new\.md/);
    expect(built).toBeNull();
  });

  it("stops on a pattern that would have swept both in", () => {
    const { status, output, corpus: built } = build("docs/*.md\n");
    expect(status).not.toBe(0);
    expect(output).toMatch(/pattern or an exclusion/);
    expect(built).toBeNull();
  });

  it("reports uncommitted changes when a tracked source was edited", () => {
    put("docs/tracked.md", "## Overview\n\nA tracked document, edited and not committed.\n");
    try {
      const { status, output, corpus: built } = build("docs/tracked.md\n");
      expect(status, output).toBe(0);
      expect(built!.dirty).toBe(true);
    } finally {
      git("checkout", "-q", "--", "docs/tracked.md");
    }
  });

  it("stops when a tracked source cannot be read", () => {
    chmodSync(join(repo, "docs/tracked.md"), 0o000);
    try {
      const { status, corpus: built } = build("docs/tracked.md\n");
      expect(status).not.toBe(0);
      expect(built).toBeNull();
    } finally {
      chmodSync(join(repo, "docs/tracked.md"), 0o644);
    }
  });
});

describe("the section sent with every answer", () => {
  const orientation = corpus.chunks.find((c) => c.id === ORIENTATION_ID);

  it("is the overview of the team's question sheet, and the corpus has it", () => {
    expect(ORIENTATION_ID).toBe("docs/notes/groupmate-faq.md#overview");
    expect(orientation, "the corpus has no section with the orientation's id").toBeDefined();
    expect(orientation!.paragraphs.join(" ").length).toBeGreaterThan(200);
  });

  it("comes first for a question that finds anything, and only once", () => {
    const index = new SearchIndex(corpus.chunks);
    for (const question of ["is there a user study?", "what are the research questions?", "how does undo work"]) {
      const ids = retrieve(index, corpus, { question, history: [], mode: "quick" }).map((c) => c.id);
      expect(ids[0], question).toBe(ORIENTATION_ID);
      expect(ids.filter((id) => id === ORIENTATION_ID), question).toHaveLength(1);
    }
  });

  it("is not the vision document's overview, which describes a user study the thesis no longer has", () => {
    const index = new SearchIndex(corpus.chunks);
    // A question with no word of the vision overview in it: the old
    // orientation would still have been sent.
    const ids = retrieve(index, corpus, { question: "what does round 8 measure", history: [], mode: "quick" }).map((c) => c.id);
    expect(ids).not.toContain("docs/vision.md#overview");
  });
});

describe("the prompt", () => {
  it("does not tell the model that slides are among its sources", () => {
    for (const { system } of Object.values(MODE_SETTINGS)) {
      expect(system).not.toMatch(/slide|speaker notes|proposal-defense/i);
    }
  });
});
