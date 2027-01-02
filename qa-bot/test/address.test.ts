// The page says where it lives in four tags, which a link preview reads
// without running any script: the canonical link, the preview's own link and
// the picture in its two forms. They must all name one address, or a shared
// link shows one site's title over another's picture.

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

const page = readFileSync(fileURLToPath(new URL("../public/index.html", import.meta.url)), "utf8");

/** The one value of a tag's attribute; the tag must be in the page exactly once. */
function only(tag: RegExp): string {
  const all = [...page.matchAll(tag)];
  expect(all.length, `times in the page: ${tag}`).toBe(1);
  return all[0]![1]!;
}

const canonical = () => only(/<link rel="canonical" href="([^"]*)">/g);

describe("the page's address", () => {
  it("is one https address, at the root of its host", () => {
    const url = new URL(canonical());
    expect(url.protocol).toBe("https:");
    expect(`${url.origin}/`).toBe(canonical());
  });

  it("is the same in the preview's link and under both pictures", () => {
    expect(only(/<meta property="og:url" content="([^"]*)">/g)).toBe(canonical());
    expect(only(/<meta property="og:image" content="([^"]*)">/g)).toBe(`${canonical()}og-image.png`);
    expect(only(/<meta name="twitter:image" content="([^"]*)">/g)).toBe(`${canonical()}og-image.png`);
  });

  it("is named nowhere else in the page", () => {
    expect(page.split(new URL(canonical()).host).length - 1).toBe(4);
  });
});
