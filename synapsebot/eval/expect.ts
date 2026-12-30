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
  /** Entries naming a section its file no longer has: a stale expectation. */
  stale: string[];
}

/**
 * Sorts a question's entries against the corpus. An entry whose file is not
 * in the corpus is dropped, since branches differ in which files exist; one
 * whose file is there but whose section is not is reported, never dropped,
 * so a renamed heading cannot quietly empty a question's list.
 */
export function resolve(entries: readonly string[], chunks: readonly Chunk[]): Expectation {
  const paths = new Set(chunks.map((c) => c.path));
  const present: string[] = [];
  const stale: string[] = [];
  for (const entry of entries) {
    if (!paths.has(entryPath(entry))) continue;
    if (chunks.some((c) => matches(entry, c.id))) present.push(entry);
    else stale.push(entry);
  }
  return { present, stale };
}
