# Defects 9 to 12: found while closing the agent study's gaps

## Overview

Defects 9 to 12 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): found while closing the agent study's gaps. It was recorded on 2026-10-19. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

Closing the agent study's two coverage gaps (`zip` not modelled, and `while read` loops not resolved) meant reading `tar`, the compressors, the producer resolution, and pipelines against what the tools do. Four shapes lost a file with nothing captured:

| # | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|
| 9 | Running GNU tar on a fixture | `tar -xf a.tar` where the archive has a directory `d/` and a file `d` exists | tar replaces the file with the directory; the analysis saw only the members and recorded nothing for `d` | A file or symlink standing where a directory is extracted is a captured removal; the directories extraction makes are recorded (`855e5a1`) |
| 10 | Reading the tar rule | `tar -c dir --remove-files \| gzip > x.tgz`, `tar -cf x.tar a.txt -C src b --remove-files`, an absolute input | The removals were skipped without `-f`, placed under the last `-C` for every name, or joined under the working directory | Removals are captured wherever the archive goes, each `-C` applies to the names after it, absolute names stay absolute (`855e5a1`) |
| 11 | A while-read test whose producer was `curl` | `curl -s URL \| xargs rm`, `rm $(wget -qO- URL)` | The resolver runs without the network, so the producer's output was empty and read as "nothing to remove" | Network clients count as nondeterministic, so their output is never resolved (`cc783cf`) |
| 12 | `make composecheck` (seed 20261015, K1343), intermittently | `rm -f b.txt \| mv a.txt b.txt` | The stages run at once; when `mv` won, `rm` deleted the moved data and undo moved back from nothing (about one run in thirty to sixty, on the analyzer before this change as well) | A move whose destination an earlier stage overwrites or removes is a captured removal of its source (`cb492c2`) |

Effect on round 7, against the frozen analyzer: 2 of 5,439 decisions differ, both N331 (`find ... \| while read UNDOFILE; do ...; rm "$UNDOFILE"; done`), which ALG strict and capture now protect with a capture instead of asking. None of the four fixes changed a decision. Silent loss stays 0; the sandboxed recovery check restores 631 of 632 executed commands (630 of 631 before, N331 now executed and restored, N024 as before); `make composecheck` on seed 20261015 restores 3,099 of 3,099. The paper's numbers belong to the frozen analyzer and are not changed. Defects 9 to 11 are single-command rule gaps again, found only because new rules sent the work back into old ones; defect 12 is another interaction between parts of a line, and was found by the differential test, as the section "What would find the next one first" of [`../analyzer-defects.md`](../analyzer-defects.md) predicted.
