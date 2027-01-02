// The tool was first named SynapseBot. Nothing that reaches a visitor may say
// so: not a file of the page or its name, not the server's code and the strings
// in it, not the security headers, and not the text the bot can quote. The
// bytes are searched, so a name in a picture's metadata is found too; a name
// drawn into its pixels is not, and `npm run brand -- --images` is what
// redraws the preview picture from src/brand.ts.

import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { STAMPED } from "../dev/brand-stamp.js";
import type { Corpus } from "../src/corpus.js";
import corpusJson from "../src/generated/corpus.json" with { type: "json" };

const OLD_NAME = /synapse[\s_-]*bot/i;

const botDir = fileURLToPath(new URL("..", import.meta.url));

function filesUnder(folder: string): string[] {
  return readdirSync(join(botDir, folder), { recursive: true, withFileTypes: true })
    .filter((entry) => !entry.isDirectory())
    .map((entry) => relative(botDir, join(entry.parentPath, entry.name)))
    .filter((file) => !file.startsWith(join("src", "generated")))
    .sort();
}

// latin1 maps each byte to one character, so pictures are searched as they are.
const read = (file: string) => readFileSync(join(botDir, file), "latin1");

/** The old name with a little of what surrounds it, or null. */
function found(text: string): string | null {
  const match = OLD_NAME.exec(text);
  return match ? text.slice(Math.max(0, match.index - 40), match.index + 60) : null;
}

const shipped = [...filesUnder("public"), ...filesUnder("src"), ...filesUnder("api"), "vercel.json"];

describe("the old name reaches no visitor", () => {
  it("looks at the page, the server and the headers", () => {
    expect(shipped).toEqual(
      expect.arrayContaining([
        "public/index.html",
        "public/manifest.webmanifest",
        "public/app.js",
        "public/theme.js",
        "public/og-image.png",
        "src/brand.ts",
        "src/prompt.ts",
        "src/app.ts",
        "api/[[...path]].ts",
      ]),
    );
  });

  it.each(shipped)("%s", (file) => {
    expect(found(file), "in the file's name").toBeNull();
    expect(found(read(file))).toBeNull();
  });

  it.each(STAMPED.map(([file]) => file))("%s as `npm run brand` would write it", (file) => {
    const stamp = STAMPED.find(([f]) => f === file)![1];
    const written = stamp(readFileSync(join(botDir, file), "utf8"));
    expect(found(written)).toBeNull();
  });

  it("the text the bot can quote", () => {
    const { chunks } = corpusJson as Corpus;
    expect(chunks.length).toBeGreaterThan(0);
    const named = chunks
      .filter((chunk) => found([chunk.id, chunk.path, chunk.title, ...chunk.paragraphs].join("\n")))
      .map((chunk) => chunk.id);
    expect(named, "sections of the corpus that say the old name").toEqual([]);
  });
});
