// What the tool is called and which thesis it answers about. This is the one
// place either is written: the server reads these constants, and
// `npm run brand` writes them into the static page and its manifest
// (dev/brand.ts), which a test keeps in step.

/** The tool's name, as a reader sees it. */
export const NAME = "Recoverability Analysis Q&A";

/** The thesis's title, shown as the one line under the name. */
export const THESIS_TITLE = "Recoverability Analysis of Language-Model-Generated Shell Commands";

/** One sentence for search and link previews. */
export const DESCRIPTION = `Sourced answers to questions about the thesis “${THESIS_TITLE}”.`;

/** The line a link preview reads out for its image. */
export const IMAGE_ALT = `${NAME}: questions answered from the thesis, with sources`;

/** The page's title: the name, then the thesis. */
export const PAGE_TITLE = `${NAME}: ${THESIS_TITLE}`;
