// `npm run brand`: after a change to src/brand.ts, rewrites the static page
// and the manifest to match. `npm run brand -- --images` also redraws the
// link-preview image and the icons, which needs Python with Pillow and the
// DejaVu Sans fonts (dev/brand-images.py says what it draws).

import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { NAME, THESIS_TITLE } from "../src/brand.js";
import { STAMPED } from "./brand-stamp.js";

const root = fileURLToPath(new URL("../", import.meta.url));

for (const [file, stamp] of STAMPED) {
  const before = readFileSync(`${root}${file}`, "utf8");
  const after = stamp(before);
  if (after !== before) writeFileSync(`${root}${file}`, after);
  console.log(`${after === before ? "unchanged" : "rewritten"}  ${file}`);
}

if (process.argv.includes("--images")) {
  execFileSync("python3", [`${root}dev/brand-images.py`, NAME, THESIS_TITLE, `${root}public`], { stdio: "inherit" });
}
