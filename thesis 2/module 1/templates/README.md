## Overview

Clean blank copies of the course's Thesis 2 action plan templates (AP1 cover page, AP2 activities, AP3 deliverables), for the group to fill instead of the originals. The originals in `../references/` keep the content the course issued and are never edited; only the creator and last-saved-by fields of their metadata were removed (#195), since this repository is public. These copies keep the originals' layout, wording and required rows, and remove only their accidents: stray ink marks, printed line numbers, filler text, mixed paper sizes and typos. They are built by `clean_templates.py`, so every change from the originals is in that one file and can be re-run when the course issues new templates. The filled action plan is made from these copies, never from the originals.

## Table of Contents

- [Overview](#overview)
- [Files](#files)
- [What differs from the originals](#what-differs-from-the-originals)
- [Rebuilding](#rebuilding)

## Files

- `AP1_CoverPage.docx`, `AP2_Activities.docx`, `AP3_Deliverables.docx`: the clean blanks. The term code reads `<term code>`.
- `clean_templates.py`: builds the three from `../references/`.

## What differs from the originals

- **All three:** A4 paper throughout, since AP2 and AP3 say to use A4 and the originals mixed it with Letter. Table rows never split across a page break, and a table that continues on a second page repeats its column headings. The author and last-modified-by fields in each file's metadata are blanked: the originals name the person who last saved them, and this repository is public.
- **AP1:** the line of typed "vvvv…" under the box is removed, as is the stray "-" after member line 3. "ActionPlan" and "Coverpage" are spelled out.
- **AP2:** printed line numbering is switched off. The table sits in the text flow instead of floating, so the note after it prints once rather than on every page. Fixed: "Coments", "etc.,and", "ActionPlan", "StatusReportWk7".
- **AP3:**
  - Removed the stray pen-ink dots in the title line.
  - The note under the table no longer sits in the middle of a three-column section, and is no longer cut off.
  - The last section's 7.5-inch bottom margin now matches the first section's margins.
  - The mandatory headings and their dates are raised to the 12pt the form asks for.
  - Fixed: "up 2 pages", "ich shall", "Coordinato)r", the unclosed "(Completed and signed…", "ActionPlan", "Status ReportWk7", "by Week7", "By Week10".

## Rebuilding

Needs `python-docx`. From the repository root:

```
python3 "thesis 2/module 1/templates/clean_templates.py"
```

The script stops with an error, before writing any file, if an original no longer contains something it corrects. That covers both the typos and the structural accidents: the ink strokes, the filler lines, the note, and the mandatory rows. An error is the signal that the course has issued new templates and the corrections need checking.
