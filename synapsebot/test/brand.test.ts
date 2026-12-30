// The tool's name and the thesis's title are written once, in src/brand.ts.
// These tests hold the static page, the manifest and the system prompt to it,
// and check that the script that rewrites the static files refuses to guess.

import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { STAMPED, stampManifest, stampPage } from "../dev/brand-stamp.js";
import { DESCRIPTION, NAME, PAGE_TITLE, THESIS_TITLE } from "../src/brand.js";
import { MODE_SETTINGS, MODES } from "../src/prompt.js";

function read(file: string): string {
  return readFileSync(new URL(`../${file}`, import.meta.url), "utf8");
}

const escaped = (text: string) => text.replace(/&/g, "&amp;").replace(/"/g, "&quot;");

describe("the static files", () => {
  it.each(STAMPED.map(([file]) => file))("%s carries the name and title of src/brand.ts (run `npm run brand`)", (file) => {
    const stamp = STAMPED.find(([f]) => f === file)![1];
    const text = read(file);
    expect(stamp(text)).toBe(text);
  });

  it("show the name as the heading and the thesis title under it", () => {
    const page = read("public/index.html");
    expect(page).toContain(`<h1 id="site-name">${escaped(NAME)}</h1>`);
    expect(page).toContain(`<p id="thesis-title" class="thesis-title">${escaped(THESIS_TITLE)}</p>`);
    expect(page).toContain(`<title>${escaped(PAGE_TITLE)}</title>`);
    expect(JSON.parse(read("public/manifest.webmanifest"))).toMatchObject({ name: NAME, short_name: NAME, description: DESCRIPTION });
  });

  it("still ask search engines not to index the page", () => {
    expect(read("public/index.html")).toContain('<meta name="robots" content="noindex, nofollow">');
  });
});

describe("stampPage", () => {
  const page = read("public/index.html");

  it("rewrites every place from a page that holds other words", () => {
    const stale = page.replaceAll(escaped(NAME), "Old Name").replaceAll(escaped(THESIS_TITLE), "Old Title");
    expect(stale).not.toBe(page);
    expect(stampPage(stale)).toBe(page);
  });

  it("stops when a place is missing", () => {
    expect(() => stampPage(page.replace(/<title>[^<]*<\/title>/, ""))).toThrow(/expected one place for <title>, found 0/);
    expect(() => stampPage("")).toThrow(/found 0/);
  });

  it("stops when a place appears twice", () => {
    const doubled = page.replace("</head>", '<meta property="og:title" content="x"></head>');
    expect(() => stampPage(doubled)).toThrow(/expected one place for og:title, found 2/);
  });

  it("escapes what it writes, so a name such as \"Q&A\" leaves the page valid HTML", () => {
    // Every ampersand in the page starts a character reference.
    expect(page).not.toMatch(/&(?!amp;|lt;|gt;|quot;|#\d+;)/);
    expect(page).toContain(`<meta name="application-name" content="${escaped(NAME)}">`);
  });
});

describe("stampManifest", () => {
  it("stops on a manifest with no name to rewrite, or that is not JSON", () => {
    expect(() => stampManifest('{"short_name":"x","description":"y"}')).toThrow(/no "name"/);
    expect(() => stampManifest("not json")).toThrow();
  });

  it("keeps the other fields", () => {
    const out = JSON.parse(stampManifest('{"name":"a","short_name":"b","description":"c","start_url":"/","icons":[{"src":"/i.png"}]}'));
    expect(out).toEqual({ name: NAME, short_name: NAME, description: DESCRIPTION, start_url: "/", icons: [{ src: "/i.png" }] });
  });
});

describe("the system prompt", () => {
  it.each(MODES)("in %s mode names the tool and the thesis by its title, with SynapseOS as the platform", (mode) => {
    const system = MODE_SETTINGS[mode].system;
    expect(system).toContain(`You are ${NAME}`);
    expect(system).toContain(`titled "${THESIS_TITLE}"`);
    expect(system).toContain("it is the platform, not the thesis");
    expect(system).not.toMatch(/thesis called SynapseOS/);
    expect(system).not.toMatch(/SynapseBot/);
  });

  it("asks for the two parts without the labels the page adds", () => {
    const system = MODE_SETTINGS.quick.system;
    expect(system).toContain("[[practice]]");
    expect(system).not.toMatch(/In principle|In practice/);
  });
});
