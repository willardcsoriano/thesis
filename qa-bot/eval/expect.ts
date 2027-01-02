// How an entry in a question's "expect" list is matched against a chunk.
//
// An entry is a file ("docs/stack.md": any section of it will do) or one
// section of a file ("docs/stack.md#inference-layer": that section, whole or
// in any of the parts a long section is split into). A file is the weaker
// claim: the paper has well over a hundred sections and some of them come
// back for almost any question, so a question whose answer is one section of
// a long file names the section.

import type { Chunk } from "../src/corpus.js";

/** The file an entry names. */
export function entryPath(entry: string): string {
  const at = entry.indexOf("#");
  return at < 0 ? entry : entry.slice(0, at);
}

/** True when the chunk with this id is what the entry asks for. */
export function matches(entry: string, chunkId: string): boolean {
  if (!entry.includes("#")) return entryPath(chunkId) === entry;
  return chunkId === entry || chunkId.startsWith(`${entry}~`);
}

export interface Expectation {
  /** Entries that at least one chunk of the corpus satisfies. */
  present: string[];
  /** Entries naming a file the corpus does not read, or a section its file no longer has: stale expectations. */
  stale: string[];
}

/**
 * Sorts a question's entries against the corpus. An entry that no chunk
 * satisfies is reported, never dropped: its file was taken out of
 * sources.txt, or its heading was renamed, and either way the question no
 * longer checks what it says. The corpus is built from a fixed list of
 * tracked files, so it does not differ from one branch to the next.
 */
export function resolve(entries: readonly string[], chunks: readonly Chunk[]): Expectation {
  const present: string[] = [];
  const stale: string[] = [];
  for (const entry of entries) {
    if (chunks.some((c) => matches(entry, c.id))) present.push(entry);
    else stale.push(entry);
  }
  return { present, stale };
}
