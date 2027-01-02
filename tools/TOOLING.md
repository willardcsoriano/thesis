## Overview

This file tracks which parts of the PDF-export toolchain have been moved into Python (`tools/export_pdf.py`, running inside `tools/venv/`) versus which parts are native, compiled binaries that can never become Python code — they're vendored into `tools/vendor/` instead, so they live inside the repo rather than depending on anything installed system-wide. The short version: all *orchestration logic* (page loading, PDF generation, outline/bookmark generation, page-number lookup) is now Python; the actual browser engine, its shared libraries, the PDF-text-extraction tool, and the fonts are native code and data that Python can only call, never replace. A handful of things remain genuinely irreducible — present on the host machine no matter what — and those are listed separately below.

## Table of Contents

- [Overview](#overview)
- [Exported to Python](#exported-to-python)
- [Vendored, not Python (native binaries/data — `tools/vendor/`)](#vendored-not-python-native-binariesdata-toolsvendor)
- [Genuinely irreducible (can't be vendored away)](#genuinely-irreducible-cant-be-vendored-away)

## Exported to Python

- **`tools/export_pdf.py`** — the single entrypoint. Drives the browser, generates the PDF (including the outline/bookmarks sidebar via a direct `Page.printToPDF` CDP call), and provides `find_page()` for locating a heading's page number in an already-exported PDF.
- **`tools/build_paper.py`** — builds the submission PDF. The paper's source is the ordered parts in `thesis 2/consolidated/src/` (`00-front-matter.html`, `01-chapter-1.html` to `05-chapter-5.html`, `06-references.html`, `07-appendices.html`); the script joins them by plain concatenation into `Recoverability_Analysis_Paper.html` (generated, committed because the Q&A bot (`qa-bot/`) reads it; it refuses to overwrite that file if it was edited directly, so such an edit is never silently lost, and the git-ignored `.generated.sha256` beside it records what the last build wrote). It then renders the HTML through `export_pdf.py`, settles the table-of-contents page numbers with `fix_toc.py`, writes the settled numbers back into the front-matter part (`fix_toc.py` only edits entries that live there), and stamps page numbers with `stamp_pages.py` following the university writing guidelines (`pagelabels.py`): roman numerals for the front matter, Arabic from Chapter 1, bottom centre on the page that carries a major title, top right elsewhere. Run it with `SYNAPSE_CHROMIUM=/usr/bin/chromium tools/venv/bin/python tools/build_paper.py`. Given an HTML path elsewhere it builds that file as is and leaves the parts alone (an adviser copy); give it a PDF path outside the repository too, since the text copy is written beside the PDF (a PDF in `thesis 2/consolidated/` would replace the tracked `text/`). It needs `pypdf` and `reportlab` in the venv (see `requirements.txt`). Keep every table inside the printable width: an overflowing element makes the browser shrink the whole document below 12 pt.
- **`tools/export_text.py`** — run by `build_paper.py` after stamping: writes the built paper as plain text, one file per part (`front-matter.txt`, `chapter-1.txt`, `chapter-2.txt`, `chapter-3.txt`, `references-and-appendices.txt`) under `thesis 2/consolidated/text/`, each page headed by its printed number from `pagelabels.py`. These files are generated, never edited: they exist so reviews read current text, findings can be cited by page, and pull requests show readable wording diffs instead of a binary PDF. Run it alone with `tools/venv/bin/python tools/export_text.py [paper.pdf] [out_dir]`.
- **`playwright`** (pip package, inside `tools/venv/`) — the only real Python dependency. Talks to the vendored Chromium over the DevTools Protocol; replaces the hand-rolled WebSocket/CDP client and the old ad-hoc bash invocation.
- **Page-load waiting, retries, CDP session handling** — previously hand-rolled (and buggy, as of the first hand-rolled attempt this session); now Playwright's job.

## Vendored, not Python (native binaries/data — `tools/vendor/`)

These can't be "exported to Python" because they aren't logic, they're compiled machine code or binary data. Python calls them; it doesn't replace them. Vendoring means the *files* live in the repo instead of the host system, but they still run as native code:

- **`tools/vendor/chromium/`** — the actual Chromium browser binary (`chrome`, ~280 MB) and its bundled resource files. A real web-rendering engine; there is no pure-Python substitute that renders this document's CSS/print layout correctly.
- **`tools/vendor/libs/`** — ~98 shared libraries (`.so` files: NSS, Cairo, Pango, X11, fontconfig, etc.) that the Chromium binary links against at runtime. Resolved once via `apt-get download` + `dpkg -x` (no root, no system install) rather than assuming they're present on the host.
- **`tools/vendor/pdftotext` / `pdfinfo`** — poppler's PDF-text-extraction tools, used by `find_page()` to read page-indexed text back out of a generated PDF. Same vendoring approach as the libs.
- **`tools/vendor/fonts/`** — Liberation and DejaVu font files (Times New Roman substitutes), since no system font config exists in this environment.

## Genuinely irreducible (can't be vendored away)

- **A Python 3 interpreter on the host** — `tools/venv/` is created *from* a system Python; a venv cannot bootstrap itself. This is the one unavoidable host dependency for any of this to run at all.
- **The OS kernel + dynamic linker (`ld.so`) + glibc** — every vendored `.so` file and the Chromium binary still get loaded and executed by the host's own kernel and linker. Vendoring the libraries doesn't vendor the kernel underneath them.
- **Architecture/distro compatibility** — everything in `tools/vendor/` was resolved for this specific machine (Debian 13 Trixie, x86-64). It is not portable to a different CPU architecture or a sufficiently different Linux distribution without re-resolving.
