// Retrieval eval over the real corpus: for each question a professor might
// ask, the section that answers it must be among what Claude is shown. Free to
// run (no API calls); it fails when a docs change or a chunking change makes
// the right section unreachable.

import { describe, expect, it } from "vitest";
import { matches, resolve } from "../eval/expect.js";
import questions from "../eval/questions.json" with { type: "json" };
import { retrieve } from "../src/answer.js";
import type { Corpus } from "../src/corpus.js";
import corpusJson from "../src/generated/corpus.json" with { type: "json" };
import { SearchIndex } from "../src/search.js";

const corpus = corpusJson as Corpus;
const index = new SearchIndex(corpus.chunks);

describe("retrieval", () => {
  it.each(questions)("$question", ({ question, expect: entries }) => {
    const { present, stale } = resolve(entries, corpus.chunks);
    // A section that is gone from a file still in the corpus is a stale
    // expectation, and says so; it is never skipped.
    expect(stale, "sections named in eval/questions.json that the corpus no longer has").toEqual([]);
    // A file missing on this branch can't be retrieved; skip rather than fail.
    if (present.length === 0) return;
    const got = retrieve(index, corpus, { question, history: [], mode: "quick" }).map((c) => c.id);
    expect(got.some((id) => present.some((entry) => matches(entry, id))), `retrieved: ${got.join(", ")}`).toBe(true);
  });
});
