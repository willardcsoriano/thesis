package effects

import (
	"path/filepath"
	"testing"
)

// #403: a moved file whose new name is written later on the line. The undo of the
// move would be a move back, which is wrong once the destination's content changed,
// so the source is captured; a hardlink capture shares the inode the write changes,
// so what is captured must be the bytes.
func TestMovedThenWrittenKeepsTheSourceBytes(t *testing.T) {
	for _, line := range []string{
		"mv a.txt b.txt && echo x > b.txt",
		"mv a.txt fresh.txt && echo x > fresh.txt",
		"mv a.txt b.txt; echo x >> b.txt",
		"mv a.txt tmp.txt && mv tmp.txt fresh.txt && echo x > fresh.txt",
		"mv a.txt t1 && mv t1 t2 && mv t2 fresh.txt && echo x > fresh.txt",
	} {
		t.Run(line, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, line, true)
			src := filepath.Join(wd, "a.txt")
			content := false
			for _, c := range a.Plan().Captures {
				if c.Path == src && c.Mechanism == Content {
					content = true
				}
			}
			if !content {
				t.Errorf("a.txt is not captured as content: verdict %v, plan %+v", a.Verdict().Class, a.Plan().Captures)
			}
		})
	}
}

// A move that is not written at its new name is still undone by moving back, with
// nothing copied; a directory is not a file a write goes through.
func TestMovedWithoutWriteStaysAMove(t *testing.T) {
	for _, line := range []string{
		"mv a.txt fresh.txt",
		"mv a.txt fresh.txt && cat fresh.txt",
		"mv a.txt fresh.txt && echo x > other.txt",
	} {
		t.Run(line, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, line, true)
			src := filepath.Join(wd, "a.txt")
			for _, c := range a.Plan().Captures {
				if c.Path == src {
					t.Errorf("a.txt is captured (%v) though only moved", c.Mechanism)
				}
			}
		})
	}
	wd := fixture(t)
	a := analyze(t, wd, "mv src moved && echo x > moved/new.txt", true)
	for _, e := range a.Effects {
		if e.Kind == Write && e.Path == filepath.Join(wd, "src") {
			t.Errorf("a directory source got a write effect: %+v", e)
		}
	}
}

// Review of #431: a write the analysis cannot place on the moved name still reaches
// the moved file's bytes, so the source is captured as content when the write is in a
// nested shell, under a folder the file was moved into and that was then moved, or
// after a removal of the moved name that may not run.
func TestMovedThenWrittenInTheHardShapesKeepsTheSourceBytes(t *testing.T) {
	for _, line := range []string{
		"mv a.txt notes2.md && bash -c 'echo x > notes2.md'",
		"mv a.txt notes2.md && sh -c 'echo x > notes2.md'",
		"mv a.txt notes2.md && eval 'echo x > notes2.md'",
		"mv a.txt logs/ && mv logs moved && echo x > moved/a.txt",
		"mv a.txt logs/ && mv logs moved && mv moved again && echo x > again/a.txt",
		"mv a.txt notes2.md && false && rm notes2.md; echo x > notes2.md",
		"mv a.txt notes2.md && true || rm notes2.md; echo x > notes2.md",
		"mv a.txt notes2.md && if false; then rm notes2.md; fi; echo x > notes2.md",
	} {
		t.Run(line, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, line, true)
			src := filepath.Join(wd, "a.txt")
			content := false
			for _, c := range a.Plan().Captures {
				if c.Path == src && c.Mechanism == Content {
					content = true
				}
			}
			if !content {
				t.Errorf("a.txt is not captured as content: verdict %v, plan %+v", a.Verdict().Class, a.Plan().Captures)
			}
		})
	}
}

// The removal of the moved name that does run ends the share: writing a new file under
// the name afterwards needs no copy of the source.
func TestMovedThenRemovedThenWrittenNeedsNoContentCopy(t *testing.T) {
	wd := fixture(t)
	a := analyze(t, wd, "mv a.txt notes2.md && rm notes2.md && echo x > notes2.md", true)
	for _, c := range a.Plan().Captures {
		if c.Path == filepath.Join(wd, "a.txt") && c.Mechanism == Content {
			t.Errorf("a.txt is copied though the moved name was removed first: %+v", c)
		}
	}
}

// #430: a file written inside a directory the line moved. The disk shows nothing at
// the new name until the line runs, so the write has to be read as one to the file
// at the directory's old name, whose bytes the capture must then hold.
func TestWriteInsideAMovedFolderKeepsTheOriginalBytes(t *testing.T) {
	for _, line := range []string{
		"mv src moved && echo x > moved/main.go",
		"mv src moved && echo x >> moved/main.go",
		"mv src moved && : > moved/main.go",
		"mv src moved && mv moved/main.go g && echo x > g",
		"mv src moved && mv moved/main.go moved/h && echo x > moved/h",
		"mv src moved; echo x > moved/main.go",
	} {
		t.Run(line, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, line, true)
			orig := filepath.Join(wd, "src", "main.go")
			content := false
			for _, c := range a.Plan().Captures {
				if c.Path == orig && c.Mechanism == Content {
					content = true
				}
			}
			if !content {
				t.Errorf("src/main.go is not captured as content: verdict %v, plan %+v", a.Verdict().Class, a.Plan().Captures)
			}
		})
	}
}

// A file the line makes inside a moved folder is a creation, and what is read from
// inside it is not a loss.
func TestNewFileInsideAMovedFolderNeedsNoCapture(t *testing.T) {
	for _, line := range []string{
		"mv src moved && echo x > moved/new.go",
		"mv src moved && cat moved/main.go",
	} {
		t.Run(line, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, line, true)
			orig := filepath.Join(wd, "src", "main.go")
			for _, c := range a.Plan().Captures {
				if c.Path == orig {
					t.Errorf("src/main.go is captured: %+v", c)
				}
			}
		})
	}
}
