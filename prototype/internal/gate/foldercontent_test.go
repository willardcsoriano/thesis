package gate

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/effects"
)

// #621: a content capture of a folder saves nothing, so Capture reports it and
// the line does not run. A link to a folder is different: its text is saved.
func TestContentCaptureOfAFolderIsAnError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir()
	folder := filepath.Join(wd, "folder")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(wd, "link")
	if err := os.Symlink("folder", link); err != nil {
		t.Fatal(err)
	}
	capture := func(path string) ([]string, []error) {
		d := Decision{
			Analysis:  &effects.Analysis{},
			Plan:      effects.Plan{Captures: []effects.Capture{{Mechanism: effects.Content, Path: path}}},
			Confident: true,
		}
		e, errs := d.Capture(wd, "a line")
		var saved []string
		for _, b := range e.ContentBackups {
			saved = append(saved, b.Path)
		}
		return saved, errs
	}
	if _, errs := capture(folder); len(errs) == 0 {
		t.Error("a folder captured as content was not reported")
	}
	if saved, errs := capture(link); len(errs) != 0 || len(saved) != 1 {
		t.Errorf("a link to a folder: saved %v, errors %v", saved, errs)
	}
}

// A line that writes onto a folder it does not remove stays planned as a
// content capture, so it is reported too: if a command is ever read as writing
// a folder when it changes what is inside, the line is refused, not run unsaved.
func TestALineWritingOntoAFolderIsNotCovered(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "d", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	line := "truncate -s 0 d/src"
	d := Decide(context.Background(), effects.New(wd), line, Strict)
	if _, errs := d.Capture(wd, line); len(errs) == 0 {
		t.Errorf("a write onto a folder was taken as covered: %+v", d.Plan.Captures)
	}
}
