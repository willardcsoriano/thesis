// Package undo is a best-effort, disk-persisted safety net for CLI mode's
// executed commands, covering two distinct cases by two distinct
// mechanisms.
//
// For Reversible-classified commands (the common case — nothing was
// destructive to begin with, just inconveniently placed), it works by
// snapshotting the command's working directory before and after execution,
// diffing what appeared vs. disappeared, and pairing disappeared/appeared
// paths by basename to reconstruct moves. A path that appears with no
// matching disappeared basename is treated as pure creation (safe to remove
// on undo); a path that disappears with no matching appeared basename can't
// be safely reconstructed from a directory diff alone, so it's recorded but
// left unhandled rather than guessed at. This half does not parse bash
// syntax at all — it only ever looks at directory listings before and
// after, never the command text.
//
// For a specific, narrow slice of Irreversible-classified commands — the
// content-mutating shapes classifier.ContentMutationTargets and
// CpOverwriteTarget recognize (sed -i, awk -i inplace, truncate, a
// truncating redirect, tee without -a, cp onto an existing destination) —
// that the user explicitly confirmed anyway, BackupContent takes a
// full-content copy of the target file(s) immediately before execution, so
// Apply can restore them even though a directory diff would show nothing
// unusual (the file never disappeared, its content just changed in place —
// verified empirically, Session 25: cp overwrites an existing destination's
// same inode, exactly like sed -i, rather than unlinking and recreating it,
// which is why it needs a real content copy and not the cheaper mechanism
// below). This is the "guiltless" half of accurate-and-guiltless (Session
// 24): even a wrongly confirmed "yes" should be recoverable, not just an
// accurately blocked one.
//
// For pure deletions — rm, and (via classifier.TrashTargets and
// internal/precapture's dry run) git clean -f — TrashPreserve takes a cheaper
// path: a hardlink into a holding directory, not a byte-for-byte copy.
// Removing a directory entry (what rm actually does, at the syscall level)
// never touches the target's underlying data, so a hardlink taken
// beforehand keeps that data alive through the deletion at a cost
// independent of the file's size — a whole gigabyte-sized tree costs the
// same to protect as an empty one. This is specifically NOT safe for
// anything that mutates a file's content in place (cp overwrite included,
// per the inode note above) — a hardlink shares the very data being
// overwritten, so it protects nothing in that case; those commands stay on
// the content-copy path.
//
// Two more mechanisms, each suited to what actually changes: BackupMetadata
// records a file's mode/ownership (not its content, and not a deletion
// either) before a confirmed recursive chmod/chown, since only a few bytes
// per file need saving regardless of the file's size. CaptureGitHead
// records the current commit HEAD before a confirmed git reset --hard,
// since git already has its own object store — no file-level backup of any
// kind is needed, just the one commit hash Apply resets back to.
package undo

import (
	"golang.org/x/sys/unix"

	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"synapseos/internal/executor"

	"synapseos/internal/birthtime"
)

// Move is one file or directory this package believes moved from OldPath to
// NewPath, both relative to the Entry's Dir.
type Move struct {
	OldPath string `json:"old_path"`
	NewPath string `json:"new_path"`
	// ID identifies the moved file, taken from OldPath before the command ran. When
	// set, undo moves NewPath back only if it is still that file: a move on a branch
	// that did not run, or after a part that failed, never happened, and moving
	// whatever sits at NewPath onto OldPath would destroy OldPath.
	ID *FileID `json:"id,omitempty"`
	// Born is when that file was made, 0 where the filesystem does not say. A
	// move onto another filesystem removes the original, as a later rm does,
	// and the next file made may be given its number: ID alone then names
	// whatever that is, and undo would not set it aside before writing over it.
	Born int64 `json:"born,omitempty"`
	// NewExisted records whether NewPath existed before the command ran. When the
	// file at NewPath is not the moved one and NewPath is new, what sits there was
	// made by the line (an earlier part replaced the file before moving it, as
	// sed -i does) and is removed; the original comes back from its own capture.
	NewExisted bool `json:"new_existed,omitempty"`
	// Copy is set on a move mv may make by copying, to another filesystem:
	// what arrives at NewPath is then a new file, removed by undo while the
	// original comes back from the trash.
	Copy *MoveCopy `json:"copy,omitempty"`
}

// MoveCopy is what undoing a move that copied needs.
type MoveCopy struct {
	// Saved lists the paths saved in the trash that what arrived was copied
	// from, none for one the line made itself.
	Saved []string `json:"saved,omitempty"`
	// EmptyDir is the mode of the empty folder a folder replaced.
	EmptyDir *os.FileMode `json:"empty_dir,omitempty"`
}

// IDOf returns the identity of the file at p, without following a symlink.
func IDOf(p string) (FileID, bool) {
	fi, err := os.Lstat(p)
	if err != nil {
		return FileID{}, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return FileID{}, false
	}
	return FileID{Dev: uint64(st.Dev), Ino: uint64(st.Ino)}, true
}

// ContentBackup records a full-content backup of one file taken immediately
// before a confirmed content-mutating command ran (sed -i, awk -i inplace,
// truncate, a truncating redirect, tee without -a — see
// classifier.ContentMutationTargets), letting Apply restore the file even
// though the command itself has no undo of its own. Unlike Moves/Created,
// which BuildEntry infers automatically from a before/after directory diff
// for any Reversible command, a ContentBackup only exists for a command the
// classifier flagged Irreversible that the user explicitly confirmed
// anyway — the "guiltless" half of accurate-and-guiltless (Session 24):
// even a wrongly confirmed "yes" should be recoverable, not just an
// accurately blocked one.
type ContentBackup struct {
	Path       string      `json:"path"`        // absolute path to the file that was backed up
	BackupPath string      `json:"backup_path"` // absolute path to the saved copy, empty for a link with no file behind it
	Mode       os.FileMode `json:"mode"`        // the original file's permissions, restored alongside its content
	// LinkText and LinkTarget are set when Path was a symlink: its own text,
	// and the file it resolved to, whose content BackupPath holds. A write
	// through the link (`echo x > link`) changes the target; `sed -i link`
	// replaces the link with a file. Undo restores both: the target's content
	// and the link itself (findings r2-atk7-01, r2-atk6-03).
	LinkText   string `json:"link_text,omitempty"`
	LinkTarget string `json:"link_target,omitempty"`
}

// TrashedItem records a file or directory tree preserved via hardlink (see
// TrashPreserve) immediately before a confirmed deletion ran. Unlike
// ContentBackup, this is a directory-entry-removal case — rm never touches
// the target's underlying data — so preservation costs nothing proportional
// to size.
type TrashedItem struct {
	OriginalPath string `json:"original_path"` // absolute path the item lived at before deletion
	TrashPath    string `json:"trash_path"`    // absolute path it's preserved at, restorable by moving it back
	// CopiedFrom is set when a file could not be hardlinked into the trash, on
	// another filesystem, so that restore can still tell the file it copied.
	CopiedFrom *CopiedFrom `json:"copied_from,omitempty"`
	// Partial says part of the item was not saved, all of it when TrashPath is
	// empty, so an undo restores what there is and reports the failure.
	Partial bool `json:"partial,omitempty"`
}

// CopiedFrom is what a file was when the trash took a copy of it. A filesystem
// gives a removed file's inode number to the next file made, so the number alone
// names no file: the birth time tells them apart.
type CopiedFrom struct {
	ID   FileID `json:"id"`
	Born int64  `json:"born,omitempty"` // Unix nanoseconds; 0 where the filesystem records none
}

// sameFile reports that the file at p is the one that was copied, not another
// made since. Where no birth time is recorded the inode number has to do.
func (c CopiedFrom) sameFile(p string) bool {
	id, ok := IDOf(p)
	return ok && id == c.ID && (c.Born == 0 || birthTime(p) == c.Born)
}

// birthTime is when the file at p was made, or 0 if the filesystem does not say.
func birthTime(p string) int64 {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, p, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 {
		return 0
	}
	return st.Btime.Sec*1e9 + int64(st.Btime.Nsec)
}

// sameContent reports that a and b are alike in type, mode and content: two
// regular files with equal bytes, or two symlinks with equal targets.
func sameContent(a, b string) bool {
	ai, aerr := os.Lstat(a)
	bi, berr := os.Lstat(b)
	if aerr != nil || berr != nil || ai.Mode() != bi.Mode() {
		return false
	}
	switch {
	case ai.Mode()&os.ModeSymlink != 0:
		at, aerr := os.Readlink(a)
		bt, berr := os.Readlink(b)
		return aerr == nil && berr == nil && at == bt
	case !ai.Mode().IsRegular():
		return false
	}
	return sameBytes(a, b)
}

// sameBytes reports that the files at a and b hold the same bytes.
func sameBytes(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	if aerr != nil || berr != nil || ai.Size() != bi.Size() {
		return false
	}
	af, err := os.Open(a)
	if err != nil {
		return false
	}
	defer af.Close()
	bf, err := os.Open(b)
	if err != nil {
		return false
	}
	defer bf.Close()
	ab, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, aerr := io.ReadFull(af, ab)
		m, berr := io.ReadFull(bf, bb)
		if !bytes.Equal(ab[:n], bb[:m]) {
			return false
		}
		if aerr == io.EOF || aerr == io.ErrUnexpectedEOF {
			return berr == aerr
		}
		if aerr != nil || berr != nil {
			return false
		}
	}
}

// MetadataBackup records one file's permission mode and ownership,
// captured immediately before a confirmed recursive chmod/chown ran over
// the directory tree containing it (see classifier.RecursivePermissionTargets).
// The cheapest of the three per-file backup shapes: a few bytes of
// metadata regardless of the file's own size, since chmod/chown never
// touch a file's content or its directory entry, only these two
// properties.
type MetadataBackup struct {
	Path string      `json:"path"`
	Mode os.FileMode `json:"mode"`
	UID  int         `json:"uid"`
	GID  int         `json:"gid"`
}

// Entry records one command's filesystem effect, well enough to reverse it.
// Dir is the absolute directory the command ran in; Moves, Created, and
// Unhandled paths are relative to it. ContentBackups', Trashed's, and
// MetadataBackups' paths are absolute (they come from classifier functions
// that already resolve against the working directory) since a
// confirmed-Irreversible command's target isn't necessarily inside Dir the
// way a Reversible command's snapshot diff always is. GitRepos holds, for each
// repository a confirmed git reset --hard was about to reset, the commit its
// HEAD pointed at immediately before; the repository need not be Dir (git -C
// names another one), so each pair carries its own. GitReset is the same for
// the repository at Dir alone, as older entries and the pre-capture path
// record it. Both are empty when not applicable; GitResets reads both.
type Entry struct {
	Timestamp time.Time `json:"timestamp"`
	Command   string    `json:"command"`
	Dir       string    `json:"dir"`
	// Session is the session the step ran in (CurrentSession); empty in an
	// entry written before it was recorded, which undo treats as another one.
	Session         string           `json:"session,omitempty"`
	Moves           []Move           `json:"moves,omitempty"`
	Created         []string         `json:"created,omitempty"`
	Unhandled       []string         `json:"unhandled,omitempty"`
	ContentBackups  []ContentBackup  `json:"content_backups,omitempty"`
	Trashed         []TrashedItem    `json:"trashed,omitempty"`
	GitReset        string           `json:"git_reset,omitempty"`
	GitRepos        []GitRepo        `json:"git_repos,omitempty"`
	MetadataBackups []MetadataBackup `json:"metadata_backups,omitempty"`
	// Inverses put package or service state back by running a command.
	Inverses []Inverse `json:"inverses,omitempty"`
	// Preexisting gives the identity, before the command ran, of each Created path
	// that already existed then: the analysis records a creation where it expects
	// an earlier part of the line to have moved or removed the path, and if that part
	// did not happen, what stands there after undo is the original and is kept.
	Preexisting map[string]FileID `json:"preexisting,omitempty"`
	// PreexistingBorn is when each of those was made, where the filesystem says:
	// a line may remove one and then make the path again under the same number.
	PreexistingBorn map[string]int64 `json:"preexisting_born,omitempty"`
	// Pending marks the entry written before its command ran and not yet
	// replaced by what the command was seen to do: synapse was stopped in the
	// middle, or the command is still running (#312).
	Pending bool `json:"pending,omitempty"`
	// Writer is the WriterID of the synapse that wrote a pending entry.
	Writer string `json:"writer,omitempty"`
}

// Settled is what undo may act on. A finished entry is returned as it is. A
// pending one only says what the command was expected to do, so it is judged
// against what is on disk now: a move whose file is still where it started did
// not happen, and neither did a creation or a move whose result is nowhere. A
// git reset is never applied: nothing on disk says it ran, and applying it for
// one that did not would drop commits made since.
func (e Entry) Settled() Entry {
	if !e.Pending {
		return e
	}
	at := func(p string) string { return filepath.Join(e.Dir, p) }
	// A file still sitting where one of its moves starts has made only the
	// moves before that one.
	stopped := map[FileID]bool{}
	var moves []Move
	for _, m := range e.Moves {
		if m.ID != nil {
			if id, ok := IDOf(at(m.OldPath)); ok && id == *m.ID {
				stopped[id] = true
			}
			if stopped[*m.ID] {
				continue
			}
		}
		// With no identity to go by, only a destination that was free before
		// and a source that is gone say the move happened.
		if _, err := os.Lstat(at(m.OldPath)); m.ID == nil && (m.NewExisted || err == nil) {
			continue
		}
		moves = append(moves, m)
	}
	e.Moves = moves
	e.GitReset, e.GitRepos = "", nil
	return e.KeepObserved()
}

// Inverse is one command that undoes a change to package or service state.
type Inverse struct {
	Argv []string `json:"argv"`
	Sudo bool     `json:"sudo,omitempty"`
}

// String renders the command as the user would type it, for the manual fallback.
func (i Inverse) String() string {
	argv := i.Argv
	if i.Sudo {
		argv = append([]string{"sudo"}, argv...)
	}
	return strings.Join(argv, " ")
}

// KeepObserved drops from e what the command was expected to do but did not:
// a creation or a move whose result exists nowhere after it ran, following
// later moves of the same path. The journal used to record the analysis's
// prediction, so a command that failed before doing anything left an entry
// whose undo reported "move back" for files that never moved and "Undo
// complete" with nothing done, and that entry stood in front of the person's
// real last change (finding r3-atk9-03). Captures stay: they were taken
// before the command ran and restore whatever it did manage. A copy of
// something the command left as it was becomes a hardlink (relinkUntouched).
func (e Entry) KeepObserved() Entry {
	relinkUntouched(e.Trashed)
	exists := func(p string) bool {
		_, err := os.Lstat(filepath.Join(e.Dir, p))
		return err == nil
	}
	// A path the command moved on again is not gone: for mv a b; mv b c the
	// file the first move made is the one the second moved, so a->b is kept
	// when b's chain of later moves ends at a path that exists. Judging each
	// move by its own destination dropped a->b, and undo then left the file
	// at b and reported success (ship review, 2026-10-27).
	reaches := func(start string, from int) bool {
		at, seen := start, map[string]bool{}
		for !exists(at) {
			if seen[at] {
				return false
			}
			seen[at] = true
			next := -1
			for j := from; j < len(e.Moves); j++ {
				if o := e.Moves[j].OldPath; at == o || strings.HasPrefix(at, o+"/") {
					next = j
					break
				}
			}
			if next < 0 {
				return false
			}
			// A path inside a directory that moved goes where the directory went.
			at, from = e.Moves[next].NewPath+strings.TrimPrefix(at, e.Moves[next].OldPath), next+1
		}
		return true
	}
	// Paths a move touched, taken before pruning: a file a move put somewhere
	// was not written in place, so its bytes matching the backup's proves
	// nothing about the file it overwrote (#509 review).
	movedOver := map[string]bool{}
	abs := func(p string) string {
		if !filepath.IsAbs(p) {
			p = filepath.Join(e.Dir, p)
		}
		return filepath.Clean(p)
	}
	for _, m := range e.Moves {
		movedOver[abs(m.OldPath)], movedOver[abs(m.NewPath)] = true, true
	}
	for _, c := range e.Created {
		movedOver[abs(c)] = true
	}
	var created []string
	for _, c := range e.Created {
		if reaches(c, 0) {
			created = append(created, c)
		}
	}
	var moves []Move
	for i, m := range e.Moves {
		if reaches(m.NewPath, i+1) {
			moves = append(moves, m)
		}
	}
	e.Created, e.Moves = created, moves
	e.ContentBackups = writtenBackups(e.ContentBackups, movedOver)
	return e
}

// writtenBackups keeps the content backups of files the command changed. A
// backup is taken before the command runs, from what the analysis expects it to
// write, so a command that never got to the write (`false && cp a f`) leaves the
// file as the backup has it. Restoring such a backup at undo time would put old
// bytes over whatever the person has written there since (#509). A file that
// cannot be read, a link, or one whose bytes or permissions differ from the
// backup keeps its backup. So does a path a move or a creation touched
// (movedOver): the file there may be the moved one, with the same bytes as the
// file it overwrote, and the backup is then the only copy of the original.
func writtenBackups(backups []ContentBackup, movedOver map[string]bool) []ContentBackup {
	var kept []ContentBackup
	for _, cb := range backups {
		if movedOver[filepath.Clean(cb.Path)] || (cb.LinkTarget != "" && movedOver[filepath.Clean(cb.LinkTarget)]) || !leftAsBacked(cb) {
			kept = append(kept, cb)
		}
	}
	return kept
}

// leftAsBacked reports that the file cb covers is, now, what the backup holds:
// the same bytes under the same permissions. A path that was a link must still
// be that link, and the file it reaches must match.
func leftAsBacked(cb ContentBackup) bool {
	if cb.linkOnly() {
		return cb.linkIntact()
	}
	target := cb.Path
	if cb.LinkText != "" {
		if text, err := os.Readlink(cb.Path); err != nil || text != cb.LinkText {
			return false
		}
		target = cb.LinkTarget
	}
	fi, err := os.Lstat(target)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != cb.Mode.Perm() {
		return false
	}
	return sameBytes(cb.BackupPath, target)
}

// Restorable reports whether undoing e would put anything back. An entry
// holding only Unhandled changes records that something happened that could
// not be captured, and restores nothing.
func (e Entry) Restorable() bool {
	return len(e.Moves) > 0 || len(e.Created) > 0 || len(e.ContentBackups) > 0 || len(e.Trashed) > 0 ||
		len(e.GitResets()) > 0 || len(e.MetadataBackups) > 0 || len(e.Inverses) > 0
}

// IsNoop reports whether e has nothing to undo — no filesystem effect was
// observed (or none this package could account for). Callers should not
// journal a no-op entry.
func (e Entry) IsNoop() bool {
	return len(e.Moves) == 0 && len(e.Created) == 0 && len(e.Unhandled) == 0 &&
		len(e.ContentBackups) == 0 && len(e.Trashed) == 0 &&
		len(e.GitResets()) == 0 && len(e.MetadataBackups) == 0 && len(e.Inverses) == 0
}

// GitRepo is one repository a git reset --hard was about to move, and the
// commit its HEAD was at before.
type GitRepo struct {
	Dir string `json:"dir"`
	SHA string `json:"sha"`
}

// GitResets lists every repository whose HEAD undo puts back: those in
// GitRepos, and the one at Dir that GitReset records. A repository named
// twice is listed once, at the first commit recorded for it.
func (e Entry) GitResets() []GitRepo {
	var out []GitRepo
	seen := map[string]bool{}
	add := func(r GitRepo) {
		if r.SHA == "" || seen[r.Dir] {
			return
		}
		seen[r.Dir] = true
		out = append(out, r)
	}
	if e.GitReset != "" {
		add(GitRepo{Dir: e.Dir, SHA: e.GitReset})
	}
	for _, r := range e.GitRepos {
		add(r)
	}
	return out
}

// Snapshot lists dir's contents up to one level of nesting (dir's direct
// children, plus one level inside any subdirectory), returning the set of
// paths found, relative to dir. Depth is deliberately shallow: full
// recursion would make every reversible command pay a filesystem-walk cost
// proportional to however much unrelated data happens to live nearby. One
// level is enough to see files moved into (or already inside) a newly
// created subfolder, which is the common "mkdir dest && mv *.log dest"
// shape this package exists to handle.
func Snapshot(dir string) (map[string]bool, error) {
	paths := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("snapshot %s: %w", dir, err)
	}
	for _, e := range entries {
		paths[e.Name()] = true
		if !e.IsDir() {
			continue
		}
		inner, err := os.ReadDir(filepath.Join(dir, e.Name()))
		if err != nil {
			continue // permission issue etc. on a subdirectory: skip it, not fatal to the whole snapshot
		}
		for _, ie := range inner {
			paths[filepath.Join(e.Name(), ie.Name())] = true
		}
	}
	return paths, nil
}

// FileID identifies a file independent of its name: the same device and inode
// before and after means the same data, so a path that disappeared and a path
// that appeared with the same FileID is a rename or move, whatever either is called.
type FileID struct{ Dev, Ino uint64 }

// Seen is a file as one snapshot listed it. The birth time tells it from a later
// file that was given its inode, which would otherwise read as a rename of it.
type Seen struct {
	ID      FileID
	Born    int64 // 0 where the filesystem does not say
	Type    fs.FileMode
	Size    int64
	ModTime int64 // nanoseconds
}

// sameBirth reports that the two listings are of the very same file.
func (s Seen) sameBirth(o Seen) bool { return s.ID == o.ID && s.Born == o.Born }

// sameShape is the evidence for a rename that changed the birth time, as
// overlayfs does to a file it copies up: the rename kept everything else.
func (s Seen) sameShape(o Seen) bool {
	return s.ID == o.ID && s.Type == o.Type && s.Size == o.Size && s.ModTime == o.ModTime
}

// seenAt is what is at abs, without following a symlink.
func seenAt(abs string) (Seen, bool) {
	fi, err := os.Lstat(abs)
	if err != nil {
		return Seen{}, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return Seen{}, false
	}
	return Seen{
		ID:   FileID{Dev: uint64(st.Dev), Ino: uint64(st.Ino)},
		Born: birthtime.Of(abs), Type: fi.Mode().Type(), Size: fi.Size(), ModTime: fi.ModTime().UnixNano(),
	}, true
}

// SnapshotIDs is Snapshot's companion: the FileID of each path Snapshot would
// list, from lstat so a symlink is identified as itself. Take both before the
// command runs and both after, and pass them to BuildEntryIDs.
func SnapshotIDs(dir string) (map[string]Seen, error) {
	ids := map[string]Seen{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("snapshot %s: %w", dir, err)
	}
	record := func(rel, abs string) {
		if seen, ok := seenAt(abs); ok {
			ids[rel] = seen
		}
	}
	for _, e := range entries {
		record(e.Name(), filepath.Join(dir, e.Name()))
		if !e.IsDir() {
			continue
		}
		inner, err := os.ReadDir(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, ie := range inner {
			rel := filepath.Join(e.Name(), ie.Name())
			record(rel, filepath.Join(dir, rel))
		}
	}
	return ids, nil
}

// BuildEntry diffs before (snapshotted just before cmd ran) against after
// (snapshotted just after) and pairs disappeared/appeared paths by basename
// to reconstruct Moves, Created, and Unhandled. Pairing by basename alone
// cannot see a rename to a new name; prefer BuildEntryIDs.
func BuildEntry(dir, cmd string, before, after map[string]bool) Entry {
	return BuildEntryIDs(dir, cmd, before, after, nil, nil)
}

// BuildEntryIDs is BuildEntry with file identity. Paths that vanished and
// appeared with the same FileID are paired first, so `mv notes.txt renamed.txt`
// is a move and is undone by moving it back, where basename pairing alone would
// record "renamed.txt" as created and delete it on undo. Whatever identity
// cannot pair falls back to the basename rule, which still covers moves across
// filesystems (a new inode). Nil id maps give plain BuildEntry behaviour.
func BuildEntryIDs(dir, cmd string, before, after map[string]bool, beforeIDs, afterIDs map[string]Seen) Entry {
	var appeared, disappeared []string
	for p := range after {
		if !before[p] {
			appeared = append(appeared, p)
		}
	}
	for p := range before {
		if !after[p] {
			disappeared = append(disappeared, p)
		}
	}
	sort.Strings(appeared)
	sort.Strings(disappeared)

	disappearedByBase := map[string][]string{}
	for _, p := range disappeared {
		b := filepath.Base(p)
		disappearedByBase[b] = append(disappearedByBase[b], p)
	}

	var moves []Move
	var created []string
	used := map[string]bool{}
	usedAppeared := map[string]bool{}

	// unsure holds new paths that may or may not be a vanished file renamed.
	// Undo leaves them alone, since removing one could remove the only copy.
	unsure := map[string]bool{}
	if beforeIDs != nil && afterIDs != nil {
		byID := map[FileID][]string{}
		for _, p := range disappeared {
			if seen, ok := beforeIDs[p]; ok {
				byID[seen.ID] = append(byID[seen.ID], p)
			}
		}
		// The files that are certainly the same are paired first.
		for _, same := range []func(Seen, Seen) bool{Seen.sameBirth, Seen.sameShape} {
			for _, p := range appeared {
				seen, ok := afterIDs[p]
				if !ok || usedAppeared[p] {
					continue
				}
				for _, cand := range byID[seen.ID] {
					if !used[cand] && same(beforeIDs[cand], seen) {
						used[cand] = true
						usedAppeared[p] = true
						moves = append(moves, Move{OldPath: cand, NewPath: p})
						break
					}
				}
			}
		}
		for _, p := range appeared {
			seen, ok := afterIDs[p]
			if !ok || usedAppeared[p] {
				continue
			}
			for _, cand := range byID[seen.ID] {
				unsure[p] = unsure[p] || !used[cand]
			}
		}
	}

	// A renamed directory drags every path one level inside it along with it in
	// the snapshot. Those nested pairs are implied by the directory's own move, and
	// undoing them separately recreates the old directory first and then fails to
	// move the directory back onto it.
	moves = dropNestedMoves(moves)

	for _, p := range appeared {
		if usedAppeared[p] || unsure[p] {
			continue
		}
		b := filepath.Base(p)
		matched := ""
		for _, candidate := range disappearedByBase[b] {
			if !used[candidate] {
				matched = candidate
				break
			}
		}
		if matched != "" {
			used[matched] = true
			moves = append(moves, Move{OldPath: matched, NewPath: p})
		} else {
			created = append(created, p)
		}
	}

	var unhandled []string
	for _, p := range disappeared {
		if !used[p] {
			unhandled = append(unhandled, p)
		}
	}
	for _, p := range appeared {
		if unsure[p] {
			unhandled = append(unhandled, p)
		}
	}

	return Entry{
		Timestamp: time.Now(),
		Command:   cmd,
		Dir:       dir,
		Moves:     moves,
		Created:   created,
		Unhandled: unhandled,
	}
}

// dropNestedMoves removes a move whose old and new paths are each inside the old
// and new paths of another move, by the same relative remainder.
func dropNestedMoves(moves []Move) []Move {
	var out []Move
	for i, m := range moves {
		nested := false
		for j, outer := range moves {
			if i == j {
				continue
			}
			if strings.HasPrefix(m.OldPath, outer.OldPath+"/") && strings.HasPrefix(m.NewPath, outer.NewPath+"/") &&
				strings.TrimPrefix(m.OldPath, outer.OldPath) == strings.TrimPrefix(m.NewPath, outer.NewPath) {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, m)
		}
	}
	return out
}

// Apply reverses e: moves are moved back to their original location, and
// created paths are removed. It keeps going after an individual failure so
// one bad step doesn't strand the rest of an otherwise-undoable entry, and
// returns every error encountered (nil if everything succeeded). Created
// paths are removed deepest-first (reverse lexical order) so a file inside
// a newly created directory is removed before the now-hopefully-empty
// directory itself; a directory that isn't actually empty at that point
// fails os.Remove rather than being force-deleted, since this package would
// rather report a stuck cleanup than guess wrong and delete something it
// doesn't understand.
func Apply(e Entry) []error {
	var errs []error

	// Order matters, and each step below exists because the step before it would
	// otherwise undo it:
	//  0. A created path that a capture restores is removed first (see below).
	//  1. Moves go back first. A move onto an existing name leaves the moved
	//     data sitting at the destination; restoring the destination's old
	//     content before moving it back would write the old bytes into the
	//     moved file and destroy it.
	//  2. Trash is restored next; it puts back whole paths.
	//  3. git reset --hard runs before content is restored. A hard reset
	//     discards working-tree changes, so restoring a dirty file first and
	//     resetting after would erase exactly what was just restored.
	//  4. Content and metadata are restored last, on top of the settled tree.
	//  5. Other created paths are removed once nothing needs them.
	//
	// A moved file that could not be moved back stays where it is, and no later
	// step writes over it or removes it.
	//
	// A created path that a capture restores (the line removed a file and made one
	// of the same name) is removed before the restore, not after, or removing "what
	// the command created" would delete the restored original. A path that is still
	// the captured original, because the part that would have removed it never ran,
	// is kept.
	created := append([]string(nil), e.Created...)
	sort.Sort(sort.Reverse(sort.StringSlice(created)))
	targets := restoreTargets(e)
	var late []string
	for _, c := range created {
		abs := filepath.Join(e.Dir, c)
		if !targets.covers(abs) {
			late = append(late, c)
			continue
		}
		if targets.isOriginal(abs) {
			continue
		}
		if err := os.Remove(abs); err != nil {
			// Not yet empty, or not there until a move puts its directory back.
			late = append(late, c)
		}
	}

	// Moves go back by identity: each moved file returns to the origin of the move
	// that carried it, wherever it ended up, so the order in which the line's parts
	// ran (a pipeline's stages run at once) does not matter. What sits at a move's
	// destination that is no moved file, and was not there before, was made by the
	// line and is removed.
	byID := map[FileID]Move{}
	for _, m := range e.Moves {
		if m.ID != nil {
			byID[*m.ID] = m
		}
	}
	var stuck stuckSet
	takeBack := func(m Move, newAbs string) {
		if stuck.holds(newAbs) || stuck.within(newAbs) {
			return
		}
		if err := e.removeCopy(m); err != nil {
			errs = append(errs, err)
			stuck.add(newAbs)
		}
	}
	for i := len(e.Moves) - 1; i >= 0; i-- {
		m := e.Moves[i]
		newAbs := filepath.Join(e.Dir, m.NewPath)
		back := m
		// another: the destination holds the file of a different move, which
		// goes back where that one says, and is never taken for a copy.
		another := false
		if m.ID != nil || m.Copy != nil {
			id, ok := IDOf(newAbs)
			if !ok {
				continue
			}
			// The number names a moved file only with its birth time: one made
			// since, such as the copy of a folder crossing the other way, may be
			// given the number of one the line removed (#632).
			if m.ID == nil || id != *m.ID || madeSince(newAbs, id, m.Born) {
				other, known := byID[id]
				switch {
				case known && !madeSince(newAbs, id, other.Born):
					back, another = other, true
				case m.Copy != nil:
					// The original comes back from its own capture.
					takeBack(m, newAbs)
					continue
				default:
					// Its data, if an original, comes back from its own capture.
					switch {
					case m.NewExisted || stuck.holds(newAbs):
					case !e.accountedFor(i):
						errs = append(errs, fmt.Errorf("%s was left as it is: it is not the file that was at %s, and nothing was saved of that one", m.NewPath, m.OldPath))
						stuck.add(newAbs)
					default:
						if err := os.Remove(newAbs); err != nil {
							errs = append(errs, fmt.Errorf("removing %s: %w", m.NewPath, err))
						}
					}
					continue
				}
			}
		}
		to := filepath.Join(e.Dir, back.OldPath)
		// A copy cannot be renamed back, even one given the inode number
		// its original had.
		if m.Copy != nil && !another && MayCopy(newAbs, to) {
			takeBack(m, newAbs)
			continue
		}
		if stuck.holds(to) {
			errs = append(errs, fmt.Errorf("%s was not moved back to %s, which holds a file that could not be moved back", m.NewPath, back.OldPath))
			stuck.add(newAbs)
			continue
		}
		from := inRealFolder(newAbs)
		err := moveBack(newAbs, to)
		// A folder moved back, whole or in part, takes its stuck files with it.
		stuck.carry(from, inRealFolder(to))
		if err != nil {
			errs = append(errs, fmt.Errorf("moving %s back to %s: %w", m.NewPath, back.OldPath, err))
			stuck.add(newAbs)
		}
	}

	// A file restored by copy is a new file, and as much the original as one
	// renamed back: the removal of created paths below must leave it.
	restoredCopy := func(p string) {
		if id, ok := IDOf(p); ok {
			targets.originals[p] = id
		}
	}
	for _, item := range e.Trashed {
		if item.Partial {
			errs = append(errs, fmt.Errorf("%s was not saved in full, so what is missing from it cannot be restored", item.OriginalPath))
		}
		if item.TrashPath == "" {
			continue
		}
		if stuck.holds(item.OriginalPath) {
			errs = append(errs, fmt.Errorf("%s was not restored, since a file that could not be moved back is there; the saved copy is at %s", item.OriginalPath, item.TrashPath))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(item.OriginalPath), 0o755); err != nil {
			errs = append(errs, fmt.Errorf("restoring %s: %w", item.OriginalPath, err))
			continue
		}
		clearOtherShape(e, item)
		if err := restoreTrashed(item, restoredCopy); err != nil {
			errs = append(errs, fmt.Errorf("restoring %s from trash: %w", item.OriginalPath, err))
		}
	}

	for _, g := range e.GitResets() {
		if len(stuck.paths) > 0 {
			errs = append(errs, fmt.Errorf("git HEAD in %s was not restored, since that could write over a file that could not be moved back; once it is safe, run git reset --hard %s", g.Dir, g.SHA))
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		result := executor.RunIn(ctx, g.Dir, "git reset --hard "+g.SHA)
		cancel()
		if result.Err != nil {
			errs = append(errs, fmt.Errorf("restoring git HEAD to %s in %s: %w", g.SHA, g.Dir, result.Err))
		} else if result.ExitCode != 0 {
			errs = append(errs, fmt.Errorf("restoring git HEAD to %s in %s: exit %d: %s", g.SHA, g.Dir, result.ExitCode, strings.TrimSpace(result.Stderr)))
		}
	}

	// Package and service state goes back by running the inverse command. It runs
	// after trash so that configuration files restored from trash are already in
	// place (the inverse install keeps them), and before content restore. They run
	// in the order stored, which the journal writer makes the reverse of the changes.
	for _, inv := range e.Inverses {
		if err := inverseRunner(inv); err != nil {
			errs = append(errs, fmt.Errorf("undoing package or service state failed (%w); run it yourself: %s", err, inv))
		}
	}

	// A file restored from trash is the original inode. If a path whose content is
	// about to be restored is that same inode (an earlier part of the line moved the
	// file there and a later part failed), writing in place would rewrite the
	// restored original too, so that path is unlinked and written afresh.
	// A second name of a stuck file is separated the same way. So is a name of a
	// saved copy left in the trash by a restore that failed, the only kind a link
	// is not written through to (#560): writing through a link to a restored file
	// keeps that file's other names.
	restored, left := map[FileID]bool{}, map[FileID]bool{}
	for _, id := range stuck.ids {
		restored[id] = true
	}
	for _, item := range e.Trashed {
		if item.TrashPath == "" {
			continue
		}
		if id, ok := IDOf(item.OriginalPath); ok {
			restored[id] = true
		}
		noteLeft(item.TrashPath, item.OriginalPath, left)
	}
	maps.Copy(restored, left)
	for _, cb := range e.ContentBackups {
		if stuck.holds(cb.Path) || cb.LinkTarget != "" && (stuck.holds(cb.LinkTarget) || stuck.sameFile(cb.LinkTarget)) {
			errs = append(errs, fmt.Errorf("%s was not restored, since that would write over a file that could not be moved back; %s", cb.Path, cb.saved()))
			continue
		}
		if err := cb.separate(restored, left); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := restoreContent(cb); err != nil {
			errs = append(errs, fmt.Errorf("restoring content of %s: %w", cb.Path, err))
		}
	}

	for _, mb := range e.MetadataBackups {
		if err := os.Chmod(mb.Path, mb.Mode); err != nil {
			errs = append(errs, fmt.Errorf("restoring mode of %s: %w", mb.Path, err))
		}
		if err := os.Chown(mb.Path, mb.UID, mb.GID); err != nil {
			errs = append(errs, fmt.Errorf("restoring ownership of %s: %w", mb.Path, err))
		}
	}

	for _, c := range late {
		abs := filepath.Join(e.Dir, c)
		if targets.isOriginal(abs) || targets.savedFolder(abs) || targets.contentRestored(abs) || stuck.holds(abs) {
			continue // what is there now is the restored original, or a stuck file
		}
		err := os.Remove(abs)
		if os.IsNotExist(err) {
			// Made inside a directory the line then moved: the move went back, so
			// the path is now under the directory's old name (#430).
			// Unless what is there is a file the line moved or a capture restored.
			if old, ok := e.movedBackName(c); ok {
				oabs := filepath.Join(e.Dir, old)
				if targets.isOriginal(oabs) || targets.savedFolder(oabs) || targets.contentRestored(oabs) || stuck.holds(oabs) || movedFile(e, old) {
					continue
				}
				err = os.Remove(oabs)
			}
		}
		if err != nil && !os.IsNotExist(err) {
			errs = append(errs, fmt.Errorf("removing %s: %w", c, err))
		}
	}
	return errs
}

// stuckSet holds the places of moved files whose move back did not happen. What
// is there may be the only copy of what the move carried.
type stuckSet struct {
	paths []string // each spelled by the folder it is really in
	ids   []FileID
}

func (s *stuckSet) add(p string) {
	if id, ok := IDOf(p); ok { // nothing there means nothing to lose
		s.paths = append(s.paths, inRealFolder(p))
		s.ids = append(s.ids, id)
	}
}

// carry renames the stuck paths under from that are now under to.
func (s *stuckSet) carry(from, to string) {
	for i, p := range s.paths {
		if rel, ok := strings.CutPrefix(p, from+"/"); ok {
			moved := filepath.Join(to, rel)
			if id, ok := IDOf(moved); ok && id == s.ids[i] {
				s.paths[i] = moved
			}
		}
	}
}

// holds reports whether abs is a stuck path or lies inside a stuck folder.
func (s stuckSet) holds(abs string) bool {
	if len(s.paths) == 0 {
		return false
	}
	abs = inRealFolder(abs)
	for _, p := range s.paths {
		if abs == p || strings.HasPrefix(abs, p+"/") {
			return true
		}
	}
	return false
}

// within reports whether a stuck path lies inside the folder abs.
func (s stuckSet) within(abs string) bool {
	if len(s.paths) == 0 {
		return false
	}
	abs = inRealFolder(abs) + "/"
	return slices.ContainsFunc(s.paths, func(p string) bool { return strings.HasPrefix(p, abs) })
}

// sameFile reports whether abs is a stuck file under any name.
func (s stuckSet) sameFile(abs string) bool {
	id, ok := IDOf(abs)
	return ok && slices.Contains(s.ids, id)
}

// noteLeft adds the identity of every file at or under saved, in the trash, that
// is not also at its own name under original.
func noteLeft(saved, original string, ids map[FileID]bool) {
	// What cannot be read is skipped, and a saved copy that is gone adds nothing.
	_ = filepath.WalkDir(saved, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		id, ok := IDOf(path)
		own, there := IDOf(original + strings.TrimPrefix(path, saved))
		if ok && (!there || own != id) {
			ids[id] = true
		}
		return nil
	})
}

// separate removes each name the restore of cb would write that is another name of
// a file it must leave alone, so the restore makes a new file there: cb.Path when
// it is one of the files in named, the target of its link when one of those in
// linked.
func (cb ContentBackup) separate(named, linked map[FileID]bool) error {
	remove := func(p string, ids map[FileID]bool) error {
		if id, ok := IDOf(p); ok && ids[id] {
			if err := os.Remove(p); err != nil {
				return fmt.Errorf("separating %s from a restored file: %w", p, err)
			}
		}
		return nil
	}
	if err := remove(cb.Path, named); err != nil {
		return err
	}
	if cb.LinkTarget == "" || cb.linkOnly() {
		return nil
	}
	return remove(cb.LinkTarget, linked)
}

// saved says where what a content capture holds can be found.
func (cb ContentBackup) saved() string {
	if cb.linkOnly() {
		return "it was a link to " + cb.LinkText
	}
	return "the saved copy is at " + cb.BackupPath
}

// movedBackName maps a path inside a directory the line moved to the path it has
// once the move is undone, or reports that it is not inside one.
func (e Entry) movedBackName(c string) (string, bool) {
	for _, m := range e.Moves {
		if rel, err := filepath.Rel(m.NewPath, c); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return filepath.Join(m.OldPath, rel), true
		}
	}
	return "", false
}

// restoreSet is what Apply puts back: the paths captures restore, and the identity of
// each captured original that may still be in place.
type restoreSet struct {
	paths     []string
	originals map[string]FileID
	content   map[string]bool
	// held maps the identity of every file a capture holds, inside a trashed or
	// moved directory as well as at its top, to the path it belongs at. A file is an
	// original only at that path; the same file under another name (a second link
	// the line left behind) is a leftover.
	held map[FileID]string
	// folders names every folder a saved copy holds, by the path it belongs at. A
	// folder restored there has no identity to know it by: the saved copy is another
	// folder than the one the line removed, and only some filesystems give the new
	// one the old inode number (#613).
	folders map[string]bool
}

func restoreTargets(e Entry) restoreSet {
	r := restoreSet{originals: map[string]FileID{}, content: map[string]bool{}, held: map[FileID]string{}, folders: map[string]bool{}}
	for _, m := range e.Moves {
		abs := filepath.Join(e.Dir, m.OldPath)
		r.paths = append(r.paths, abs)
		if m.ID != nil && m.Copy == nil && !madeSince(abs, *m.ID, m.Born) {
			r.originals[abs] = *m.ID
		}
	}
	for _, m := range e.Moves {
		if abs := filepath.Join(e.Dir, m.OldPath); m.ID != nil && !madeSince(abs, *m.ID, m.Born) {
			r.held[*m.ID] = abs
		}
	}
	for rel, id := range e.Preexisting {
		if abs := filepath.Join(e.Dir, rel); !madeSince(abs, id, e.PreexistingBorn[rel]) {
			r.originals[abs] = id
		}
	}
	for _, t := range e.Trashed {
		real := inRealFolder(t.OriginalPath)
		_ = filepath.WalkDir(t.TrashPath, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, rerr := filepath.Rel(t.TrashPath, p)
			if rerr != nil {
				return nil
			}
			if d.IsDir() {
				r.folders[filepath.Join(t.OriginalPath, rel)] = true
				r.folders[filepath.Join(real, rel)] = true
			} else if id, ok := IDOf(p); ok {
				r.held[id] = filepath.Join(t.OriginalPath, rel)
			}
			return nil
		})
		r.paths = append(r.paths, t.OriginalPath)
		if c := t.CopiedFrom; c != nil {
			if c.sameFile(t.OriginalPath) {
				r.originals[t.OriginalPath] = c.ID
			}
		} else if id, ok := IDOf(t.TrashPath); ok {
			if fi, err := os.Lstat(t.TrashPath); err == nil && !fi.IsDir() {
				r.originals[t.OriginalPath] = id // a file's capture is a hardlink to it
			}
		}
	}
	for _, cb := range e.ContentBackups {
		r.paths = append(r.paths, cb.Path)
		r.content[cb.Path] = true
	}
	return r
}

// savedFolder reports whether abs is a folder now and a saved copy holds a folder
// there, under either spelling of the folders on the way to it. Such a folder is
// not one the line made, whatever its identity.
func (r restoreSet) savedFolder(abs string) bool {
	if fi, err := os.Lstat(abs); err != nil || !fi.IsDir() {
		return false
	}
	return r.folders[abs] || r.folders[inRealFolder(abs)]
}

// contentRestored reports whether a content capture put back the file at abs. One
// line may name a file two ways, through a symlinked folder and by the folder
// itself (#569), so names are also compared by the folder each is really in, read
// now that the restores are done.
func (r restoreSet) contentRestored(abs string) bool {
	if r.content[abs] {
		return true
	}
	// Resolving a folder reads the disk, and a line can restore thousands of
	// files, so only a path with the same last name is resolved.
	base, name := filepath.Base(abs), ""
	for p := range r.content {
		if filepath.Base(p) != base {
			continue
		}
		if name == "" {
			name = inRealFolder(abs)
		}
		if inRealFolder(p) == name {
			return true
		}
	}
	return false
}

// inRealFolder spells p by the folder it is really in. The last element is kept as
// it is, so a link and what it points to stay two names.
func inRealFolder(p string) string {
	if dir, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(dir, filepath.Base(p))
	}
	return p
}

// covers reports whether abs is, or lies under, a path a capture restores.
func (r restoreSet) covers(abs string) bool {
	for _, p := range r.paths {
		if abs == p || strings.HasPrefix(abs, p+"/") {
			return true
		}
	}
	return false
}

// isOriginal reports whether abs is the very file a capture holds, at the path it
// belongs at.
func (r restoreSet) isOriginal(abs string) bool {
	id, ok := IDOf(abs)
	if !ok {
		return false
	}
	if want, ok := r.originals[abs]; ok && id == want {
		return true
	}
	return r.held[id] == abs
}

// madeSince reports that the file at p has the number id but was not made when
// born says: a later file given the number of one the line removed, and so not
// an original. With born 0, none recorded, the number has to do.
func madeSince(p string, id FileID, born int64) bool {
	got, ok := IDOf(p)
	return ok && got == id && born != 0 && birthTime(p) != born
}

// moveBack moves a moved file or directory from where it is to where it was. A
// directory of the same name made again after the move is merged into, as for a
// directory restored from trash; a file made at the vacated name after the move
// (mv logs tmp/ ; echo y > logs) is replaced, since the line made it.
func moveBack(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	err := renameGranting(os.Rename, from, to)
	if err == nil {
		return nil
	}
	src, serr := os.Lstat(from)
	dst, derr := os.Lstat(to)
	if serr != nil || derr != nil || !src.IsDir() {
		return err
	}
	if dst.IsDir() {
		if merr := mergeTree(from, to, src.Mode().Perm(), func(string) {}); merr != nil {
			return merr
		}
		return os.Remove(from)
	}
	if rerr := os.Remove(to); rerr != nil {
		return err
	}
	return renameGranting(os.Rename, from, to)
}

// clearOtherShape makes room for a trashed item whose path now holds the other shape:
// the item was a file and the line made a folder there (git checkout of a file whose
// parent had been a file), or it was a folder and the line made a file. What stands
// there cannot be the original, which is safe in the trash, so it was made by the line
// and goes. A folder goes only as far as the paths the line is known to have created,
// the folders on the way to them, and what is left empty; anything else in it stays,
// and the restore then reports it.
func clearOtherShape(e Entry, item TrashedItem) {
	if item.TrashPath == "" {
		return
	}
	src, serr := os.Lstat(item.TrashPath)
	dst, derr := os.Lstat(item.OriginalPath)
	if serr != nil || derr != nil || src.IsDir() == dst.IsDir() {
		return
	}
	if !dst.IsDir() {
		_ = os.Remove(item.OriginalPath)
		return
	}
	created := append([]string(nil), e.Created...)
	sort.Sort(sort.Reverse(sort.StringSlice(created)))
	below := item.OriginalPath + string(filepath.Separator)
	for _, c := range created {
		abs := filepath.Join(e.Dir, c)
		if !strings.HasPrefix(abs, below) {
			continue
		}
		_ = os.Remove(abs)
		// git makes the folders on the way to a file, and the line names none of
		// them (#533): each goes once nothing is left in it. Rmdir takes only an
		// empty folder, never a file or a link.
		for d := filepath.Dir(abs); strings.HasPrefix(d, below); d = filepath.Dir(d) {
			if syscall.Rmdir(d) != nil {
				break
			}
		}
	}
	_ = os.Remove(item.OriginalPath)
}

// restoreTrashed moves a trashed item back. When a directory of the same name exists
// again (the line made it anew, or the removal never ran), the trashed tree is merged
// into it: each entry missing from it is moved back, and the directory gets its
// original mode. An entry present in both is left as it is.
func restoreTrashed(item TrashedItem, restored func(string)) error {
	// Where the trash holds a hardlink, renaming it onto the file that was
	// never removed does nothing. A copy would replace it, and anything written
	// to it since, so that file is left. A file made at the path since is the
	// line's own, and is replaced.
	if c := item.CopiedFrom; c != nil {
		if sameContent(item.TrashPath, item.OriginalPath) {
			return nil // what was saved is what is there
		}
		if c.sameFile(item.OriginalPath) {
			return fmt.Errorf("the file there is the one that was saved, changed since, and was left as it is; the saved copy is at %s", item.TrashPath)
		}
	}
	err := putBack(item.TrashPath, item.OriginalPath, restored)
	if err == nil {
		return nil
	}
	src, serr := os.Lstat(item.TrashPath)
	dst, derr := os.Lstat(item.OriginalPath)
	if serr != nil || derr != nil || !src.IsDir() || !dst.IsDir() {
		return err
	}
	return mergeTree(item.TrashPath, item.OriginalPath, src.Mode().Perm(), restored)
}

func mergeTree(from, into string, mode os.FileMode, restored func(string)) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	var errs []error
	for _, en := range entries {
		s, d := filepath.Join(from, en.Name()), filepath.Join(into, en.Name())
		di, derr := os.Lstat(d)
		switch {
		case os.IsNotExist(derr):
			if err := putBack(s, d, restored); err != nil {
				errs = append(errs, err)
			}
		case derr == nil && en.IsDir() && di.IsDir():
			if si, err := os.Lstat(s); err == nil {
				if err := mergeTree(s, d, si.Mode().Perm(), restored); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	if err := os.Chmod(into, mode); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// inverseRunner is how Apply runs an inverse; a variable so tests can observe
// and order-check the calls without executing a package manager.
var inverseRunner = runInverse

// restoreContent puts a file's bytes and permission bits back. If the command replaced
// the file with a symlink (ln -sf), writing through it would overwrite the link's
// target and leave the link in place, so the link is removed first. The mode is set
// explicitly afterwards, because a command that recreated the file (git checkout,
// install) gave it a mode of its own and opening an existing file keeps that mode.
func restoreContent(cb ContentBackup) error {
	if cb.linkOnly() {
		if err := os.MkdirAll(filepath.Dir(cb.Path), 0o755); err != nil {
			return fmt.Errorf("making the folder of %s again: %w", cb.Path, err)
		}
		return restoreLink(cb)
	}
	if cb.LinkText != "" {
		return restoreThroughLink(cb)
	}
	if fi, err := os.Lstat(cb.Path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(cb.Path); err != nil {
			return fmt.Errorf("removing the link that replaced %s: %w", cb.Path, err)
		}
	}
	// An earlier undo step may have removed the folder the file was in (git
	// reset --hard back to the old commit removes the folder of a file the other
	// commit added), so the folder is made again.
	if err := os.MkdirAll(filepath.Dir(cb.Path), 0o755); err != nil {
		return fmt.Errorf("making the folder of %s again: %w", cb.Path, err)
	}
	if err := copyFile(cb.BackupPath, cb.Path, cb.Mode); err != nil {
		return err
	}
	if err := os.Chmod(cb.Path, cb.Mode); err != nil {
		return fmt.Errorf("restoring mode of %s: %w", cb.Path, err)
	}
	return nil
}

// restoreThroughLink restores a file that was reached through a symlink: the
// target gets its old content back, and the path becomes that same link again
// if the command replaced it.
func restoreThroughLink(cb ContentBackup) error {
	if err := os.MkdirAll(filepath.Dir(cb.LinkTarget), 0o755); err != nil {
		return err
	}
	if fi, err := os.Lstat(cb.LinkTarget); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(cb.LinkTarget); err != nil {
			return fmt.Errorf("removing the link that replaced %s: %w", cb.LinkTarget, err)
		}
	}
	if err := copyFile(cb.BackupPath, cb.LinkTarget, cb.Mode); err != nil {
		return err
	}
	if err := os.Chmod(cb.LinkTarget, cb.Mode); err != nil {
		return fmt.Errorf("restoring mode of %s: %w", cb.LinkTarget, err)
	}
	return restoreLink(cb)
}

// linkOnly reports a record of a link that had no file to copy behind it: it
// led to a pipe, a device, a folder or nothing.
func (cb ContentBackup) linkOnly() bool { return cb.BackupPath == "" && cb.LinkText != "" }

// linkIntact reports that Path is still the link it was.
func (cb ContentBackup) linkIntact() bool {
	text, err := os.Readlink(cb.Path)
	return err == nil && text == cb.LinkText
}

// restoreLink makes Path the link it was, and writes nothing through it.
func restoreLink(cb ContentBackup) error {
	if cb.linkIntact() {
		return nil // the link is still there
	}
	if err := os.Remove(cb.Path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing what replaced the link %s: %w", cb.Path, err)
	}
	if err := os.Symlink(cb.LinkText, cb.Path); err != nil {
		return fmt.Errorf("restoring the link %s: %w", cb.Path, err)
	}
	return nil
}

// runInverse runs one inverse command attached to the terminal, so a privilege
// prompt can be answered. Time-limited so a wedged package manager cannot hang undo.
func runInverse(inv Inverse) error {
	if len(inv.Argv) == 0 {
		return errors.New("empty command")
	}
	argv := inv.Argv
	if inv.Sudo && os.Geteuid() != 0 {
		argv = append([]string{"sudo"}, argv...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// DefaultJournalPath is ~/.synapse/undo.log, creating the parent directory
// if needed.
func DefaultJournalPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locating home directory: %w", err)
	}
	dir := filepath.Join(home, ".synapse")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return filepath.Join(dir, "undo.log"), nil
}

// DefaultContentBackupDir is ~/.synapse/content-backups, creating it if
// needed — where BackupContent saves the full-content copies ContentBackup
// entries point at.
func DefaultContentBackupDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locating home directory: %w", err)
	}
	dir := filepath.Join(home, ".synapse", "content-backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}

// BackupContent copies each existing regular file in paths into
// DefaultContentBackupDir, returning one ContentBackup per file that
// existed and was copied successfully. A link to anything but a regular file
// is recorded with its text and no copy. A path that doesn't exist as a
// regular file or a link (classifier.ContentMutationTargets's own heuristic can
// return a false positive — a script argument mistaken for a filename, or
// a genuinely nonexistent target) is skipped, not an error: there's simply
// nothing to protect. A real copy failure (permission denied, disk full)
// is collected and returned alongside whatever backups did succeed, rather
// than aborting the whole batch — callers should still journal the
// backups that succeeded rather than lose them over one failure.
//
// Call this immediately before running a confirmed content-mutating
// command, using classifier.ContentMutationTargets to get paths — the
// backup has to happen before execution, since afterward the original
// content is exactly what's gone.
func BackupContent(paths []string) ([]ContentBackup, []error) {
	backupDir, err := DefaultContentBackupDir()
	if err != nil {
		return nil, []error{err}
	}

	var backups []ContentBackup
	var errs []error
	for i, path := range paths {
		li, lerr := os.Lstat(path)
		link := lerr == nil && li.Mode()&os.ModeSymlink != 0
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			// Nothing to read: reading a terminal or a pipe would wait for input
			// that may never come, before the line has run. A link to such a
			// thing, or to nothing, can still be replaced, so its text is kept.
			if link {
				text, err := os.Readlink(path)
				if err != nil {
					errs = append(errs, fmt.Errorf("backing up %s: reading the link: %w", path, err))
					continue
				}
				backups = append(backups, ContentBackup{Path: path, Mode: li.Mode(), LinkText: text})
			}
			continue
		}
		cb := ContentBackup{Path: path, Mode: info.Mode()}
		if link {
			text, terr := os.Readlink(path)
			target, rerr := filepath.EvalSymlinks(path)
			if terr != nil || rerr != nil {
				errs = append(errs, fmt.Errorf("backing up %s: resolving the link: %v %v", path, terr, rerr))
				continue
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(path), target)
			}
			cb.LinkText, cb.LinkTarget = text, target
		}

		cb.BackupPath = filepath.Join(backupDir, fmt.Sprintf("%d-%d-%s", time.Now().UnixNano(), i, filepath.Base(path)))
		if err := copyFile(path, cb.BackupPath, info.Mode()); err != nil {
			errs = append(errs, fmt.Errorf("backing up %s: %w", path, err))
			continue
		}
		backups = append(backups, cb)
	}
	return backups, errs
}

// DefaultTrashDir is ~/.synapse/trash, creating it if needed — where
// TrashPreserve hardlinks (or, on a cross-device fallback, copies) the
// items ContentBackup's ContentBackups counterpart, TrashedItem, points at.
func DefaultTrashDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locating home directory: %w", err)
	}
	dir := filepath.Join(home, ".synapse", "trash")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}

// TrashPreserve preserves each existing path (file or directory tree) by
// hardlinking it into DefaultTrashDir immediately before a confirmed
// deletion runs, returning one TrashedItem per path preserved
// successfully. A nonexistent path is skipped, not an error — nothing to
// protect, same convention as BackupContent.
//
// This is deliberately not a copy: hardlinking a regular file, or
// recreating a directory's structure while hardlinking every regular file
// inside it, shares the same underlying data rather than duplicating it,
// so the cost is independent of how much data the path contains — a
// directory holding gigabytes costs the same to preserve as an empty one.
// This is only correct for commands that remove a directory entry without
// touching the target's data (rm, at the syscall level) — see the package
// doc comment for why this must never be used for a command that mutates a
// file's content in place (that path stays on BackupContent instead).
//
// A path on a different filesystem than the trash directory can't be
// hardlinked (EXDEV) — falls back to an actual copy for that path only,
// the one case where preservation genuinely costs proportional to size.
func TrashPreserve(paths []string) ([]TrashedItem, []error) {
	return preserve(paths, linkFunc)
}

// TrashCopy is TrashPreserve with copies instead of hardlinks, for a line that
// can write into a file before removing it: a hardlink is the same file, so it
// would hold what was written, not what was there.
func TrashCopy(paths []string) ([]TrashedItem, []error) {
	return preserve(paths, copyEntry)
}

// copyEntry makes dst an independent copy of the file or symlink src. Anything
// else has no content to overwrite and is hardlinked. So is a file that cannot
// be copied (no read permission, no space left), which is reported: the link
// still brings it back after a removal, though not after a write into it.
func copyEntry(src, dst string) error {
	info, err := os.Lstat(src)
	switch {
	case err != nil:
		return err
	case info.Mode()&os.ModeSymlink != 0:
		return (&copier{}).copy(src, dst)
	case !info.Mode().IsRegular():
		return os.Link(src, dst)
	}
	if err := (&copier{}).copy(src, dst); err != nil {
		// A partial copy put back over a file would lose its content.
		if rerr := os.Remove(dst); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return errors.Join(err, rerr)
		}
		if os.Link(src, dst) == nil {
			return fmt.Errorf("%w; kept as a link, so undo cannot take back a write into it", err)
		}
		return err
	}
	return nil
}

func preserve(paths []string, keep func(src, dst string) error) ([]TrashedItem, []error) {
	trashDir, err := DefaultTrashDir()
	if err != nil {
		return nil, []error{err}
	}

	var items []TrashedItem
	var errs []error
	var unsaved []string
	for i, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			continue // nothing to protect: not there
		}

		trashPath := filepath.Join(trashDir, fmt.Sprintf("%d-%d-%s", time.Now().UnixNano(), i, filepath.Base(path)))
		copied, err := preserveVia(path, trashPath, info, keep)
		partial := false
		if err != nil {
			errs = append(errs, fmt.Errorf("preserving %s: %w", path, err))
			// What could be kept still comes back.
			if _, serr := os.Lstat(trashPath); serr != nil {
				unsaved = append(unsaved, path)
				continue
			}
			partial = incomplete(path, trashPath)
		}
		item := TrashedItem{OriginalPath: path, TrashPath: trashPath, Partial: partial}
		if id, ok := IDOf(path); ok && copied {
			item.CopiedFrom = &CopiedFrom{ID: id, Born: birthTime(path)}
		}
		items = append(items, item)
	}
	// With nothing saved at all there is nothing to undo, which was said when
	// it failed. Beside others, the failure is kept so that undoing them does
	// not report success.
	if len(items) > 0 {
		for _, path := range unsaved {
			items = append(items, TrashedItem{OriginalPath: path, Partial: true})
		}
	}
	return items, errs
}

// incomplete reports that something under src has no counterpart under dst, or
// that src could not be read to the end.
func incomplete(src, dst string) bool {
	missing := false
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (path == dst || isTrashRoot(path)) {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(filepath.Join(dst, rel)); err != nil {
			missing = true
			return filepath.SkipAll
		}
		return nil
	})
	return missing || err != nil
}

// BackupMetadata walks each directory tree in dirs — dirs themselves
// included — recording every entry's current mode and ownership
// immediately before a confirmed recursive chmod/chown runs over it (see
// classifier.RecursivePermissionTargets). Only metadata is recorded, never
// content, so the cost is a few bytes per file regardless of the file's
// own size. A walk error partway through one dir is reported but doesn't
// stop the others in dirs from being attempted; whatever entries were
// already recorded before the failure are still returned, since a partial
// backup is strictly better than none.
func BackupMetadata(dirs []string) ([]MetadataBackup, []error) {
	var backups []MetadataBackup
	var errs []error
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			stat, ok := info.Sys().(*syscall.Stat_t)
			if !ok {
				return fmt.Errorf("could not read ownership metadata for %s", path)
			}
			backups = append(backups, MetadataBackup{Path: path, Mode: info.Mode(), UID: int(stat.Uid), GID: int(stat.Gid)})
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("backing up permissions under %s: %w", dir, err))
		}
	}
	return backups, errs
}

// BackupMetadataPaths records the mode and ownership of exactly the paths given,
// without walking into them. BackupMetadata walks each tree, which is right when
// the caller names a directory and lets chmod -R reach everything under it; a
// caller that has already listed every affected path (internal/gate) would pay
// for the same walk once per path.
func BackupMetadataPaths(paths []string) ([]MetadataBackup, []error) {
	var backups []MetadataBackup
	var errs []error
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			continue // not there: nothing to protect
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			errs = append(errs, fmt.Errorf("could not read ownership metadata for %s", p))
			continue
		}
		backups = append(backups, MetadataBackup{Path: p, Mode: info.Mode(), UID: int(stat.Uid), GID: int(stat.Gid)})
	}
	return backups, errs
}

// CaptureGitHead returns the commit HEAD currently points at in the git
// repository at dir, for a caller to record on Entry.GitRepos immediately
// before a confirmed git reset --hard runs there. Apply restores it via
// `git reset --hard <sha>` — git already has its own object store, so a
// single commit hash is a complete, correct snapshot with no file-level
// backup needed at all.
func CaptureGitHead(dir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result := executor.RunIn(ctx, dir, "git rev-parse HEAD")
	if result.Err != nil {
		return "", result.Err
	}
	if result.ExitCode != 0 {
		return "", fmt.Errorf("git rev-parse HEAD exited %d: %s", result.ExitCode, strings.TrimSpace(result.Stderr))
	}
	return strings.TrimSpace(result.Stdout), nil
}

// preserveViaHardlink hardlinks src to dst if src is a regular file, or
// recreates src's directory structure at dst while hardlinking every
// regular file inside it. Falls back to a real copy per-file only on
// EXDEV (src and dst on different filesystems).
func preserveViaHardlink(src, dst string, info os.FileInfo) error {
	_, err := preserveVia(src, dst, info, linkFunc)
	return err
}

// preserveVia is preserveViaHardlink with each file kept by keep. copied
// reports that src, not a directory, had to be copied to another filesystem.
func preserveVia(src, dst string, info os.FileInfo, keep func(src, dst string) error) (copied bool, err error) {
	if info.IsDir() {
		return false, keepTree(src, dst, keep)
	}
	if err := keep(src, dst); err != nil {
		if errors.Is(err, syscall.EXDEV) {
			if err := (&copier{}).copy(src, dst); err != nil {
				// Half a file put back would pass for the file.
				_ = os.Remove(dst)
				return true, err
			}
			return true, nil
		}
		return false, err
	}
	return false, nil
}

// linkFunc is os.Link, indirected so tests can simulate the EXDEV
// cross-device case without needing two real filesystems — a genuine
// EXDEV isn't reproducible inside a single-filesystem test sandbox, but
// the fallback behavior it triggers still needs real coverage.
var linkFunc = os.Link

// hardlinkTree walks srcDir, recreating its directory structure at dstDir
// and hardlinking each regular file it contains rather than copying data.
// isTrashRoot reports whether dir is synapse's trash directory.
func isTrashRoot(dir string) bool {
	home, err := os.UserHomeDir()
	return err == nil && filepath.Clean(dir) == filepath.Join(home, ".synapse", "trash")
}

func hardlinkTree(srcDir, dstDir string) error {
	return keepTree(srcDir, dstDir, linkFunc)
}

// keepTree is hardlinkTree with each file kept by keep. An entry that cannot be
// kept does not stop the others: all the failures are returned together.
func keepTree(srcDir, dstDir string, keep func(src, dst string) error) error {
	// Directory modes are applied after the walk, deepest first: a directory
	// captured as read-only could not otherwise receive its own children, and
	// a hardlink shares its file's mode but a new directory would come back as
	// 0755 whatever it was.
	type dirMode struct {
		path string
		info os.FileInfo
	}
	var dirs []dirMode
	var across copier
	var errs []error
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, err) // unreadable: the walk goes on past it
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		// The destination itself, when the tree being kept contains the
		// trash (`rm -rf ~/.synapse`), is skipped: walking into it would
		// copy the copy into itself until the path grew too long (finding
		// r2-atk5-06).
		if d.IsDir() && (path == dstDir || isTrashRoot(path)) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			info, ierr := d.Info()
			if ierr == nil {
				ierr = os.MkdirAll(target, 0o755)
			}
			if ierr != nil {
				errs = append(errs, ierr)
				return filepath.SkipDir
			}
			dirs = append(dirs, dirMode{target, info})
			return nil
		}
		err = keep(path, target)
		if errors.Is(err, syscall.EXDEV) {
			if err = across.copy(path, target); err != nil {
				os.Remove(target) // never leave half a copy to be put back
			}
		}
		if err != nil {
			errs = append(errs, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if cerr := copyMeta(dirs[i].path, dirs[i].info); cerr != nil {
			errs = append(errs, cerr)
		}
	}
	return errors.Join(errs...)
}

// copyFile copies src to dst, creating dst with the given mode.
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("copy %s to %s: %w", src, dst, err)
	}
	return nil
}

// The journal is shared by every synapse process of one user, so each change
// to it holds an exclusive lock on a sibling file (path + ".lock") for its
// whole read-modify-write. The lock lives beside the journal, not on it,
// because a pop replaces the journal file and a lock on the old file would
// not cover the new one. A rewrite goes to a temporary file that is synced
// and renamed into place, so a crash leaves the old journal or the new one,
// never a half-written one. A line that does not parse (an append cut off by
// a crash, or damage) is kept as it is and skipped, so one bad line cannot
// disable every undo.

// ErrJournalChanged is returned by PopLastJournalIf when the newest entry is
// no longer the one the caller showed the person, because another process
// appended or undid something in between.
var ErrJournalChanged = errors.New("the undo journal changed while the undo was being confirmed")

// withJournalLock runs fn holding the journal's exclusive lock.
func withJournalLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("locking undo journal %s: %w", path, err)
	}
	l, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("locking undo journal %s: %w", path, err)
	}
	defer l.Close()
	if err := syscall.Flock(int(l.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("locking undo journal %s: %w", path, err)
	}
	defer syscall.Flock(int(l.Fd()), syscall.LOCK_UN)
	return fn()
}

// JournalWritable reports whether an entry could be appended to the journal
// at path now: its lock and the journal itself open for writing. It creates
// them if absent and writes nothing.
func JournalWritable(path string) error {
	return withJournalLock(path, func() error {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return fmt.Errorf("opening undo journal %s: %w", path, err)
		}
		return f.Close()
	})
}

// AppendJournal appends e to the journal at path as one JSON line.
func AppendJournal(path string, e Entry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("encoding undo entry: %w", err)
	}
	return withJournalLock(path, func() error {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return fmt.Errorf("opening undo journal %s: %w", path, err)
		}
		// A line cut off by a crash has no newline; without one written first,
		// this entry would be glued onto it and lost with it (finding atk4-09).
		line := append(b, '\n')
		if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
			last := make([]byte, 1)
			if _, err := f.ReadAt(last, fi.Size()-1); err == nil && last[0] != '\n' {
				line = append([]byte{'\n'}, line...)
			}
		}
		if _, err := f.Write(line); err != nil {
			f.Close()
			return fmt.Errorf("writing undo journal %s: %w", path, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("writing undo journal %s: %w", path, err)
		}
		return nil
	})
}

// ReplaceJournal replaces the newest entry equal to old with new, or removes
// it when new is nil. Another session may have appended since old was written,
// so it need not be the last. If old is gone, nothing is written and the error
// is ErrJournalChanged: putting back an entry that was already undone would
// leave one that can never apply in front of every older one.
func ReplaceJournal(path string, old Entry, new *Entry) error {
	want, err := json.Marshal(old)
	if err != nil {
		return fmt.Errorf("encoding undo entry: %w", err)
	}
	var line []byte
	if new != nil {
		if line, err = json.Marshal(new); err != nil {
			return fmt.Errorf("encoding undo entry: %w", err)
		}
	}
	// An entry read back from the journal has lost the bytes of a name that is
	// not UTF-8, so old is compared as it would read.
	var read Entry
	if err := json.Unmarshal(want, &read); err != nil {
		return fmt.Errorf("decoding undo entry: %w", err)
	}
	if want, err = json.Marshal(read); err != nil {
		return fmt.Errorf("encoding undo entry: %w", err)
	}
	return withJournalLock(path, func() error {
		lines, err := readJournal(path)
		if err != nil {
			return err
		}
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].entry == nil {
				continue
			}
			if b, _ := json.Marshal(lines[i].entry); bytes.Equal(b, want) {
				if new == nil {
					lines = append(lines[:i], lines[i+1:]...)
				} else {
					lines[i].raw = line
				}
				return rewriteJournal(path, lines)
			}
		}
		if new != nil {
			return ErrJournalChanged
		}
		return nil
	})
}

// PeekLastJournal returns the most recent entry in the journal at path
// without removing it — for showing the user what an undo would do before
// they've confirmed it. ok is false (with a zero Entry) if the journal
// doesn't exist or holds no readable entry.
func PeekLastJournal(path string) (entry Entry, ok bool, err error) {
	lines, err := readJournal(path)
	if err != nil {
		return Entry{}, false, err
	}
	if i := lastEntry(lines); i >= 0 {
		return *lines[i].entry, true, nil
	}
	return Entry{}, false, nil
}

// UnreadableJournalLines counts the journal lines that do not parse as an
// entry and are therefore skipped, so a caller can say so.
func UnreadableJournalLines(path string) (int, error) {
	lines, err := readJournal(path)
	n := 0
	for _, l := range lines {
		if l.entry == nil {
			n++
		}
	}
	return n, err
}

// PopLastJournal removes the most recent entry from the journal at path and
// returns it. ok is false (with a zero Entry) if there is none. Callers that
// show the entry before removing it should use PopLastJournalIf, so that an
// entry another process added in the meantime is not removed unapplied.
func PopLastJournal(path string) (entry Entry, ok bool, err error) {
	err = withJournalLock(path, func() error {
		var e error
		entry, ok, e = popLocked(path, nil)
		return e
	})
	return entry, ok, err
}

// PopLastJournalIf removes the most recent entry only if it is still want,
// the entry the caller peeked and showed. Otherwise it removes nothing and
// returns ErrJournalChanged.
func PopLastJournalIf(path string, want Entry) error {
	return withJournalLock(path, func() error {
		_, ok, err := popLocked(path, &want)
		if err == nil && !ok {
			return ErrJournalChanged
		}
		return err
	})
}

// popLocked removes the last readable entry, if it equals want when want is
// set, keeping every other line, readable or not, byte for byte. The caller
// holds the lock.
func popLocked(path string, want *Entry) (Entry, bool, error) {
	lines, err := readJournal(path)
	if err != nil {
		return Entry{}, false, err
	}
	i := lastEntry(lines)
	if i < 0 {
		return Entry{}, false, nil
	}
	if want != nil {
		a, _ := json.Marshal(lines[i].entry)
		b, _ := json.Marshal(want)
		if !bytes.Equal(a, b) {
			return Entry{}, false, nil
		}
	}
	popped := *lines[i].entry
	if err := rewriteJournal(path, append(lines[:i], lines[i+1:]...)); err != nil {
		return Entry{}, false, err
	}
	return popped, true, nil
}

// rewriteJournal replaces the journal at path with lines. The caller holds the
// lock.
func rewriteJournal(path string, lines []journalLine) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".undo-journal-*")
	if err != nil {
		return fmt.Errorf("rewriting undo journal %s: %w", path, err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	w := bufio.NewWriter(tmp)
	for _, l := range lines {
		w.Write(l.raw)
		w.WriteByte('\n')
	}
	if err = w.Flush(); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("rewriting undo journal %s: %w", path, err)
	}
	return nil
}

// journalLine is one line of the journal: its bytes, and its entry when it
// parses.
type journalLine struct {
	raw   []byte
	entry *Entry
}

func lastEntry(lines []journalLine) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].entry != nil {
			return i
		}
	}
	return -1
}

// readJournal reads every non-empty line. A line of any length is read whole;
// one that does not parse is returned with a nil entry.
func readJournal(path string) ([]journalLine, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading undo journal %s: %w", path, err)
	}
	defer f.Close()

	var lines []journalLine
	r := bufio.NewReader(f)
	for {
		raw, rerr := r.ReadBytes('\n')
		raw = bytes.TrimRight(raw, "\n")
		if len(bytes.TrimSpace(raw)) > 0 {
			l := journalLine{raw: raw}
			var e Entry
			if json.Unmarshal(raw, &e) == nil {
				l.entry = &e
			}
			lines = append(lines, l)
		}
		if rerr == io.EOF {
			return lines, nil
		}
		if rerr != nil {
			return nil, fmt.Errorf("reading undo journal %s: %w", path, rerr)
		}
	}
}

// movedFile reports whether the line itself moved something from path p: a file
// the move carried, which undo has just put back, not one the line made.
func movedFile(e Entry, p string) bool {
	for _, m := range e.Moves {
		if m.OldPath == p {
			return true
		}
	}
	return false
}
