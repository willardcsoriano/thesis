// Writes the name and the thesis title from src/brand.ts into the static
// files that must carry them as plain text: the page (a link preview reads
// its tags without running any script) and the web manifest.
//
// Each place is found by the tag that holds it, and must be found exactly
// once: a place that is missing or doubled stops the run, since writing to a
// guess would leave the old name standing somewhere with nothing to say so.

import { DESCRIPTION, IMAGE_ALT, NAME, PAGE_TITLE, THESIS_TITLE } from "../src/brand.js";

function escapeHtml(text: string): string {
  return text.replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]!);
}

function meta(attribute: "name" | "property", key: string): RegExp {
  return new RegExp(`(<meta ${attribute}="${key}" content=")[^"]*(">)`, "g");
}

/** Where each value goes in the page: the text around it, and the value. */
const PAGE_SLOTS: ReadonlyArray<[label: string, pattern: RegExp, value: string]> = [
  ["<title>", /(<title>)[^<]*(<\/title>)/g, PAGE_TITLE],
  ["description", meta("name", "description"), DESCRIPTION],
  ["application-name", meta("name", "application-name"), NAME],
  ["apple-mobile-web-app-title", meta("name", "apple-mobile-web-app-title"), NAME],
  ["og:site_name", meta("property", "og:site_name"), NAME],
  ["og:title", meta("property", "og:title"), PAGE_TITLE],
  ["og:description", meta("property", "og:description"), DESCRIPTION],
  ["og:image:alt", meta("property", "og:image:alt"), IMAGE_ALT],
  ["twitter:title", meta("name", "twitter:title"), PAGE_TITLE],
  ["twitter:description", meta("name", "twitter:description"), DESCRIPTION],
  ["twitter:image:alt", meta("name", "twitter:image:alt"), IMAGE_ALT],
  ["the name heading", /(<h1 id="site-name">)[^<]*(<\/h1>)/g, NAME],
  ["the thesis title line", /(<p id="thesis-title" class="thesis-title">)[^<]*(<\/p>)/g, THESIS_TITLE],
];

/** The page with every name-bearing place rewritten from src/brand.ts. */
export function stampPage(html: string): string {
  let out = html;
  for (const [label, pattern, value] of PAGE_SLOTS) {
    const found = out.match(pattern)?.length ?? 0;
    if (found !== 1) throw new Error(`index.html: expected one place for ${label}, found ${found}`);
    out = out.replace(pattern, (_all, before: string, after: string) => `${before}${escapeHtml(value)}${after}`);
  }
  return out;
}

/** The manifest with its name and description rewritten from src/brand.ts. */
export function stampManifest(json: string): string {
  const manifest = JSON.parse(json) as Record<string, unknown>;
  for (const key of ["name", "short_name", "description"]) {
    if (typeof manifest[key] !== "string") throw new Error(`manifest.webmanifest: no "${key}" to rewrite`);
  }
  manifest.name = NAME;
  manifest.short_name = NAME;
  manifest.description = DESCRIPTION;
  return `${JSON.stringify(manifest, null, 2)}\n`;
}

/** The static files that carry the name, with the function that rewrites each. */
export const STAMPED: ReadonlyArray<[file: string, stamp: (text: string) => string]> = [
  ["public/index.html", stampPage],
  ["public/manifest.webmanifest", stampManifest],
];
