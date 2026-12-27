package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// racingFixture is the fixture with three folders each holding item.txt, the way the
// issue's reproductions lay them out.
func racingFixture(t *testing.T) string {
	t.Helper()
	wd := fixture(t)
	for _, d := range []string{"dir_a", "dir_b", "dir_c", "dir_e"} {
		os.MkdirAll(filepath.Join(wd, d), 0o755)
		if d != "dir_e" {
			os.WriteFile(filepath.Join(wd, d, "item.txt"), []byte(d+"\n"), 0o644)
		}
	}
	os.WriteFile(filepath.Join(wd, "list"), []byte("item.txt\n"), 0o644)
	return wd
}

// racesAtTheSameTime reports whether the analysis asks because a part of the line
// running at the same time changes what another part listed beforehand.
func racesAtTheSameTime(t *testing.T, wd, cmd string) bool {
	t.Helper()
	a := analyze(t, wd, cmd, true)
	for _, is := range a.Issues {
		if strings.Contains(is.Reason, "runs at the same time as") {
			return a.Verdict().Class == Unrecoverable
		}
	}
	return false
}

// TestGlobAndListRacesAsk (#481): a command whose words a glob expanded acts on the
// names the directory held before the line, so a name another stage adds there may or
// may not be in the set; rsync's decision rests on its destination and list files as
// they were before the line. Each asks. The same commands with nothing racing them,
// or racing somewhere they do not read, stay as they were.
func TestGlobAndListRacesAsk(t *testing.T) {
	wd := racingFixture(t)
	for _, cmd := range []string{
		"{ sleep 0.3; cp dir_a/* dir_e; } | touch dir_a/new.txt",
		"{ sleep 0.3; cp -r dir_a/* dir_e; } | touch dir_a/new.txt",
		"{ sleep 0.3; install dir_a/* dir_e; } | touch dir_a/new.txt",
		"{ sleep 0.3; for f in dir_a/*; do cp $f dir_e; done; } | touch dir_a/new.txt",
		"{ sleep 0.3; mv dir_a/* dir_e/; } | mv b.txt dir_a/",
		"cp dir_a/* dir_e & touch dir_a/new.txt",
		"{ sleep 0.3; rsync -a --files-from=list dir_a/ dir_c/; } | echo other > list",
		"rsync -a --files-from=list dir_a/ dir_c/ & echo other > list",
		"{ sleep 0.3; rsync -a --delete dir_a/ dir_c/; } | mv b.txt dir_c/",
		"rsync -a --delete dir_a/ dir_c/ & touch dir_c/keep",
	} {
		if !racesAtTheSameTime(t, wd, cmd) {
			t.Errorf("%s: want it to ask because a part running at the same time changes what it listed", cmd)
		}
	}
	for _, cmd := range []string{
		"{ sleep 0.3; cp dir_a/* dir_e; } | touch dir_c/new.txt",                   // elsewhere
		"{ sleep 0.3; cp dir_a/item.txt dir_e; } | touch dir_a/new.txt",            // no glob: the name is fixed
		"{ sleep 0.3; for f in dir_a/*; do cp $f dir_e; done; } | touch dir_b/new", // elsewhere
		"cp dir_a/* dir_e; touch dir_a/new.txt",                                    // after the copy, in order
		"{ sleep 0.3; rsync -a --files-from=list dir_a/ dir_c/; } | echo x > unrelated",
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } | touch dir_b/new.txt",
	} {
		if racesAtTheSameTime(t, wd, cmd) {
			t.Errorf("%s: asks about a race, but nothing races what it listed", cmd)
		}
	}
}

// TestRacingMoveOverwrittenInPlaceKeepsItsBytes (#481): when the stage that
// overwrites the destination of a later stage's move is demoted to a captured removal,
// the capture must hold the bytes. A hardlink shares the inode the move puts at the
// destination, which the other stage then writes through, so undo would hand back the
// overwriting stage's content.
func TestRacingMoveOverwrittenInPlaceKeepsItsBytes(t *testing.T) {
	wd := racingFixture(t)
	a := analyze(t, wd, "{ sleep 0.3; cp -r dir_a/. dir_c; } | mv b.txt dir_c/item.txt", false)
	for _, c := range a.Plan().Captures {
		if c.Path == filepath.Join(wd, "b.txt") {
			if c.Mechanism != Content {
				t.Fatalf("b.txt is captured as %s, which shares the inode the copy writes through", c.Mechanism)
			}
			return
		}
	}
	t.Fatalf("b.txt is not captured: %+v", a.Plan().Captures)
}
