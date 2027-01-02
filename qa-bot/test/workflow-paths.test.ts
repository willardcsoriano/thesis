// The workflow that tests and deploys the bot runs only when a path in its two
// `paths` lists changes. A file sources.txt reads that neither list matches
// could change without the deployed bot ever being rebuilt, so every file the
// corpus was built from must be matched by both lists. A path that matches no
// tracked file is dead and misleads the next reader, so that fails too.

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { trackedFiles } from "../ingest/build-index.js";
import type { Corpus } from "../src/corpus.js";
import corpusJson from "../src/generated/corpus.json" with { type: "json" };

const workflow = readFileSync(
  fileURLToPath(new URL("../../.github/workflows/qa-bot.yml", import.meta.url)),
  "utf8",
);

/** The `paths` lists of the workflow, in the order they are written. */
export function pathLists(yaml: string): string[][] {
  const lists: string[][] = [];
  let current: string[] | null = null;
  for (const line of yaml.split("\n")) {
    if (/^\s*paths:\s*$/.test(line)) {
      current = [];
      lists.push(current);
      continue;
    }
    const item = /^\s*-\s*"(.*)"\s*$/.exec(line);
    if (current && item) current.push(item[1]!);
    else current = null;
  }
  return lists;
}

/** A path filter as GitHub reads it: `**` crosses folders, `*` does not. */
export function filterToRegExp(filter: string): RegExp {
  const body = filter
    .split("**")
    .map((part) =>
      part
        .split("*")
        .map((text) => text.replace(/[.+?^${}()|[\]\\]/g, "\\$&"))
        .join("[^/]*"),
    )
    .join(".*");
  return new RegExp(`^${body}$`);
}

const files = [...new Set((corpusJson as Corpus).chunks.map((chunk) => chunk.path))].sort();
const lists = pathLists(workflow);
const tracked = [...trackedFiles(fileURLToPath(new URL("../..", import.meta.url)))];

describe("workflow paths", () => {
  it("reads a filter as GitHub does", () => {
    expect(filterToRegExp("docs/**").test("docs/notes/a.md")).toBe(true);
    expect(filterToRegExp("prototype/*.md").test("prototype/README.md")).toBe(true);
    expect(filterToRegExp("prototype/*.md").test("prototype/pilot/a.md")).toBe(false);
    expect(filterToRegExp("a/stats_round*.txt").test("a/stats_round8x-X.txt")).toBe(true);
    expect(filterToRegExp("README.md").test("READMExmd")).toBe(false);
  });

  it("finds a list for push and one for pull requests, the same", () => {
    expect(lists).toHaveLength(2);
    expect(lists[0]!.length).toBeGreaterThan(0);
    expect(lists[1]).toEqual(lists[0]);
  });

  it("covers every file the corpus is built from", () => {
    expect(files.length).toBeGreaterThan(0);
    for (const list of lists) {
      const filters = list.map(filterToRegExp);
      const missed = files.filter((file) => !filters.some((filter) => filter.test(file)));
      expect(missed, "files in the corpus that no workflow path matches").toEqual([]);
    }
  });

  it("names no path that matches nothing in the repository", () => {
    for (const list of lists) {
      const dead = list.filter((filter) => !tracked.some((file) => filterToRegExp(filter).test(file)));
      expect(dead, "workflow paths that match no tracked file").toEqual([]);
    }
  });

  it("names no path under the closed Thesis 1 folders, which are not sources", () => {
    expect(lists.flat().filter((filter) => filter.startsWith("thesis 1/"))).toEqual([]);
  });
});
