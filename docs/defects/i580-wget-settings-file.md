# Defect #580: a `wget` settings file named by the line could overwrite a file without asking

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): `wget` reads a settings file before its command line, and a setting there can name a file it writes. A line that chose that file, with `WGETRC`, `SYSTEM_WGETRC` or `HOME`, was still read by its words alone, so `wget -qO- URL` ran as a read while it overwrote the file the setting named. It was recorded on 2026-12-28 and is tracked as issue #580. The other line in that issue, `wget --backups=1`, was already made to ask by #585. The entry below says which command shapes trigger it, what it cost, how it was fixed and what now asks that ran before.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `WGETRC=rc wget -qO- URL`, `SYSTEM_WGETRC=rc wget -qO- URL`, `HOME=dir wget -qO- URL`, with the variable set before the command, by `export`, or by `env`.

**Cost:** a file named only in the settings file was overwritten or appended to (`logfile`), or took the download in place of the URL's name (`output_document`), and undo had nothing to restore.

**Fix:** a `wget` line that gives one of the three variables a new value asks. This also holds through `find -exec` and `xargs`, which otherwise read `wget` by its words.

**What now asks that ran before:** a `wget` line that sets one of the three, including one whose settings file names no file, or does not exist.

**Not covered:** a settings file the environment already names, `~/.wgetrc` included, is the user's standing configuration and is not read. So a setting there that names a file still writes it without being saved first.

**Tests:** `TestWgetSettingsFileTheLineChooses` in `prototype/internal/effects/wget_settings_test.go` (`go test ./internal/effects/ -run TestWgetSettings` from `prototype/`). The three variables were each checked against `wget` 1.25.0 with a local server on 2026-12-28.
