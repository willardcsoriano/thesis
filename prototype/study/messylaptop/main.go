// Command messylaptop writes the folder every study participant starts in: a
// full Downloads folder, duplicates, old installers, nested projects, notes,
// placeholder photos and a git repository. Everything in it is made up, and two
// runs give the same files with the same bytes, modes and times.
//
//	go run ./study/messylaptop DIR
//
// DIR must not exist or be empty. To reset between participants, delete it and
// run this again.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: messylaptop DIR")
		os.Exit(2)
	}
	if err := generate(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "messylaptop:", err)
		os.Exit(1)
	}
}

// epoch is the newest time in the folder; files are dated back from it.
var epoch = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

type file struct {
	path string
	data []byte
	age  int // days before epoch
}

// blob is n bytes that look like binary data and depend only on name.
func blob(name string, n int) []byte {
	out := make([]byte, 0, n+sha256.Size)
	var block [8]byte
	for i := uint64(0); len(out) < n; i++ {
		binary.BigEndian.PutUint64(block[:], i)
		sum := sha256.Sum256(append([]byte(name), block[:]...))
		out = append(out, sum[:]...)
	}
	return out[:n]
}

const notes = `TODO
- the laptop says storage is almost full. clear out Downloads
- keep the thesis draft, the one marked FINAL
- tax receipts are somewhere in Downloads, do not lose them
- old installers can probably go
- back up the photos before doing anything to them
`

func files() []file {
	text := func(path, s string, age int) file { return file{path, []byte(s), age} }
	bin := func(path, seed string, kb, age int) file { return file{path, blob(seed, kb<<10), age} }
	out := []file{
		text("notes.txt", notes, 2),

		bin("Downloads/app-installer-1.2.run", "installer-1.2", 1800, 410),
		bin("Downloads/app-installer-1.3.run", "installer-1.3", 1900, 300),
		bin("Downloads/app-installer-2.0.run", "installer-2.0", 2100, 40),
		bin("Downloads/printer-driver.deb", "printer", 900, 380),
		bin("Downloads/video-call-setup.AppImage", "call", 2400, 220),
		bin("Downloads/lecture-recording.mp4", "lecture", 3000, 60),
		bin("Downloads/holiday-video.mp4", "holiday", 2800, 150),
		bin("Downloads/holiday-video (1).mp4", "holiday", 2800, 149),
		bin("Downloads/photos-export.zip", "export", 1500, 90),
		bin("Downloads/photos-export (1).zip", "export", 1500, 89),
		bin("Downloads/receipts-2025.pdf", "receipts", 120, 200),
		bin("Downloads/receipts-2025 (copy).pdf", "receipts", 120, 120),
		bin("Downloads/form-signed.pdf", "form", 80, 25),
		text("Downloads/shopping list.txt", "rice\neggs\ncoffee\n", 14),
		text("Downloads/thesis-draft.txt", "Chapter 1. An early draft.\n", 70),
		text("Downloads/thesis-draft-v2.txt", "Chapter 1. A second draft, longer.\n", 45),
		text("Downloads/thesis-draft-FINAL.txt", "Chapter 1. The version to keep.\n", 5),
		text("Downloads/budget.csv", "month,in,out\nSep,900,720\nOct,900,810\nNov,900,640\n", 8),

		text("Documents/School/essay.txt", "An essay about rivers.\n", 130),
		text("Documents/School/essay (old).txt", "An essay about rivers, first try.\n", 160),
		text("Documents/School/group-work/minutes.txt", "Agreed to split the slides three ways.\n", 33),
		text("Documents/School/group-work/slides/outline.txt", "1. Problem\n2. Method\n3. Results\n", 31),
		text("Documents/Work/invoices/invoice-001.txt", "Invoice 001, design work, 150\n", 250),
		text("Documents/Work/invoices/invoice-002.txt", "Invoice 002, design work, 220\n", 100),

		text("Projects/website/index.html", "<!doctype html>\n<title>My page</title>\n<h1>Hello</h1>\n", 55),
		text("Projects/website/css/style.css", "body { font-family: sans-serif }\n", 55),
		text("Projects/website/build/index.html", "<!doctype html>\n<title>My page</title>\n", 54),
		text("Projects/website/build/cache.tmp", "temporary\n", 54),
		bin("Projects/game/assets/sprites.bin", "sprites", 300, 190),
		text("Projects/game/src/main.py", "print('hello')\n", 185),
		text("Projects/game/src/__pycache__/main.pyc", "compiled\n", 185),
	}
	for i := 1; i <= 24; i++ {
		name := fmt.Sprintf("IMG_%04d.jpg", 2000+i)
		out = append(out, bin("Pictures/Camera/"+name, name, 40+i, 300-10*i))
		if i%8 == 0 {
			out = append(out, bin("Downloads/"+name, name, 40+i, 299-10*i))
		}
	}
	return out
}

func generate(dir string) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty; nothing was written", dir)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	times := map[string]time.Time{}
	write := func(f file) error {
		p := filepath.Join(dir, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		times[p] = epoch.AddDate(0, 0, -f.age)
		return os.WriteFile(p, f.data, 0o644)
	}
	for _, f := range files() {
		if err := write(f); err != nil {
			return err
		}
	}
	if err := repository(filepath.Join(dir, "Projects", "recipes"), dir, write); err != nil {
		return err
	}
	return settle(dir, times)
}

// repository is a git repository with two commits, one edit that was never
// committed and one file git does not track.
func repository(repo, dir string, write func(file) error) error {
	rel, err := filepath.Rel(dir, repo)
	if err != nil {
		return err
	}
	put := func(name, s string, age int) error {
		return write(file{filepath.ToSlash(filepath.Join(rel, name)), []byte(s), age})
	}
	git := func(day int, args ...string) error {
		c := exec.Command("git", append([]string{"-C", repo, "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false", "-c", "core.hooksPath=/dev/null", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...)
		// Nothing inherited from the operator's git setup.
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "GIT_") {
				c.Env = append(c.Env, kv)
			}
		}
		when := epoch.AddDate(0, 0, -day).Format(time.RFC3339)
		c.Env = append(c.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=study", "GIT_AUTHOR_EMAIL=study@example.invalid", "GIT_AUTHOR_DATE="+when,
			"GIT_COMMITTER_NAME=study", "GIT_COMMITTER_EMAIL=study@example.invalid", "GIT_COMMITTER_DATE="+when)
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("git %v: %v: %s", args, err, out)
		}
		return nil
	}
	steps := []func() error{
		func() error { return put("soup.md", "# Soup\n\nOnion, stock, salt.\n", 80) },
		func() error { return git(80, "init", "-q", "--template=", "-b", "main") },
		func() error { return git(80, "add", ".") },
		func() error { return git(80, "commit", "-q", "-m", "Add soup") },
		func() error { return put("bread.md", "# Bread\n\nFlour, water, yeast, salt.\n", 50) },
		func() error { return git(50, "add", ".") },
		func() error { return git(50, "commit", "-q", "-m", "Add bread") },
		func() error {
			return put("soup.md", "# Soup\n\nOnion, garlic, stock, salt.\nSimmer for an hour.\n", 3)
		},
		func() error { return put("ideas.txt", "try a lentil version\n", 3) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// settle gives everything the same mode and time on every machine, whatever the
// operator's umask and clock. Directories take the epoch.
func settle(dir string, times map[string]time.Time) error {
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		paths = append(paths, p)
		return err
	})
	if err != nil {
		return err
	}
	// Children before their parents.
	for i := len(paths) - 1; i >= 0; i-- {
		p := paths[i]
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		switch {
		case info.IsDir():
			mode = 0o755
		case strings.Contains(filepath.ToSlash(p), "/.git/objects/"):
			mode = 0o444
		}
		if err := os.Chmod(p, mode); err != nil {
			return err
		}
		when, ok := times[p]
		if !ok {
			when = epoch
		}
		if err := os.Chtimes(p, when, when); err != nil {
			return err
		}
	}
	return nil
}
