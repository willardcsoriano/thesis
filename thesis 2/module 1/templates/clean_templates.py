"""Build clean blank copies of the course's action plan templates (AP1-AP3).

Usage: python clean_templates.py   (needs python-docx)

Reads the originals in ../references/, which keep the content the course issued (only their
metadata's creator and last-saved-by fields were removed, #195), and
writes the cleaned blanks beside this script. The templates' layout and wording are kept;
only their accidents are removed: stray pen-ink strokes, line numbering, filler lines, a
three-column section, mixed paper sizes, and typos. The term code becomes "<term code>", and
the author fields in the file's metadata are blanked.
"""
from pathlib import Path

import docx
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.shared import Mm, Pt

HERE = Path(__file__).resolve().parent
SRC = HERE.parent / "references"


def replace_span(p, old, new):
    """Replace text that may be split across runs, keeping the first affected run's format."""
    runs = p.runs
    full = "".join(r.text for r in runs)
    start = full.find(old)
    if start < 0:
        raise SystemExit(f"text not found: {old!r} in {full!r}")
    end, pos, first = start + len(old), 0, True
    for r in runs:
        r_start, r_end = pos, pos + len(r.text)
        pos = r_end
        if r_end <= start or r_start >= end:
            continue
        a, b = max(start, r_start) - r_start, min(end, r_end) - r_start
        r.text = r.text[:a] + (new if first else "") + r.text[b:]
        first = False


def all_paragraphs(d):
    yield from d.paragraphs
    for t in d.tables:
        for row in t.rows:
            for c in row.cells:
                yield from c.paragraphs


def fix(d, old, new):
    """Replace text wherever it occurs; stop if the template no longer contains it."""
    found = False
    for p in all_paragraphs(d):
        text = "".join(r.text for r in p.runs)
        if old in text and new not in text:  # merged cells repeat a paragraph; fix it once
            replace_span(p, old, new)
            found = True
    if not found:
        raise SystemExit(f"template text not found: {old!r}")


def need(count, what):
    """Stop when a structural fix found nothing to fix: the template has changed."""
    if count == 0:
        raise SystemExit(f"template changed: nothing matched {what}")


def tidy(d):
    """Remove what every template carries by accident, and put it on A4 paper.

    Returns how many of each one-template accident it removed, for the caller to check."""
    found = {"ink": 0, "vvvv": 0, "dot": 0}
    # stray pen-ink strokes (they render as dots in AP3's title line)
    for r in list(d.element.body.iter(qn("w:r"))):
        if any((e.get("name") or "").startswith("Ink") for e in r.iter(qn("wp:docPr"))):
            r.getparent().remove(r)
            found["ink"] += 1
    # the originals' metadata names the person who last saved them; this repository is public
    d.core_properties.author = ""
    d.core_properties.last_modified_by = ""
    first = d.sections[0]
    for s in d.sections:
        # A4 throughout: the templates mix Letter and A4, and AP2 and AP3 say to use A4
        landscape = s.page_width > s.page_height
        s.page_width, s.page_height = (Mm(297), Mm(210)) if landscape else (Mm(210), Mm(297))
        # one set of margins: AP3's last section has a 7.5-inch bottom margin
        s.top_margin, s.bottom_margin = first.top_margin, first.bottom_margin
        s.left_margin, s.right_margin = first.left_margin, first.right_margin
        for ln in s._sectPr.findall(qn("w:lnNumType")):  # AP2 prints line numbers
            s._sectPr.remove(ln)
        for cols in s._sectPr.findall(qn("w:cols")):  # AP3's last section has 3 columns
            for c in list(cols):
                cols.remove(c)
            for a in ("w:num", "w:equalWidth"):
                cols.attrib.pop(qn(a), None)
    for t in d.tables:
        # AP2's table floats; a floating table that breaks across pages repeats the text
        # after it on every page. In the text flow it breaks like any other table.
        for pos in t._tbl.tblPr.findall(qn("w:tblpPr")):
            t._tbl.tblPr.remove(pos)
        # a row is read as one unit: never split it across a page break
        for row in t.rows:
            row._tr.get_or_add_trPr().append(OxmlElement("w:cantSplit"))
        # repeat the column headings on a continuation page
        t.rows[0]._tr.get_or_add_trPr().append(OxmlElement("w:tblHeader"))
    for p in list(d.paragraphs):
        text = p.text.strip()
        if text and set(text) <= {"v"}:  # AP1's line of typed "vvvv..."
            p._element.getparent().remove(p._element)
            found["vvvv"] += 1
        elif text == ".":  # AP3's lone dot; the empty line keeps the title off the table
            for r in p.runs:
                r.text = ""
            found["dot"] += 1
    return found


# ---------- AP1 ----------
# All three are built before any is saved, so a changed template leaves the blanks as they were.
built = {}

d = docx.Document(SRC / "AP1_3Q2324 CoverPage.docx")
need(tidy(d)["vvvv"], 'AP1\'s line of "vvvv"')
replace_span(d.paragraphs[2], "3Q2324", "<term code>")
fix(d, "Group<enter groupcode>", "Group <enter group code>")
fix(d, "ActionPlan", "Action Plan")
fix(d, "Coverpage", "Cover Page")
dashes = 0
for p in d.tables[0].rows[0].cells[0].paragraphs:  # member line 3 ends in a stray "-"
    if p.text.startswith("3.___") and "-" in p.text:
        for r in p.runs:
            r.text = r.text.replace("-", "").rstrip() if "_" not in r.text else r.text
        dashes += 1
need(dashes, 'the "-" after member line 3')
built["AP1_CoverPage.docx"] = d

# ---------- AP2 ----------
d = docx.Document(SRC / "AP2_3Q2324 ACTIVITIES.docx")
tidy(d)
replace_span(d.paragraphs[0], "3Q2324", "<term code>")
fix(d, "ActionPlan", "Action Plan")
fix(d, "Coments", "Comments")
fix(d, "etc.,and", "etc., and")
fix(d, "StatusReportWk7", "Status Report Wk7")
built["AP2_Activities.docx"] = d

# ---------- AP3 ----------
d = docx.Document(SRC / "AP3_3Q2324 DELIVERABLES.docx")
found = tidy(d)
need(found["ink"], "AP3's pen-ink strokes")
need(found["dot"], 'AP3\'s lone "."')
replace_span(d.paragraphs[2], "3Q2324", "<term code>")
d.paragraphs[2].paragraph_format.space_after = Pt(6)
fix(d, "up 2 pages", "up to 2 pages")
fix(d, "ich shall", "which shall")
fix(d, "ActionPlan", "Action Plan")
fix(d, "AP1, AP2, and AP3.", "AP1, AP2, and AP3.)")
fix(d, "(Format will be specified) by Course Coordinato)r",
    "(Format will be specified by Course Coordinator)")
fix(d, "Status ReportWk7", "Status Report Wk7")
fix(d, "by Week7", "by Week 7")
fix(d, "By Week10", "by Week 10")
notes = 0
for p in d.paragraphs:  # the note sat in a column and lost its end to a negative indent
    if p.text.startswith("Note:"):
        p.paragraph_format.right_indent = 0
        p.paragraph_format.left_indent = 0
        p.alignment = WD_ALIGN_PARAGRAPH.LEFT
        notes += 1
need(notes, 'AP3\'s "Note:" paragraph')
# the form asks for 12pt: the mandatory headings and their dates were 8-10pt. The small
# "(Format will be specified...)" notes and the roman numerals keep their size.
t = d.tables[0]
for row in (4, 7, 10):
    need(sum("Mandatory" in p.text for p in t.rows[row].cells[1].paragraphs), f'"Mandatory" in AP3 row {row}')
    for p in t.rows[row].cells[1].paragraphs:
        if "Mandatory" in p.text:
            for r in p.runs:
                if r.text.strip() and not r.text.strip().rstrip(".").isupper():
                    r.font.size = Pt(12)
    for p in t.rows[row].cells[2].paragraphs:
        for r in p.runs:
            r.font.size = Pt(12)
built["AP3_Deliverables.docx"] = d
for name, doc in built.items():
    doc.save(HERE / name)
print("wrote", sorted(built))
