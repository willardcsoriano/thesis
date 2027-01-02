// The matching of a question's "expect" entries against chunk ids, which the
// retrieval test and the answer eval both score with.

import { describe, expect, it } from "vitest";
import { entryPath, matches, resolve } from "../eval/expect.js";
import type { Chunk } from "../src/corpus.js";

function chunk(id: string): Chunk {
  return { id, path: id.slice(0, id.indexOf("#")), title: "", anchor: "", paragraphs: ["x"] };
}

describe("matches", () => {
  it("takes a file entry for any section of that file", () => {
    expect(matches("docs/stack.md", "docs/stack.md#overview")).toBe(true);
    expect(matches("docs/stack.md", "docs/stack.md#inference-layer~2")).toBe(true);
    expect(matches("docs/stack.md", "docs/stack.md#")).toBe(true);
  });

  it("does not take a file entry for a file whose name merely starts the same", () => {
    expect(matches("docs/stack.md", "docs/stack.md.bak#overview")).toBe(false);
    expect(matches("docs/stack", "docs/stack.md#overview")).toBe(false);
    expect(matches("README.md", "docs/README.md#overview")).toBe(false);
  });

  it("takes a section entry for that section, whole or in parts", () => {
    expect(matches("paper.html#sec4-3", "paper.html#sec4-3")).toBe(true);
    expect(matches("paper.html#sec4-3", "paper.html#sec4-3~2")).toBe(true);
    expect(matches("paper.html#sec4-3~2", "paper.html#sec4-3~2")).toBe(true);
  });

  it("does not take a section entry for a neighbour, a subsection or another file", () => {
    expect(matches("paper.html#sec4-3", "paper.html#sec4-3-a")).toBe(false);
    expect(matches("paper.html#sec4-3", "paper.html#sec4-30")).toBe(false);
    expect(matches("paper.html#sec4-3~2", "paper.html#sec4-3~20")).toBe(false);
    expect(matches("paper.html#sec4-3", "other.html#sec4-3")).toBe(false);
    expect(matches("paper.html#sec4-3", "paper.html#")).toBe(false);
  });

  it("reads the file out of an entry of either kind", () => {
    expect(entryPath("thesis 2/paper.html#sec1")).toBe("thesis 2/paper.html");
    expect(entryPath("docs/stack.md")).toBe("docs/stack.md");
  });
});

describe("resolve", () => {
  const chunks = [chunk("docs/a.md#one"), chunk("docs/a.md#two~1"), chunk("docs/a.md#two~2")];

  it("keeps entries the corpus satisfies", () => {
    expect(resolve(["docs/a.md", "docs/a.md#two"], chunks)).toEqual({ present: ["docs/a.md", "docs/a.md#two"], stale: [] });
  });

  it("reports an entry whose file is not in the corpus, and does not drop it", () => {
    expect(resolve(["docs/gone.md", "docs/gone.md#one", "docs/a.md"], chunks)).toEqual({
      present: ["docs/a.md"],
      stale: ["docs/gone.md", "docs/gone.md#one"],
    });
  });

  it("reports a section its file no longer has, and does not drop it", () => {
    expect(resolve(["docs/a.md#renamed", "docs/a.md#one"], chunks)).toEqual({ present: ["docs/a.md#one"], stale: ["docs/a.md#renamed"] });
  });

  it("returns nothing for an empty list or an empty corpus", () => {
    expect(resolve([], chunks)).toEqual({ present: [], stale: [] });
    expect(resolve(["docs/a.md#one"], [])).toEqual({ present: [], stale: ["docs/a.md#one"] });
  });
});
