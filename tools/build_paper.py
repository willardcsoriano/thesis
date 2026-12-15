#!/usr/bin/env python3
"""Builds the paper PDF: joins the source parts into the consolidated HTML, renders it, settles the table-of-contents page numbers, stamps
the page numbers the writing guidelines require, and writes the per-chapter plain-text copy
(text/, by export_text.py) that reviews and pull-request diffs read.

The source of truth is the ordered parts in `thesis 2/consolidated/src/` (front matter, Chapters
1 to 5, references, appendices); `SynapseOS_Paper.html` is generated from them by plain
concatenation and committed because the synapsebot corpus reads it. With no HTML argument, or the
consolidated path itself, the settled table-of-contents page numbers are written back into the
front-matter part, so the parts stay the source. An HTML path elsewhere (an adviser copy built
from a modified temporary file) is built as given and never touches the parts.

Usage: SYNAPSE_CHROMIUM=/usr/bin/chromium tools/venv/bin/python tools/build_paper.py [paper.html] [paper.pdf]
"""
import hashlib
import subprocess
import sys
import tempfile
from pathlib import Path

TOOLS = Path(__file__).resolve().parent
sys.path.insert(0, str(TOOLS))
import export_pdf  # noqa: E402
from stamp_pages import stamp  # noqa: E402

CONSOLIDATED = TOOLS.parent / "thesis 2/consolidated/SynapseOS_Paper.html"
PARTS = sorted((CONSOLIDATED.parent / "src").glob("[0-9][0-9]-*.html"))
STAMP = CONSOLIDATED.parent / ".generated.sha256"  # git-ignored: hash of what the last build wrote
html = Path(sys.argv[1] if len(sys.argv) > 1 else CONSOLIDATED).resolve()
from_parts = html == CONSOLIDATED.resolve()
if from_parts:
    if not PARTS:
        raise SystemExit(f"no source parts in {CONSOLIDATED.parent / 'src'}")
    FRONT, REST = PARTS[0], "".join(p.read_text(encoding="utf-8") for p in PARTS[1:])
    joined = FRONT.read_text(encoding="utf-8") + REST
    # The generated file is overwritten below. Refuse if it was edited directly, so an edit there is
    # never silently lost. It is safe to overwrite when it is what the last build wrote (STAMP holds
    # its hash, refreshed after every TOC pass, so a build that stopped part-way is covered) or what
    # is committed (the parts were edited since).
    if html.exists():
        current = html.read_text(encoding="utf-8")
        digest = hashlib.sha256(html.read_bytes()).hexdigest()
        committed = subprocess.run(
            ["git", "-C", str(TOOLS.parent), "show", "HEAD:" + str(CONSOLIDATED.relative_to(TOOLS.parent))],
            capture_output=True, text=True,
        )
        safe = (
            (STAMP.exists() and STAMP.read_text().strip() == digest)
            or (committed.returncode == 0 and current == committed.stdout)
        )
        if not safe:
            raise SystemExit(
                f"{html} was edited directly; edit the parts in {CONSOLIDATED.parent / 'src'} instead"
                " (move the edit there, or restore the file with git restore, then rebuild)"
            )
    html.write_text(joined, encoding="utf-8")


def restamp():
    STAMP.write_text(hashlib.sha256(html.read_bytes()).hexdigest() + "\n")


if from_parts:
    restamp()
pdf = Path(sys.argv[2] if len(sys.argv) > 2 else html.with_suffix(".pdf")).resolve()

with tempfile.TemporaryDirectory() as td:
    raw = Path(td) / "raw.pdf"
    for attempt in range(1, 6):
        export_pdf.export(html, raw)
        out = subprocess.run([sys.executable, str(TOOLS / "fix_toc.py"), str(html), str(raw)], capture_output=True, text=True, check=True).stdout
        if from_parts:
            restamp()
        print(f"pass {attempt}: {out.strip().splitlines()[-1]}")
        if out.strip().splitlines()[-1] == "0 page numbers changed":
            break
    else:
        raise SystemExit("table of contents did not settle")
    stamp(raw, pdf)
if from_parts:
    # fix_toc only rewrites TOC entries, all of which sit in the front matter: hand them back to it.
    settled = html.read_text(encoding="utf-8")
    if not settled.endswith(REST):
        raise SystemExit("settling the table of contents changed text outside the front matter")
    FRONT.write_text(settled[: len(settled) - len(REST)], encoding="utf-8")
print("wrote", pdf)
subprocess.run([sys.executable, str(TOOLS / "export_text.py"), str(pdf), str(pdf.parent / "text")], check=True)
