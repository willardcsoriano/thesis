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

/**
 * The one thing that still says it: the page's address, in the four tags a
 * link preview reads. The new address does not exist until the host's owner
 * adds it, and a name there cannot be reserved ahead
 * (https://vercel.com/docs/domains/working-with-domains), so pointing these at
 * it first could leave every preview dead. The change that moves them deletes
 * this list; each tag must be there exactly once, so it cannot be left behind.
 */
const OLD_ADDRESS_TAGS = [
  '<link rel="canonical" href="https://synapsebot-thesis.vercel.app/">',
  '<meta property="og:url" content="https://synapsebot-thesis.vercel.app/">',
  '<meta property="og:image" content="https://synapsebot-thesis.vercel.app/og-image.png">',
  '<meta name="twitter:image" content="https://synapsebot-thesis.vercel.app/og-image.png">',
];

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

function withoutOldAddress(page: string): string {
  return OLD_ADDRESS_TAGS.reduce((text, tag) => {
    const parts = text.split(tag);
    expect(parts.length - 1, `times in the page: ${tag}`).toBe(1);
    return parts.join("");
  }, page);
}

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
    const text = read(file);
    expect(found(file === "public/index.html" ? withoutOldAddress(text) : text)).toBeNull();
  });

  it.each(STAMPED.map(([file]) => file))("%s as `npm run brand` would write it", (file) => {
    const stamp = STAMPED.find(([f]) => f === file)![1];
    const written = stamp(readFileSync(join(botDir, file), "utf8"));
    expect(found(file === "public/index.html" ? withoutOldAddress(written) : written)).toBeNull();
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
